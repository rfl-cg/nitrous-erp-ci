package entregas

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/vendas"
)

// ---------- Separar a carga ----------

type SeparacaoLinhaEntregaInput struct {
	ID       uuid.UUID `json:"id" doc:"Id da linha de separação (itens da parada)"`
	Separado string    `json:"separado" doc:"Quantas unidades foram para o carro (0 até a quantidade do pedido). O valor é absoluto: repetir o envio dá o mesmo resultado"`
}

type SeparacaoEntregaInput struct {
	ConferidaPapel bool                         `json:"conferida_papel,omitempty" required:"false" doc:"«Conferido no papel»: marca tudo como separado por quem chama. As linhas de itens, se vierem, ajustam depois"`
	Itens          []SeparacaoLinhaEntregaInput `json:"itens,omitempty" required:"false" maxItems:"2000"`
}

// Separar grava o que foi para o carro. Não altera a venda: só a tabela de separação da carga.
func (s *Service) Separar(ctx context.Context, id uuid.UUID, in SeparacaoEntregaInput) (CargaEntrega, error) {
	if err := perms.Require(ctx, "vendas.entregas.criar|vendas.entregas.editar"); err != nil {
		return CargaEntrega{}, err
	}
	var out CargaEntrega
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, err := travarEntrega(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := podeOperar(ctx, tx, e.entregador); err != nil {
			if !perms.Has(ctx, "vendas.entregas.criar") {
				return err
			}
		}
		if e.status != StatusSeparando && e.status != StatusPronta {
			return apperr.Conflict("Esta carga já saiu ou foi encerrada; a separação não pode mais ser alterada.")
		}
		if in.ConferidaPapel {
			if _, err := tx.Exec(ctx, `UPDATE entrega_separacao_itens SET separado = quantidade, updated_at = now() WHERE entrega_id = $1`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE entregas SET conferida_papel = true WHERE id = $1`, id); err != nil {
				return err
			}
		}
		f := apperr.Fields{}
		for i, l := range in.Itens {
			v := num.Dec(f, fmt.Sprintf("itens[%d].separado", i), l.Separado)
			if v.IsNegative() || v.Exponent() < -3 {
				f.Add(fmt.Sprintf("itens[%d].separado", i), "Informe uma quantidade de 0 até a do pedido, com no máximo 3 casas.")
				continue
			}
			tag, err := tx.Exec(ctx, `UPDATE entrega_separacao_itens SET separado = $3, updated_at = now() WHERE id = $1 AND entrega_id = $2 AND quantidade >= $3`, l.ID, id, v)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				f.Add(fmt.Sprintf("itens[%d].id", i), "Linha não encontrada nesta carga, ou quantidade maior que a do pedido.")
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		var faltam int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM entrega_separacao_itens i JOIN entrega_paradas pa ON pa.id = i.parada_id WHERE i.entrega_id = $1 AND i.separado < i.quantidade AND pa.status NOT IN ('entregue', 'nao_entregue')`, id).Scan(&faltam); err != nil {
			return err
		}
		novo := StatusSeparando
		if faltam == 0 {
			novo = StatusPronta
		}
		p := authctx.Atual(ctx)
		if _, err := tx.Exec(ctx, `UPDATE entregas SET status = $2, separada_em = CASE WHEN $2 = 'pronta' THEN coalesce(separada_em, now()) ELSE NULL END,
			separada_por = CASE WHEN $2 = 'pronta' THEN coalesce(separada_por, $3) ELSE NULL END, updated_at = now() WHERE id = $1`, id, novo, num.UUIDOuNil(p.AtorID())); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "entrega", id, "separacao", map[string]any{"completa": faltam == 0, "papel": in.ConferidaPapel}); err != nil {
			return err
		}
		out, err = carregarEntrega(ctx, tx, id)
		return err
	})
	return out, err
}

type linhaEntrega struct {
	status     string
	entregador uuid.UUID
	loja       uuid.UUID
	numero     int64
}

func travarEntrega(ctx context.Context, tx pgx.Tx, id uuid.UUID) (linhaEntrega, error) {
	var e linhaEntrega
	err := tx.QueryRow(ctx, `SELECT status, entregador_id, loja_id, numero FROM entregas WHERE id = $1 FOR UPDATE`, id).Scan(&e.status, &e.entregador, &e.loja, &e.numero)
	if err == pgx.ErrNoRows {
		return e, apperr.NotFound("Entrega")
	}
	if err != nil {
		return e, err
	}
	return e, perms.RequireLoja(ctx, tx, e.loja)
}

// ---------- Sair, rota, cancelar ----------

// Sair marca a carga como em rota. Repetir não faz nada.
func (s *Service) Sair(ctx context.Context, id uuid.UUID) (CargaEntrega, error) {
	if err := perms.Require(ctx, "vendas.entregas.editar"); err != nil {
		return CargaEntrega{}, err
	}
	var out CargaEntrega
	saiu := false
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, err := travarEntrega(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := podeOperar(ctx, tx, e.entregador); err != nil {
			return err
		}
		switch e.status {
		case StatusEmRota, StatusConcluida:
			out, err = carregarEntrega(ctx, tx, id)
			return err
		case StatusCancelada:
			return apperr.Conflict("Esta carga foi cancelada.")
		}
		if _, err := tx.Exec(ctx, `UPDATE entregas SET status = 'em_rota', saiu_em = now(), aviso_saida_pendente = $2, updated_at = now() WHERE id = $1`, id, s.mensagens != nil); err != nil {
			return err
		}
		saiu = true
		var n int
		if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT count(*) FROM entrega_paradas WHERE entrega_id = $1`, id), &n); err != nil {
			return err
		}
		if err := publicar(ctx, tx, "entrega.saiu", id, e.loja, map[string]any{"id": id, "numero": e.numero, "loja_id": e.loja, "entregador_id": e.entregador, "paradas": n}); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "entrega", id, "saiu", map[string]any{"numero": e.numero}); err != nil {
			return err
		}
		out, err = carregarEntrega(ctx, tx, id)
		return err
	})
	if err == nil && saiu {
		s.enfileirarAvisosDepois(ctx, id) // ENT-05: «saiu para entrega» (desligado por padrão), fora do caminho da resposta
	}
	return out, err
}

type RotaEntregaInput struct {
	Paradas []uuid.UUID `json:"paradas" minItems:"1" maxItems:"100" doc:"Todas as paradas da carga, na nova ordem"`
}

// Reordenar muda a ordem da rota (o desenho do mapa e as chegadas previstas ficam do lado de quem mostra).
func (s *Service) Reordenar(ctx context.Context, id uuid.UUID, in RotaEntregaInput) (CargaEntrega, error) {
	if err := perms.Require(ctx, "vendas.entregas.criar|vendas.entregas.editar"); err != nil {
		return CargaEntrega{}, err
	}
	var out CargaEntrega
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		retrato, err := audit.Retratar(ctx, tx, `SELECT id, row_number() OVER (ORDER BY ordem, id) AS posicao FROM entrega_paradas WHERE entrega_id = $1`, id)
		if err != nil {
			return err
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "entrega", id, "reordenada", nil)
			}
		}()
		e, err := travarEntrega(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := podeOperar(ctx, tx, e.entregador); err != nil && !perms.Has(ctx, "vendas.entregas.criar") {
			return err
		}
		if e.status == StatusConcluida || e.status == StatusCancelada {
			return apperr.Conflict("Esta carga já foi encerrada.")
		}
		if err := aplicarOrdem(ctx, tx, id, in.Paradas); err != nil {
			return err
		}
		if err := invalidarCalculo(ctx, tx, id); err != nil {
			return err
		}
		out, err = carregarEntrega(ctx, tx, id)
		return err
	})
	return out, err
}

// Cancelar encerra uma carga que ninguém entregou. Com entrega feita, primeiro se desfaz a entrega.
func (s *Service) Cancelar(ctx context.Context, id uuid.UUID) (CargaEntrega, error) {
	if err := perms.Require(ctx, "vendas.entregas.excluir"); err != nil {
		return CargaEntrega{}, err
	}
	var out CargaEntrega
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, err := travarEntrega(ctx, tx, id)
		if err != nil {
			return err
		}
		if e.status == StatusCancelada {
			out, err = carregarEntrega(ctx, tx, id)
			return err
		}
		var feitas int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM entrega_paradas WHERE entrega_id = $1 AND status = 'entregue'`, id).Scan(&feitas); err != nil {
			return err
		}
		if feitas > 0 {
			return apperr.Conflict("Esta carga já tem entregas feitas. Desfaça cada uma antes de cancelar.")
		}
		if _, err := tx.Exec(ctx, `UPDATE entregas SET status = 'cancelada', cancelada_em = now(), updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "entrega", id, "cancelada", map[string]any{"numero": e.numero}); err != nil {
			return err
		}
		out, err = carregarEntrega(ctx, tx, id)
		return err
	})
	return out, err
}

// ---------- Na rua ----------

type PontoEntregaInput struct {
	Em        *time.Time `json:"em,omitempty" required:"false" doc:"Instante no aparelho (usado quando o envio ocorre depois, sem conexão)"`
	Lat       *float64   `json:"lat,omitempty" required:"false" minimum:"-90" maximum:"90"`
	Lng       *float64   `json:"lng,omitempty" required:"false" minimum:"-180" maximum:"180"`
	PrecisaoM *float64   `json:"precisao_m,omitempty" required:"false" minimum:"0"`
}

func (p PontoEntregaInput) validar(f apperr.Fields) {
	if (p.Lat == nil) != (p.Lng == nil) {
		f.Add("lat", "Informe latitude e longitude juntas.")
	}
}

func (p PontoEntregaInput) quando() time.Time {
	if p.Em != nil && !p.Em.After(time.Now().Add(5*time.Minute)) {
		return *p.Em
	}
	return time.Now()
}

type linhaParada struct {
	id, pedido, cliente uuid.UUID
	entrega             uuid.UUID
	status              string
	ordem               int
	areceber            decimal.Decimal
	baixas              []byte
}

// travarParada trava a carga e a parada e confere quem opera.
func (s *Service) travarParada(ctx context.Context, tx pgx.Tx, entregaID, paradaID uuid.UUID) (linhaEntrega, linhaParada, error) {
	e, err := travarEntrega(ctx, tx, entregaID)
	if err != nil {
		return e, linhaParada{}, err
	}
	if err := podeOperar(ctx, tx, e.entregador); err != nil {
		return e, linhaParada{}, err
	}
	var p linhaParada
	var cli *uuid.UUID
	err = tx.QueryRow(ctx, `SELECT pa.id, pa.pedido_id, pa.entrega_id, pa.status, pa.ordem, pa.a_receber, pa.baixas, pe.cliente_id
		FROM entrega_paradas pa JOIN pedidos pe ON pe.id = pa.pedido_id WHERE pa.id = $1 AND pa.entrega_id = $2 FOR UPDATE OF pa, pe`, paradaID, entregaID).
		Scan(&p.id, &p.pedido, &p.entrega, &p.status, &p.ordem, &p.areceber, &p.baixas, &cli)
	if err == pgx.ErrNoRows {
		return e, p, apperr.NotFound("Parada")
	}
	if cli != nil {
		p.cliente = *cli
	}
	return e, p, err
}

// vendaEntregavel diz se a venda ainda pode ser baixada e mudar de situação pela entrega: é venda, não foi excluída e a situação atual
// ainda fatura (lança estoque ou financeiro) e não é «cancelada» nem «devolvida». O pedido já está travado por `travarParada`.
func vendaEntregavel(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) (bool, string, error) {
	var etapa, nome string
	var excluida, fatura bool
	err := tx.QueryRow(ctx, `SELECT p.etapa, p.deleted_at IS NOT NULL, coalesce(sv.nome, ''), coalesce(sv.lanca_estoque OR sv.lanca_financeiro, false)
		FROM pedidos p LEFT JOIN situacoes_pedido sv ON sv.id = p.situacao_venda_id WHERE p.id = $1`, pedido).Scan(&etapa, &excluida, &nome, &fatura)
	if err == pgx.ErrNoRows {
		return false, "A venda não existe mais.", nil
	}
	if err != nil {
		return false, "", err
	}
	n := strings.ToLower(nome)
	switch {
	case excluida:
		return false, "A venda foi excluída no escritório.", nil
	case etapa != "venda":
		return false, "A venda voltou a ser orçamento no escritório.", nil
	case !fatura || strings.Contains(n, "cancelad") || strings.Contains(n, "devolvid"):
		return false, "A venda está «" + nome + "» no escritório.", nil
	}
	return true, "", nil
}

// Chegou registra a chegada do entregador na parada (e o ponto, quando há sinal de GPS).
func (s *Service) Chegou(ctx context.Context, entregaID, paradaID uuid.UUID, in PontoEntregaInput) (CargaEntrega, error) {
	if err := perms.Require(ctx, "vendas.entregas.editar"); err != nil {
		return CargaEntrega{}, err
	}
	f := apperr.Fields{}
	in.validar(f)
	if err := f.Err(); err != nil {
		return CargaEntrega{}, err
	}
	var out CargaEntrega
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, p, err := s.travarParada(ctx, tx, entregaID, paradaID)
		if err != nil {
			return err
		}
		if e.status == StatusCancelada || e.status == StatusConcluida {
			return apperr.Conflict("Esta carga já foi encerrada.")
		}
		if p.status == ParadaPendente || p.status == ParadaAdiada {
			if err := iniciarRota(ctx, tx, entregaID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE entrega_paradas SET status = 'chegou', chegou_em = $2, lat = $3, lng = $4, precisao_m = $5, updated_at = now() WHERE id = $1`,
				p.id, in.quando(), in.Lat, in.Lng, in.PrecisaoM); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "entrega", entregaID, "chegada_registrada", map[string]any{"parada_id": p.id}); err != nil {
				return err
			}
		}
		out, err = carregarEntrega(ctx, tx, entregaID)
		return err
	})
	return out, err
}

// iniciarRota põe a carga em rota se a saída ainda não foi registrada (a fila offline pode subir «chegou» antes de «saiu»).
func iniciarRota(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE entregas SET status = 'em_rota', saiu_em = coalesce(saiu_em, now()), updated_at = now() WHERE id = $1 AND status IN ('separando', 'pronta')`, id)
	return err
}

// concluirSeTerminou encerra a carga quando todas as paradas têm resultado final.
func concluirSeTerminou(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE entregas SET status = 'concluida', concluida_em = now(), updated_at = now()
		WHERE id = $1 AND status = 'em_rota' AND NOT EXISTS (SELECT 1 FROM entrega_paradas WHERE entrega_id = $1 AND status NOT IN ('entregue', 'nao_entregue'))`, id)
	return err
}

type AdiarEntregaInput struct {
	PontoEntregaInput
	Motivo string `json:"motivo,omitempty" required:"false" maxLength:"200"`
}

// Adiar manda a parada para o fim da rota.
func (s *Service) Adiar(ctx context.Context, entregaID, paradaID uuid.UUID, in AdiarEntregaInput) (CargaEntrega, error) {
	if err := perms.Require(ctx, "vendas.entregas.editar"); err != nil {
		return CargaEntrega{}, err
	}
	var out CargaEntrega
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, p, err := s.travarParada(ctx, tx, entregaID, paradaID)
		if err != nil {
			return err
		}
		if e.status == StatusCancelada || e.status == StatusConcluida {
			return apperr.Conflict("Esta carga já foi encerrada.")
		}
		if p.status == ParadaPendente || p.status == ParadaChegou {
			if err := iniciarRota(ctx, tx, entregaID); err != nil {
				return err
			}
			if err := paraOFim(ctx, tx, entregaID, p.id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE entrega_paradas SET status = 'adiada', motivo = $2, updated_at = now() WHERE id = $1`, p.id, strings.TrimSpace(in.Motivo)); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "entrega", entregaID, "parada_adiada", map[string]any{"parada_id": p.id}); err != nil {
				return err
			}
		}
		out, err = carregarEntrega(ctx, tx, entregaID)
		return err
	})
	return out, err
}

func paraOFim(ctx context.Context, tx pgx.Tx, entrega, parada uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE entrega_paradas SET ordem = (SELECT coalesce(max(ordem), 0) + 1 FROM entrega_paradas WHERE entrega_id = $1) WHERE id = $2`, entrega, parada)
	return err
}

type NaoEntregueEntregaInput struct {
	PontoEntregaInput
	Motivo string `json:"motivo" minLength:"1" maxLength:"200" doc:"O que aconteceu (cliente ausente, loja fechada, endereço não encontrado, recusou…)"`
	Depois string `json:"depois" enum:"tentar_hoje,voltar" doc:"tentar_hoje: vai para o fim da rota; voltar: retorna com a mercadoria (destinada a uma próxima carga)"`
	Foto   string `json:"foto,omitempty" required:"false" maxLength:"4000000" doc:"Foto da porta fechada (data URL JPEG/PNG/WebP), opcional"`
}

// NaoEntregue registra a falha. Com «tentar_hoje» a parada fica aberta no fim da rota; com «voltar» ela encerra e a venda
// volta a poder entrar em outra carga.
func (s *Service) NaoEntregue(ctx context.Context, entregaID, paradaID uuid.UUID, in NaoEntregueEntregaInput) (CargaEntrega, error) {
	if err := perms.Require(ctx, "vendas.entregas.editar"); err != nil {
		return CargaEntrega{}, err
	}
	f := apperr.Fields{}
	in.validar(f)
	if strings.TrimSpace(in.Motivo) == "" {
		f.Add("motivo", "Informe o ocorrido.")
	}
	foto, tipo := lerFoto(f, "foto", in.Foto)
	if err := f.Err(); err != nil {
		return CargaEntrega{}, err
	}
	var out CargaEntrega
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, p, err := s.travarParada(ctx, tx, entregaID, paradaID)
		if err != nil {
			return err
		}
		if e.status == StatusCancelada || e.status == StatusConcluida {
			return apperr.Conflict("Esta carga já foi encerrada.")
		}
		switch p.status {
		case ParadaNaoEntregue:
			out, err = carregarEntrega(ctx, tx, entregaID)
			return err
		case ParadaEntregue:
			return apperr.Conflict("Esta parada já foi entregue. Para alterar, desfaça a entrega.")
		}
		if err := iniciarRota(ctx, tx, entregaID); err != nil {
			return err
		}
		agora := in.quando()
		if in.Depois == "tentar_hoje" {
			if err := paraOFim(ctx, tx, entregaID, p.id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE entrega_paradas SET status = 'adiada', motivo = $2, depois = 'tentar_hoje', updated_at = now() WHERE id = $1`, p.id, strings.TrimSpace(in.Motivo)); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(ctx, `UPDATE entrega_paradas SET status = 'nao_entregue', motivo = $2, depois = 'voltar', concluida_em = $3, lat = $4, lng = $5, precisao_m = $6, updated_at = now() WHERE id = $1`,
				p.id, strings.TrimSpace(in.Motivo), agora, in.Lat, in.Lng, in.PrecisaoM); err != nil {
				return err
			}
			if err := concluirSeTerminou(ctx, tx, entregaID); err != nil {
				return err
			}
		}
		if foto != nil {
			if _, err := tx.Exec(ctx, `INSERT INTO entrega_provas (tenant_id, parada_id, foto, foto_tipo, colhida_em) VALUES (app_tenant(), $1, $2, $3, $4)
				ON CONFLICT (parada_id) DO UPDATE SET foto = EXCLUDED.foto, foto_tipo = EXCLUDED.foto_tipo, colhida_em = EXCLUDED.colhida_em`, p.id, foto, tipo, agora); err != nil {
				return err
			}
		}
		nv, err := numeroVendaDoPedido(ctx, tx, p.pedido)
		if err != nil {
			return err
		}
		if err := publicar(ctx, tx, "entrega.nao_entregue", entregaID, e.loja, map[string]any{"id": entregaID, "numero": e.numero, "loja_id": e.loja, "entregador_id": e.entregador,
			"parada_id": p.id, "pedido_id": p.pedido, "numero_venda": nv, "motivo": strings.TrimSpace(in.Motivo), "depois": in.Depois}); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "entrega", entregaID, "nao_entregue", map[string]any{"parada_id": p.id, "numero_venda": nv, "motivo": in.Motivo, "depois": in.Depois}); err != nil {
			return err
		}
		out, err = carregarEntrega(ctx, tx, entregaID)
		return err
	})
	return out, err
}

// numeroVendaDoPedido devolve o número da venda para o evento e a auditoria da parada. Venda sem número (ou que sumiu) devolve 0, como
// sempre; erro de banco (contexto cancelado, transação abortada) volta ao chamador em vez de seguir com 0 (ROB-51).
func numeroVendaDoPedido(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) (int64, error) {
	var nv int64
	_, err := db.Opcional(tx.QueryRow(ctx, `SELECT coalesce(numero_venda, 0) FROM pedidos WHERE id = $1`, pedido), &nv)
	return nv, err
}

// ---------- Entregar ----------

type EntregarParadaInput struct {
	PontoEntregaInput
	RecebeuNome      string `json:"recebeu_nome" minLength:"1" maxLength:"120" doc:"Quem recebeu"`
	Foto             string `json:"foto,omitempty" required:"false" maxLength:"4000000" doc:"Foto da entrega: data URL JPEG, PNG ou WebP (até 2,5 MB)"`
	Assinatura       string `json:"assinatura,omitempty" required:"false" maxLength:"360000" doc:"Traço da assinatura em PNG (data URL, até 256 KB), o mesmo do aceite presencial"`
	FormaRecebimento string `json:"forma_recebimento,omitempty" required:"false" enum:"dinheiro,pix,cartao,nao_recebi," doc:"Obrigatória quando a parada tem valor a receber"`
	ValorRecebido    string `json:"valor_recebido,omitempty" required:"false" doc:"Vazio: o valor a receber inteiro. A baixa parcial considera apenas o que foi recebido"`
}

const (
	maxFoto       = 2500 << 10
	maxAssinatura = 256 << 10
)

var (
	assinPNG  = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	jpegMagic = []byte{0xff, 0xd8, 0xff}
	webpRIFF  = []byte("RIFF")
)

// lerFoto valida e decodifica a foto (data URL). Vazio = sem foto.
func lerFoto(f apperr.Fields, campo, s string) ([]byte, string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, ""
	}
	cab, dados, ok := strings.Cut(s, ",")
	if !ok || !strings.HasPrefix(cab, "data:image/") || !strings.HasSuffix(cab, ";base64") {
		f.Add(campo, "A foto deve ser uma imagem (data URL base64).")
		return nil, ""
	}
	b, err := base64.StdEncoding.DecodeString(dados)
	if err != nil || len(b) < 16 {
		f.Add(campo, "A foto não é uma imagem válida.")
		return nil, ""
	}
	var tipo string
	switch {
	case bytes.HasPrefix(b, jpegMagic):
		tipo = "image/jpeg"
	case bytes.HasPrefix(b, assinPNG):
		tipo = "image/png"
	case bytes.HasPrefix(b, webpRIFF) && len(b) > 12 && string(b[8:12]) == "WEBP":
		tipo = "image/webp"
	default:
		f.Add(campo, "A foto deve ser JPEG, PNG ou WebP.")
		return nil, ""
	}
	if len(b) > maxFoto {
		f.Add(campo, "A foto é grande demais (até 2,5 MB).")
		return nil, ""
	}
	return b, tipo
}

func lerAssinatura(f apperr.Fields, s string) []byte {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	const pre = "data:image/png;base64,"
	if !strings.HasPrefix(s, pre) {
		f.Add("assinatura", "A assinatura deve ser um PNG (data URL).")
		return nil
	}
	b, err := base64.StdEncoding.DecodeString(s[len(pre):])
	if err != nil || !bytes.HasPrefix(b, assinPNG) {
		f.Add("assinatura", "A imagem da assinatura não é um PNG válido.")
		return nil
	}
	if len(b) > maxAssinatura {
		f.Add("assinatura", "A imagem da assinatura é grande demais (até 256 KB).")
		return nil
	}
	return b
}

type baixaFeita struct {
	LancamentoID uuid.UUID `json:"lancamento_id"`
	BaixaID      uuid.UUID `json:"baixa_id"`
	Valor        string    `json:"valor"`
}

// Entregar conclui a parada: grava a prova, baixa o que foi recebido na porta (no caixa do entregador) e, depois de confirmar tudo,
// muda a situação da venda. A parada, a prova e as baixas valem juntas (uma transação); a troca de situação roda em seguida pelo
// service de vendas e, se falhar, fica marcada em `pendencia` para o gestor reprocessar sem repetir a baixa.
func (s *Service) Entregar(ctx context.Context, entregaID, paradaID uuid.UUID, in EntregarParadaInput) (CargaEntrega, error) {
	if err := perms.Require(ctx, "vendas.entregas.editar"); err != nil {
		return CargaEntrega{}, err
	}
	f := apperr.Fields{}
	in.validar(f)
	if strings.TrimSpace(in.RecebeuNome) == "" {
		f.Add("recebeu_nome", "Informe quem recebeu.")
	}
	foto, fotoTipo := lerFoto(f, "foto", in.Foto)
	assinatura := lerAssinatura(f, in.Assinatura)
	if foto == nil && assinatura == nil {
		f.Add("foto", "Tire a foto ou colha a assinatura de quem recebeu.")
	}
	valor := decimal.Zero
	if strings.TrimSpace(in.ValorRecebido) != "" {
		valor = num.Moeda(f, "valor_recebido", in.ValorRecebido)
		if valor.IsNegative() {
			f.Add("valor_recebido", "Não pode ser negativo.")
		}
	}
	if err := f.Err(); err != nil {
		return CargaEntrega{}, err
	}
	var out CargaEntrega
	var pedidoID uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, p, err := s.travarParada(ctx, tx, entregaID, paradaID)
		if err != nil {
			return err
		}
		pedidoID = p.pedido
		if e.status == StatusCancelada {
			return apperr.Conflict("Esta carga foi cancelada.")
		}
		switch p.status {
		case ParadaEntregue: // reenvio: o que já foi feito vale
			out, err = carregarEntrega(ctx, tx, entregaID)
			return err
		case ParadaNaoEntregue:
			return apperr.Conflict("Esta parada foi marcada como não entregue. Para entregar, o gestor desfaz a falha.")
		}
		f := apperr.Fields{}
		forma := in.FormaRecebimento
		recebido := decimal.Zero
		var baixas []baixaFeita
		switch {
		case p.areceber.IsZero():
			if forma != "" {
				f.Add("forma_recebimento", "Esta parada não tem valor a receber.")
			}
			forma = ""
		case forma == "":
			f.Add("forma_recebimento", "Informe a forma de pagamento (dinheiro, Pix, cartão ou «não recebi»).")
		case forma == "nao_recebi":
		default:
			recebido = p.areceber
			if strings.TrimSpace(in.ValorRecebido) != "" {
				recebido = valor
			}
			if !recebido.IsPositive() || recebido.GreaterThan(p.areceber) {
				f.Add("valor_recebido", "Informe um valor maior que zero e até "+num.S2(p.areceber)+".")
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		agora := in.quando()
		pendencia := ""
		valida, motivoInvalida, err := vendaEntregavel(ctx, tx, p.pedido)
		if err != nil {
			return err
		}
		situacaoOK := false
		switch {
		case !valida: // a entrega e a prova ficam; nada é baixado nem muda de situação
			situacaoOK = true
			pendencia = motivoInvalida + " A entrega foi registrada, mas nenhuma baixa foi registrada e a situação não foi alterada: confira com o cliente e o Financeiro."
		case recebido.IsPositive():
			var resto decimal.Decimal
			baixas, resto, err = s.baixarNaPorta(ctx, tx, e, p, forma, recebido, agora)
			if err != nil {
				return err
			}
			if resto.IsPositive() {
				pendencia = "Pagamento já baixado no escritório; conferir (falta registrar a baixa de " + num.S2(resto) + " de " + num.S2(recebido) + " recebidos na porta)."
			}
		}
		if err := iniciarRota(ctx, tx, entregaID); err != nil {
			return err
		}
		if foto != nil || assinatura != nil {
			if _, err := tx.Exec(ctx, `INSERT INTO entrega_provas (tenant_id, parada_id, foto, foto_tipo, assinatura, colhida_em) VALUES (app_tenant(), $1, $2, $3, $4, $5)
				ON CONFLICT (parada_id) DO UPDATE SET foto = EXCLUDED.foto, foto_tipo = EXCLUDED.foto_tipo, assinatura = EXCLUDED.assinatura, colhida_em = EXCLUDED.colhida_em`,
				p.id, foto, coalesceStr(fotoTipo, "image/jpeg"), assinatura, agora); err != nil {
				return err
			}
		}
		// o ponto da porta: guarda o de quem entregou, se o GPS era bom, e mede a distância ao ponto anterior
		var dist *float64
		if in.Lat != nil && in.Lng != nil {
			if p.cliente != uuid.Nil {
				var plat, plng float64
				if err := tx.QueryRow(ctx, `SELECT lat, lng FROM entrega_portas WHERE pessoa_id = $1`, p.cliente).Scan(&plat, &plng); err == nil {
					d := distanciaM(plat, plng, *in.Lat, *in.Lng)
					dist = &d
				}
				if in.PrecisaoM == nil || *in.PrecisaoM <= 150 {
					if _, err := tx.Exec(ctx, `INSERT INTO entrega_portas (tenant_id, pessoa_id, lat, lng) VALUES (app_tenant(), $1, $2, $3)
						ON CONFLICT (pessoa_id) DO UPDATE SET lat = EXCLUDED.lat, lng = EXCLUDED.lng, atualizado_em = now()`, p.cliente, *in.Lat, *in.Lng); err != nil {
						return err
					}
				}
			}
		}
		bj, _ := json.Marshal(baixas)
		if _, err := tx.Exec(ctx, `UPDATE entrega_paradas SET status = 'entregue', concluida_em = $2, recebeu_nome = $3, forma_recebimento = $4, valor_recebido = $5,
			lat = coalesce($6, lat), lng = coalesce($7, lng), precisao_m = coalesce($8, precisao_m), distancia_m = $9, baixas = $10, situacao_ok = $11, pendencia = $12, updated_at = now()
			WHERE id = $1`, p.id, agora, strings.TrimSpace(in.RecebeuNome), forma, recebido, in.Lat, in.Lng, in.PrecisaoM, dist, bj, situacaoOK, pendencia); err != nil {
			return err
		}
		if err := concluirSeTerminou(ctx, tx, entregaID); err != nil {
			return err
		}
		nv, err := numeroVendaDoPedido(ctx, tx, p.pedido)
		if err != nil {
			return err
		}
		if err := publicar(ctx, tx, "entrega.entregue", entregaID, e.loja, map[string]any{"id": entregaID, "numero": e.numero, "loja_id": e.loja, "entregador_id": e.entregador,
			"parada_id": p.id, "pedido_id": p.pedido, "numero_venda": nv, "recebeu_nome": strings.TrimSpace(in.RecebeuNome), "valor_recebido": num.S2(recebido)}); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "entrega", entregaID, "entregue", map[string]any{"parada_id": p.id, "numero_venda": nv, "recebido": num.S2(recebido), "forma": forma})
	})
	if err != nil {
		return CargaEntrega{}, err
	}
	s.aplicarSituacao(ctx, entregaID, paradaID, pedidoID)
	s.enfileirarAvisos(ctx, entregaID, &paradaID, false) // ENT-05: «entregue» (desligado por padrão)
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = carregarEntrega(ctx, tx, entregaID)
		return err
	})
	return out, err
}

func coalesceStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// baixarNaPorta reparte o valor recebido pelas contas a receber em aberto da venda (a de vencimento mais antigo primeiro) e baixa cada
// uma no caixa do entregador, com a forma que o entregador informou.
func (s *Service) baixarNaPorta(ctx context.Context, tx pgx.Tx, e linhaEntrega, p linhaParada, forma string, valor decimal.Decimal, quando time.Time) ([]baixaFeita, decimal.Decimal, error) {
	var conta *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT conta_id FROM entregas WHERE id = $1`, p.entrega).Scan(&conta); err != nil {
		return nil, decimal.Zero, err
	}
	if conta == nil { // o caixa foi definido depois de a carga ser montada
		if err := tx.QueryRow(ctx, `SELECT conta_id FROM entrega_entregadores WHERE funcionario_id = $1`, e.entregador).Scan(&conta); err != nil {
			if err == pgx.ErrNoRows {
				return nil, decimal.Zero, apperr.Conflict("O entregador não tem caixa definido. Defina a conta dele em Entregas › Configurar.")
			}
			return nil, decimal.Zero, err
		}
	}
	tipos := map[string]string{"dinheiro": "dinheiro", "pix": "pix", "cartao": "cartao_credito"}
	var formaID *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM formas_pagamento WHERE tipo = $1 AND ativo ORDER BY ordem, nome LIMIT 1`, tipos[forma]).Scan(&formaID); err != nil && err != pgx.ErrNoRows {
		return nil, decimal.Zero, err
	}
	rows, err := tx.Query(ctx, `SELECT l.id, `+saldoSQL+` FROM lancamentos l WHERE l.origem = 'venda' AND l.origem_id = $1 AND l.tipo = 'receber' AND l.deleted_at IS NULL
		AND l.cancelado_em IS NULL AND `+saldoSQL+` > 0 ORDER BY l.vencimento, l.parcela, l.numero FOR UPDATE OF l`, p.pedido)
	if err != nil {
		return nil, decimal.Zero, err
	}
	type aberto struct {
		id    uuid.UUID
		saldo decimal.Decimal
	}
	var abertos []aberto
	for rows.Next() {
		var a aberto
		if err := rows.Scan(&a.id, &a.saldo); err != nil {
			rows.Close()
			return nil, decimal.Zero, err
		}
		abertos = append(abertos, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, decimal.Zero, err
	}
	nv, err := numeroVendaDoPedido(ctx, tx, p.pedido)
	if err != nil {
		return nil, decimal.Zero, err
	}
	resto := valor
	var feitas []baixaFeita
	for _, a := range abertos {
		if !resto.IsPositive() {
			break
		}
		v := decimal.Min(resto, a.saldo)
		id, err := s.fin.BaixarRecebimentoEmTx(ctx, tx, a.id, financeiro.LancamentoBaixaInput{
			Data: quando.In(br.Local()).Format("2006-01-02"), Valor: num.S2(v), FormaPagamentoID: formaID, ContaBancariaID: conta,
			Observacao: fmt.Sprintf("Recebido na entrega nº %d (venda %d)", e.numero, nv),
		})
		if err != nil {
			return nil, decimal.Zero, err
		}
		feitas = append(feitas, baixaFeita{LancamentoID: a.id, BaixaID: id, Valor: num.S2(v)})
		resto = resto.Sub(v)
	}
	// o escritório já pode ter baixado ou cancelado a conta: baixa só o que ainda está em aberto e devolve o resto para a pendência
	return feitas, resto, nil
}

// aplicarSituacao muda a situação da venda para a de «entregue» da empresa, pelo service de vendas (mesmas automações). Roda depois da
// transação da entrega e é repetível: a venda que já está na situação não dispara nada de novo.
func (s *Service) aplicarSituacao(ctx context.Context, entregaID, paradaID, pedidoID uuid.UUID) {
	var alvo *uuid.UUID
	var atual, anteriorSalvo *uuid.UUID
	var ja, valida bool
	var motivo string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT situacao_ok, situacao_anterior_id FROM entrega_paradas WHERE id = $1`, paradaID).Scan(&ja, &anteriorSalvo); err != nil {
			return err
		}
		if ja {
			return nil
		}
		var err error
		if _, err = tx.Exec(ctx, `SELECT 1 FROM pedidos WHERE id = $1 FOR UPDATE`, pedidoID); err != nil {
			return err
		}
		if valida, motivo, err = vendaEntregavel(ctx, tx, pedidoID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT situacao_entregue_id FROM entrega_config WHERE tenant_id = app_tenant()`).Scan(&alvo); err != nil && err != pgx.ErrNoRows {
			return err
		}
		return tx.QueryRow(ctx, `SELECT situacao_venda_id FROM pedidos WHERE id = $1`, pedidoID).Scan(&atual)
	})
	if err != nil || ja {
		return
	}
	registrar := func(ok bool, pendencia string, anterior *uuid.UUID) {
		_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
			// a pendência acumula (o aviso de «pagamento já baixado» sobrevive); só o aviso de troca de situação anterior é trocado pelo novo
			_, err := tx.Exec(ctx, `UPDATE entrega_paradas SET situacao_ok = $2,
				pendencia = btrim(CASE WHEN $3 <> '' AND position($3 in pendencia) > 0 THEN pendencia
					ELSE regexp_replace(pendencia, $5, '', 'g') || CASE WHEN $3 <> '' AND regexp_replace(pendencia, $5, '', 'g') <> '' THEN E'\n' ELSE '' END || $3 END, E'\n'),
				situacao_anterior_id = coalesce($4, situacao_anterior_id), updated_at = now() WHERE id = $1`, paradaID, ok, pendencia, anterior, reAvisoSituacao)
			return err
		})
	}
	if !valida { // a venda foi cancelada/devolvida/excluída depois da entrega: não muda a situação nem reabre estoque e financeiro
		registrar(true, motivo+" A situação não foi alterada pela entrega.", nil)
		return
	}
	if alvo == nil || (atual != nil && *atual == *alvo) { // nada a mudar
		registrar(true, "", nil)
		return
	}
	const alterada = "Situação alterada no escritório; não reaplicada."
	// nova tentativa: só reaplica se a venda continua na situação em que estava antes da entrega; senão vale a escolha do escritório
	if anteriorSalvo != nil && atual != nil && *atual != *anteriorSalvo {
		registrar(true, alterada, nil)
		return
	}
	if _, err := s.vendas.TrocarSituacaoDaEntrega(ctx, pedidoID, *alvo, atual); err != nil {
		if errors.Is(err, vendas.ErrSituacaoDiferente) { // mudou entre a leitura e a troca
			registrar(true, alterada, nil)
			return
		}
		msg := err.Error()
		if ae, ok := apperr.As(err); ok && ae != nil {
			msg = ae.Msg
		}
		slog.WarnContext(ctx, "entregas: a situação da venda não mudou", "entrega", entregaID, "parada", paradaID, "err", err)
		registrar(false, "A situação da venda não foi alterada: "+msg, atual)
		return
	}
	registrar(true, "", atual)
}

// reAvisoSituacao acha o aviso de troca de situação gravado na pendência da parada, para o novo substituir o anterior.
// Aceita o texto antigo (já salvo em paradas existentes) e o atual.
const reAvisoSituacao = `(^|\n)(A venda não mudou de situação|A situação da venda não foi alterada)[^\n]*`

// reprocessarPendentes tenta de novo, sozinho, as trocas de situação que falharam (situacao_ok = false) nas paradas entregues das cargas dadas
// (ou, sem ids, nas do entregador logado). Só repete uma parada depois de 1 minuto da última tentativa, para uma recusa persistente não
// virar uma tentativa a cada leitura. Devolve se tentou alguma.
func (s *Service) reprocessarPendentes(ctx context.Context, ids []uuid.UUID, minhas bool) bool {
	type alvo struct{ entrega, parada, pedido uuid.UUID }
	var alvos []alvo
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
		q := `SELECT pa.entrega_id, pa.id, pa.pedido_id FROM entrega_paradas pa JOIN entregas e ON e.id = pa.entrega_id
			WHERE pa.status = 'entregue' AND NOT pa.situacao_ok AND pa.updated_at < now() - interval '1 minute' AND e.status <> 'cancelada'`
		var args []any
		if minhas {
			me, ok := meuFuncionario(ctx, tx)
			if !ok {
				return nil
			}
			q += ` AND e.entregador_id = $1`
			args = append(args, me)
		} else {
			q += ` AND pa.entrega_id = ANY($1)`
			args = append(args, ids)
		}
		rows, err := tx.Query(ctx, q+` LIMIT 20`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a alvo
			if err := rows.Scan(&a.entrega, &a.parada, &a.pedido); err != nil {
				return err
			}
			alvos = append(alvos, a)
		}
		return rows.Err()
	})
	for _, a := range alvos {
		s.aplicarSituacao(ctx, a.entrega, a.parada, a.pedido)
		// a falha de novo também renova o updated_at, que segura a próxima tentativa
		_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE entrega_paradas SET updated_at = now() WHERE id = $1`, a.parada)
			return err
		})
	}
	return len(alvos) > 0
}

// Reprocessar tenta de novo a troca de situação de uma parada entregue (depois de o motivo da recusa ser resolvido).
func (s *Service) Reprocessar(ctx context.Context, entregaID, paradaID uuid.UUID) (CargaEntrega, error) {
	if err := perms.Require(ctx, "vendas.entregas.editar"); err != nil {
		return CargaEntrega{}, err
	}
	var pedido uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, p, err := s.travarParada(ctx, tx, entregaID, paradaID)
		if err != nil {
			return err
		}
		if p.status != ParadaEntregue {
			return apperr.Conflict("Só uma parada entregue tem situação a ajustar.")
		}
		pedido = p.pedido
		return nil
	})
	if err != nil {
		return CargaEntrega{}, err
	}
	s.aplicarSituacao(ctx, entregaID, paradaID, pedido)
	return s.Obter(ctx, entregaID)
}

// Desfazer desfaz uma entrega: estorna as baixas da porta, devolve a venda à situação em que estava e reabre a parada.
func (s *Service) Desfazer(ctx context.Context, entregaID, paradaID uuid.UUID) (CargaEntrega, error) {
	if err := perms.Require(ctx, "vendas.entregas.excluir"); err != nil {
		return CargaEntrega{}, err
	}
	var pedido uuid.UUID
	var anterior *uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, p, err := s.travarParada(ctx, tx, entregaID, paradaID)
		if err != nil {
			return err
		}
		if p.status != ParadaEntregue && p.status != ParadaNaoEntregue {
			return apperr.Conflict("Só uma parada entregue (ou devolvida) pode ser desfeita.")
		}
		pedido = p.pedido
		var baixas []baixaFeita
		if err := db.DecodificarJSON(p.baixas, &baixas, "entrega_paradas.baixas"); err != nil {
			return err
		}
		for _, b := range baixas {
			if err := s.fin.EstornarBaixaEmTx(ctx, tx, b.LancamentoID, b.BaixaID); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `SELECT situacao_anterior_id FROM entrega_paradas WHERE id = $1`, p.id).Scan(&anterior); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE entrega_paradas SET status = 'pendente', concluida_em = NULL, chegou_em = NULL, recebeu_nome = '', forma_recebimento = '', valor_recebido = 0,
			motivo = '', depois = '', baixas = '[]', situacao_ok = true, situacao_anterior_id = NULL, pendencia = '', updated_at = now() WHERE id = $1`, p.id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM entrega_provas WHERE parada_id = $1`, p.id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE entregas SET status = 'em_rota', concluida_em = NULL, updated_at = now() WHERE id = $1 AND status = 'concluida'`, entregaID); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "entrega", entregaID, "desfeita", map[string]any{"parada_id": p.id, "numero": e.numero, "baixas_estornadas": len(baixas)})
	})
	if err != nil {
		return CargaEntrega{}, err
	}
	if anterior != nil {
		// só devolve a situação se a venda ainda está na de «entregue»: se o escritório já mexeu, a escolha dele vale
		var naEntregue bool
		var entregueID *uuid.UUID
		// ROB-51: o desfazer já foi gravado na transação de cima, então o erro de banco aqui NÃO volta ao usuário (a resposta diria que
		// falhou o que já valeu). Vai ao log e a parada fica marcada com a pendência, o mesmo caminho de quando a troca de situação
		// falha. Sem linha de configuração (ou sem situação «entregue») entregueID fica nulo e naEntregue falso, como antes.
		errLer := s.db.Tx(ctx, func(tx pgx.Tx) error {
			var err error
			entregueID, naEntregue, err = situacaoEntregueDaVenda(ctx, tx, pedido)
			return err
		})
		switch {
		case errLer != nil:
			slog.ErrorContext(ctx, "entregas: não deu para conferir a situação da venda depois de desfazer", "entrega", entregaID, "err", errLer)
			s.marcarSituacaoNaoVoltou(ctx, paradaID)
		case naEntregue:
			if _, err := s.vendas.TrocarSituacaoDaEntrega(ctx, pedido, *anterior, entregueID); err != nil && !errors.Is(err, vendas.ErrSituacaoDiferente) {
				slog.WarnContext(ctx, "entregas: a situação anterior não voltou", "entrega", entregaID, "err", err)
				s.marcarSituacaoNaoVoltou(ctx, paradaID)
			}
		}
	}
	return s.Obter(ctx, entregaID)
}

// situacaoEntregueDaVenda lê a situação «entregue» da configuração e diz se a venda ainda está nela. Sem linha de configuração
// devolve nulo e falso (como sempre); erro de banco volta ao chamador (ROB-51).
func situacaoEntregueDaVenda(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) (entregueID *uuid.UUID, naEntregue bool, err error) {
	if _, err = db.Opcional(tx.QueryRow(ctx, `SELECT situacao_entregue_id FROM entrega_config WHERE tenant_id = app_tenant()`), &entregueID); err != nil {
		return nil, false, err
	}
	if _, err = db.Opcional(tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pedidos p JOIN entrega_config c ON c.tenant_id = app_tenant() WHERE p.id = $1 AND p.situacao_venda_id = c.situacao_entregue_id)`, pedido), &naEntregue); err != nil {
		return nil, false, err
	}
	return entregueID, naEntregue, nil
}

// marcarSituacaoNaoVoltou deixa na parada a pendência de ajustar a situação da venda à mão (o estorno já valeu).
func (s *Service) marcarSituacaoNaoVoltou(ctx context.Context, paradaID uuid.UUID) {
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE entrega_paradas SET situacao_ok = false, pendencia = 'O pagamento foi estornado, mas a venda continua na situação «entregue»: ajuste a situação na venda.' WHERE id = $1`, paradaID)
		return err
	}); err != nil {
		slog.ErrorContext(ctx, "entregas: a pendência da situação não foi gravada", "parada", paradaID, "err", err)
	}
}

// ---------- Prova (imagens) ----------

type ProvaImagem struct {
	Tipo  string
	Dados []byte
}

// Imagem devolve a foto ou o traço da assinatura de uma parada.
func (s *Service) Imagem(ctx context.Context, entregaID, paradaID uuid.UUID, qual string) (ProvaImagem, error) {
	if err := perms.Require(ctx, "vendas.entregas.ver"); err != nil {
		return ProvaImagem{}, err
	}
	var out ProvaImagem
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT e.loja_id FROM entrega_paradas pa JOIN entregas e ON e.id = pa.entrega_id WHERE pa.id = $1 AND e.id = $2`, paradaID, entregaID).Scan(&loja); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Prova")
			}
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		var foto, ass []byte
		var tipo string
		if err := tx.QueryRow(ctx, `SELECT foto, assinatura, foto_tipo FROM entrega_provas WHERE parada_id = $1`, paradaID).Scan(&foto, &ass, &tipo); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Prova")
			}
			return err
		}
		if qual == "assinatura" {
			out = ProvaImagem{Tipo: "image/png", Dados: ass}
		} else {
			out = ProvaImagem{Tipo: tipo, Dados: foto}
		}
		if len(out.Dados) == 0 {
			return apperr.NotFound("Prova")
		}
		return nil
	})
	return out, err
}

// ---------- Configuração ----------

type EntregadorContaEntrega struct {
	FuncionarioID   uuid.UUID `json:"funcionario_id"`
	FuncionarioNome string    `json:"funcionario_nome"`
	ContaID         uuid.UUID `json:"conta_id"`
	ContaNome       string    `json:"conta_nome"`
}

type ConfigEntregas struct {
	TilesURL             string                   `json:"tiles_url" doc:"Modelo do endereço das peças do mapa (ENT-03)"`
	PMTilesURL           string                   `json:"pmtiles_url" doc:"Arquivo PMTiles do mapa vetorial; vazio: usar as peças raster de tiles_url"`
	Atribuicao           string                   `json:"atribuicao" doc:"Crédito que deve aparecer sobre o mapa"`
	SituacaoEntregueID   *uuid.UUID               `json:"situacao_entregue_id" doc:"Situação de venda atribuída à venda na entrega (as automações da situação são executadas). Vazio: a situação não é alterada"`
	SituacaoEntregueNome string                   `json:"situacao_entregue_nome"`
	Entregadores         []EntregadorContaEntrega `json:"entregadores" doc:"Caixa de cada entregador: a conta que recebe o dinheiro e o Pix da porta"`
}

type ConfigEntregasInput struct {
	SituacaoEntregueID *uuid.UUID `json:"situacao_entregue_id,omitempty" required:"false"`
	Entregadores       []struct {
		FuncionarioID uuid.UUID `json:"funcionario_id"`
		ContaID       uuid.UUID `json:"conta_id"`
	} `json:"entregadores" maxItems:"200" doc:"A lista inteira: quem não está nela fica sem caixa"`
}

func (s *Service) ObterConfig(ctx context.Context) (ConfigEntregas, error) {
	if err := perms.Require(ctx, "vendas.entregas.ver"); err != nil {
		return ConfigEntregas{}, err
	}
	out := ConfigEntregas{Entregadores: []EntregadorContaEntrega{}}
	if s.mapas != nil {
		out.TilesURL, out.Atribuicao = s.mapas.DadosDoMapa()
		out.PMTilesURL = s.mapas.PMTilesDoMapa()
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT c.situacao_entregue_id, coalesce(sp.nome, '') FROM entrega_config c LEFT JOIN situacoes_pedido sp ON sp.id = c.situacao_entregue_id`).Scan(&out.SituacaoEntregueID, &out.SituacaoEntregueNome)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT x.funcionario_id, f.nome, x.conta_id, c.nome FROM entrega_entregadores x JOIN funcionarios f ON f.id = x.funcionario_id JOIN contas_bancarias c ON c.id = x.conta_id ORDER BY f.nome`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x EntregadorContaEntrega
			if err := rows.Scan(&x.FuncionarioID, &x.FuncionarioNome, &x.ContaID, &x.ContaNome); err != nil {
				return err
			}
			out.Entregadores = append(out.Entregadores, x)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) SalvarConfig(ctx context.Context, in ConfigEntregasInput) (ConfigEntregas, error) {
	if err := perms.Require(ctx, "vendas.auxiliares.editar"); err != nil {
		return ConfigEntregas{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		f := apperr.Fields{}
		if in.SituacaoEntregueID != nil {
			var etapa string
			if err := tx.QueryRow(ctx, `SELECT etapa FROM situacoes_pedido WHERE id = $1`, *in.SituacaoEntregueID).Scan(&etapa); err != nil || etapa != "venda" {
				f.Add("situacao_entregue_id", "Escolha uma situação de venda.")
			}
		}
		vistos := map[uuid.UUID]bool{}
		for i, x := range in.Entregadores {
			if vistos[x.FuncionarioID] {
				f.Add(fmt.Sprintf("entregadores[%d].funcionario_id", i), "Entregador repetido.")
			}
			vistos[x.FuncionarioID] = true
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM funcionarios WHERE id = $1 AND deleted_at IS NULL)`, x.FuncionarioID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				f.Add(fmt.Sprintf("entregadores[%d].funcionario_id", i), "Funcionário não encontrado.")
			}
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM contas_bancarias WHERE id = $1 AND ativo)`, x.ContaID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				f.Add(fmt.Sprintf("entregadores[%d].conta_id", i), "Conta não encontrada.")
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO entrega_config (tenant_id, situacao_entregue_id) VALUES (app_tenant(), $1)
			ON CONFLICT (tenant_id) DO UPDATE SET situacao_entregue_id = EXCLUDED.situacao_entregue_id, updated_at = now()`, in.SituacaoEntregueID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM entrega_entregadores`); err != nil {
			return err
		}
		for _, x := range in.Entregadores {
			if _, err := tx.Exec(ctx, `INSERT INTO entrega_entregadores (tenant_id, funcionario_id, conta_id) VALUES (app_tenant(), $1, $2)`, x.FuncionarioID, x.ContaID); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, "entrega_config", authctx.Atual(ctx).TenantID, "salva", map[string]any{"entregadores": len(in.Entregadores)})
	})
	if err != nil {
		return ConfigEntregas{}, err
	}
	return s.ObterConfig(ctx)
}

package estoque

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// EST-02: transferência em dois passos. Com `transferencia_transito` ligado na config do estoque, CriarTransferencia só dá a saída
// na origem e deixa a transferência «em_transito»; ReceberTransferencia (na loja de destino) confere itens e quantidades e dá a
// entrada; CancelarTransferencia devolve a saída à origem. Toda mudança de saldo passa por movimento.Aplicar.

type ReceberItemInput struct {
	Ordem       int    `json:"ordem" minimum:"1" doc:"Posição da linha na transferência (campo ordem dos itens)"`
	QtdRecebida string `json:"qtd_recebida" doc:"Quantidade recebida. Pode ser zero, menor (falta) ou maior (sobra) que a enviada"`
	Motivo      string `json:"motivo,omitempty" required:"false" maxLength:"500" doc:"Obrigatório quando a quantidade difere da enviada"`
}

type ReceberTransferenciaInput struct {
	Itens []ReceberItemInput `json:"itens,omitempty" required:"false" maxItems:"500" doc:"Apenas as linhas conferidas; a linha não informada é considerada recebida como enviada"`
	// ResolucaoFalta: perda (o que faltou continua baixado da origem) ou devolver_origem (volta ao saldo da origem). A sobra sai da origem.
	ResolucaoFalta string `json:"resolucao_falta,omitempty" required:"false" enum:"perda,devolver_origem," doc:"Tratamento da falta. Padrão: perda"`
}

type ACaminho struct {
	ItemID     uuid.UUID `json:"item_id"`
	LojaID     uuid.UUID `json:"loja_id" doc:"Loja de origem: a quantidade a caminho soma ao saldo dela, nunca ao do destino"`
	Quantidade string    `json:"quantidade"`
	Numeros    []int64   `json:"numeros" doc:"EST-09: números das transferências em trânsito que somam essa quantidade (para o tooltip da grade de saldo)"`
}

type FiltroACaminho struct {
	ItemID string `query:"item_id" doc:"Filtra por um produto; vazio: todos"`
}

func guardarLotesSaida(ctx context.Context, tx pgx.Tx, id uuid.UUID, ordem int, aloc []movimento.LoteQtd) error {
	if len(aloc) == 0 {
		return nil
	}
	raw, err := json.Marshal(aloc)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE transferencia_itens SET lotes = $3 WHERE transferencia_id = $1 AND ordem = $2`, id, ordem, raw)
	return err
}

// repartirLotes separa os lotes guardados na saída em «os primeiros qtd» e o resto (o que sobrou fica no último lote se qtd passar do total).
func repartirLotes(lotes []movimento.LoteQtd, qtd decimal.Decimal) (dentro, resto []movimento.LoteQtd) {
	restante := qtd
	for _, l := range lotes {
		q := decimal.Min(restante, l.Qtd)
		if q.IsPositive() {
			dentro = append(dentro, movimento.LoteQtd{LoteID: l.LoteID, Qtd: q})
			restante = restante.Sub(q)
		}
		if l.Qtd.Sub(q).IsPositive() {
			resto = append(resto, movimento.LoteQtd{LoteID: l.LoteID, Qtd: l.Qtd.Sub(q)})
		}
	}
	if restante.IsPositive() && len(dentro) > 0 { // sobra: acompanha o último lote
		dentro[len(dentro)-1].Qtd = dentro[len(dentro)-1].Qtd.Add(restante)
	}
	return
}

type linhaTransito struct {
	ordem int
	item  uuid.UUID
	qtd   decimal.Decimal
	custo decimal.Decimal
	lotes []movimento.LoteQtd
}

func lerLinhasTransito(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]linhaTransito, error) {
	rows, err := tx.Query(ctx, `SELECT ordem, item_id, quantidade, custo_unit, lotes FROM transferencia_itens WHERE transferencia_id = $1 ORDER BY ordem`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (linhaTransito, error) {
		var l linhaTransito
		var raw []byte
		err := r.Scan(&l.ordem, &l.item, &l.qtd, &l.custo, &raw)
		if err == nil && len(raw) > 0 {
			err = json.Unmarshal(raw, &l.lotes)
		}
		return l, err
	})
}

type cabecaTransito struct {
	numero               int64
	origem, destino      uuid.UUID
	origemNome, destNome string
	situacao             string
}

func travarTransferencia(ctx context.Context, tx pgx.Tx, id uuid.UUID) (cabecaTransito, error) {
	var c cabecaTransito
	err := tx.QueryRow(ctx, `SELECT t.numero, t.loja_origem_id, t.loja_destino_id, lo.nome, ld.nome, t.situacao
		FROM transferencias t JOIN lojas lo ON lo.id = t.loja_origem_id JOIN lojas ld ON ld.id = t.loja_destino_id WHERE t.id = $1 FOR UPDATE OF t`, id).
		Scan(&c.numero, &c.origem, &c.destino, &c.origemNome, &c.destNome, &c.situacao)
	if err == pgx.ErrNoRows {
		return c, apperr.NotFound("Transferência")
	}
	return c, err
}

func (s *Service) ReceberTransferencia(ctx context.Context, id uuid.UUID, in ReceberTransferenciaInput) (Transferencia, error) {
	if err := perms.Require(ctx, "estoque.transferencias.criar"); err != nil {
		return Transferencia{}, err
	}
	var out Transferencia
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := fechamento.ConferirDia(ctx, tx, fechamento.Estoque, br.Hoje()); err != nil {
			return err
		}
		c, err := travarTransferencia(ctx, tx, id)
		if err != nil {
			return err
		}
		// só quem tem acesso à loja de destino recebe (S-04)
		if err := perms.RequireLoja(ctx, tx, c.destino); err != nil {
			return err
		}
		if c.situacao != "em_transito" {
			return apperr.Conflict("Só é possível receber uma transferência em trânsito.")
		}
		linhas, err := lerLinhasTransito(ctx, tx, id)
		if err != nil {
			return err
		}
		precisao, err := num.LerPrecisao(ctx, tx)
		if err != nil {
			return err
		}
		f := apperr.Fields{}
		recebido := make(map[int]ReceberItemInput, len(in.Itens))
		indice := make(map[int]int, len(in.Itens)) // ordem -> posição no corpo, para o erro cair no campo certo
		for i, it := range in.Itens {
			indice[it.Ordem] = i
			if _, dup := recebido[it.Ordem]; dup {
				f.Add(fmt.Sprintf("itens.%d.ordem", i), "Linha repetida.")
			}
			achou := false
			for _, l := range linhas {
				achou = achou || l.ordem == it.Ordem
			}
			if !achou {
				f.Add(fmt.Sprintf("itens.%d.ordem", i), "Esta linha não existe na transferência.")
			}
			recebido[it.Ordem] = it
		}
		resolucao := in.ResolucaoFalta
		if resolucao == "" {
			resolucao = "perda"
		}
		negativo, err := movimento.PermiteNegativo(ctx, tx)
		if err != nil {
			return err
		}
		p := authctx.Atual(ctx)
		divergiu, temFalta := false, false
		type destino struct {
			l      linhaTransito
			rec    decimal.Decimal
			motivo string
		}
		var plano []destino
		for _, l := range linhas {
			rec, motivo := l.qtd, ""
			if r, ok := recebido[l.ordem]; ok {
				idx := indice[l.ordem]
				rec = precisao.Quantidade(f, fmt.Sprintf("itens.%d.qtd_recebida", idx), r.QtdRecebida)
				motivo = r.Motivo
				if rec.IsNegative() {
					f.Add(fmt.Sprintf("itens.%d.qtd_recebida", idx), "A quantidade não pode ser negativa.")
				}
				if !rec.Equal(l.qtd) && motivo == "" {
					f.Add(fmt.Sprintf("itens.%d.motivo", idx), "Informe o motivo da diferença.")
				}
			}
			if !rec.Equal(l.qtd) {
				divergiu = true
				temFalta = temFalta || rec.LessThan(l.qtd)
			}
			plano = append(plano, destino{l, rec, motivo})
		}
		if err := f.Err(); err != nil {
			return err
		}
		for _, d := range plano {
			l, rec := d.l, d.rec
			base := movimento.Mov{ItemID: l.item, Custo: l.custo, Origem: "transferencia", OrigemID: &id, Numero: c.numero, PermiteNegativo: true}
			// a sobra sai da origem no mesmo lote (o último) que o destino recebe; consequências na origem não exigem acesso a ela (M3)
			dentro, resto := repartirLotes(l.lotes, rec)
			if rec.IsPositive() {
				e := base
				e.LojaID, e.Tipo, e.Qtd, e.Lotes = c.destino, movimento.Entrada, rec, dentro
				e.Entidade, e.Desc = c.origemNome, fmt.Sprintf("Transferência nº %d de %s (recebida)", c.numero, c.origemNome)
				if _, err := movimento.Aplicar(ctx, tx, e); err != nil {
					return err
				}
			}
			switch {
			case rec.LessThan(l.qtd) && resolucao == "devolver_origem":
				e := base
				e.LojaID, e.Tipo, e.Qtd, e.Lotes, e.SemConferirLoja = c.origem, movimento.Entrada, l.qtd.Sub(rec), resto, true
				e.Entidade, e.Desc = c.destNome, fmt.Sprintf("Falta no recebimento da transferência nº %d (volta à origem)", c.numero)
				if _, err := movimento.Aplicar(ctx, tx, e); err != nil {
					return err
				}
			case rec.GreaterThan(l.qtd):
				e := base
				extra := rec.Sub(l.qtd)
				e.LojaID, e.Tipo, e.Qtd, e.SemConferirLoja, e.PermiteNegativo = c.origem, movimento.Saida, extra, true, negativo
				if n := len(l.lotes); n > 0 {
					e.Lotes = []movimento.LoteQtd{{LoteID: l.lotes[n-1].LoteID, Qtd: extra}}
				}
				e.Entidade, e.Desc = c.destNome, fmt.Sprintf("Sobra no recebimento da transferência nº %d (ajuste na origem)", c.numero)
				if _, err := movimento.Aplicar(ctx, tx, e); err != nil {
					if ae, ok := apperr.As(err); ok && ae.Kind == apperr.KindConflict {
						return apperr.Conflict("A sobra deixaria o estoque da loja de origem negativo: faça um ajuste de estoque na origem e receba novamente.")
					}
					return err
				}
			}
			var motivo *string
			if d.motivo != "" {
				motivo = &d.motivo
			}
			if _, err := tx.Exec(ctx, `UPDATE transferencia_itens SET qtd_recebida = $3::numeric, divergencia_motivo = $4 WHERE transferencia_id = $1 AND ordem = $2`, id, l.ordem, rec.String(), motivo); err != nil {
				return err
			}
		}
		situacao := "recebida"
		var res *string
		if divergiu {
			situacao = "recebida_com_divergencia"
		}
		if temFalta {
			res = &resolucao
		}
		if _, err := tx.Exec(ctx, `UPDATE transferencias SET situacao = $2, recebida_em = now(), recebida_por = $3, recebida_por_nome = $4, resolucao_falta = $5 WHERE id = $1`,
			id, situacao, p.AtorID(), num.Nz(p.Nome), res); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "transferencia", id, "recebido", map[string]any{"numero": c.numero, "situacao": situacao}); err != nil {
			return err
		}
		if err := notificacoes.ResolverAvisosTx(ctx, tx, notificacoes.TransferenciaChegando, id); err != nil {
			return err
		}
		out, err = obterTransferencia(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *Service) CancelarTransferencia(ctx context.Context, id uuid.UUID, conferir ...edicao.Conferencia) (Transferencia, error) {
	if err := perms.Require(ctx, "estoque.transferencias.criar"); err != nil {
		return Transferencia{}, err
	}
	var out Transferencia
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := fechamento.ConferirDia(ctx, tx, fechamento.Estoque, br.Hoje()); err != nil {
			return err
		}
		c, err := travarTransferencia(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, c.origem); err != nil {
			return err
		}
		if err := edicao.ConferirTudo(ctx, tx, conferir); err != nil {
			return err
		}
		if c.situacao != "em_transito" {
			return apperr.Conflict("Só é possível cancelar uma transferência em trânsito.")
		}
		var emitida bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM notas_fiscais WHERE transferencia_id = $1 AND status = 'autorizada')`, id).Scan(&emitida); err != nil {
			return err
		}
		if emitida {
			return apperr.Conflict("A NF-e desta transferência já foi autorizada: cancele a nota antes de cancelar a transferência.")
		}
		linhas, err := lerLinhasTransito(ctx, tx, id)
		if err != nil {
			return err
		}
		for _, l := range linhas {
			e := movimento.Mov{ItemID: l.item, Custo: l.custo, Origem: "transferencia", OrigemID: &id, Numero: c.numero, PermiteNegativo: true,
				LojaID: c.origem, Tipo: movimento.Entrada, Qtd: l.qtd, Lotes: l.lotes, Entidade: c.destNome,
				Desc: fmt.Sprintf("Transferência nº %d para %s cancelada (volta à origem)", c.numero, c.destNome)}
			if _, err := movimento.Aplicar(ctx, tx, e); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE transferencias SET situacao = 'cancelada', cancelada_em = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "transferencia", id, "cancelado", map[string]any{"numero": c.numero}); err != nil {
			return err
		}
		if err := notificacoes.ResolverAvisosTx(ctx, tx, notificacoes.TransferenciaChegando, id); err != nil {
			return err
		}
		out, err = obterTransferencia(ctx, tx, id)
		return err
	})
	return out, err
}

// ListarACaminho soma, por produto e loja de origem, o que está em trânsito (não é saldo disponível de ninguém).
func (s *Service) ListarACaminho(ctx context.Context, fl FiltroACaminho) ([]ACaminho, error) {
	if err := perms.Require(ctx, "estoque.transferencias.ver"); err != nil {
		return nil, err
	}
	out := []ACaminho{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		f := apperr.Fields{}
		var item *uuid.UUID
		if id, ok := db.IDFiltro(f, "item_id", fl.ItemID); ok {
			item = &id
		}
		if err := f.Err(); err != nil {
			return err
		}
		restrito, _, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT x.item_id, t.loja_origem_id, sum(x.quantidade), array_agg(DISTINCT t.numero ORDER BY t.numero)
			FROM transferencias t JOIN transferencia_itens x ON x.transferencia_id = t.id
			WHERE t.situacao = 'em_transito' AND ($1::uuid IS NULL OR x.item_id = $1)
			  AND ($2::uuid[] IS NULL OR t.loja_origem_id = ANY($2) OR t.loja_destino_id = ANY($2))
			GROUP BY x.item_id, t.loja_origem_id ORDER BY 1, 2`, item, restrito)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ACaminho, error) {
			var a ACaminho
			var q decimal.Decimal
			err := r.Scan(&a.ItemID, &a.LojaID, &q, &a.Numeros)
			a.Quantidade = q.String()
			return a, err
		})
		return err
	})
	return out, err
}

// avisarTransferenciaChegando (EST-09) põe no sino da loja de destino o aviso «transferência chegando»; EventoID é o id da transferência,
// para o recebimento ou o cancelamento resolverem o mesmo aviso.
func avisarTransferenciaChegando(ctx context.Context, tx pgx.Tx, id uuid.UUID, numero int64, origemNome, destNome string, destino uuid.UUID) error {
	_, err := notificacoes.AvisarLojaTx(ctx, tx, destino, notificacoes.NovoAviso{
		EventoID: id, Tipo: notificacoes.TransferenciaChegando,
		Titulo: fmt.Sprintf("Transferência nº %d em trânsito", numero),
		Texto:  fmt.Sprintf("Enviada de %s para %s; está em trânsito. Quando a mercadoria for entregue, registre o recebimento em Estoque › Transferências.", origemNome, destNome),
		Link:   "/estoque/transferencias",
	})
	return err
}

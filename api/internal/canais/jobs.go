package canais

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/texto"
)

// enfileirar cria um job, ou junta com o que já espera: dois pedidos iguais (mesma conta e mesma chave) ainda pendentes viram
// um só, com o payload mais novo e a hora mais cedo. Um job já reservado (em andamento) não conta: a mudança que chega
// enquanto ele corre gera outro, que enviará o valor mais recente.
func (s *Service) enfileirar(ctx context.Context, tx pgx.Tx, conta uuid.UUID, tipo, alvo, chave string, payload any, quando time.Time) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO mkt_jobs (id, tenant_id, conta_id, tipo, alvo, chave_idempotencia, payload, proxima_em)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7)
		ON CONFLICT (conta_id, chave_idempotencia) WHERE estado = 'pendente'
		DO UPDATE SET payload = EXCLUDED.payload, proxima_em = LEAST(mkt_jobs.proxima_em, EXCLUDED.proxima_em)`,
		uuid.Must(uuid.NewV7()), conta, tipo, alvo, chave, raw, quando)
	return err
}

// job é um job reservado por um trabalhador.
type job struct {
	ID         uuid.UUID
	Conta      ContaRef
	Tipo, Alvo string
	Payload    json.RawMessage
	Tentativas int
}

// reservarJobs escolhe os jobs vencidos de contas conectadas e os reserva. A escolha é em RODÍZIO entre as contas: a
// primeira de cada conta, depois a segunda de cada uma… assim uma conta com milhares de jobs não esgota a cota do canal
// (compartilhada por todas as empresas) antes das outras. Dentro da conta, por hora e ordem de criação.
func (s *Service) reservarJobs(ctx context.Context, tenant uuid.UUID) ([]job, error) {
	var out []job
	err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			WITH vencidos AS (
				SELECT j.id, row_number() OVER (PARTITION BY j.conta_id ORDER BY j.proxima_em, j.criado_em) AS rn, j.proxima_em
				FROM mkt_jobs j JOIN mkt_contas c ON c.id = j.conta_id AND c.situacao = 'conectada'
				WHERE (j.estado = 'pendente' AND j.proxima_em <= now()) OR (j.estado = 'reservado' AND j.reservado_ate < now())
			), escolhidos AS (
				SELECT j.id FROM mkt_jobs j JOIN vencidos v ON v.id = j.id ORDER BY v.rn, v.proxima_em LIMIT $1 FOR UPDATE OF j SKIP LOCKED
			)
			UPDATE mkt_jobs j SET estado = 'reservado', tentativas = j.tentativas + 1, reservado_ate = now() + $2::interval
			FROM escolhidos e, mkt_contas c WHERE j.id = e.id AND c.id = j.conta_id
			RETURNING j.id, j.conta_id, c.loja_id, c.canal, j.tipo, j.alvo, j.payload, j.tentativas`,
			s.cfg.LoteJobs, fmt.Sprintf("%d milliseconds", s.cfg.Reserva.Milliseconds()))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var j job
			if err := rows.Scan(&j.ID, &j.Conta.ID, &j.Conta.LojaID, &j.Conta.Canal, &j.Tipo, &j.Alvo, &j.Payload, &j.Tentativas); err != nil {
				return err
			}
			out = append(out, j)
		}
		return rows.Err()
	})
	return out, err
}

// processarJob executa um job e grava o resultado. Nada aqui fala com o banco enquanto espera o canal: o job está reservado.
func (s *Service) processarJob(ctx context.Context, tenant uuid.UUID, j job) {
	err := s.executar(ctx, tenant, j)
	s.concluirJob(ctx, tenant, j, err)
}

func (s *Service) executar(ctx context.Context, tenant uuid.UUID, j job) (err error) {
	defer jobs.Proteger(ctx, "canais: pânico no job", func(r any) {
		err = fmt.Errorf("pânico no job %s: %v", j.Tipo, r)
	}, "tipo", j.Tipo)
	switch j.Tipo {
	case JobEstoque:
		return s.jobEstoque(ctx, tenant, j)
	case JobPreco:
		return s.jobPreco(ctx, tenant, j)
	case JobSync:
		return s.jobSync(ctx, tenant, j)
	case JobPedido:
		return s.jobPedido(ctx, tenant, j)
	case JobAnuncio:
		return s.jobAnuncio(ctx, tenant, j)
	case JobPergunta:
		return s.jobPergunta(ctx, tenant, j)
	case JobMensagem:
		return s.jobMensagem(ctx, tenant, j)
	case JobNFe:
		return s.jobNFe(ctx, tenant, j)
	case JobPublicar:
		return s.jobPublicar(ctx, tenant, j)
	case JobPendentes:
		_, err := s.retentarPendencias(ctx, tenant, j.Conta)
		return err
	}
	return &conector.ErrRegra{Codigo: "tipo_desconhecido", Msg: "Tipo de tarefa desconhecido."}
}

// concluirJob decide o destino do job pelo erro:
//   - sem erro: feito;
//   - ErrRegra (o canal recusou por regra): falhou na hora, com o motivo em português (repetir não resolve);
//   - ErrLimite: volta para a fila depois do Retry-After do canal;
//   - ErrAutenticacao ou conta sem acesso: volta para a fila sem gastar tentativa (a conta está em «reconectar» e o job
//     só é escolhido de novo quando ela voltar);
//   - o resto (rede, 5xx, bug): espera crescente com variação, até MaxTentativas.
func (s *Service) concluirJob(ctx context.Context, tenant uuid.UUID, j job, erro error) {
	gravar, cancel := context.WithTimeout(context.WithoutCancel(sistema(ctx, tenant)), 15*time.Second)
	defer cancel()
	regra, ehRegra := conector.Regra(erro)
	var lim *conector.ErrLimite
	var aut *conector.ErrAutenticacao
	estado, quando, publico, tecnico, devolve := "feito", s.agora(), "", "", 0
	switch {
	case erro == nil:
	case ehRegra:
		estado, publico, tecnico = "falhou", regra.Msg, regra.Codigo
	case errors.As(erro, &lim):
		estado, quando, tecnico, devolve = "pendente", s.agora().Add(max(lim.Espera, s.cfg.Espera(1)/4)), "limite", 1
	case errors.As(erro, &aut) || errors.Is(erro, errContaIndisponivel):
		estado, quando, tecnico, devolve = "pendente", s.agora().Add(time.Minute), "sem acesso", 1
	case errors.Is(erro, context.Canceled):
		estado, quando, devolve = "pendente", s.agora(), 1 // desligamento: o job volta inteiro
	default:
		tecnico = texto.Limitar(erro.Error(), 500)
		if j.Tentativas >= s.cfg.MaxTentativas {
			estado, publico = "falhou", "O canal não respondeu depois de várias tentativas. Tente de novo mais tarde."
		} else {
			estado, quando = "pendente", s.agora().Add(s.cfg.Espera(j.Tentativas))
		}
	}
	err := s.db.Tx(gravar, func(tx pgx.Tx) error {
		var concluido *time.Time
		if estado == "feito" || estado == "falhou" {
			t := s.agora()
			concluido = &t
		}
		if estado == "pendente" {
			// pode já existir outro job pendente igual (mudança que chegou durante a execução): este se junta a ele
			var existe bool
			if err := tx.QueryRow(gravar, `SELECT EXISTS (SELECT 1 FROM mkt_jobs o JOIN mkt_jobs x ON x.id = $1 WHERE o.id <> x.id AND o.conta_id = x.conta_id
				AND o.chave_idempotencia = x.chave_idempotencia AND o.estado = 'pendente')`, j.ID).Scan(&existe); err != nil {
				return err
			}
			if existe {
				estado, concluido = "feito", func() *time.Time { t := s.agora(); return &t }()
				tecnico = "substituído por outro job pendente"
			}
		}
		_, err := tx.Exec(gravar, `UPDATE mkt_jobs SET estado = $2, proxima_em = $3, reservado_ate = NULL, tentativas = greatest(tentativas - $4, 0),
			erro_publico = $5, erro_tecnico = $6, concluido_em = $7 WHERE id = $1`, j.ID, estado, quando, devolve, publico, tecnico, concluido)
		if err != nil {
			return err
		}
		if estado == "falhou" {
			return s.registrar(gravar, tx, j.Conta.ID, "falha_job", "erro", publico, map[string]any{"job": j.ID, "tipo": j.Tipo, "alvo": j.Alvo})
		}
		return nil
	})
	if err != nil {
		slog.Error("canais: gravar o resultado do job", "job", j.ID, "err", err)
	}
}

// ---------- tipos de job ----------

type alvoPayload struct {
	AnuncioID  uuid.UUID  `json:"anuncio_id"`
	VariacaoID *uuid.UUID `json:"variacao_id,omitempty"`
	Preco      string     `json:"preco,omitempty"`
	Anuncios   bool       `json:"anuncios,omitempty"`
	Forcar     bool       `json:"forcar,omitempty"` // pedido explícito (reenviar, ressincronizar): ignora «já está no número certo» e as chaves «enviar»
}

// jobEstoque envia o saldo ATUAL (lido na hora do envio, nunca o valor que estava no evento) pela regra de estoque da conta:
// compartilhado = saldo da loja da conta (no kit, quantos kits os componentes formam), sem frações, nunca negativo, menos a reserva
// de segurança; reservado = a quantidade fixa do anúncio, limitada ao que há. Anúncio com a sincronização pausada, ou com «enviar
// estoque» desligado, não envia (a não ser num pedido explícito, que respeita só a pausa). Se o canal já tem o número, não chama.
func (s *Service) jobEstoque(ctx context.Context, tenant uuid.UUID, j job) error {
	var p alvoPayload
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return &conector.ErrRegra{Codigo: "payload", Msg: "Tarefa de estoque inválida."}
	}
	var extID, extVar string
	var itemID *uuid.UUID
	var enviada, fixa *int
	var pausada, envia bool
	var qtd int
	var enviar bool
	err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		variacaoEnvia := true
		if p.VariacaoID == nil {
			if err := tx.QueryRow(ctx, `SELECT a.ext_id, a.item_id, a.qtd_enviada, a.qtd_fixa, a.sync_pausada, a.envia_estoque FROM mkt_anuncios a WHERE a.id = $1 AND a.conta_id = $2`,
				p.AnuncioID, j.Conta.ID).Scan(&extID, &itemID, &enviada, &fixa, &pausada, &envia); err != nil {
				return err
			}
		} else if err := tx.QueryRow(ctx, `SELECT a.ext_id, v.ext_variacao_id, v.item_id, v.qtd_enviada, a.qtd_fixa, a.sync_pausada, a.envia_estoque, v.envia FROM mkt_variacoes v
			JOIN mkt_anuncios a ON a.id = v.anuncio_id WHERE v.id = $1 AND a.id = $2 AND a.conta_id = $3`, *p.VariacaoID, p.AnuncioID, j.Conta.ID).Scan(&extID, &extVar, &itemID, &enviada, &fixa, &pausada, &envia, &variacaoEnvia); err != nil {
			return err
		}
		if itemID == nil || pausada || !variacaoEnvia || (!envia && !p.Forcar) {
			return nil
		}
		saldo, controla, err := saldoDisponivel(ctx, tx, *itemID, j.Conta.LojaID)
		if err != nil || !controla {
			return err
		}
		cfg, _, err := lerConfig(ctx, tx, j.Conta.ID)
		if err != nil {
			return err
		}
		qtd, enviar = quantidadeParaCanal(saldo, cfg, fixa), true
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // o anúncio foi apagado: nada a enviar
	}
	if err != nil {
		return err
	}
	if !enviar {
		return nil // sem vínculo, pausado ou desligado: nada a enviar
	}
	if !p.Forcar && enviada != nil && *enviada == qtd {
		return nil // o canal já tem este número
	}
	err = s.chamarCanal(ctx, tenant, j.Conta, func(c context.Context, cn conector.Conector, cr conector.Credencial) error {
		return cn.AtualizarEstoque(c, cr, conector.Alvo{AnuncioExtID: extID, VariacaoExtID: extVar}, qtd)
	})
	if err != nil {
		return err
	}
	return s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		if p.VariacaoID != nil {
			_, err := tx.Exec(ctx, `UPDATE mkt_variacoes SET qtd_enviada = $2, qtd_canal = $2 WHERE id = $1`, *p.VariacaoID, qtd)
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE mkt_anuncios SET qtd_enviada = $2, qtd_canal = $2 WHERE id = $1`, p.AnuncioID, qtd)
		return err
	})
}

// jobPreco envia o preço do anúncio. Sem preço no payload, o job CALCULA pela regra do canal na hora do envio (preço fixo do
// anúncio, ou o do produto com o ajuste e o arredondamento) e a margem mínima barra o que daria prejuízo: o preço não vai, o
// estado do anúncio vira «abaixo da margem» e o job falha com o motivo (que a atividade da conta registra). Com preço no payload
// (uso interno), o valor vai como está.
func (s *Service) jobPreco(ctx context.Context, tenant uuid.UUID, j job) error {
	var p alvoPayload
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return &conector.ErrRegra{Codigo: "payload", Msg: "Tarefa de preço inválida."}
	}
	var preco decimal.Decimal
	if p.Preco != "" {
		var err error
		if preco, err = decimal.NewFromString(p.Preco); err != nil || !preco.IsPositive() {
			return &conector.ErrRegra{Codigo: "payload", Msg: "Preço inválido."}
		}
	}
	var extID, extVar string
	var atual *decimal.Decimal
	var recusa *conector.ErrRegra
	var enviar bool
	err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		var itemID, anuncioItem *uuid.UUID
		var fixo *decimal.Decimal
		var pausada, envia bool
		variacaoEnvia := true
		if p.VariacaoID != nil {
			if err := tx.QueryRow(ctx, `SELECT v.ext_variacao_id, v.item_id, v.envia FROM mkt_variacoes v WHERE v.id = $1 AND v.anuncio_id = $2`, *p.VariacaoID, p.AnuncioID).Scan(&extVar, &itemID, &variacaoEnvia); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `SELECT a.ext_id, a.preco_canal, a.item_id, a.preco_fixo, a.sync_pausada, a.envia_preco FROM mkt_anuncios a WHERE a.id = $1 AND a.conta_id = $2`,
			p.AnuncioID, j.Conta.ID).Scan(&extID, &atual, &anuncioItem, &fixo, &pausada, &envia); err != nil {
			return err
		}
		if p.Preco != "" {
			enviar = true
			return nil
		}
		if p.VariacaoID == nil {
			itemID = anuncioItem
		}
		if itemID == nil || pausada || !variacaoEnvia || (!envia && !p.Forcar) {
			return nil
		}
		cfg, _, err := lerConfig(ctx, tx, j.Conta.ID)
		if err != nil {
			return err
		}
		r, err := calcularPreco(ctx, tx, *itemID, j.Conta.LojaID, cfg, fixo)
		if err != nil {
			return err
		}
		if r.Status != PrecoOK {
			if p.VariacaoID == nil {
				if _, err := tx.Exec(ctx, `UPDATE mkt_anuncios SET preco_esperado = $2, preco_status = $3, preco_motivo = $4 WHERE id = $1`, p.AnuncioID, nullDec(r.Esperado), r.Status, r.Motivo); err != nil {
					return err
				}
			}
			recusa = &conector.ErrRegra{Codigo: r.Status, Msg: r.Motivo}
			return nil
		}
		preco, enviar = r.Esperado, true
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if recusa != nil {
		return recusa // o estado já foi gravado; a falha vai para a atividade da conta
	}
	if !enviar {
		return nil
	}
	if p.VariacaoID == nil && !p.Forcar && atual != nil && atual.Equal(preco) {
		return s.reavaliar(ctx, tenant, j.Conta.ID, p.AnuncioID)
	}
	err = s.chamarCanal(ctx, tenant, j.Conta, func(c context.Context, cn conector.Conector, cr conector.Credencial) error {
		return cn.AtualizarPreco(c, cr, conector.Alvo{AnuncioExtID: extID, VariacaoExtID: extVar}, preco)
	})
	if err != nil {
		return err
	}
	if p.VariacaoID != nil {
		return nil
	}
	if err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE mkt_anuncios SET preco_canal = $2 WHERE id = $1`, p.AnuncioID, preco.StringFixed(2))
		return err
	}); err != nil {
		return err
	}
	return s.reavaliar(ctx, tenant, j.Conta.ID, p.AnuncioID)
}

// reavaliar refaz o estado do preço de um anúncio (depois de enviar, ou de ver que o canal já tem o preço certo).
func (s *Service) reavaliar(ctx context.Context, tenant, conta, anuncio uuid.UUID) error {
	return s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		cfg, _, err := lerConfig(ctx, tx, conta)
		if err != nil {
			return err
		}
		_, err = s.avaliarPreco(ctx, tx, anuncio, cfg)
		return err
	})
}

func nullDec(d decimal.Decimal) *decimal.Decimal {
	if d.IsPositive() {
		return &d
	}
	return nil
}

// jobPedido busca de novo um pedido que o canal avisou e o entrega a AoPedido (idempotente por id externo).
func (s *Service) jobPedido(ctx context.Context, tenant uuid.UUID, j job) error {
	var ped conector.PedidoCanal
	err := s.chamarCanal(ctx, tenant, j.Conta, func(c context.Context, cn conector.Conector, cr conector.Credencial) error {
		var err error
		ped, err = cn.ObterPedido(c, cr, j.Alvo)
		return err
	})
	if err != nil {
		return err
	}
	return s.receberPedido(ctx, tenant, j.Conta, ped)
}

// jobAnuncio busca de novo os anúncios que o canal avisou (alvo = ids separados por vírgula ou um só) e atualiza o espelho.
func (s *Service) jobAnuncio(ctx context.Context, tenant uuid.UUID, j job) error {
	var anuncios []conector.Anuncio
	err := s.chamarCanal(ctx, tenant, j.Conta, func(c context.Context, cn conector.Conector, cr conector.Credencial) error {
		var err error
		anuncios, err = cn.ObterAnuncios(c, cr, []string{j.Alvo})
		return err
	})
	if err != nil {
		return err
	}
	return s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		for _, a := range anuncios {
			if err := s.gravarAnuncio(ctx, tx, j.Conta.ID, a); err != nil {
				return err
			}
		}
		return nil
	})
}

// gravarAnuncio atualiza o espelho do anúncio no Nitrous e refaz o vínculo automático (por SKU) e o estado do preço. Não mexe no
// que foi ligado à mão nem no que foi enviado. O permalink só é gravado se for http(s) (permalinkSeguro, SEG-34). Anúncio que passa a ter produto ligado ganha o envio do estoque; com «enviar o
// preço automaticamente», o preço do canal que destoa da regra é corrigido.
func (s *Service) gravarAnuncio(ctx context.Context, tx pgx.Tx, conta uuid.UUID, a conector.Anuncio) error {
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO mkt_anuncios (id, tenant_id, conta_id, ext_id, titulo, permalink, sku, estado_canal, preco_canal, qtd_canal)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (conta_id, ext_id) DO UPDATE SET titulo = EXCLUDED.titulo, permalink = EXCLUDED.permalink, sku = EXCLUDED.sku, estado_canal = EXCLUDED.estado_canal,
			preco_canal = EXCLUDED.preco_canal, qtd_canal = EXCLUDED.qtd_canal, visto_em = now() RETURNING id`,
		uuid.Must(uuid.NewV7()), conta, a.ExtID, a.Titulo, permalinkSeguro(a.Permalink), a.SKU, a.Estado, a.Preco.StringFixed(2), a.Qtd).Scan(&id); err != nil {
		return err
	}
	for _, v := range a.Variacoes {
		if _, err := tx.Exec(ctx, `INSERT INTO mkt_variacoes (id, tenant_id, anuncio_id, ext_variacao_id, sku, qtd_canal) VALUES ($1, app_tenant(), $2, $3, $4, $5)
			ON CONFLICT (anuncio_id, ext_variacao_id) DO UPDATE SET sku = EXCLUDED.sku, qtd_canal = EXCLUDED.qtd_canal`,
			uuid.Must(uuid.NewV7()), id, v.ExtID, v.SKU, v.Qtd); err != nil {
			return err
		}
	}
	novo, err := s.vincularAuto(ctx, tx, id)
	if err != nil {
		return err
	}
	if novo {
		if err := s.enfileirarEstoqueAnuncio(ctx, tx, conta, id, false); err != nil {
			return err
		}
	}
	cfg, _, err := lerConfig(ctx, tx, conta)
	if err != nil {
		return err
	}
	status, err := s.avaliarPreco(ctx, tx, id, cfg)
	if err != nil {
		return err
	}
	if cfg.EnviarAutomatico && status == PrecoDivergente {
		var pausada bool
		if err := tx.QueryRow(ctx, `SELECT sync_pausada FROM mkt_anuncios WHERE id = $1`, id).Scan(&pausada); err != nil {
			return err
		}
		if !pausada {
			return s.enfileirar(ctx, tx, conta, JobPreco, id.String(), "preco:"+id.String(), alvoPayload{AnuncioID: id}, s.agora())
		}
	}
	return nil
}

const (
	janelaPrimeiraSyncDias = 30
	paginasPorSync         = 100
)

// jobSync é a consulta de reserva: cobre o aviso perdido, o canal fora do ar e a primeira conexão. Lista os pedidos
// alterados desde o marco (30 dias na primeira vez), entrega cada um a AoPedido e avança o marco. Com payload.anuncios,
// também atualiza o espelho dos anúncios. Se o canal limitar no meio, o job volta para a fila e retoma do marco antigo
// (a importação é idempotente).
func (s *Service) jobSync(ctx context.Context, tenant uuid.UUID, j job) error {
	var p alvoPayload
	// ROB-72: payload quebrado falha o job com a causa (não roda «do início», sem o marco e sem a opção de anúncios).
	if err := db.DecodificarJSON(j.Payload, &p, "mkt_jobs.payload"); err != nil {
		return &conector.ErrRegra{Codigo: "payload", Msg: "Tarefa de sincronização inválida: o conteúdo gravado está ilegível."}
	}
	inicio := s.agora()
	var marco *time.Time
	if err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT marco_pedidos FROM mkt_contas WHERE id = $1`, j.Conta.ID).Scan(&marco)
	}); err != nil {
		return err
	}
	desde := inicio.AddDate(0, 0, -janelaPrimeiraSyncDias)
	if marco != nil {
		desde = *marco
	}
	recursos := conector.Recursos{}
	if cn, ok := s.reg.Obter(j.Conta.Canal); ok {
		recursos = cn.Recursos()
	}
	novos := 0
	if recursos.Pedidos {
		cursor := ""
		for pag := 0; pag < paginasPorSync; pag++ {
			var pagina conector.Pagina[conector.PedidoCanal]
			err := s.chamarCanal(ctx, tenant, j.Conta, func(c context.Context, cn conector.Conector, cr conector.Credencial) error {
				var err error
				pagina, err = cn.ListarPedidos(c, cr, desde, cursor)
				return err
			})
			if err != nil {
				return err
			}
			for _, ped := range pagina.Itens {
				if err := s.receberPedido(ctx, tenant, j.Conta, ped); err != nil {
					return err
				}
			}
			novos += len(pagina.Itens)
			if pagina.Proximo == "" {
				break
			}
			cursor = pagina.Proximo
		}
	}
	if recursos.Pedidos {
		if _, err := s.retentarPendencias(ctx, tenant, j.Conta); err != nil {
			return err
		}
	}
	if err := s.sincronizarPerguntas(ctx, tenant, j.Conta); err != nil { // CV-09: o aviso perdido de pergunta (sem efeito em canal sem perguntas)
		return err
	}
	anuncios := 0
	if p.Anuncios && recursos.Anuncios {
		cursor := ""
		for pag := 0; pag < paginasPorSync; pag++ {
			var pagina conector.Pagina[conector.Anuncio]
			err := s.chamarCanal(ctx, tenant, j.Conta, func(c context.Context, cn conector.Conector, cr conector.Credencial) error {
				var err error
				pagina, err = cn.ListarAnuncios(c, cr, cursor)
				return err
			})
			if err != nil {
				return err
			}
			if err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
				for _, a := range pagina.Itens {
					if err := s.gravarAnuncio(ctx, tx, j.Conta.ID, a); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return err
			}
			anuncios += len(pagina.Itens)
			if pagina.Proximo == "" {
				break
			}
			cursor = pagina.Proximo
		}
	}
	return s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		// o marco recua 5 minutos: pedido gravado no canal na hora da consulta não escapa da próxima
		if _, err := tx.Exec(ctx, `UPDATE mkt_contas SET marco_pedidos = $2, ultima_sync_em = now(), updated_at = now() WHERE id = $1 AND situacao = 'conectada'`,
			j.Conta.ID, inicio.Add(-5*time.Minute)); err != nil {
			return err
		}
		return s.registrar(ctx, tx, j.Conta.ID, "sync", "info", "Sincronização concluída.", map[string]any{"pedidos": novos, "anuncios": anuncios})
	})
}

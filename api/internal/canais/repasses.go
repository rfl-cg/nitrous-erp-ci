package canais

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/ordem"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// Tarifas e repasses (CV-11, docs/modulos/canais-venda.md §3.10).
//
// Cada pedido do canal tem UM repasse: «previsto» pelo líquido do pedido (mercadorias e frete cobrado, menos comissão, tarifa fixa e frete
// do vendedor) e «recebido» ou «divergente» quando o dinheiro aparece. De onde vem o dinheiro:
//   - Mercado Livre paga pelo Mercado Pago: o relatório de liberações (planilha CSV) é importado na Conciliação (decisão do Rafael); cada
//     linha entra no extrato da conta bancária e, pelo id do pagamento ou pelo número do pedido, é ligada ao repasse do pedido;
//   - Shopee: o detalhe de pagamento do pedido (get_escrow_detail) traz as tarifas reais e a liberação.
//
// Conciliar o repasse dá a baixa da conta a receber da venda no valor cheio e leva a diferença para a tarifa da baixa, classificada no
// plano de contas da conta do canal (padrão: «Comissões de marketplace», se existir; senão a categoria padrão da DRE).

const (
	PermRepassesVer       = "canais.repasses.ver"
	PermRepassesConciliar = "canais.repasses.conciliar"

	// toleranciaRepasse é a diferença que ainda conta como «recebido» (arredondamento do canal).
	toleranciaRepasse = "0.05"

	maxRelatorioBytes = 5 << 20
)

// ComFinanceiro liga o Financeiro à conciliação dos repasses (sem isso, o repasse só é listado).
func (s *Service) ComFinanceiro(f *financeiro.Service) { s.fin = f }

func (s *Service) financeiroPronto() error {
	if s.fin == nil {
		return apperr.Conflict("O Financeiro não está integrado aos canais neste ambiente.")
	}
	return nil
}

// ---------- tipos ----------

type RepasseCanal struct {
	ID              uuid.UUID  `json:"id"`
	ContaID         uuid.UUID  `json:"conta_id"`
	Canal           string     `json:"canal"`
	ContaApelido    string     `json:"conta_apelido"`
	PedidoCanalID   uuid.UUID  `json:"pedido_canal_id"`
	ExtPedidoID     string     `json:"ext_pedido_id"`
	NumeroVenda     *int64     `json:"numero_venda"`
	Estado          string     `json:"estado" enum:"previsto,recebido,divergente,conciliado" doc:"previsto = o canal ainda não liberou; recebido = liberou o valor esperado; divergente = liberou valor diferente; conciliado = a linha do extrato já foi conciliada"`
	Origem          string     `json:"origem" enum:"previsto,relatorio_mp,shopee" doc:"De onde veio o valor liberado"`
	Bruto           string     `json:"bruto" doc:"O que o comprador pagou (mercadorias mais frete): a conta a receber da venda"`
	Comissao        string     `json:"comissao" sensivel:"comissao"`
	TarifaFixa      string     `json:"tarifa_fixa"`
	FreteVendedor   string     `json:"frete_vendedor"`
	Tarifas         string     `json:"tarifas" doc:"Soma de comissão, tarifa fixa e frete do vendedor"`
	TarifasFonte    string     `json:"tarifas_fonte" enum:"pedido,pagamento" doc:"pedido = tarifas do pedido do canal; pagamento = do detalhe de pagamento"`
	Esperado        string     `json:"esperado" doc:"Líquido que o pedido promete"`
	Recebido        *string    `json:"recebido" doc:"Líquido que o canal liberou; vazio enquanto não liberou"`
	TaxaPagamento   string     `json:"taxa_pagamento" doc:"Taxa do meio de pagamento que o relatório informa"`
	Diferenca       string     `json:"diferenca" doc:"Recebido menos esperado"`
	LiberadoEm      *string    `json:"liberado_em" doc:"AAAA-MM-DD"`
	Arquivo         string     `json:"arquivo,omitempty"`
	ExtratoLinhaID  *uuid.UUID `json:"extrato_linha_id" doc:"Linha do extrato da conciliação que recebeu o repasse"`
	ExtratoID       *uuid.UUID `json:"extrato_id"`
	Conciliavel     bool       `json:"conciliavel" doc:"Já é possível conciliar: o canal liberou e a linha do extrato ainda está pendente (ou o repasse é da Shopee, e a linha se escolhe)"`
	AtualizadoEm    time.Time  `json:"atualizado_em"`
	PedidoCancelado bool       `json:"pedido_cancelado"`
}

type PaginaRepasses struct {
	Items   []RepasseCanal `json:"items"`
	Total   int            `json:"total"`
	Page    int            `json:"page"`
	PerPage int            `json:"per_page"`
}

// FiltroRepasses: estado = previsto | recebido | divergente | conciliado | a_conciliar (liberado e ainda não conciliado).
type FiltroRepasses struct {
	ContaID uuid.UUID
	Estado  string
	Busca   string
	De, Ate string
	Page    int
	PerPage int
}

type ResumoRepasses struct {
	Pedidos         int    `json:"pedidos" doc:"Pedidos com repasse no período"`
	Bruto           string `json:"bruto"`
	Comissao        string `json:"comissao" sensivel:"comissao"`
	TarifaFixa      string `json:"tarifa_fixa"`
	FreteVendedor   string `json:"frete_vendedor"`
	Tarifas         string `json:"tarifas"`
	Previstos       int    `json:"previstos"`
	ValorPrevisto   string `json:"valor_previsto" doc:"Líquido pendente de liberação pelo canal"`
	Recebidos       int    `json:"recebidos"`
	Divergentes     int    `json:"divergentes"`
	Conciliados     int    `json:"conciliados"`
	ValorRecebido   string `json:"valor_recebido"`
	DiferencaTotal  string `json:"diferenca_total" doc:"Soma das diferenças entre o liberado e o esperado"`
	AConciliar      int    `json:"a_conciliar"`
	ValorAConciliar string `json:"valor_a_conciliar"`
}

type ConfigTarifas struct {
	PlanoContaID    *uuid.UUID `json:"plano_conta_id" required:"false" doc:"Conta do plano (pagamento, último nível) das tarifas do canal. Vazio: «Comissões de marketplace», se existir, ou a categoria padrão da DRE"`
	PlanoContaNome  string     `json:"plano_conta_nome,omitempty" required:"false"`
	CentroCustoID   *uuid.UUID `json:"centro_custo_id" required:"false"`
	ContaBancariaID *uuid.UUID `json:"conta_bancaria_id" required:"false" doc:"Conta bancária dos repasses do canal (a da planilha do Mercado Pago e a do extrato da Shopee)"`
}

type ConciliarRepasseIn struct {
	ExtratoLinhaID     *uuid.UUID `json:"extrato_linha_id,omitempty" required:"false" doc:"Linha de crédito do extrato. Vazio: a linha informada no relatório (Mercado Pago) ou a única pendente com o mesmo valor, perto da data (Shopee)"`
	ConfirmarDiferenca bool       `json:"confirmar_diferenca,omitempty" required:"false" doc:"Confirma a conciliação quando a diferença registrada como tarifa não é a esperada do canal (repasse divergente ou tarifa diferente da prevista). Sem isso a API recusa com 422 e informa o valor"`
	// MP-04
	ConfirmarMaquininha bool `json:"confirmar_cobranca_na_maquininha,omitempty" required:"false" doc:"Conciliar mesmo havendo cobrança desta conta na maquininha (sem isso, 409 cobranca-na-maquininha)"`
}

type ImportarLiberacoesIn struct {
	ContaBancariaID uuid.UUID
	Nome            string
	Conteudo        []byte
}

type RelatorioLiberacoes struct {
	Arquivo     string     `json:"arquivo"`
	Repetido    bool       `json:"repetido" doc:"O mesmo arquivo já tinha sido importado nesta conta: nada foi duplicado"`
	Linhas      int        `json:"linhas" doc:"Liberações lidas do relatório"`
	Casadas     int        `json:"casadas" doc:"Vinculadas a um pedido dos canais"`
	SemPedido   int        `json:"sem_pedido" doc:"Sem pedido do canal (saques, links de pagamento, vendas de outra origem): ficam só na Conciliação"`
	Novas       int        `json:"novas" doc:"Linhas novas no extrato da conciliação"`
	Divergentes int        `json:"divergentes" doc:"Repasses com valor diferente do esperado"`
	ExtratoID   *uuid.UUID `json:"extrato_id"`
	Mensagem    string     `json:"mensagem"`
}

// ---------- previsto e recálculo ----------

// atualizarPrevisto mantém o repasse do pedido: cria o «previsto» (ou atualiza o esperado) enquanto o pedido é venda e não foi cancelado, e
// tira o que sobrou de pedido cancelado sem liberação. Roda na mesma transação que grava o pedido.
func atualizarPrevisto(ctx context.Context, tx pgx.Tx, mktPedido uuid.UUID) error {
	if _, err := tx.Exec(ctx, `INSERT INTO mkt_repasses (conta_id, pedido_canal_id, bruto, tarifas, esperado)
		SELECT m.conta_id, m.id, m.bruto + m.frete_comprador, m.comissao + m.tarifa_fixa + m.frete_vendedor, m.liquido
		FROM mkt_pedidos m WHERE m.id = $1 AND m.pedido_id IS NOT NULL AND m.cancelado_em IS NULL
		ON CONFLICT (pedido_canal_id) DO UPDATE SET bruto = EXCLUDED.bruto, tarifas = EXCLUDED.tarifas, esperado = EXCLUDED.esperado, updated_at = now()`, mktPedido); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mkt_repasses r USING mkt_pedidos m WHERE r.pedido_canal_id = $1 AND m.id = r.pedido_canal_id AND m.cancelado_em IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM mkt_repasse_linhas l WHERE l.repasse_id = r.id)`, mktPedido); err != nil {
		return err
	}
	return recalcularRepasse(ctx, tx, mktPedido)
}

// recalcularRepasse soma as liberações do repasse e compara com o esperado.
func recalcularRepasse(ctx context.Context, tx pgx.Tx, mktPedido uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE mkt_repasses r SET recebido = s.v, taxa_pagamento = s.t, liberado_em = s.d, diferenca = s.v - r.esperado,
			estado = CASE WHEN abs(s.v - r.esperado) <= `+toleranciaRepasse+` THEN 'recebido' ELSE 'divergente' END, updated_at = now()
		FROM (SELECT sum(l.valor) v, sum(l.taxa) t, max(l.data) d FROM mkt_repasse_linhas l JOIN mkt_repasses x ON x.id = l.repasse_id WHERE x.pedido_canal_id = $1) s
		WHERE r.pedido_canal_id = $1 AND s.v IS NOT NULL`, mktPedido)
	return err
}

// ---------- tarifas reais do canal (Shopee) ----------

// statusSemTarifa: o pedido que ainda não foi pago ou foi cancelado não tem detalhe de pagamento a buscar.
func statusSemTarifa(st string) bool {
	switch st {
	case StatusAguardando, "invalido", "cancelado", "devolucao":
		return true
	}
	return false
}

// completarTarifas busca no canal as tarifas reais do pedido (só conectores que as informam, ComTarifas) e, se o dinheiro já foi
// liberado, grava a liberação no repasse. É um complemento: falha aqui nunca derruba a importação do pedido.
func (s *Service) completarTarifas(ctx context.Context, tenant uuid.UUID, conta ContaRef, id uuid.UUID, p conector.PedidoCanal) {
	cn, ok := s.reg.Obter(conta.Canal)
	if !ok {
		return
	}
	ct, ok := cn.(conector.ComTarifas)
	if !ok || statusSemTarifa(p.Status) {
		return
	}
	sctx := sistema(ctx, tenant)
	var pular bool
	if err := s.db.Tx(sctx, func(tx pgx.Tx) error {
		// pedido com repasse já liberado e tarifas do pagamento: nada mais a buscar
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM mkt_repasses r JOIN mkt_pedidos m ON m.id = r.pedido_canal_id
			WHERE m.id = $1 AND (m.tarifas_fonte = 'pagamento' AND r.recebido IS NOT NULL OR m.pedido_id IS NULL OR m.cancelado_em IS NOT NULL))`, id).Scan(&pular)
	}); err != nil || pular {
		return
	}
	var t conector.TarifasPedido
	err := s.chamarCanal(ctx, tenant, conta, func(c context.Context, _ conector.Conector, cr conector.Credencial) error {
		var e error
		t, e = ct.ObterTarifas(c, cr, p.ExtID)
		return e
	})
	if err != nil {
		slog.WarnContext(ctx, "canais: tarifas do pedido", "pedido", p.ExtID, "err", err)
		s.linha(sctx, tenant, conta, id, "aviso", "Não foi possível ler as tarifas do pedido "+p.ExtID+" no canal agora; a leitura será repetida na próxima consulta.")
		return
	}
	if err := s.gravarTarifas(sctx, tenant, conta, id, p.ExtID, t); err != nil {
		observ.Falha(sctx, "canais.tarifas", err)
		slog.ErrorContext(ctx, "canais: gravar tarifas", "err", err)
	}
}

func (s *Service) gravarTarifas(ctx context.Context, tenant uuid.UUID, conta ContaRef, id uuid.UUID, ext string, t conector.TarifasPedido) error {
	if t.Comissao.IsZero() && t.TarifaFixa.IsZero() && t.FreteVendedor.IsZero() && t.Liquido.IsZero() {
		return nil // o canal ainda não calculou o pagamento
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE mkt_pedidos SET comissao = $2, tarifa_fixa = $3, frete_vendedor = $4, tarifas_fonte = 'pagamento',
				liquido = bruto + frete_comprador - $2 - $3 - $4, atualizado_em = now() WHERE id = $1`, id, t.Comissao, t.TarifaFixa, t.FreteVendedor); err != nil {
			return err
		}
		if err := atualizarPrevisto(ctx, tx, id); err != nil {
			return err
		}
		if t.Liberado && t.Liquido.IsPositive() {
			var repasse uuid.UUID
			err := tx.QueryRow(ctx, `SELECT id FROM mkt_repasses WHERE pedido_canal_id = $1`, id).Scan(&repasse)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			data := t.LiberadoEm
			if data.IsZero() {
				data = s.agora()
			}
			if _, err := tx.Exec(ctx, `INSERT INTO mkt_repasse_linhas (repasse_id, chave, data, tipo, pagamento_id, valor, bruto)
				VALUES ($1, $2, $3, 'liberacao', '', $4, $5) ON CONFLICT (tenant_id, chave) DO UPDATE SET valor = EXCLUDED.valor, data = EXCLUDED.data`,
				repasse, "shopee:"+conta.ID.String()+":"+ext, data.Format("2006-01-02"), t.Liquido, t.Liquido); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE mkt_repasses SET origem = 'shopee' WHERE id = $1`, repasse); err != nil {
				return err
			}
			return recalcularRepasse(ctx, tx, id)
		}
		return nil
	})
}

// AtualizarRepasses refaz a consulta das tarifas e das liberações dos pedidos da conta que ainda não foram liberados (conectores que
// informam o detalhe de pagamento). Devolve quantos pedidos foram consultados; no máximo 40 por chamada, os mais antigos primeiro.
func (s *Service) AtualizarRepasses(ctx context.Context, contaID uuid.UUID) (int, error) {
	if err := perms.Require(ctx, PermRepassesConciliar); err != nil {
		return 0, err
	}
	var conta ContaRef
	var situacao string
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		conta, situacao, err = s.confereConta(ctx, tx, contaID)
		return err
	}); err != nil {
		return 0, err
	}
	if err := erroDaConta(situacao, ""); err != nil {
		return 0, err
	}
	if cn, ok := s.reg.Obter(conta.Canal); !ok {
		return 0, apperr.Conflict("O canal não está disponível no Nitrous.")
	} else if _, ok := cn.(conector.ComTarifas); !ok {
		return 0, apperr.Conflict("Este canal não informa tarifas e repasses pela API: no Mercado Livre, importe o relatório de liberações do Mercado Pago.")
	}
	type alvo struct {
		id  uuid.UUID
		ext string
		st  string
	}
	var alvos []alvo
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT m.id, m.ext_pedido_id, m.status_canal FROM mkt_repasses r JOIN mkt_pedidos m ON m.id = r.pedido_canal_id
			WHERE r.conta_id = $1 AND r.recebido IS NULL ORDER BY m.criado_canal_em NULLS LAST LIMIT 40`, contaID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a alvo
			if err := rows.Scan(&a.id, &a.ext, &a.st); err != nil {
				return err
			}
			alvos = append(alvos, a)
		}
		return rows.Err()
	}); err != nil {
		return 0, err
	}
	pr := authctx.Atual(ctx)
	tenantID := pr.TenantID
	n := 0
	for _, a := range alvos {
		s.completarTarifas(ctx, tenantID, conta, a.id, conector.PedidoCanal{ExtID: a.ext, Status: a.st})
		n++
	}
	if n > 0 {
		_ = s.db.TxRegistrando(ctx, "canais: registrar atualização de repasses", func(tx pgx.Tx) error {
			return audit.Log(ctx, tx, "mkt_conta", contaID, "tarifas_atualizadas", map[string]any{"quantidade": n})
		})
	}
	return n, nil
}

// ---------- configuração da conta ----------

func (s *Service) ObterConfigTarifas(ctx context.Context, contaID uuid.UUID) (ConfigTarifas, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return ConfigTarifas{}, err
	}
	var c ConfigTarifas
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja uuid.UUID
		err := tx.QueryRow(ctx, `SELECT c.loja_id, c.plano_tarifa_id, coalesce(p.nome, ''), c.centro_tarifa_id, c.conta_bancaria_id FROM mkt_contas c LEFT JOIN plano_contas p ON p.id = c.plano_tarifa_id WHERE c.id = $1`, contaID).
			Scan(&loja, &c.PlanoContaID, &c.PlanoContaNome, &c.CentroCustoID, &c.ContaBancariaID)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Conta do canal")
		}
		if err != nil {
			return err
		}
		return perms.RequireLoja(ctx, tx, loja)
	})
	return c, err
}

func (s *Service) SalvarConfigTarifas(ctx context.Context, contaID uuid.UUID, in ConfigTarifas) (ConfigTarifas, error) {
	if err := perms.Require(ctx, PermConfigurar); err != nil {
		return ConfigTarifas{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT loja_id FROM mkt_contas WHERE id = $1 FOR UPDATE`, contaID).Scan(&loja); errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Conta do canal")
		} else if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		f := apperr.Fields{}
		if in.PlanoContaID != nil {
			var mov string
			var nivel int
			var ativo bool
			if err := tx.QueryRow(ctx, `SELECT movimentacao, nivel, ativo FROM plano_contas WHERE id = $1`, *in.PlanoContaID).Scan(&mov, &nivel, &ativo); errors.Is(err, pgx.ErrNoRows) {
				f.Add("plano_conta_id", "Conta do plano não encontrada.")
			} else if err != nil {
				return err
			} else if mov != "pagamento" || nivel != 3 || !ativo {
				f.Add("plano_conta_id", "Escolha uma conta de pagamento do último nível do plano de contas.")
			}
		}
		if in.CentroCustoID != nil {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM centros_custo WHERE id = $1`, *in.CentroCustoID).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				f.Add("centro_custo_id", "Centro de custo não encontrado.")
			}
		}
		if in.ContaBancariaID != nil {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM contas_bancarias WHERE id = $1 AND ativo`, *in.ContaBancariaID).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				f.Add("conta_bancaria_id", "Conta bancária não encontrada ou inativa.")
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mkt_contas SET plano_tarifa_id = $2, centro_tarifa_id = $3, conta_bancaria_id = $4, updated_at = now() WHERE id = $1`,
			contaID, in.PlanoContaID, in.CentroCustoID, in.ContaBancariaID); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "mkt_conta", contaID, "config_tarifas", map[string]any{"plano": in.PlanoContaID, "centro": in.CentroCustoID, "conta_bancaria": in.ContaBancariaID})
	})
	if err != nil {
		return ConfigTarifas{}, err
	}
	return s.ObterConfigTarifas(ctx, contaID)
}

// planoDasTarifas é a conta do plano das tarifas: a da conta do canal, ou «Comissões de marketplace» se existir.
func planoDasTarifas(ctx context.Context, tx pgx.Tx, contaID uuid.UUID) (plano, centro *uuid.UUID, err error) {
	if err = tx.QueryRow(ctx, `SELECT plano_tarifa_id, centro_tarifa_id FROM mkt_contas WHERE id = $1`, contaID).Scan(&plano, &centro); err != nil {
		return nil, nil, err
	}
	if plano == nil {
		var id uuid.UUID
		e := tx.QueryRow(ctx, `SELECT id FROM plano_contas WHERE movimentacao = 'pagamento' AND nivel = 3 AND ativo AND lower(nome) LIKE 'comiss% de marketplace%' ORDER BY codigo LIMIT 1`).Scan(&id)
		if e == nil {
			plano = &id
		} else if !errors.Is(e, pgx.ErrNoRows) {
			return nil, nil, e
		}
	}
	return plano, centro, nil
}

// ---------- leitura ----------

const selectRepasse = `SELECT r.id, r.conta_id, c.canal, c.apelido, r.pedido_canal_id, m.ext_pedido_id, p.numero_venda, r.origem,
	CASE WHEN coalesce(ln.situacao, '') = 'conciliada' THEN 'conciliado' ELSE r.estado END,
	r.bruto::text, m.comissao::text, m.tarifa_fixa::text, m.frete_vendedor::text, r.tarifas::text, m.tarifas_fonte, r.esperado::text, r.recebido::text, r.taxa_pagamento::text, r.diferenca::text,
	to_char(r.liberado_em, 'YYYY-MM-DD'), r.arquivo, ln.id, ln.extrato_id, coalesce(ln.situacao, ''), r.updated_at, m.cancelado_em IS NOT NULL
	FROM mkt_repasses r JOIN mkt_contas c ON c.id = r.conta_id JOIN mkt_pedidos m ON m.id = r.pedido_canal_id
	LEFT JOIN pedidos p ON p.id = m.pedido_id
	LEFT JOIN LATERAL (SELECT x.id, x.extrato_id, x.situacao FROM mkt_repasse_linhas l JOIN extrato_linhas x ON x.id = l.extrato_linha_id WHERE l.repasse_id = r.id
		ORDER BY (x.situacao = 'conciliada') DESC, x.valor DESC LIMIT 1) ln ON true`

func lerRepasse(r pgx.Row) (RepasseCanal, error) {
	var x RepasseCanal
	var linhaSit string
	err := r.Scan(&x.ID, &x.ContaID, &x.Canal, &x.ContaApelido, &x.PedidoCanalID, &x.ExtPedidoID, &x.NumeroVenda, &x.Origem, &x.Estado,
		&x.Bruto, &x.Comissao, &x.TarifaFixa, &x.FreteVendedor, &x.Tarifas, &x.TarifasFonte, &x.Esperado, &x.Recebido, &x.TaxaPagamento, &x.Diferenca,
		&x.LiberadoEm, &x.Arquivo, &x.ExtratoLinhaID, &x.ExtratoID, &linhaSit, &x.AtualizadoEm, &x.PedidoCancelado)
	if err != nil {
		return x, err
	}
	// conciliável: o canal liberou, a linha do extrato (se há) ainda está pendente, e o pedido não foi cancelado
	x.Conciliavel = x.Recebido != nil && x.Estado != "conciliado" && !x.PedidoCancelado && (x.ExtratoLinhaID == nil || linhaSit == "pendente")
	return x, nil
}

func (f FiltroRepasses) onde(ctx context.Context, tx pgx.Tx) (string, []any, error) {
	c := db.NovasCondicoes("c.situacao <> 'desconectada'")
	lojas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return "", nil, err
	}
	if restrito {
		c.Add("c.loja_id = ANY(?)", lojas)
	}
	if f.ContaID != uuid.Nil {
		c.Add("r.conta_id = ?", f.ContaID)
	}
	if err := c.Buscar(ctx, tx, "mkt_pedidos m", colunasPedidoCanal, f.Busca); err != nil {
		return "", nil, err
	}
	var dias [2]*time.Time
	for i, p := range []struct{ campo, v string }{{"de", f.De}, {"ate", f.Ate}} { // «de» antes de «ate»: o erro é sempre o do primeiro campo errado (ROB-78)
		if p.v == "" {
			continue
		}
		d, ok := br.DataISO(p.v)
		if !ok {
			return "", nil, apperr.Invalid(map[string]string{p.campo: br.MsgDataNoFormato})
		}
		dias[i] = &d
	}
	c.Dias("m.criado_canal_em", dias[0], dias[1])
	est := `CASE WHEN coalesce(ln.situacao, '') = 'conciliada' THEN 'conciliado' ELSE r.estado END`
	switch f.Estado {
	case "":
	case "previsto", "recebido", "divergente", "conciliado":
		c.Add(est+" = ?", f.Estado)
	case "a_conciliar":
		c.Raw(est + " IN ('recebido', 'divergente') AND m.cancelado_em IS NULL")
	default:
		return "", nil, apperr.Invalid(map[string]string{"estado": "Estado inválido."})
	}
	return " WHERE " + strings.Join(c.Onde, " AND "), c.Args, nil
}

const juncaoRepasseLinha = ` LEFT JOIN LATERAL (SELECT x.id, x.extrato_id, x.situacao FROM mkt_repasse_linhas l JOIN extrato_linhas x ON x.id = l.extrato_linha_id WHERE l.repasse_id = r.id
	ORDER BY (x.situacao = 'conciliada') DESC, x.valor DESC LIMIT 1) ln ON true`

// ListarRepasses devolve os repasses das contas das lojas a que a pessoa tem acesso.
func (s *Service) ListarRepasses(ctx context.Context, f FiltroRepasses) (PaginaRepasses, error) {
	if err := perms.Require(ctx, PermRepassesVer); err != nil {
		return PaginaRepasses{}, err
	}
	jan := db.NovaJanela(f.Page, f.PerPage, 25, 200)
	f.Page, f.PerPage = jan.Page, jan.Per
	out := PaginaRepasses{Items: []RepasseCanal{}, Page: f.Page, PerPage: f.PerPage}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		w, args, err := f.onde(ctx, tx)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM mkt_repasses r JOIN mkt_contas c ON c.id = r.conta_id JOIN mkt_pedidos m ON m.id = r.pedido_canal_id`+juncaoRepasseLinha+w, args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(len(args) + 1)
		args = append(args, argsJ...)
		rows, err := tx.Query(ctx, selectRepasse+w+` ORDER BY r.liberado_em DESC NULLS LAST, m.criado_canal_em DESC NULLS LAST, r.id`+limite, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			x, err := lerRepasse(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, x)
		}
		return rows.Err()
	})
	return out, err
}

// ObterRepasse devolve um repasse (404 para o de outra empresa ou de loja sem acesso).
func (s *Service) ObterRepasse(ctx context.Context, id uuid.UUID) (RepasseCanal, error) {
	if err := perms.Require(ctx, PermRepassesVer); err != nil {
		return RepasseCanal{}, err
	}
	var x RepasseCanal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		x, err = s.repasseEmTx(ctx, tx, id)
		return err
	})
	return x, err
}

func (s *Service) repasseEmTx(ctx context.Context, tx pgx.Tx, id uuid.UUID) (RepasseCanal, error) {
	x, err := lerRepasse(tx.QueryRow(ctx, selectRepasse+` WHERE r.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return x, apperr.NotFound("Repasse")
	}
	if err != nil {
		return x, err
	}
	var loja uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT loja_id FROM mkt_contas WHERE id = $1`, x.ContaID).Scan(&loja); err != nil {
		return x, err
	}
	return x, perms.RequireLoja(ctx, tx, loja)
}

// ResumoRepasses soma as tarifas e o estado dos repasses do filtro (conta e período do pedido; o estado do filtro não se aplica).
func (s *Service) ResumoRepasses(ctx context.Context, f FiltroRepasses) (ResumoRepasses, error) {
	if err := perms.Require(ctx, PermRepassesVer); err != nil {
		return ResumoRepasses{}, err
	}
	f.Estado, f.Busca = "", ""
	var r ResumoRepasses
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		w, args, err := f.onde(ctx, tx)
		if err != nil {
			return err
		}
		est := `CASE WHEN coalesce(ln.situacao, '') = 'conciliada' THEN 'conciliado' ELSE r.estado END`
		return tx.QueryRow(ctx, `SELECT count(*), coalesce(sum(r.bruto), 0)::text, coalesce(sum(m.comissao), 0)::text, coalesce(sum(m.tarifa_fixa), 0)::text, coalesce(sum(m.frete_vendedor), 0)::text, coalesce(sum(r.tarifas), 0)::text,
				count(*) FILTER (WHERE e = 'previsto'), coalesce(sum(r.esperado) FILTER (WHERE e = 'previsto'), 0)::text,
				count(*) FILTER (WHERE e = 'recebido'), count(*) FILTER (WHERE e = 'divergente'), count(*) FILTER (WHERE e = 'conciliado'),
				coalesce(sum(r.recebido) FILTER (WHERE e <> 'previsto'), 0)::text, coalesce(sum(r.diferenca) FILTER (WHERE e <> 'previsto'), 0)::text,
				count(*) FILTER (WHERE e IN ('recebido', 'divergente')), coalesce(sum(r.recebido) FILTER (WHERE e IN ('recebido', 'divergente')), 0)::text
			FROM (SELECT r.*, `+est+` AS e FROM mkt_repasses r JOIN mkt_contas c ON c.id = r.conta_id JOIN mkt_pedidos m ON m.id = r.pedido_canal_id`+juncaoRepasseLinha+w+`) r JOIN mkt_pedidos m ON m.id = r.pedido_canal_id`, args...).
			Scan(&r.Pedidos, &r.Bruto, &r.Comissao, &r.TarifaFixa, &r.FreteVendedor, &r.Tarifas, &r.Previstos, &r.ValorPrevisto, &r.Recebidos, &r.Divergentes, &r.Conciliados,
				&r.ValorRecebido, &r.DiferencaTotal, &r.AConciliar, &r.ValorAConciliar)
	})
	return r, err
}

// ---------- importar o relatório de liberações do Mercado Pago ----------

// ImportarLiberacoes recebe a planilha do relatório de liberações do Mercado Pago (Mercado Livre paga por ele): grava as linhas novas no
// extrato da conta bancária e liga cada liberação ao repasse do pedido (pelo id do pagamento ou pelo número do pedido). Reenviar o mesmo
// arquivo, ou um que se sobrepõe, não duplica nada.
func (s *Service) ImportarLiberacoes(ctx context.Context, in ImportarLiberacoesIn) (RelatorioLiberacoes, error) {
	var out RelatorioLiberacoes
	if err := perms.Require(ctx, PermRepassesConciliar); err != nil {
		return out, err
	}
	if err := s.financeiroPronto(); err != nil {
		return out, err
	}
	if in.ContaBancariaID == uuid.Nil {
		return out, apperr.Invalid(map[string]string{"conta_bancaria_id": "Escolha a conta bancária que recebe os repasses."})
	}
	if len(in.Conteudo) == 0 || len(in.Conteudo) > maxRelatorioBytes {
		return out, apperr.Invalid(map[string]string{"arquivo": "Envie o relatório (CSV) de até 5 MB."})
	}
	hash := token.HashHexDe(in.Conteudo)
	out.Arquivo = in.Nome
	var anterior *RelatorioLiberacoes
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var r RelatorioLiberacoes
		var extrato *uuid.UUID
		err := tx.QueryRow(ctx, `SELECT nome, linhas, casadas, sem_pedido, extrato_id FROM mkt_repasse_arquivos WHERE conta_bancaria_id = $1 AND sha256 = $2`, in.ContaBancariaID, hash).
			Scan(&r.Arquivo, &r.Linhas, &r.Casadas, &r.SemPedido, &extrato)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if extrato != nil {
			r.ExtratoID = extrato
		}
		r.Repetido = true
		anterior = &r
		return err
	}); err != nil {
		return out, err
	}
	if anterior != nil {
		anterior.Mensagem = "Este arquivo já tinha sido importado: nada foi duplicado."
		return *anterior, nil
	}
	lib, err := s.fin.ImportarLiberacoesMP(ctx, in.ContaBancariaID, in.Nome, in.Conteudo)
	if err != nil {
		return out, err
	}
	out.Linhas, out.Novas = len(lib.Linhas), lib.Novas
	if lib.ExtratoID != uuid.Nil {
		id := lib.ExtratoID
		out.ExtratoID = &id
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		tocados := map[uuid.UUID]bool{}
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		esc := escopoLiberacao{conta: in.ContaBancariaID, lojas: lojas, restrito: restrito}
		for _, l := range lib.Linhas {
			// o número do pedido (referência do pagamento) vale mais que o id do pagamento: um pagamento pode cobrir um pacote de pedidos
			mkt, qtd, err := achaPedidoDaLiberacao(ctx, tx, esc, l.Referencia, "")
			if err == nil && qtd == 0 {
				mkt, qtd, err = achaPedidoDaLiberacao(ctx, tx, esc, "", l.PagamentoID)
			}
			if err != nil {
				return err
			}
			if qtd != 1 { // nenhum pedido (ou mais de um: ambíguo, fica para a conciliação manual)
				out.SemPedido++
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO mkt_repasse_linhas (repasse_id, chave, data, tipo, pagamento_id, valor, bruto, taxa, extrato_linha_id)
				SELECT r.id, $2, $3, $4, $5, $6, $7, $8, $9 FROM mkt_repasses r WHERE r.pedido_canal_id = $1
				ON CONFLICT (tenant_id, chave) DO UPDATE SET extrato_linha_id = coalesce(mkt_repasse_linhas.extrato_linha_id, EXCLUDED.extrato_linha_id)`,
				mkt, l.Chave, l.Data.Format("2006-01-02"), l.Tipo, l.PagamentoID, l.Liquido, l.Bruto, l.Taxa.Abs(), l.ExtratoLinhaID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE mkt_repasses SET origem = 'relatorio_mp', arquivo = $2 WHERE pedido_canal_id = $1`, mkt, texto.Limitar(in.Nome, 120)); err != nil {
				return err
			}
			tocados[mkt] = true
			out.Casadas++
		}
		for _, mkt := range ordem.UUIDs(tocados) { // ordem fixa: recalcula os repasses sempre na mesma ordem (ROB-79)
			if err := recalcularRepasse(ctx, tx, mkt); err != nil {
				return err
			}
			var div bool
			if err := tx.QueryRow(ctx, `SELECT estado = 'divergente' FROM mkt_repasses WHERE pedido_canal_id = $1`, mkt).Scan(&div); err != nil {
				return err
			}
			if div {
				out.Divergentes++
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO mkt_repasse_arquivos (conta_bancaria_id, nome, sha256, linhas, casadas, sem_pedido, novas, extrato_id, importado_por)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT (tenant_id, conta_bancaria_id, sha256) DO NOTHING`,
			in.ContaBancariaID, texto.Limitar(in.Nome, 120), hash, out.Linhas, out.Casadas, out.SemPedido, out.Novas, out.ExtratoID, authctx.Atual(ctx).Nome)
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "mkt_repasses", in.ContaBancariaID, "relatorio_importado", map[string]any{"arquivo": texto.Limitar(in.Nome, 120), "linhas": out.Linhas, "casadas": out.Casadas, "novas": out.Novas})
	})
	if err != nil {
		return out, err
	}
	out.Mensagem = fmt.Sprintf("%s: %s a pedidos dos canais, %d sem pedido; %s na Conciliação.", texto.Plural(out.Linhas, "liberação lida", "liberações lidas"), texto.Plural(out.Casadas, "ligada", "ligadas"), out.SemPedido, texto.Plural(out.Novas, "linha nova", "linhas novas"))
	if out.Divergentes > 0 {
		out.Mensagem += " " + texto.Plural(out.Divergentes, "repasse", "repasses") + " com valor diferente do esperado."
	}
	return out, nil
}

// ---------- conciliar ----------

// ConciliarRepasse dá a baixa da conta a receber da venda com o valor cheio e leva a diferença para a tarifa da baixa, casando com a linha do
// extrato do repasse. Desfazer na Conciliação estorna tudo.
func (s *Service) ConciliarRepasse(ctx context.Context, id uuid.UUID, in ConciliarRepasseIn) (RepasseCanal, error) {
	if err := perms.Require(ctx, PermRepassesConciliar); err != nil {
		return RepasseCanal{}, err
	}
	if err := s.financeiroPronto(); err != nil {
		return RepasseCanal{}, err
	}
	var (
		r        RepasseCanal
		pedido   *uuid.UUID
		linhaID  uuid.UUID
		lanc     uuid.UUID
		plano    *uuid.UUID
		centro   *uuid.UUID
		deShopee bool
	)
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if r, err = s.repasseEmTx(ctx, tx, id); err != nil {
			return err
		}
		switch {
		case r.Estado == "conciliado":
			return apperr.Conflict("Este repasse já foi conciliado.")
		case r.PedidoCancelado:
			return apperr.Conflict("O pedido foi cancelado no canal: não há repasse a conciliar.")
		case r.Recebido == nil:
			return apperr.Conflict("O canal ainda não liberou este repasse. No Mercado Livre, importe o relatório de liberações do Mercado Pago; na Shopee, atualize os repasses.")
		}
		if err := tx.QueryRow(ctx, `SELECT pedido_id FROM mkt_pedidos WHERE id = $1`, r.PedidoCanalID).Scan(&pedido); err != nil {
			return err
		}
		if pedido == nil {
			return apperr.Conflict("O pedido do canal ainda não foi convertido em venda no Nitrous.")
		}
		if lanc, err = s.fin.RecebivelDaVenda(ctx, tx, *pedido); err != nil {
			return err
		}
		if plano, centro, err = planoDasTarifas(ctx, tx, r.ContaID); err != nil {
			return err
		}
		deShopee = r.Origem == "shopee"
		switch {
		case in.ExtratoLinhaID != nil:
			linhaID = *in.ExtratoLinhaID
		case r.ExtratoLinhaID != nil && !deShopee:
			if r.ExtratoLinhaID != nil {
				linhaID = *r.ExtratoLinhaID
			}
		default:
			linhaID, err = s.linhaDoRepasse(ctx, tx, r)
			return err
		}
		return nil
	}); err != nil {
		return RepasseCanal{}, err
	}
	recebido := num.DecOuZero(*r.Recebido)
	tarifas := num.DecOuZero(r.Tarifas)
	taxa := num.DecOuZero(r.TaxaPagamento)
	tol := num.DecOuZero(toleranciaRepasse)
	var out RepasseCanal
	_, err := s.fin.ConciliarComTarifa(ctx, financeiro.ConciliarTarifaIn{
		LinhaID: linhaID, LancamentoID: lanc, PlanoContaID: plano, CentroCustoID: centro, ConfirmarMaquininha: in.ConfirmarMaquininha,
		Conferir: func(valor, saldo, tarifa decimal.Decimal) error {
			// a linha tem de ser o que o canal liberou: uma liberação parcial não pode virar «tarifa»
			if valor.Sub(recebido).Abs().GreaterThan(tol) {
				return apperr.Conflict(fmt.Sprintf("A linha do extrato é de %s, mas o canal liberou %s neste repasse. Escolha a linha do valor liberado (o repasse pode ter sido pago em mais de uma parte).", br.Reais(valor), br.Reais(recebido)))
			}
			esperada := tarifa.Sub(tarifas).Abs().LessThanOrEqual(tol) || tarifa.Sub(tarifas.Add(taxa)).Abs().LessThanOrEqual(tol)
			if (!esperada || r.Estado == "divergente") && !in.ConfirmarDiferenca {
				return apperr.Invalid(map[string]string{"confirmar_diferenca": fmt.Sprintf("A diferença de %s entre a conta a receber (%s) e a entrada do banco (%s) será lançada como tarifa, mas o canal informava %s de tarifas. Confirme para lançar %s como tarifa.", br.Reais(tarifa), br.Reais(saldo), br.Reais(valor), br.Reais(tarifas), br.Reais(tarifa))})
			}
			return nil
		},
		Depois: func(ctx context.Context, tx pgx.Tx, l financeiro.ExtratoLinhaBancaria) error {
			// a linha escolhida passa a ser a da liberação do repasse que ainda não tem linha (ou já é esta): nunca toma a de outra liberação
			if _, err := tx.Exec(ctx, `UPDATE mkt_repasse_linhas SET extrato_linha_id = $2 WHERE id = (SELECT id FROM mkt_repasse_linhas
				WHERE repasse_id = $1 AND (extrato_linha_id IS NULL OR extrato_linha_id = $2) ORDER BY (extrato_linha_id = $2) DESC NULLS LAST, abs(valor - $3), valor DESC LIMIT 1)
				AND extrato_linha_id IS DISTINCT FROM $2`, id, linhaID, recebido); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "mkt_repasses", id, "conciliado", map[string]any{"pedido": r.ExtPedidoID, "linha": linhaID, "tarifa": r.Tarifas, "confirmou_diferenca": in.ConfirmarDiferenca}); err != nil {
				return err
			}
			var err error
			out, err = s.repasseEmTx(ctx, tx, id)
			return err
		},
	})
	return out, err
}

// linhaDoRepasse acha a linha de crédito pendente do extrato com o valor liberado, perto da data da liberação, na conta bancária dos repasses.
func (s *Service) linhaDoRepasse(ctx context.Context, tx pgx.Tx, r RepasseCanal) (uuid.UUID, error) {
	var conta *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT conta_bancaria_id FROM mkt_contas WHERE id = $1`, r.ContaID).Scan(&conta); err != nil {
		return uuid.Nil, err
	}
	if conta == nil {
		return uuid.Nil, apperr.Conflict("Escolha a conta bancária dos repasses nas configurações do canal (Tarifas e repasses) ou informe a linha do extrato.")
	}
	valor := num.DecOuZero(*r.Recebido)
	data := br.DataISOOu(num.Str(r.LiberadoEm), s.agora())
	rows, err := tx.Query(ctx, `SELECT x.id FROM extrato_linhas x WHERE x.conta_id = $1 AND x.situacao = 'pendente' AND x.valor = $2 AND x.data BETWEEN $3::date - 10 AND $3::date + 10
		ORDER BY abs(x.data - $3::date), x.id LIMIT 3`, *conta, valor, data)
	if err != nil {
		return uuid.Nil, err
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return uuid.Nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return uuid.Nil, err
	}
	switch len(ids) {
	case 1:
		return ids[0], nil
	case 0:
		return uuid.Nil, apperr.Conflict(fmt.Sprintf("Não há entrada pendente de %s no extrato da conta dos repasses perto de %s. Importe o extrato (OFX) ou informe a linha.", br.Reais(valor), br.DataBRDe(data)))
	}
	return uuid.Nil, apperr.Conflict(fmt.Sprintf("Há mais de uma entrada pendente de %s perto de %s: escolha a linha do extrato.", br.Reais(valor), br.DataBRDe(data)))
}

// achaPedidoDaLiberacao procura o pedido do Mercado Livre com repasse pelo número do pedido ou do pacote (referencia) ou pelo id do pagamento.
// Só vale pedido de loja a que a pessoa tem acesso e que usa a conta bancária do relatório (se a conta tem lojas definidas).
type escopoLiberacao struct {
	conta    uuid.UUID
	lojas    []uuid.UUID
	restrito bool
}

func achaPedidoDaLiberacao(ctx context.Context, tx pgx.Tx, esc escopoLiberacao, referencia, pagamento string) (uuid.UUID, int, error) {
	var mkt uuid.UUID
	if referencia == "" && pagamento == "" {
		return mkt, 0, nil
	}
	rows, err := tx.Query(ctx, `SELECT m.id FROM mkt_pedidos m JOIN mkt_contas c ON c.id = m.conta_id JOIN mkt_repasses r ON r.pedido_canal_id = m.id
		WHERE c.canal = 'ml' AND c.situacao <> 'desconectada' AND m.cancelado_em IS NULL
		AND ((NULLIF($1, '') IS NOT NULL AND (m.ext_pedido_id = $1 OR m.ext_pack_id = $1)) OR (NULLIF($2, '') IS NOT NULL AND $2 = ANY(m.pagamento_ids)))
		AND (NOT $3::bool OR c.loja_id = ANY($4::uuid[]))
		AND (NOT EXISTS (SELECT 1 FROM conta_bancaria_lojas b WHERE b.conta_id = $5) OR c.loja_id IN (SELECT b.loja_id FROM conta_bancaria_lojas b WHERE b.conta_id = $5))`,
		referencia, pagamento, esc.restrito, esc.lojas, esc.conta)
	if err != nil {
		return mkt, 0, err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		n++
		if err := rows.Scan(&mkt); err != nil {
			return mkt, n, err
		}
	}
	return mkt, n, rows.Err()
}

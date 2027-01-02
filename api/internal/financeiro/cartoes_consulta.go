package financeiro

import (
	"context"
	"errors"
	"fmt"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Listas, resumo e ações pontuais da conciliação de cartões (CON-01).

type ParcelaAdquirente struct {
	ID               uuid.UUID  `json:"id"`
	TransacaoID      uuid.UUID  `json:"transacao_id"`
	Adquirente       string     `json:"adquirente"`
	NSU              string     `json:"nsu" doc:"Identificador único da venda na adquirente (NSU)"`
	Autorizacao      string     `json:"autorizacao"`
	RefExterna       string     `json:"ref_externa" doc:"Código que o lojista enviou (pedido, número da venda)"`
	Bandeira         string     `json:"bandeira"`
	Metodo           string     `json:"metodo" enum:"credito,debito,voucher,pix,boleto,outro,"`
	NumParcelas      int        `json:"num_parcelas"`
	Numero           int        `json:"numero" doc:"Número desta parcela"`
	CapturadaEm      *time.Time `json:"capturada_em"`
	ValorBruto       string     `json:"valor_bruto"`
	TaxaMDR          string     `json:"taxa_mdr" doc:"MDR (ou a taxa única, quando a adquirente soma antecipação e MDR)"`
	TaxaAntecipacao  string     `json:"taxa_antecipacao"`
	ValorLiquido     string     `json:"valor_liquido"`
	TaxaPct          string     `json:"taxa_pct" doc:"MDR cobrado sobre o bruto (%). Vazio quando não é possível separar da antecipação"`
	TaxaEsperadaPct  string     `json:"taxa_esperada_pct" doc:"Taxa esperada (%): a da forma de pagamento da conta a receber ou a da configuração. Vazio: sem taxa para conferir"`
	Divergente       bool       `json:"divergente" doc:"A taxa cobrada difere da esperada além da tolerância"`
	Previsao         string     `json:"previsao"`
	PagoEm           string     `json:"pago_em"`
	Antecipada       bool       `json:"antecipada"`
	OriginalEm       string     `json:"original_em" doc:"Data em que a parcela seria paga, quando foi antecipada (vazio se não foi)"`
	Situacao         string     `json:"situacao" enum:"prevista,paga,cancelada,chargeback"`
	VendaSituacao    string     `json:"venda_situacao" enum:"capturada,cancelada,cancelada_parcial,chargeback"`
	Casamento        string     `json:"casamento" enum:"nsu,autorizacao,valor_data,manual," doc:"Como a parcela foi vinculada à conta a receber (vazio: sem conta)"`
	LancamentoID     *uuid.UUID `json:"lancamento_id"`
	LancamentoNumero *int64     `json:"lancamento_numero"`
	LancamentoDesc   string     `json:"lancamento_descricao"`
	BaixaID          *uuid.UUID `json:"baixa_id" doc:"Baixa dada pela conciliação com o extrato"`
	Conciliada       bool       `json:"conciliada" doc:"A conta a receber foi baixada pela conciliação (repasse casado com o banco)"`
	PagamentoChave   string     `json:"pagamento_chave"`
	Revisao          string     `json:"revisao" doc:"Preenchido quando há alteração depois do pagamento (valores, data ou chargeback): confira e marque como revisada. Vazio: nada a revisar"`
}

type PaginaParcelasAdquirente struct {
	Items   []ParcelaAdquirente `json:"items"`
	Total   int                 `json:"total"`
	Page    int                 `json:"page"`
	PerPage int                 `json:"per_page"`
}

type FiltroParcelasAdquirente struct {
	Adquirente  string `query:"adquirente" doc:"Vazio: todas"`
	LojaID      string `query:"loja_id" doc:"Padrão: loja atual. 'todas' = todas as lojas"`
	Situacao    string `query:"situacao" enum:"prevista,paga,cancelada,chargeback," doc:"Situação da parcela na adquirente"`
	Conta       string `query:"conta" enum:"casada,sem_conta," doc:"casada = vinculada a uma conta a receber; sem_conta = ainda sem conta"`
	Conciliacao string `query:"conciliacao" enum:"pendente,conciliada," doc:"conciliada = a conta a receber já foi baixada pelo repasse"`
	Revisar     bool   `query:"revisar" doc:"Apenas as parcelas alteradas depois do pagamento que aguardam conferência"`
	Divergentes bool   `query:"divergentes" doc:"Só as de taxa diferente da esperada"`
	De          string `query:"de" doc:"Data prevista ou de pagamento inicial (AAAA-MM-DD)"`
	Ate         string `query:"ate" doc:"Data prevista ou de pagamento final (AAAA-MM-DD)"`
	Q           string `query:"q" doc:"NSU, autorização ou código do pedido"`
	Page        int    `query:"page" default:"1" minimum:"1"`
	PerPage     int    `query:"per_page" default:"50" minimum:"1" maximum:"200"`
}

const parcelaCartaoCols = `p.id, t.id, t.adquirente, t.chave, t.autorizacao, t.ref_externa, t.bandeira, t.metodo, t.num_parcelas, p.numero, t.capturada_em,
	p.valor_bruto, p.taxa_mdr, p.taxa_antecipacao, p.valor_liquido, p.taxa_pct, p.taxa_esperada_pct, p.divergente, p.previsao, p.pago_em, p.antecipada, p.original_em, p.situacao, t.situacao,
	p.casamento, p.lancamento_id, l.numero, coalesce(l.descricao, ''), p.baixa_id, p.pagamento_chave, p.revisao`

const parcelaCartaoFrom = ` FROM cartao_parcelas p JOIN cartao_transacoes t ON t.id = p.transacao_id LEFT JOIN lancamentos l ON l.id = p.lancamento_id`

func lerParcelaCartao(r pgx.CollectableRow) (ParcelaAdquirente, error) {
	var x ParcelaAdquirente
	var bruto, mdr, ant, liq decimal.Decimal
	var pct, esp *decimal.Decimal
	var prev, pago, original *time.Time
	err := r.Scan(&x.ID, &x.TransacaoID, &x.Adquirente, &x.NSU, &x.Autorizacao, &x.RefExterna, &x.Bandeira, &x.Metodo, &x.NumParcelas, &x.Numero, &x.CapturadaEm,
		&bruto, &mdr, &ant, &liq, &pct, &esp, &x.Divergente, &prev, &pago, &x.Antecipada, &original, &x.Situacao, &x.VendaSituacao,
		&x.Casamento, &x.LancamentoID, &x.LancamentoNumero, &x.LancamentoDesc, &x.BaixaID, &x.PagamentoChave, &x.Revisao)
	x.ValorBruto, x.TaxaMDR, x.TaxaAntecipacao, x.ValorLiquido = num.S2(bruto), num.S2(mdr), num.S2(ant), num.S2(liq)
	if pct != nil {
		x.TaxaPct = pct.StringFixed(2)
	}
	if esp != nil {
		x.TaxaEsperadaPct = esp.StringFixed(2)
	}
	x.Previsao, x.PagoEm, x.OriginalEm, x.Conciliada = num.DStr(prev), num.DStr(pago), num.DStr(original), x.BaixaID != nil
	return x, err
}

// ListarParcelasCartao lista as parcelas da adquirente (recebíveis de cartão) da loja. Exige financeiro.receber.ver.
func (s *Service) ListarParcelasCartao(ctx context.Context, fl FiltroParcelasAdquirente) (PaginaParcelasAdquirente, error) {
	out := PaginaParcelasAdquirente{Items: []ParcelaAdquirente{}, Page: max(fl.Page, 1), PerPage: fl.PerPage}
	if err := exigirVerCartoes(ctx); err != nil {
		return out, err
	}
	j := db.NovaJanela(fl.Page, fl.PerPage, 50, 0)
	out.Page, out.PerPage = j.Page, j.Per
	f := apperr.Fields{}
	de, ate := num.Data(f, "de", fl.De, false), num.Data(f, "ate", fl.Ate, false)
	if err := f.Err(); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c := db.NovasCondicoes()
		if lojas, filtrar, err := perms.FiltroLojas(ctx, tx, fl.LojaID); err != nil {
			return err
		} else if filtrar {
			c.Add("t.loja_id = ANY(?)", lojas)
		}
		if fl.Adquirente != "" {
			c.Add("t.adquirente = ?", strings.ToLower(fl.Adquirente))
		}
		if fl.Situacao != "" {
			c.Add("p.situacao = ?", fl.Situacao)
		}
		opcoes := apperr.Fields{}
		db.OpcaoFiltro(opcoes, "conta", fl.Conta, "casada", "sem_conta")
		db.OpcaoFiltro(opcoes, "conciliacao", fl.Conciliacao, "pendente", "conciliada")
		if err := opcoes.Err(); err != nil {
			return err
		}
		switch fl.Conta {
		case "casada":
			c.Raw("p.lancamento_id IS NOT NULL")
		case "sem_conta":
			c.Raw("p.lancamento_id IS NULL")
		}
		switch fl.Conciliacao {
		case "pendente":
			c.Raw("p.baixa_id IS NULL")
		case "conciliada":
			c.Raw("p.baixa_id IS NOT NULL")
		}
		if fl.Revisar {
			c.Raw("p.revisao <> ''")
		}
		if fl.Divergentes {
			c.Raw("p.divergente")
		}
		if de != nil {
			c.Add("coalesce(p.pago_em, p.previsao) >= ?", *de)
		}
		if ate != nil {
			c.Add("coalesce(p.pago_em, p.previsao) <= ?", *ate)
		}
		if q := strings.TrimSpace(fl.Q); q != "" {
			c.AddArgs("(lower(t.chave) LIKE ?1 OR lower(t.autorizacao) LIKE ?1 OR lower(t.ref_externa) LIKE ?1)", db.Contem(strings.ToLower(q)))
		}
		w := ""
		if len(c.Onde) > 0 {
			w = " WHERE " + strings.Join(c.Onde, " AND ")
		}
		if err := tx.QueryRow(ctx, `SELECT count(*)`+parcelaCartaoFrom+w, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := j.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		rows, err := tx.Query(ctx, `SELECT `+parcelaCartaoCols+parcelaCartaoFrom+w+` ORDER BY coalesce(p.pago_em, p.previsao) DESC NULLS LAST, t.chave, p.numero`+limite, c.Args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, lerParcelaCartao)
		return err
	})
	if out.Items == nil {
		out.Items = []ParcelaAdquirente{}
	}
	return out, err
}

// DivergenciasTaxaCartao lista só as parcelas com taxa diferente da esperada (as mais recentes primeiro).
func (s *Service) DivergenciasTaxaCartao(ctx context.Context, fl FiltroParcelasAdquirente) (PaginaParcelasAdquirente, error) {
	fl.Divergentes = true
	return s.ListarParcelasCartao(ctx, fl)
}

type ResumoAdquirente struct {
	Adquirente             string     `json:"adquirente"`
	AReceberQtd            int        `json:"a_receber_qtd" doc:"Parcelas previstas, ainda não pagas pela adquirente"`
	AReceberLiquido        string     `json:"a_receber_liquido"`
	PagasSemBaixaQtd       int        `json:"pagas_sem_baixa_qtd" doc:"Parcelas pagas pela adquirente cuja conta a receber ainda não foi baixada pela conciliação"`
	PagasSemBaixaLiquido   string     `json:"pagas_sem_baixa_liquido"`
	SemContaQtd            int        `json:"sem_conta_qtd" doc:"Parcelas sem conta a receber casada"`
	RevisarQtd             int        `json:"revisar_qtd" doc:"Parcelas alteradas depois do pagamento que aguardam conferência"`
	DivergentesQtd         int        `json:"divergentes_qtd"`
	DivergentesExcesso     string     `json:"divergentes_excesso" doc:"Quanto a adquirente cobrou a mais do que a taxa esperada, nas parcelas divergentes"`
	TaxasMes               string     `json:"taxas_mes" doc:"Taxas (MDR e antecipação) das parcelas pagas neste mês"`
	RepassesPendentesQtd   int        `json:"repasses_pendentes_qtd" doc:"Repasses que ainda não foram casados com o extrato do banco"`
	RepassesPendentesValor string     `json:"repasses_pendentes_valor"`
	ChargebacksQtd         int        `json:"chargebacks_qtd"`
	ChargebacksValor       string     `json:"chargebacks_valor"`
	CancelamentosQtd       int        `json:"cancelamentos_qtd"`
	UltimoArquivoEm        *time.Time `json:"ultimo_arquivo_em"`
	UltimoArquivoRef       string     `json:"ultimo_arquivo_ref" doc:"Data de referência do último arquivo importado"`
}

// ResumoCartoes devolve os números da tela. Exige financeiro.receber.ver.
func (s *Service) ResumoCartoes(ctx context.Context, adq, lojaID string) (ResumoAdquirente, error) {
	out := ResumoAdquirente{Adquirente: adq}
	if err := exigirVerCartoes(ctx); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, filtrar, err := perms.FiltroLojas(ctx, tx, lojaID)
		if err != nil {
			return err
		}
		if !filtrar {
			rows, e := tx.Query(ctx, `SELECT id FROM lojas`)
			if e != nil {
				return e
			}
			if lojas, e = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); e != nil {
				return e
			}
		}
		var aLiq, sbLiq, exc, taxas, repV, cbV decimal.Decimal
		err = tx.QueryRow(ctx, `SELECT
			count(*) FILTER (WHERE p.situacao = 'prevista'), coalesce(sum(p.valor_liquido) FILTER (WHERE p.situacao = 'prevista'), 0),
			count(*) FILTER (WHERE p.situacao = 'paga' AND p.baixa_id IS NULL), coalesce(sum(p.valor_liquido) FILTER (WHERE p.situacao = 'paga' AND p.baixa_id IS NULL), 0),
			count(*) FILTER (WHERE p.lancamento_id IS NULL AND p.situacao IN ('prevista', 'paga')),
			count(*) FILTER (WHERE p.divergente), count(*) FILTER (WHERE p.revisao <> ''),
			coalesce(sum(greatest(p.taxa_mdr - p.valor_bruto * p.taxa_esperada_pct / 100, 0)) FILTER (WHERE p.divergente), 0),
			coalesce(sum(p.taxa_mdr + p.taxa_antecipacao) FILTER (WHERE p.situacao = 'paga' AND date_trunc('month', p.pago_em) = date_trunc('month', `+hojeSQL()+`)), 0)
			FROM cartao_parcelas p JOIN cartao_transacoes t ON t.id = p.transacao_id
			WHERE t.loja_id = ANY($1) AND ($2 = '' OR t.adquirente = $2)`, lojas, adq).
			Scan(&out.AReceberQtd, &aLiq, &out.PagasSemBaixaQtd, &sbLiq, &out.SemContaQtd, &out.DivergentesQtd, &out.RevisarQtd, &exc, &taxas)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(sum(valor), 0) FROM cartao_pagamentos WHERE loja_id = ANY($1) AND ($2 = '' OR adquirente = $2) AND extrato_linha_id IS NULL`, lojas, adq).Scan(&out.RepassesPendentesQtd, &repV); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE e.tipo = 'chargeback'), coalesce(sum(e.valor) FILTER (WHERE e.tipo = 'chargeback'), 0), count(*) FILTER (WHERE e.tipo = 'cancelamento')
			FROM cartao_eventos e JOIN cartao_transacoes t ON t.id = e.transacao_id
			WHERE t.loja_id = ANY($1) AND ($2 = '' OR t.adquirente = $2) AND e.data >= `+hojeSQL()+` - 60`, lojas, adq).Scan(&out.ChargebacksQtd, &cbV, &out.CancelamentosQtd); err != nil {
			return err
		}
		var ref *time.Time
		e := tx.QueryRow(ctx, `SELECT created_at, data_referencia FROM cartao_arquivos WHERE loja_id = ANY($1) AND ($2 = '' OR adquirente = $2) ORDER BY created_at DESC LIMIT 1`, lojas, adq).Scan(&out.UltimoArquivoEm, &ref)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		out.UltimoArquivoRef = num.DStr(ref)
		out.AReceberLiquido, out.PagasSemBaixaLiquido, out.DivergentesExcesso, out.TaxasMes = num.S2(aLiq), num.S2(sbLiq), num.S2(exc), num.S2(taxas)
		out.RepassesPendentesValor, out.ChargebacksValor = num.S2(repV), num.S2(cbV)
		return nil
	})
	return out, err
}

// ---------- Repasses ----------

type RepasseAdquirente struct {
	ID               uuid.UUID  `json:"id"`
	Adquirente       string     `json:"adquirente"`
	Chave            string     `json:"chave"`
	Data             string     `json:"data"`
	Valor            string     `json:"valor"`
	Carteira         string     `json:"carteira" doc:"Arranjo do repasse (ex.: Visa Crédito)"`
	Banco            string     `json:"banco" doc:"ISPB do banco que recebeu"`
	Agencia          string     `json:"agencia" sensivel:"bancario"`
	Conta            string     `json:"conta"`
	Conciliado       bool       `json:"conciliado"`
	ConciliadoEm     *time.Time `json:"conciliado_em"`
	ExtratoID        *uuid.UUID `json:"extrato_id"`
	LinhaID          *uuid.UUID `json:"linha_id"`
	LinhasCandidatas int        `json:"linhas_candidatas" doc:"Linhas pendentes do extrato que casam em valor e data"`
	Pronto           bool       `json:"pronto" doc:"As parcelas conferem com o repasse e têm conta a receber: é possível conciliar"`
	Bloqueio         string     `json:"bloqueio" doc:"Por que ainda não é possível conciliar"`
	Parcelas         int        `json:"parcelas" doc:"Parcelas pagas neste repasse"`
	Taxa             string     `json:"taxa" doc:"Taxa retida nas parcelas deste repasse"`
}

type PaginaRepassesAdquirente struct {
	Items   []RepasseAdquirente `json:"items"`
	Total   int                 `json:"total"`
	Page    int                 `json:"page"`
	PerPage int                 `json:"per_page"`
}

type FiltroRepassesAdquirente struct {
	Adquirente string `query:"adquirente"`
	LojaID     string `query:"loja_id" doc:"Padrão: loja atual. 'todas' = todas as lojas"`
	Situacao   string `query:"situacao" enum:"pendente,conciliado," doc:"pendente = ainda não casado com o extrato"`
	Page       int    `query:"page" default:"1" minimum:"1"`
	PerPage    int    `query:"per_page" default:"50" minimum:"1" maximum:"200"`
}

func obterPagamentoCartao(ctx context.Context, tx pgx.Tx, id uuid.UUID) (pagamentoCartao, error) {
	rows, err := tx.Query(ctx, `SELECT `+pagamentoCols+` FROM cartao_pagamentos p WHERE p.id = $1`, id)
	if err != nil {
		return pagamentoCartao{}, err
	}
	p, err := pgx.CollectExactlyOneRow(rows, lerPagamentoCartao)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, apperr.NotFound("Repasse")
	}
	if err != nil {
		return p, err
	}
	return p, perms.RequireLoja(ctx, tx, p.Loja)
}

func (s *Service) repasseDe(ctx context.Context, tx pgx.Tx, p pagamentoCartao, conta, banco, agencia, ccorrente string, em *time.Time, extrato *uuid.UUID, cfgs map[string]cfgCartao) (RepasseAdquirente, error) {
	r := RepasseAdquirente{ID: p.ID, Adquirente: p.Adquirente, Chave: p.Chave, Data: p.Data.Format("2006-01-02"), Valor: num.S2(p.Valor), Carteira: p.Carteira,
		Banco: banco, Agencia: agencia, Conta: ccorrente, Conciliado: p.LinhaID != nil, ConciliadoEm: em, LinhaID: p.LinhaID, ExtratoID: extrato, Taxa: "0.00"}
	_ = conta
	if p.LinhaID != nil {
		return r, nil
	}
	ck := p.Adquirente + p.Loja.String()
	cfg, ok := cfgs[ck]
	if !ok {
		var err error
		if cfg, err = lerCfg(ctx, tx, p.Adquirente, p.Loja); err != nil {
			return r, err
		}
		cfgs[ck] = cfg
	}
	rep, err := calcularRepasse(ctx, tx, p, cfg, false)
	r.Parcelas, r.Taxa = len(rep.Parcelas), num.S2(rep.taxaTotal())
	if err != nil {
		if e, ok := apperr.As(err); ok {
			r.Bloqueio = e.Msg
		} else {
			return r, err
		}
	} else {
		r.Pronto = true
	}
	if cfg.ContaID != nil {
		ls, err := linhasDoRepasse(ctx, tx, *cfg.ContaID, p, cfg)
		if err != nil {
			return r, err
		}
		r.LinhasCandidatas = len(ls)
	} else if r.Bloqueio == "" {
		r.Bloqueio = "Escolha a conta bancária da adquirente na configuração."
		r.Pronto = false
	}
	return r, nil
}

// ListarRepassesCartao lista os depósitos da adquirente, com o que falta para casar cada um com o extrato. Exige financeiro.receber.ver.
func (s *Service) ListarRepassesCartao(ctx context.Context, fl FiltroRepassesAdquirente) (PaginaRepassesAdquirente, error) {
	out := PaginaRepassesAdquirente{Items: []RepasseAdquirente{}, Page: max(fl.Page, 1), PerPage: fl.PerPage}
	if err := exigirVerCartoes(ctx); err != nil {
		return out, err
	}
	j := db.NovaJanela(fl.Page, fl.PerPage, 50, 0)
	out.Page, out.PerPage = j.Page, j.Per
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c := db.NovasCondicoes()
		if lojas, filtrar, err := perms.FiltroLojas(ctx, tx, fl.LojaID); err != nil {
			return err
		} else if filtrar {
			c.Add("p.loja_id = ANY(?)", lojas)
		}
		if fl.Adquirente != "" {
			c.Add("p.adquirente = ?", strings.ToLower(fl.Adquirente))
		}
		opcoes := apperr.Fields{}
		db.OpcaoFiltro(opcoes, "situacao", fl.Situacao, "pendente", "conciliado")
		if err := opcoes.Err(); err != nil {
			return err
		}
		switch fl.Situacao {
		case "pendente":
			c.Raw("p.extrato_linha_id IS NULL")
		case "conciliado":
			c.Raw("p.extrato_linha_id IS NOT NULL")
		}
		w := ""
		if len(c.Onde) > 0 {
			w = " WHERE " + strings.Join(c.Onde, " AND ")
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM cartao_pagamentos p`+w, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := j.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		rows, err := tx.Query(ctx, `SELECT `+pagamentoCols+`, p.banco, p.agencia, p.conta, p.conciliado_em, (SELECT x.extrato_id FROM extrato_linhas x WHERE x.id = p.extrato_linha_id)
			FROM cartao_pagamentos p`+w+` ORDER BY p.data DESC, p.chave`+limite, c.Args...)
		if err != nil {
			return err
		}
		type linhaRep struct {
			p                pagamentoCartao
			banco, ag, conta string
			em               *time.Time
			extrato          *uuid.UUID
		}
		lrs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (linhaRep, error) {
			var x linhaRep
			return x, r.Scan(&x.p.ID, &x.p.Loja, &x.p.Adquirente, &x.p.Chave, &x.p.Data, &x.p.Valor, &x.p.Carteira, &x.p.LinhaID, &x.banco, &x.ag, &x.conta, &x.em, &x.extrato)
		})
		if err != nil {
			return err
		}
		cfgs := map[string]cfgCartao{}
		for _, x := range lrs {
			r, err := s.repasseDe(ctx, tx, x.p, "", x.banco, x.ag, x.conta, x.em, x.extrato, cfgs)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, r)
		}
		return nil
	})
	return out, err
}

func (s *Service) repasseParaTela(ctx context.Context, tx pgx.Tx, id uuid.UUID) (RepasseAdquirente, error) {
	rows, err := tx.Query(ctx, `SELECT `+pagamentoCols+`, p.banco, p.agencia, p.conta, p.conciliado_em, (SELECT x.extrato_id FROM extrato_linhas x WHERE x.id = p.extrato_linha_id)
		FROM cartao_pagamentos p WHERE p.id = $1`, id)
	if err != nil {
		return RepasseAdquirente{}, err
	}
	var p pagamentoCartao
	var banco, ag, conta string
	var em *time.Time
	var extrato *uuid.UUID
	if !rows.Next() {
		rows.Close()
		if err := rows.Err(); err != nil {
			return RepasseAdquirente{}, err
		}
		return RepasseAdquirente{}, apperr.NotFound("Repasse")
	}
	if err := rows.Scan(&p.ID, &p.Loja, &p.Adquirente, &p.Chave, &p.Data, &p.Valor, &p.Carteira, &p.LinhaID, &banco, &ag, &conta, &em, &extrato); err != nil {
		rows.Close()
		return RepasseAdquirente{}, err
	}
	rows.Close()
	return s.repasseDe(ctx, tx, p, "", banco, ag, conta, em, extrato, map[string]cfgCartao{})
}

type LinhaRepasseAdquirente struct {
	LinhaID   uuid.UUID `json:"linha_id"`
	ExtratoID uuid.UUID `json:"extrato_id"`
	Data      string    `json:"data"`
	Valor     string    `json:"valor"`
	Descricao string    `json:"descricao"`
}

// LinhasDoRepasseCartao mostra as linhas pendentes do extrato que podem ser este repasse.
func (s *Service) LinhasDoRepasseCartao(ctx context.Context, id uuid.UUID) ([]LinhaRepasseAdquirente, error) {
	if err := exigirVerCartoes(ctx); err != nil {
		return nil, err
	}
	out := []LinhaRepasseAdquirente{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		p, err := obterPagamentoCartao(ctx, tx, id)
		if err != nil {
			return err
		}
		cfg, err := lerCfg(ctx, tx, p.Adquirente, p.Loja)
		if err != nil || cfg.ContaID == nil {
			return err
		}
		ids, err := linhasDoRepasse(ctx, tx, *cfg.ContaID, p, cfg)
		if err != nil || len(ids) == 0 {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT x.id, x.extrato_id, x.data, x.valor, x.descricao FROM extrato_linhas x WHERE x.id = ANY($1) ORDER BY abs(x.data - $2::date), x.id`, ids, p.Data)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (LinhaRepasseAdquirente, error) {
			var c LinhaRepasseAdquirente
			var d time.Time
			var v decimal.Decimal
			err := r.Scan(&c.LinhaID, &c.ExtratoID, &d, &v, &c.Descricao)
			c.Data, c.Valor = d.Format("2006-01-02"), num.S2(v)
			return c, err
		})
		return err
	})
	return out, err
}

// ---------- Arquivos importados ----------

type ArquivoAdquirente struct {
	ID             uuid.UUID `json:"id"`
	Adquirente     string    `json:"adquirente"`
	Nome           string    `json:"nome"`
	Origem         string    `json:"origem" enum:"arquivo,api"`
	DataReferencia string    `json:"data_referencia"`
	Transacoes     int       `json:"transacoes"`
	Parcelas       int       `json:"parcelas"`
	Pagamentos     int       `json:"pagamentos"`
	Novas          int       `json:"novas"`
	Atualizadas    int       `json:"atualizadas"`
	ImportadoPor   string    `json:"importado_por"`
	CriadoEm       time.Time `json:"criado_em"`
}

func (s *Service) ListarArquivosCartao(ctx context.Context, adq, lojaID string) ([]ArquivoAdquirente, error) {
	if err := exigirVerCartoes(ctx); err != nil {
		return nil, err
	}
	out := []ArquivoAdquirente{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, filtrar, err := perms.FiltroLojas(ctx, tx, lojaID)
		if err != nil {
			return err
		}
		q := `SELECT id, adquirente, nome, origem, data_referencia, transacoes, parcelas, pagamentos, novas, atualizadas, importado_por, created_at FROM cartao_arquivos WHERE ($1 = '' OR adquirente = $1)`
		args := []any{strings.ToLower(adq)}
		if filtrar {
			q += ` AND loja_id = ANY($2)`
			args = append(args, lojas)
		}
		rows, err := tx.Query(ctx, q+` ORDER BY created_at DESC LIMIT 30`, args...)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ArquivoAdquirente, error) {
			var a ArquivoAdquirente
			var d *time.Time
			err := r.Scan(&a.ID, &a.Adquirente, &a.Nome, &a.Origem, &d, &a.Transacoes, &a.Parcelas, &a.Pagamentos, &a.Novas, &a.Atualizadas, &a.ImportadoPor, &a.CriadoEm)
			a.DataReferencia = num.DStr(d)
			return a, err
		})
		return err
	})
	return out, err
}

// ---------- Vínculo manual ----------

type VincularParcelaAdquirenteInput struct {
	LancamentoID uuid.UUID `json:"lancamento_id" doc:"Conta a receber de cartão em aberto, da mesma loja"`
}

func parcelaDoCartao(ctx context.Context, tx pgx.Tx, id uuid.UUID, travar bool) (uuid.UUID, uuid.UUID, *uuid.UUID, *uuid.UUID, decimal.Decimal, error) {
	var loja, trans uuid.UUID
	var lanc, baixa *uuid.UUID
	var bruto decimal.Decimal
	lock := ""
	if travar {
		lock = " FOR UPDATE OF p"
	}
	err := tx.QueryRow(ctx, `SELECT t.loja_id, t.id, p.lancamento_id, p.baixa_id, p.valor_bruto FROM cartao_parcelas p JOIN cartao_transacoes t ON t.id = p.transacao_id WHERE p.id = $1`+lock, id).Scan(&loja, &trans, &lanc, &baixa, &bruto)
	if errors.Is(err, pgx.ErrNoRows) {
		return loja, trans, lanc, baixa, bruto, apperr.NotFound("Parcela")
	}
	if err != nil {
		return loja, trans, lanc, baixa, bruto, err
	}
	return loja, trans, lanc, baixa, bruto, perms.RequireLoja(ctx, tx, loja)
}

// VincularParcelaCartao liga a parcela a uma conta a receber à mão (o casamento automático não achou ou ficou ambíguo).
func (s *Service) VincularParcelaCartao(ctx context.Context, id uuid.UUID, in VincularParcelaAdquirenteInput) (ParcelaAdquirente, error) {
	if err := exigirCartoes(ctx); err != nil {
		return ParcelaAdquirente{}, err
	}
	var out ParcelaAdquirente
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, _, lanc, baixa, _, err := parcelaDoCartao(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if baixa != nil {
			return apperr.Conflict("A conta a receber desta parcela já foi baixada pela conciliação: desfaça a conciliação do repasse antes.")
		}
		x, err := carregar(ctx, tx, Receber, in.LancamentoID, true)
		if err != nil {
			return err
		}
		switch {
		case x.LojaID != loja:
			return apperr.Conflict("A conta a receber é de outra loja que a da venda.")
		case x.CanceladoEm != nil || x.saldo().Sign() <= 0:
			return apperr.Conflict("A conta a receber está cancelada ou já quitada.")
		}
		var ja uuid.UUID
		if e := tx.QueryRow(ctx, `SELECT id FROM cartao_parcelas WHERE lancamento_id = $1 AND id <> $2`, x.ID, id).Scan(&ja); e == nil {
			return apperr.Conflict("Esta conta a receber já está vinculada a outra parcela da adquirente.")
		} else if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if _, err := tx.Exec(ctx, `UPDATE cartao_parcelas SET lancamento_id = $2, casamento = 'manual', casado_em = now(), updated_at = now() WHERE id = $1`, id, x.ID); err != nil {
			return err
		}
		if lanc != nil && *lanc != x.ID {
			if err := audit.Log(ctx, tx, "cartao_parcela", id, "revincular", map[string]any{"de": *lanc, "para": x.ID}); err != nil {
				return err
			}
		}
		if err := s.reconferirLoja(ctx, tx, loja); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "cartao_parcela", id, "vincular", map[string]any{"lancamento": x.ID}); err != nil {
			return err
		}
		out, err = obterParcelaCartao(ctx, tx, id)
		return err
	})
	return out, err
}

// DesvincularParcelaCartao solta a parcela da conta a receber (só enquanto a conta não foi baixada pela conciliação).
func (s *Service) DesvincularParcelaCartao(ctx context.Context, id uuid.UUID) (ParcelaAdquirente, error) {
	if err := exigirCartoes(ctx); err != nil {
		return ParcelaAdquirente{}, err
	}
	var out ParcelaAdquirente
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, _, lanc, baixa, _, err := parcelaDoCartao(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if baixa != nil {
			return apperr.Conflict("A conta a receber desta parcela já foi baixada pela conciliação: desfaça a conciliação do repasse antes.")
		}
		if lanc == nil {
			return apperr.Conflict("A parcela não está vinculada a nenhuma conta a receber.")
		}
		if _, err := tx.Exec(ctx, `UPDATE cartao_parcelas SET lancamento_id = NULL, casamento = '', casado_em = NULL, updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if err := s.reconferirLoja(ctx, tx, loja); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "cartao_parcela", id, "desvincular", map[string]any{"lancamento": *lanc}); err != nil {
			return err
		}
		out, err = obterParcelaCartao(ctx, tx, id)
		return err
	})
	return out, err
}

func obterParcelaCartao(ctx context.Context, tx pgx.Tx, id uuid.UUID) (ParcelaAdquirente, error) {
	rows, err := tx.Query(ctx, `SELECT `+parcelaCartaoCols+parcelaCartaoFrom+` WHERE p.id = $1`, id)
	if err != nil {
		return ParcelaAdquirente{}, err
	}
	return pgx.CollectExactlyOneRow(rows, lerParcelaCartao)
}

// reconferirLoja refaz a conferência das taxas de todas as adquirentes da loja (a forma de pagamento da conta casada mudou).
func (s *Service) reconferirLoja(ctx context.Context, tx pgx.Tx, loja uuid.UUID) error {
	rows, err := tx.Query(ctx, `SELECT DISTINCT adquirente FROM cartao_transacoes WHERE loja_id = $1`, loja)
	if err != nil {
		return err
	}
	adqs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, a := range adqs {
		cfg, err := lerCfg(ctx, tx, a, loja)
		if err != nil {
			return err
		}
		if _, _, err := conferirTaxasCartao(ctx, tx, loja, cfg, nil); err != nil {
			return err
		}
	}
	return nil
}

type ContaCandidataAdquirente struct {
	LancamentoID uuid.UUID `json:"lancamento_id"`
	Numero       int64     `json:"numero"`
	Descricao    string    `json:"descricao"`
	Parcela      int       `json:"parcela"`
	Parcelas     int       `json:"parcelas"`
	Vencimento   string    `json:"vencimento"`
	Saldo        string    `json:"saldo"`
	Forma        string    `json:"forma"`
}

// CandidatosContaCartao lista contas a receber de cartão em aberto, sem parcela ligada, da mais próxima da parcela (valor e data) à mais distante.
func (s *Service) CandidatosContaCartao(ctx context.Context, id uuid.UUID, q string) ([]ContaCandidataAdquirente, error) {
	if err := exigirVerCartoes(ctx); err != nil {
		return nil, err
	}
	out := []ContaCandidataAdquirente{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, _, _, _, bruto, err := parcelaDoCartao(ctx, tx, id, false)
		if err != nil {
			return err
		}
		var alvo *time.Time
		if err := tx.QueryRow(ctx, `SELECT coalesce(pago_em, previsao) FROM cartao_parcelas WHERE id = $1`, id).Scan(&alvo); err != nil {
			return err
		}
		if alvo == nil {
			h := br.HojeData()
			alvo = &h
		}
		rows, err := tx.Query(ctx, `SELECT l.id, l.numero, l.descricao, l.parcela, l.parcelas, l.vencimento, `+saldoSQL+`, f.nome
			FROM lancamentos l JOIN formas_pagamento f ON f.id = l.forma_pagamento_id
			WHERE l.tipo = 'receber' AND l.loja_id = $1 AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND l.transferencia_id IS NULL
			  AND `+saldoSQL+` > 0 AND NOT EXISTS (SELECT 1 FROM cartao_parcelas c WHERE c.lancamento_id = l.id)
			  AND ($2 = '' OR lower(l.descricao) LIKE lower($5) OR l.numero::text = $2)
			ORDER BY abs(`+saldoSQL+` - $3) , abs(l.vencimento - $4::date), l.numero LIMIT 30`, loja, strings.TrimSpace(q), bruto, alvo, db.Contem(strings.TrimSpace(q)))
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ContaCandidataAdquirente, error) {
			var c ContaCandidataAdquirente
			var v time.Time
			var saldo decimal.Decimal
			err := r.Scan(&c.LancamentoID, &c.Numero, &c.Descricao, &c.Parcela, &c.Parcelas, &v, &saldo, &c.Forma)
			c.Vencimento, c.Saldo = v.Format("2006-01-02"), num.S2(saldo)
			return c, err
		})
		return err
	})
	return out, err
}

// ReprocessarCartoes refaz o casamento das parcelas soltas e a conferência das taxas (depois de cadastrar contas a receber, por exemplo).
func (s *Service) ReprocessarCartoes(ctx context.Context, adq string, lojaID *uuid.UUID) (ImportacaoAdquirente, error) {
	if err := exigirCartoes(ctx); err != nil {
		return ImportacaoAdquirente{}, err
	}
	if _, err := adquirenteDe(adq); err != nil {
		return ImportacaoAdquirente{}, err
	}
	out := ImportacaoAdquirente{Adquirente: adq}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		mudou := false
		defer func() {
			if err == nil && mudou { // nada casado nem reconferido: não há o que registrar
				err = audit.Log(ctx, tx, "cartao_parcela", authctx.Atual(ctx).TenantID, "reprocessadas", map[string]any{"adquirente": adq, "casadas": out.CasadasContas, "sem_conta": out.SemConta, "divergentes": out.Divergentes})
			}
		}()
		loja, err := lojaCartao(ctx, tx, lojaID)
		if err != nil {
			return err
		}
		cfg, err := lerCfg(ctx, tx, adq, loja)
		if err != nil {
			return err
		}
		r, err := reprocessarCartoes(ctx, tx, loja, adq, cfg, nil)
		if err != nil {
			return err
		}
		mudou = r.Casadas > 0 || r.TaxasAlteradas > 0
		out.CasadasContas, out.SemConta, out.Divergentes, out.PagamentosLinha = r.Casadas, r.SemConta, r.Divergentes, r.PagamentosComLinha
		out.Mensagem = fmt.Sprintf("%s agora; %d ainda sem conta a receber; %d com taxa divergente.", texto.Plural(r.Casadas, "parcela casada", "parcelas casadas"), r.SemConta, r.Divergentes)
		return nil
	})
	return out, err
}

// RevisarParcelaCartao marca como revisada a parcela que mudou depois do pagamento (limpa o aviso). Exige importar extrato.
func (s *Service) RevisarParcelaCartao(ctx context.Context, id uuid.UUID) (ParcelaAdquirente, error) {
	if err := exigirCartoes(ctx); err != nil {
		return ParcelaAdquirente{}, err
	}
	var out ParcelaAdquirente
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, _, _, _, _, err := parcelaDoCartao(ctx, tx, id, true); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE cartao_parcelas SET revisao = '', updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "cartao_parcela", id, "revisada", map[string]any{}); err != nil {
			return err
		}
		var err error
		out, err = obterParcelaCartao(ctx, tx, id)
		return err
	})
	return out, err
}

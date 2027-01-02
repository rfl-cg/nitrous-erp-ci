package financeiro

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// Casamento da parcela da adquirente com a conta a receber de cartão e conferência da taxa (CON-01).

type resultadoReproc struct {
	Casadas            int
	SemConta           int
	Divergentes        int
	PagamentosComLinha int
	TaxasAlteradas     int // parcelas em que a conferência da taxa mudou o que estava gravado
}

// reprocessarCartoes refaz o casamento das parcelas ainda soltas da loja, confere as taxas e conta os repasses que já têm linha no
// extrato. transacoes limita a contagem de pendências ao que acabou de entrar (vazio = a loja inteira).
func reprocessarCartoes(ctx context.Context, tx pgx.Tx, loja uuid.UUID, adq string, cfg cfgCartao, transacoes []uuid.UUID) (resultadoReproc, error) {
	var r resultadoReproc
	n, err := casarParcelasCartao(ctx, tx, loja, cfg)
	if err != nil {
		return r, err
	}
	r.Casadas = n
	if r.Divergentes, r.TaxasAlteradas, err = conferirTaxasCartao(ctx, tx, loja, cfg, transacoes); err != nil {
		return r, err
	}
	filtro, args := ``, []any{loja}
	if len(transacoes) > 0 {
		filtro, args = ` AND p.transacao_id = ANY($2)`, append(args, transacoes)
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM cartao_parcelas p JOIN cartao_transacoes t ON t.id = p.transacao_id
		WHERE t.loja_id = $1 AND p.lancamento_id IS NULL AND p.situacao IN ('prevista', 'paga')`+filtro, args...).Scan(&r.SemConta); err != nil {
		return r, err
	}
	if cfg.ContaID != nil {
		pgs, err := pagamentosPendentesCartao(ctx, tx, loja, adq)
		if err != nil {
			return r, err
		}
		for _, p := range pgs {
			ls, err := linhasDoRepasse(ctx, tx, *cfg.ContaID, p, cfg)
			if err != nil {
				return r, err
			}
			if len(ls) > 0 {
				r.PagamentosComLinha++
			}
		}
	}
	return r, nil
}

type parcelaSolta struct {
	ID          uuid.UUID
	Transacao   uuid.UUID
	Chave       string
	Autorizacao string
	Ref         string
	Metodo      string
	NParcelas   int
	Numero      int
	Bruto       decimal.Decimal
	Alvo        *time.Time // pago_em, senão a previsão
}

type candidatoConta struct {
	ID                uuid.UUID
	Parcela, Parcelas int
	Valor, Saldo      decimal.Decimal
	Vencimento        time.Time
	Texto             string
	FormaTipo         string
}

// textoTem diz se o texto da conta (descrição, observação, campos extras) cita o código (NSU, autorização ou pedido), sem confundir
// com um número maior que o contém.
func textoTem(texto, codigo string) bool {
	codigo = strings.ToLower(strings.TrimSpace(codigo))
	if len(codigo) < 5 {
		return false
	}
	texto = strings.ToLower(texto)
	for i := 0; ; {
		j := strings.Index(texto[i:], codigo)
		if j < 0 {
			return false
		}
		ini, fim := i+j, i+j+len(codigo)
		antes := ini == 0 || !alnum(texto[ini-1])
		depois := fim >= len(texto) || !alnum(texto[fim])
		if antes && depois {
			return true
		}
		i = ini + 1
	}
}

func alnum(b byte) bool { return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' }

func modalidadeCombina(metodo, formaTipo string) bool {
	switch metodo {
	case "debito":
		return formaTipo == "cartao_debito"
	case "credito", "voucher", "":
		return formaTipo == "cartao_credito"
	}
	return false
}

func abs(d decimal.Decimal) decimal.Decimal { return d.Abs() }

// casarParcelasCartao casa as parcelas sem conta com as contas a receber de cartão em aberto da loja. Ordem de confiança:
// 1) o NSU escrito na conta; 2) o código de autorização escrito na conta (com o valor); 3) valor e data dentro da tolerância, só
// quando há um único melhor candidato (empate = ambíguo, fica para a pessoa). Devolve quantas casou.
func casarParcelasCartao(ctx context.Context, tx pgx.Tx, loja uuid.UUID, cfg cfgCartao) (int, error) {
	rows, err := tx.Query(ctx, `SELECT p.id, t.id, t.chave, t.autorizacao, t.ref_externa, t.metodo, t.num_parcelas, p.numero, p.valor_bruto, coalesce(p.pago_em, p.previsao)
		FROM cartao_parcelas p JOIN cartao_transacoes t ON t.id = p.transacao_id
		WHERE t.loja_id = $1 AND p.lancamento_id IS NULL AND p.situacao IN ('prevista', 'paga') AND t.metodo IN ('credito', 'debito', 'voucher', '')
		ORDER BY coalesce(p.pago_em, p.previsao), t.chave, p.numero LIMIT $2`, loja, cartaoLoteCasamento)
	if err != nil {
		return 0, err
	}
	soltas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (parcelaSolta, error) {
		var x parcelaSolta
		return x, r.Scan(&x.ID, &x.Transacao, &x.Chave, &x.Autorizacao, &x.Ref, &x.Metodo, &x.NParcelas, &x.Numero, &x.Bruto, &x.Alvo)
	})
	if err != nil || len(soltas) == 0 {
		return 0, err
	}
	// contas a receber de cartão em aberto, ainda sem parcela (uma consulta só; o casamento é feito em memória)
	crows, err := tx.Query(ctx, `SELECT l.id, l.parcela, l.parcelas, l.valor + l.juros - l.desconto, greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0), l.vencimento,
			l.descricao || ' ' || coalesce(l.observacao, '') || ' ' || l.campos_extras::text, f.tipo
		FROM lancamentos l JOIN formas_pagamento f ON f.id = l.forma_pagamento_id
		WHERE l.tipo = 'receber' AND l.loja_id = $1 AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND l.transferencia_id IS NULL
		  AND f.tipo IN ('cartao_credito', 'cartao_debito')
		  AND l.valor + l.juros - l.desconto - l.valor_pago > 0
		  AND NOT EXISTS (SELECT 1 FROM cartao_parcelas c WHERE c.lancamento_id = l.id)
		ORDER BY l.vencimento, l.numero LIMIT 20000`, loja)
	if err != nil {
		return 0, err
	}
	contas, err := pgx.CollectRows(crows, func(r pgx.CollectableRow) (candidatoConta, error) {
		var c candidatoConta
		return c, r.Scan(&c.ID, &c.Parcela, &c.Parcelas, &c.Valor, &c.Saldo, &c.Vencimento, &c.Texto, &c.FormaTipo)
	})
	if err != nil || len(contas) == 0 {
		return 0, err
	}
	usadas := map[uuid.UUID]bool{}
	casadas := 0
	dentro := func(p parcelaSolta, c candidatoConta) bool {
		if !modalidadeCombina(p.Metodo, c.FormaTipo) || usadas[c.ID] {
			return false
		}
		if c.Parcelas > 1 && p.NParcelas > 1 && c.Parcela != p.Numero { // mesmo parcelamento: só a parcela de mesmo número
			return false
		}
		return abs(c.Valor.Sub(p.Bruto)).LessThanOrEqual(cfg.TolValor) || abs(c.Saldo.Sub(p.Bruto)).LessThanOrEqual(cfg.TolValor)
	}
	ligar := func(p parcelaSolta, c candidatoConta, como string) error {
		usadas[c.ID] = true
		casadas++
		_, err := tx.Exec(ctx, `UPDATE cartao_parcelas SET lancamento_id = $2, casamento = $3, casado_em = now(), updated_at = now() WHERE id = $1`, p.ID, c.ID, como)
		return err
	}
	for _, p := range soltas {
		var porNSU, porAut []candidatoConta
		for _, c := range contas {
			if !dentro(p, c) {
				continue
			}
			switch {
			case textoTem(c.Texto, p.Chave):
				porNSU = append(porNSU, c)
			case textoTem(c.Texto, p.Autorizacao) || textoTem(c.Texto, p.Ref):
				porAut = append(porAut, c)
			}
		}
		if len(porNSU) == 1 {
			if err := ligar(p, porNSU[0], "nsu"); err != nil {
				return casadas, err
			}
			continue
		}
		if len(porNSU) == 0 && len(porAut) == 1 {
			if err := ligar(p, porAut[0], "autorizacao"); err != nil {
				return casadas, err
			}
			continue
		}
		if len(porNSU) > 0 || len(porAut) > 1 || p.Alvo == nil {
			continue // vários citam o mesmo código: ambíguo
		}
		// valor e data
		var melhor *candidatoConta
		var melhorDias int
		var melhorDif decimal.Decimal
		empate := false
		for i := range contas {
			c := contas[i]
			if !dentro(p, c) {
				continue
			}
			dias := int(c.Vencimento.Sub(*p.Alvo).Hours() / 24)
			if dias < 0 {
				dias = -dias
			}
			if dias > cfg.TolDias {
				continue
			}
			dif := abs(c.Saldo.Sub(p.Bruto))
			switch {
			case melhor == nil || dias < melhorDias || dias == melhorDias && dif.LessThan(melhorDif):
				melhor, melhorDias, melhorDif, empate = &contas[i], dias, dif, false
			case dias == melhorDias && dif.Equal(melhorDif):
				empate = true
			}
		}
		if melhor != nil && !empate {
			if err := ligar(p, *melhor, "valor_data"); err != nil {
				return casadas, err
			}
		}
	}
	return casadas, nil
}

type taxaParcela struct {
	ID          uuid.UUID
	Bruto, MDR  decimal.Decimal
	Unica, Antc bool
	Metodo      string
	FormaTaxa   *decimal.Decimal
}

// conferirTaxasCartao compara a taxa cobrada (MDR sobre o bruto) com a esperada: a da forma de pagamento da conta a receber casada ou,
// sem ela, a da configuração (crédito/débito). Quando a adquirente soma antecipação e MDR numa taxa só e a parcela foi antecipada,
// não dá para separar o MDR: não é conferida. Devolve quantas parcelas das transações indicadas (ou da loja) estão divergentes e quantas
// linhas a conferência mudou.
func conferirTaxasCartao(ctx context.Context, tx pgx.Tx, loja uuid.UUID, cfg cfgCartao, transacoes []uuid.UUID) (divergentes, alteradas int, err error) {
	rows, err := tx.Query(ctx, `SELECT p.id, p.valor_bruto, p.taxa_mdr, p.taxa_unica, p.antecipada, t.metodo, f.taxa_operadora
		FROM cartao_parcelas p JOIN cartao_transacoes t ON t.id = p.transacao_id
		LEFT JOIN lancamentos l ON l.id = p.lancamento_id LEFT JOIN formas_pagamento f ON f.id = l.forma_pagamento_id
		WHERE t.loja_id = $1 AND p.situacao <> 'cancelada' AND p.valor_bruto > 0`, loja)
	if err != nil {
		return 0, 0, err
	}
	ps, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (taxaParcela, error) {
		var x taxaParcela
		return x, r.Scan(&x.ID, &x.Bruto, &x.MDR, &x.Unica, &x.Antc, &x.Metodo, &x.FormaTaxa)
	})
	if err != nil {
		return 0, 0, err
	}
	cem := decimal.NewFromInt(100)
	for _, p := range ps {
		var pct, esperada *decimal.Decimal
		if !(p.Unica && p.Antc) {
			v := p.MDR.Mul(cem).Div(p.Bruto).Round(4)
			pct = &v
		}
		switch {
		case p.FormaTaxa != nil && p.FormaTaxa.IsPositive():
			esperada = p.FormaTaxa
		case p.Metodo == "debito" && cfg.MDRDebito.IsPositive():
			esperada = &cfg.MDRDebito
		case (p.Metodo == "credito" || p.Metodo == "voucher" || p.Metodo == "") && cfg.MDRCredito.IsPositive():
			esperada = &cfg.MDRCredito
		}
		div := pct != nil && esperada != nil && pct.Sub(*esperada).Abs().GreaterThan(cfg.TolTaxa)
		tag, err := tx.Exec(ctx, `UPDATE cartao_parcelas SET taxa_pct = $2, taxa_esperada_pct = $3, divergente = $4, updated_at = now()
			WHERE id = $1 AND (taxa_pct IS DISTINCT FROM $2 OR taxa_esperada_pct IS DISTINCT FROM $3 OR divergente <> $4)`, p.ID, pct, esperada, div)
		if err != nil {
			return 0, 0, err
		}
		alteradas += int(tag.RowsAffected())
	}
	filtro, args := ``, []any{loja}
	if len(transacoes) > 0 {
		filtro, args = ` AND p.transacao_id = ANY($2)`, append(args, transacoes)
	}
	err = tx.QueryRow(ctx, `SELECT count(*) FROM cartao_parcelas p JOIN cartao_transacoes t ON t.id = p.transacao_id WHERE t.loja_id = $1 AND p.divergente`+filtro, args...).Scan(&divergentes)
	return divergentes, alteradas, err
}

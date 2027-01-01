package financeiro

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

const (
	maxDiasFluxo  = 731
	maxItensFluxo = 2000
)

type FiltroFluxo struct {
	Relatorio            string `query:"relatorio" enum:"saldo,resumo,diario,estatisticas,demonstrativo," doc:"Aba do fluxo de caixa. Padrão: saldo. Os cartões do topo vêm em todas."`
	LojaID               string `query:"loja_id" doc:"Padrão: loja atual. 'todas' = todas as lojas"`
	De                   string `query:"de" doc:"Vencimento inicial (AAAA-MM-DD). Padrão: início do mês"`
	Ate                  string `query:"ate" doc:"Vencimento final (AAAA-MM-DD). Padrão: fim do mês"`
	ContaBancariaID      string `query:"conta_bancaria_id"`
	CentroCustoID        string `query:"centro_custo_id"`
	PlanoContaID         string `query:"plano_conta_id"`
	IncluirSaldoAnterior bool   `query:"incluir_saldo_anterior" doc:"Soma ao saldo o que as contas bancárias tinham antes do período"`
}

type FluxoLado struct {
	Quantidade int    `json:"quantidade"`
	Total      string `json:"total" doc:"Soma dos totais dos lançamentos com vencimento no período (quitados ou não)"`
	Quitado    string `json:"quitado" doc:"Já recebido ou pago"`
	Aberto     string `json:"aberto" doc:"Falta quitar"`
}

type FluxoCartoes struct {
	SaldoAnterior         string    `json:"saldo_anterior" doc:"Saldo inicial das contas bancárias ativas mais as baixas anteriores ao período"`
	SaldoAnteriorIncluido bool      `json:"saldo_anterior_incluido" doc:"O saldo anterior só compõe os saldos quando solicitado"`
	Recebimentos          FluxoLado `json:"recebimentos"`
	Pagamentos            FluxoLado `json:"pagamentos"`
	Saldo                 string    `json:"saldo" doc:"Recebido menos pago (o que já foi quitado), mais o saldo anterior se incluído"`
	FaturasAbertas        string    `json:"faturas_abertas" doc:"Previsão: faturas de cartão ainda abertas que vencem no período. Já estão em pagamentos (total, em aberto e quantidade) e no saldo previsto; apenas não são exibidas na lista de lançamentos, porque ainda não são conta a pagar. Fora do cálculo quando há filtro de conta, plano ou centro"`
	SaldoPrevisto         string    `json:"saldo_previsto" doc:"Total a receber menos total a pagar, mais o saldo anterior se incluído"`
}

type FluxoDia struct {
	Data         string `json:"data"`
	Recebimentos string `json:"recebimentos"`
	Pagamentos   string `json:"pagamentos"`
	Lancamentos  int    `json:"lancamentos"`
	Saldo        string `json:"saldo" doc:"Saldo no fim do dia, somando os lançamentos até ele"`
}

type FluxoMes struct {
	Chave        string `json:"chave" doc:"AAAA-MM"`
	Rotulo       string `json:"rotulo"`
	Recebimentos string `json:"recebimentos"`
	Pagamentos   string `json:"pagamentos"`
	Saldo        string `json:"saldo"`
}

type FluxoConta struct {
	ID    uuid.UUID `json:"id"`
	Nome  string    `json:"nome"`
	Valor string    `json:"valor" doc:"Recebimentos menos pagamentos da conta no período; pode ser negativo"`
}

type FluxoDemo struct {
	ID           uuid.UUID `json:"id"`
	Codigo       string    `json:"codigo"`
	Nome         string    `json:"nome"`
	Nivel        int       `json:"nivel" enum:"2,3" doc:"2 = conta mãe (soma as filhas), 3 = conta"`
	Movimentacao string    `json:"movimentacao" enum:"pagamento,recebimento"`
	Valor        string    `json:"valor" doc:"Recebimento positivo, pagamento negativo"`
}

type FluxoCaixa struct {
	De                 string             `json:"de"`
	Ate                string             `json:"ate"`
	Relatorio          string             `json:"relatorio" enum:"saldo,resumo,diario,estatisticas,demonstrativo"`
	Cartoes            FluxoCartoes       `json:"cartoes"`
	Itens              []LancamentoResumo `json:"itens" doc:"Saldo, resumo e diário: os lançamentos do período, por vencimento"`
	ItensTotal         int                `json:"itens_total"`
	ItensLimitado      bool               `json:"itens_limitado" doc:"Há mais lançamentos do que os exibidos na lista; os totais consideram todos"`
	Dias               []FluxoDia         `json:"dias" doc:"Diário: um item por dia do período"`
	Meses              []FluxoMes         `json:"meses" doc:"Estatísticas: um item por mês do período"`
	SaldoPeriodo       string             `json:"saldo_periodo" doc:"Estatísticas: soma do saldo dos meses (sem o saldo anterior)"`
	MediaMensal        string             `json:"media_mensal"`
	Contas             []FluxoConta       `json:"contas" doc:"Estatísticas: movimento de cada conta bancária"`
	Demonstrativo      []FluxoDemo        `json:"demonstrativo"`
	DemonstrativoTotal string             `json:"demonstrativo_total"`
}

const fluxoFrom = ` FROM lancamentos l JOIN situacoes_financeiro s ON s.id = l.situacao_id WHERE `

// Fluxo monta o fluxo de caixa de um período (por vencimento): o que entra e o que sai, o que já foi quitado e o
// que falta, nas cinco abas. Os cartões do topo valem para todas elas.
func (s *Service) Fluxo(ctx context.Context, fl FiltroFluxo) (FluxoCaixa, error) {
	return s.FluxoEscopo(ctx, fl, nil)
}

// FluxoEscopo é o Fluxo com as lojas já resolvidas pelo chamador (o painel). Com esc nil vale o loja_id do filtro.
func (s *Service) FluxoEscopo(ctx context.Context, fl FiltroFluxo, esc *EscopoLojas) (FluxoCaixa, error) {
	if err := perms.Require(ctx, permRelatorios); err != nil {
		return FluxoCaixa{}, err
	}
	rel := fl.Relatorio
	if rel == "" {
		rel = "saldo"
	}
	switch rel {
	case "saldo", "resumo", "diario", "estatisticas", "demonstrativo":
	default:
		return FluxoCaixa{}, apperr.Invalid(map[string]string{"relatorio": "Use saldo, resumo, diario, estatisticas ou demonstrativo."})
	}
	f := apperr.Fields{}
	h := br.HojeData()
	ini, fim := br.MesDe(h)
	if d := num.Data(f, "de", fl.De, false); d != nil {
		ini = *d
	}
	if d := num.Data(f, "ate", fl.Ate, false); d != nil {
		fim = *d
	}
	if fim.Before(ini) {
		f.Add("ate", "A data final não pode ser antes da inicial.")
	} else if int(fim.Sub(ini).Hours()/24) >= maxDiasFluxo {
		f.Add("ate", "Escolha um período de até 2 anos.")
	}
	ids := map[string]string{"conta_bancaria_id": fl.ContaBancariaID, "centro_custo_id": fl.CentroCustoID, "plano_conta_id": fl.PlanoContaID}
	filtro := map[string]uuid.UUID{}
	for campo, v := range ids {
		if strings.TrimSpace(v) == "" {
			continue
		}
		if id, err := uuid.Parse(v); err != nil {
			f.Add(campo, "Identificador inválido.")
		} else {
			filtro[campo] = id
		}
	}
	if err := f.Err(); err != nil {
		return FluxoCaixa{}, err
	}

	out := FluxoCaixa{De: ini.Format("2006-01-02"), Ate: fim.Format("2006-01-02"), Relatorio: rel, Itens: []LancamentoResumo{}, Dias: []FluxoDia{},
		Meses: []FluxoMes{}, Contas: []FluxoConta{}, Demonstrativo: []FluxoDemo{}, SaldoPeriodo: "0.00", MediaMensal: "0.00", DemonstrativoTotal: "0.00"}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c := db.NovasCondicoes("l.deleted_at IS NULL", "l.cancelado_em IS NULL")
		lojas, filtrar, err := esc.resolver(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		if filtrar {
			c.Add("l.loja_id = ANY(?)", lojas)
		} else {
			lojas = nil
		}
		c.Add("l.vencimento >= ?", ini)
		c.Add("l.vencimento <= ?", fim)
		if id, ok := filtro["conta_bancaria_id"]; ok {
			c.Add("l.conta_bancaria_id = ?", id)
		}
		if id, ok := filtro["plano_conta_id"]; ok {
			c.Add("(l.plano_conta_id = ? OR EXISTS (SELECT 1 FROM lancamento_rateios r WHERE r.lancamento_id = l.id AND r.plano_conta_id = ?))", id)
		}
		if id, ok := filtro["centro_custo_id"]; ok {
			c.Add("(l.centro_custo_id = ? OR EXISTS (SELECT 1 FROM lancamento_rateios r WHERE r.lancamento_id = l.id AND r.centro_custo_id = ?))", id)
		}
		cond := strings.Join(c.Onde, " AND ")
		base := fluxoFrom + cond

		// cartões
		cartoes := &out.Cartoes
		zero := FluxoLado{Total: "0.00", Quitado: "0.00", Aberto: "0.00"}
		cartoes.Recebimentos, cartoes.Pagamentos = zero, zero
		var totR, totP, pagoR, pagoP decimal.Decimal
		rows, err := tx.Query(ctx, `SELECT l.tipo, count(*)::int, coalesce(sum(`+totalFluxoSQL+`),0), coalesce(sum(l.valor_pago - `+pagoComCreditoSQL+`),0)`+base+` GROUP BY l.tipo`, c.Args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var tipo string
			var n int
			var tot, pago decimal.Decimal
			if err := rows.Scan(&tipo, &n, &tot, &pago); err != nil {
				rows.Close()
				return err
			}
			lado := FluxoLado{Quantidade: n, Total: num.S2(tot), Quitado: num.S2(pago), Aberto: num.S2(tot.Sub(pago))}
			if tipo == Receber {
				cartoes.Recebimentos, totR, pagoR = lado, tot, pago
			} else {
				cartoes.Pagamentos, totP, pagoP = lado, tot, pago
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		// FIN-04: a fatura de cartão ainda aberta vence no período e vai tirar dinheiro do caixa nessa data
		cartoes.FaturasAbertas = "0.00"
		if len(filtro) == 0 {
			nF, totF, err := faturasAbertasPrevisao(ctx, tx, ini, fim, lojas)
			if err != nil {
				return err
			}
			if nF > 0 {
				cartoes.FaturasAbertas = num.S2(totF)
				totP = totP.Add(totF)
				cartoes.Pagamentos.Quantidade += nF
				cartoes.Pagamentos.Total = num.S2(totP)
				cartoes.Pagamentos.Aberto = num.S2(totP.Sub(pagoP))
			}
		}
		anterior, err := saldoAnterior(ctx, tx, ini, lojas, filtro["conta_bancaria_id"])
		if err != nil {
			return err
		}
		cartoes.SaldoAnterior, cartoes.SaldoAnteriorIncluido = num.S2(anterior), fl.IncluirSaldoAnterior
		inicial := decimal.Zero
		if fl.IncluirSaldoAnterior {
			inicial = anterior
		}
		cartoes.Saldo = num.S2(inicial.Add(pagoR).Sub(pagoP))
		cartoes.SaldoPrevisto = num.S2(inicial.Add(totR).Sub(totP))

		switch rel {
		case "saldo", "resumo", "diario":
			out.ItensTotal = cartoes.Recebimentos.Quantidade + cartoes.Pagamentos.Quantidade
			out.ItensLimitado = out.ItensTotal > maxItensFluxo
			// x:ok sql: LIMIT %d recebe constante inteira (maxItensFluxo); cond com $n
			rows, err := tx.Query(ctx, lancSelect()+` WHERE `+cond+fmt.Sprintf(` ORDER BY l.vencimento, l.tipo DESC, l.numero, l.parcela LIMIT %d`, maxItensFluxo), c.Args...)
			if err != nil {
				return err
			}
			linhas, err := pgx.CollectRows(rows, lerLinha)
			if err != nil {
				return err
			}
			for _, x := range linhas {
				out.Itens = append(out.Itens, x.resumo())
			}
			if rel == "diario" {
				return fluxoDias(ctx, tx, &out, cond, c.Args, ini, fim, inicial)
			}
		case "estatisticas":
			return fluxoEstatisticas(ctx, tx, &out, cond, c.Args, ini, fim)
		case "demonstrativo":
			return fluxoDemonstrativo(ctx, tx, &out, cond, c.Args)
		}
		return nil
	})
	return out, err
}

// saldoAnterior: saldo inicial das contas bancárias ativas (as das lojas filtradas, se houver) mais o efeito das baixas anteriores ao período.
func saldoAnterior(ctx context.Context, tx pgx.Tx, ini time.Time, lojas []uuid.UUID, conta uuid.UUID) (decimal.Decimal, error) {
	c := db.NovasCondicoes().ComArgs(ini)
	contas := `SELECT c.id, c.saldo_inicial FROM contas_bancarias c WHERE c.ativo`
	baixas := ``
	if conta != uuid.Nil {
		contas += ` AND c.id = ` + c.Param(conta)
	}
	if lojas != nil {
		pLojas := c.Param(lojas) // o mesmo $n nas contas e nas baixas
		contas += fmt.Sprintf(` AND EXISTS (SELECT 1 FROM conta_bancaria_lojas x WHERE x.conta_id = c.id AND x.loja_id = ANY(%s))`, pLojas)
		baixas = fmt.Sprintf(` AND l.loja_id = ANY(%s)`, pLojas)
	}
	var v decimal.Decimal
	// x:ok sql: contas/baixas são fragmentos montados no próprio arquivo (literais e $n); efeitoBaixaSQL é constante
	err := tx.QueryRow(ctx, `WITH contas AS (`+contas+`)
		SELECT (SELECT coalesce(sum(saldo_inicial), 0) FROM contas)
			+ coalesce((SELECT sum(`+efeitoBaixaSQL+`) FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id
				WHERE b.estornada_em IS NULL AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND b.data < $1 AND b.conta_id IN (SELECT id FROM contas)`+baixas+`), 0)`, c.Args...).Scan(&v)
	return v, err
}

// fluxoDias: um ponto por dia do período, com o saldo acumulado no fim do dia.
func fluxoDias(ctx context.Context, tx pgx.Tx, out *FluxoCaixa, cond string, args []any, ini, fim time.Time, inicial decimal.Decimal) error {
	// x:ok sql: totalFluxoSQL e fluxoFrom são constantes do pacote; cond com $n
	rows, err := tx.Query(ctx, `SELECT l.vencimento, l.tipo, count(*)::int, coalesce(sum(`+totalFluxoSQL+`),0)`+fluxoFrom+cond+` GROUP BY 1, 2`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	type dia struct {
		rec, pag decimal.Decimal
		n        int
	}
	dias := map[string]*dia{}
	for rows.Next() {
		var d time.Time
		var tipo string
		var n int
		var tot decimal.Decimal
		if err := rows.Scan(&d, &tipo, &n, &tot); err != nil {
			return err
		}
		k := d.Format("2006-01-02")
		if dias[k] == nil {
			dias[k] = &dia{}
		}
		dias[k].n += n
		if tipo == Receber {
			dias[k].rec = dias[k].rec.Add(tot)
		} else {
			dias[k].pag = dias[k].pag.Add(tot)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	saldo := inicial
	for d := ini; !d.After(fim); d = d.AddDate(0, 0, 1) {
		x := dias[d.Format("2006-01-02")]
		if x == nil {
			x = &dia{}
		}
		saldo = saldo.Add(x.rec).Sub(x.pag)
		out.Dias = append(out.Dias, FluxoDia{Data: d.Format("2006-01-02"), Recebimentos: num.S2(x.rec), Pagamentos: num.S2(x.pag), Lancamentos: x.n, Saldo: num.S2(saldo)})
	}
	return nil
}

// fluxoEstatisticas: recebimentos e pagamentos de cada mês e o movimento de cada conta bancária.
func fluxoEstatisticas(ctx context.Context, tx pgx.Tx, out *FluxoCaixa, cond string, args []any, ini, fim time.Time) error {
	// x:ok sql: totalFluxoSQL e fluxoFrom são constantes do pacote; cond com $n
	rows, err := tx.Query(ctx, `SELECT to_char(l.vencimento, 'YYYY-MM'), l.tipo, coalesce(sum(`+totalFluxoSQL+`),0)`+fluxoFrom+cond+` GROUP BY 1, 2`, args...)
	if err != nil {
		return err
	}
	rec, pag := map[string]decimal.Decimal{}, map[string]decimal.Decimal{}
	for rows.Next() {
		var mes, tipo string
		var tot decimal.Decimal
		if err := rows.Scan(&mes, &tipo, &tot); err != nil {
			rows.Close()
			return err
		}
		if tipo == Receber {
			rec[mes] = tot
		} else {
			pag[mes] = tot
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	soma := decimal.Zero
	meses := mesesEntre(ini, fim)
	for _, m := range meses {
		k := m.Format("2006-01")
		sal := rec[k].Sub(pag[k])
		soma = soma.Add(sal)
		out.Meses = append(out.Meses, FluxoMes{Chave: k, Rotulo: rotuloMes(m), Recebimentos: num.S2(rec[k]), Pagamentos: num.S2(pag[k]), Saldo: num.S2(sal)})
	}
	out.SaldoPeriodo = num.S2(soma)
	out.MediaMensal = num.S2(soma.DivRound(decimal.NewFromInt(int64(len(meses))), 2))

	// x:ok sql: totalFluxoSQL é constante do pacote; cond com $n
	cr, err := tx.Query(ctx, `SELECT c.id, c.nome, coalesce(sum(CASE l.tipo WHEN 'receber' THEN `+totalFluxoSQL+` ELSE -`+totalFluxoSQL+` END), 0)
		FROM lancamentos l JOIN situacoes_financeiro s ON s.id = l.situacao_id JOIN contas_bancarias c ON c.id = l.conta_bancaria_id
		WHERE `+cond+`
		GROUP BY c.id, c.nome ORDER BY abs(sum(CASE l.tipo WHEN 'receber' THEN `+totalFluxoSQL+` ELSE -`+totalFluxoSQL+` END)) DESC, c.nome`, args...)
	if err != nil {
		return err
	}
	defer cr.Close()
	for cr.Next() {
		var c FluxoConta
		var v decimal.Decimal
		if err := cr.Scan(&c.ID, &c.Nome, &v); err != nil {
			return err
		}
		c.Valor = num.S2(v)
		out.Contas = append(out.Contas, c)
	}
	return cr.Err()
}

// fluxoDemonstrativo: resultado de cada conta do plano de contas no período (rateio respeitado), somado nas contas mãe.
func fluxoDemonstrativo(ctx context.Context, tx pgx.Tx, out *FluxoCaixa, cond string, args []any) error {
	fatos, err := fatosLancamentos(ctx, tx, `l.vencimento`, totalFluxoSQL, cond, args)
	if err != nil {
		return err
	}
	porPlano := map[uuid.UUID]decimal.Decimal{}
	for _, ft := range fatos {
		sinal := decimal.NewFromInt(1)
		if ft.tipo == Pagar {
			sinal = sinal.Neg()
		}
		for i, parte := range repartir(ft.total, ft.pesos()) {
			p := ft.linhas[i].plano
			porPlano[p] = porPlano[p].Add(parte.Mul(sinal))
		}
	}
	rows, err := tx.Query(ctx, `SELECT id, parent_id, codigo, nome, nivel::int, movimentacao FROM plano_contas WHERE nivel > 1 ORDER BY string_to_array(codigo, '.')::int[]`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type conta struct {
		FluxoDemo
		pai   *uuid.UUID
		valor decimal.Decimal
	}
	var contas []*conta
	maes := map[uuid.UUID]*conta{}
	for rows.Next() {
		c := &conta{}
		if err := rows.Scan(&c.ID, &c.pai, &c.Codigo, &c.Nome, &c.Nivel, &c.Movimentacao); err != nil {
			return err
		}
		c.valor = porPlano[c.ID]
		contas = append(contas, c)
		if c.Nivel == 2 {
			maes[c.ID] = c
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	total := decimal.Zero
	for _, c := range contas {
		if c.Nivel == 3 {
			total = total.Add(c.valor)
			if m := maes[*c.pai]; m != nil {
				m.valor = m.valor.Add(c.valor)
			}
		}
	}
	for _, c := range contas {
		if c.Nivel == 3 && c.valor.IsZero() {
			continue
		}
		c.Valor = num.S2(c.valor)
		out.Demonstrativo = append(out.Demonstrativo, c.FluxoDemo)
	}
	out.DemonstrativoTotal = num.S2(total)
	return nil
}

package relatorios

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Projeções (LX-14f), em Relatórios › Financeiro: o fechamento do mês (receitas, despesas e resultado até hoje e projetados até o último
// dia), o caixa dos próximos 90 dias em três cenários, o ponto de equilíbrio e o «E se» com duas hipóteses (vendas e despesas mudam X%).
//
// Não há motor novo de caixa: o saldo das contas, as faturas de cartão abertas e o saldo em aberto por vencimento vêm das mesmas regras do
// fluxo de caixa (financeiro.LerCaixaBase), o atraso dos clientes é o do aging (LX-14b), os custos fixos são as despesas recorrentes
// (LX-14e) e a margem é a da «Sobra por pedido» (LX-02). A conta fica em projecoes_calc.go (sem banco). HTTP, painel e MCP passam por
// este mesmo relatório (Gerar).

// RelatorioProjecoesID é o id do relatório no catálogo.
const RelatorioProjecoesID = "projecoes"

// permsProjecoes: o relatório, o saldo das contas (o do fluxo de caixa) e o a receber e a pagar de onde saem as datas.
var permsProjecoes = []string{"relatorios.financeiro.ver", "financeiro.relatorios.ver", "financeiro.receber.ver", "financeiro.pagar.ver"}

const projecoesAviso = "A projeção considera o que já está lançado: contas a receber, contas a pagar e faturas de cartão abertas, mais o saldo das contas. " +
	"Vendas e despesas que ainda não foram lançadas não entram no caixa (use o «E se» para estimá-las). " +
	"Os «Próximos 3 meses» são uma estimativa: a média das entradas e saídas dos 3 últimos meses fechados, com a margem de erro do mesmo cálculo em períodos anteriores."

func projecoes() *Def {
	return &Def{Perms: permsProjecoes, AceitaLoja: true, LojaPadrao: "todas", Run: rodarProjecoes,
		Info: RelatorioInfo{ID: RelatorioProjecoesID, Grupo: GrupoFinanceiro, Titulo: "Projeções", AbreGerado: true, OrdemPadrao: "ordem",
			Descricao: "Previsão de fechamento do mês, o caixa dos próximos 90 dias em três cenários (pessimista, esperado e otimista, com o atraso médio de pagamento dos clientes), o ponto de equilíbrio, a estimativa dos próximos 3 meses (com o erro medido em períodos anteriores) e a simulação «E se»: o efeito de uma variação de X% nas vendas ou nas despesas.",
			Filtros: filtrosDe([]filtroDef{{"data_base", "Data de partida", TipoData, nil},
				{"vendas_pct", "E se: as vendas variarem (%)", TipoTexto, nil}, {"despesas_pct", "E se: as despesas variarem (%)", TipoTexto, nil},
				{"custos_fixos", "Custos fixos por mês (R$)", TipoTexto, nil}}),
			Colunas: colunasDe([]colunaDef{
				{"linha", "Fechamento do mês", TipoTexto, "", true, false}, {"ate_hoje", "Até a data de partida", TipoDinheiro, "", true, false},
				{"falta", "Pendente (lançado)", TipoDinheiro, "", true, false}, {"projetado", "Projetado no fechamento", TipoDinheiro, "", true, false},
				{"ordem", "Ordem", TipoNumero, "ordem", false, false},
			})}}
}

type paramsProjecoes struct {
	hoje                   time.Time
	vendasPct, despesasPct decimal.Decimal
	custosFixos            *decimal.Decimal // nil = as despesas recorrentes
}

func lerProjecoes(f map[string]string) (paramsProjecoes, error) {
	p := paramsProjecoes{hoje: dataFiltro(br.Hoje())}
	if d := dataFiltro(f["data_base"]); !d.IsZero() {
		p.hoje = d
	}
	campos := apperr.Fields{}
	for _, x := range []struct {
		campo string
		dest  *decimal.Decimal
	}{{"vendas_pct", &p.vendasPct}, {"despesas_pct", &p.despesasPct}} {
		d := num.DecCampo(campos, x.campo, f[x.campo], true)
		if d.LessThan(decimal.NewFromInt(pctHipoteseMin)) || d.GreaterThan(decimal.NewFromInt(pctHipoteseMax)) {
			campos.Add(x.campo, fmt.Sprintf("Informe de %d a %d (%%).", pctHipoteseMin, pctHipoteseMax))
		}
		*x.dest = d
	}
	if f["custos_fixos"] != "" {
		d := num.DecCampo(campos, "custos_fixos", f["custos_fixos"], false)
		p.custosFixos = &d
	}
	return p, campos.Err()
}

func rodarProjecoes(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	p, err := lerProjecoes(c.F)
	if err != nil {
		return out, err
	}
	base, err := financeiro.LerCaixaBase(ctx, tx, financeiro.FiltroCaixaBase{Lojas: c.Lojas, FiltrarLojas: c.LojasFiltrar, Hoje: p.hoje, Dias: projecaoDias})
	if err != nil {
		return out, err
	}
	// o atraso médio de pagamento dos clientes é o do aging a receber (LX-14b): últimos 12 meses, ponderado pelo valor baixado
	ag, err := agingCalcular(ctx, tx, agingParams{lado: AgingReceber, dataBase: p.hoje.Format("2006-01-02"), criterio: "vencimento", limites: [4]int{30, 60, 90, 120}, lojas: c.Lojas, filtrar: c.LojasFiltrar}, "total", true, 1, 0)
	if err != nil {
		return out, err
	}
	atraso := num.DecOuZero(ag.AtrasoMedioDias)
	cenarios := CenariosCaixa(atraso)
	entrada := EntradaCaixa{Hoje: p.hoje, Dias: projecaoDias, SaldoInicial: base.SaldoInicial, Abertos: base.Abertos}
	hipotese := entrada
	hipotese.VendasPct, hipotese.DespesasPct = p.vendasPct, p.despesasPct
	var caixa, caixaHip [3][]PontoCaixa
	for i, cn := range cenarios {
		caixa[i], caixaHip[i] = ProjetarCaixa(entrada, cn), ProjetarCaixa(hipotese, cn)
	}
	const esp = 1 // o cenário esperado
	fech := FecharMes(p.hoje, base.RecebidoMes, base.PagoMes, caixa[esp])
	fechHip := FecharMes(p.hoje, base.RecebidoMes, base.PagoMes, caixaHip[esp])
	menor, _ := MenorSaldo(caixa[esp])
	menorHip, _ := MenorSaldo(caixaHip[esp])
	fim := func(ps []PontoCaixa) decimal.Decimal { return ps[len(ps)-1].Saldo }

	// ponto de equilíbrio: só para quem vê custos, e com as vendas liberadas (a margem sai da «Sobra por pedido»)
	var eq, eqHip *Equilibrio
	if c.VerCustos && perms.Has(ctx, "relatorios.vendas.ver") && perms.Has(ctx, "vendas.vendas.ver") {
		ent, err := entradaEquilibrio(ctx, tx, c, p)
		if err != nil {
			return out, err
		}
		a, b := PontoDeEquilibrio(ent), ent
		b.VendasPct, b.DespesasPct = p.vendasPct, p.despesasPct
		bb := PontoDeEquilibrio(b)
		eq, eqHip = &a, &bb
	}

	// cartões
	c1 := dinheiroCartao("Resultado do mês, projetado", fech.ResultadoProjetado, fmt.Sprintf("Receitas %s · despesas %s · hoje %s", br.Reais(fech.ReceitasProjetadas), br.Reais(fech.DespesasProjetadas), br.Reais(fech.ResultadoAteHoje)))
	c2 := dinheiroCartao("Caixa em 90 dias (esperado)", fim(caixa[esp]), fmt.Sprintf("Pessimista %s · otimista %s", br.Reais(fim(caixa[0])), br.Reais(fim(caixa[2]))))
	c3 := dinheiroCartao("Menor saldo do caixa (esperado)", menor.Saldo, "em "+br.DataBRDe(menor.Data))
	if menor.Saldo.IsNegative() {
		c3.Detalhe += " · o caixa fica negativo"
	}
	c4 := RelatorioCartao{Rotulo: "Atraso médio de pagamento", Valor: atraso.Round(1).String(), Tipo: TipoNumero, Detalhe: "dias, últimos 12 meses (Aging a receber); usado no cenário esperado"}
	out.Cartoes = []RelatorioCartao{c1, c2, c3, c4}
	if eq != nil {
		c5 := RelatorioCartao{Rotulo: "Ponto de equilíbrio (por mês)", Valor: "indisponível", Detalhe: eq.Motivo, Custo: true}
		if eq.Possivel {
			c5.Valor, c5.Tipo = eq.ReceitaEquilibrio.StringFixed(2), TipoDinheiro
			c5.Detalhe = fmt.Sprintf("Receita média %s · %s", br.Reais(eq.ReceitaMes), folgaTexto(*eq))
		}
		out.Cartoes = append(out.Cartoes, c5)
	}
	out.Aviso = projecoesAviso

	// tabela principal: o fechamento do mês
	linhas := []map[string]string{
		{"ordem": "1", "linha": "Receitas", "ate_hoje": fech.ReceitasAteHoje.StringFixed(2), "falta": fech.ReceitasFalta.StringFixed(2), "projetado": fech.ReceitasProjetadas.StringFixed(2)},
		{"ordem": "2", "linha": "Despesas", "ate_hoje": fech.DespesasAteHoje.StringFixed(2), "falta": fech.DespesasFalta.StringFixed(2), "projetado": fech.DespesasProjetadas.StringFixed(2)},
		{"ordem": "3", "linha": "Resultado", "ate_hoje": fech.ResultadoAteHoje.StringFixed(2), "falta": fech.ReceitasFalta.Sub(fech.DespesasFalta).StringFixed(2), "projetado": fech.ResultadoProjetado.StringFixed(2)},
	}
	out.Linhas = linhasMem(c, projecoes().Info.Colunas, linhas)
	out.Total = len(linhas)
	out.TituloLinhas = "Fechamento do mês"

	texto, data := TipoTexto, TipoData
	// caixa de 90 dias: um ponto por semana (e o último dia), com os três cenários
	colunasCaixa := []RelatorioColuna{{ID: "ate", Titulo: "Até o dia", Tipo: data, Padrao: true}, {ID: "entradas", Titulo: "Entra na semana (esperado)", Tipo: TipoDinheiro, Padrao: true},
		{ID: "saidas", Titulo: "Sai na semana (esperado)", Tipo: TipoDinheiro, Padrao: true}, {ID: "pessimista", Titulo: "Saldo pessimista", Tipo: TipoDinheiro, Padrao: true},
		{ID: "esperado", Titulo: "Saldo esperado", Tipo: TipoDinheiro, Padrao: true}, {ID: "otimista", Titulo: "Saldo otimista", Tipo: TipoDinheiro, Padrao: true}}
	var semanas []map[string]string
	ini := 0
	for _, i := range pontosSemanais(projecaoDias) {
		ent, sai := decimal.Zero, decimal.Zero
		for _, pt := range caixa[esp][ini : i+1] {
			ent, sai = ent.Add(pt.Entradas), sai.Add(pt.Saidas)
		}
		ini = i + 1
		semanas = append(semanas, map[string]string{"ate": caixa[esp][i].Data.Format("2006-01-02"), "entradas": ent.StringFixed(2), "saidas": sai.StringFixed(2),
			"pessimista": caixa[0][i].Saldo.StringFixed(2), "esperado": caixa[esp][i].Saldo.StringFixed(2), "otimista": caixa[2][i].Saldo.StringFixed(2)})
	}
	out.Extras = append(out.Extras, BlocoSaida{Titulo: "Caixa em 90 dias", Colunas: colunasCaixa, Linhas: semanas})

	// o que cada cenário supõe
	colunasCen := []RelatorioColuna{{ID: "cenario", Titulo: "Cenário", Tipo: texto, Padrao: true}, {ID: "premissa", Titulo: "Premissas", Tipo: texto, Padrao: true}, {ID: "final", Titulo: "Saldo em 90 dias", Tipo: TipoDinheiro, Padrao: true},
		{ID: "menor", Titulo: "Menor saldo", Tipo: TipoDinheiro, Padrao: true}}
	var cen []map[string]string
	for i, cn := range cenarios {
		m, _ := MenorSaldo(caixa[i])
		cen = append(cen, map[string]string{"cenario": cn.Rotulo, "premissa": premissaCenario(cn), "final": fim(caixa[i]).StringFixed(2), "menor": m.Saldo.StringFixed(2)})
	}
	out.Extras = append(out.Extras, BlocoSaida{Titulo: "Cenários", Colunas: colunasCen, Linhas: cen})

	if eq != nil {
		out.Extras = append(out.Extras, BlocoSaida{Titulo: "Ponto de equilíbrio", Colunas: colunasTexto("indicador", "Indicador", "valor", "Valor", "detalhe", "Método de cálculo"), Linhas: linhasEquilibrio(*eq, p.custosFixos != nil)})
	}
	// próximos 3 meses: estimativa pelo histórico do caixa (não usa o que já está lançado)
	corte := corteDaPrevisao(p.hoje, br.HojeData())
	fimHistorico := primeiroDiaMes(corte)
	lidos, err := financeiro.LerCaixaMensal(ctx, tx, c.Lojas, c.LojasFiltrar, fimHistorico.AddDate(0, -previsaoHistorico, 0), fimHistorico.AddDate(0, 0, -1))
	if err != nil {
		return out, err
	}
	out.Extras = append(out.Extras, blocoPrevisao(PreverMeses(p.hoje, MesesFechados(corte, lidos))))

	// «E se»: o mesmo cálculo com as duas hipóteses, lado a lado com o que não muda nada
	linhasSe := []map[string]string{
		linhaSe("Resultado do mês, projetado", br.Reais(fech.ResultadoProjetado), br.Reais(fechHip.ResultadoProjetado), fechHip.ResultadoProjetado.Sub(fech.ResultadoProjetado)),
		linhaSe("Receitas do mês, projetadas", br.Reais(fech.ReceitasProjetadas), br.Reais(fechHip.ReceitasProjetadas), fechHip.ReceitasProjetadas.Sub(fech.ReceitasProjetadas)),
		linhaSe("Despesas do mês, projetadas", br.Reais(fech.DespesasProjetadas), br.Reais(fechHip.DespesasProjetadas), fechHip.DespesasProjetadas.Sub(fech.DespesasProjetadas)),
		linhaSe("Saldo do caixa em 90 dias (esperado)", br.Reais(fim(caixa[esp])), br.Reais(fim(caixaHip[esp])), fim(caixaHip[esp]).Sub(fim(caixa[esp]))),
		linhaSe("Menor saldo do caixa (esperado)", br.Reais(menor.Saldo), br.Reais(menorHip.Saldo), menorHip.Saldo.Sub(menor.Saldo)),
	}
	if eq != nil && eq.Possivel && eqHip.Possivel {
		linhasSe = append(linhasSe,
			linhaSe("Faturamento de equilíbrio (por mês)", br.Reais(eq.ReceitaEquilibrio), br.Reais(eqHip.ReceitaEquilibrio), eqHip.ReceitaEquilibrio.Sub(eq.ReceitaEquilibrio)),
			linhaSe("Folga sobre o equilíbrio (por mês)", br.Reais(eq.Folga), br.Reais(eqHip.Folga), eqHip.Folga.Sub(eq.Folga)))
	}
	out.Extras = append(out.Extras, BlocoSaida{Titulo: "E se: " + textoHipotese(p), Colunas: colunasTexto("indicador", "Indicador", "base", "Sem variação", "hipotese", "Com a hipótese", "diferenca", "Diferença"), Linhas: linhasSe})
	return out, nil
}

// blocoPrevisao monta a aba «Próximos 3 meses»: cada valor é uma estimativa e vem com o erro que a conta teve no passado.
func blocoPrevisao(meses []MesPrevisto) BlocoSaida {
	const titulo = "Próximos 3 meses (estimativa)"
	if len(meses) == 0 {
		return BlocoSaida{Titulo: titulo, Colunas: colunasTexto("aviso", "Aviso"),
			Linhas: []map[string]string{{"aviso": "Sem histórico para estimar: são necessários 3 meses fechados desde o primeiro recebimento ou pagamento."}}}
	}
	erro := func(e ErroPrevisao, testes int) string {
		if testes == 0 {
			return "ainda sem meses suficientes para medição"
		}
		t := "± " + br.Reais(e.Medio)
		if e.TemPct {
			t += " (" + e.Pct.String() + "%)"
		}
		return t
	}
	col := func(id, titulo, tipo string) RelatorioColuna {
		return RelatorioColuna{ID: id, Titulo: titulo, Tipo: tipo, Padrao: true}
	}
	b := BlocoSaida{Titulo: titulo, Colunas: []RelatorioColuna{col("mes", "Mês", TipoTexto),
		col("receitas", "Receitas (estimativa)", TipoDinheiro), col("erro_receitas", "Erro das receitas no passado", TipoTexto),
		col("despesas", "Despesas (estimativa)", TipoDinheiro), col("erro_despesas", "Erro das despesas no passado", TipoTexto),
		col("resultado", "Resultado (estimativa)", TipoDinheiro), col("erro_resultado", "Erro do resultado no passado", TipoTexto),
		col("testes", "Previsões conferidas", TipoNumero)}}
	for _, m := range meses {
		b.Linhas = append(b.Linhas, map[string]string{"mes": m.Mes.Format("01/2006"),
			"receitas": m.Receitas.StringFixed(2), "erro_receitas": erro(m.ErroReceitas, m.Testes),
			"despesas": m.Despesas.StringFixed(2), "erro_despesas": erro(m.ErroDespesas, m.Testes),
			"resultado": m.Resultado.StringFixed(2), "erro_resultado": erro(m.ErroSaldo, m.Testes),
			"testes": strconv.Itoa(m.Testes)})
	}
	return b
}

// entradaEquilibrio lê o histórico de vendas dos 90 dias até a data de partida (receita e sobra, a mesma conta da «Sobra por pedido») e os
// custos fixos do mês: o valor informado ou, sem ele, a média mensal das despesas recorrentes (LX-14e).
func entradaEquilibrio(ctx context.Context, tx pgx.Tx, c Consulta, p paramsProjecoes) (EntradaEquilibrio, error) {
	ent := EntradaEquilibrio{Meses: projecaoMesesVendas}
	de := p.hoje.AddDate(0, 0, -(projecaoDias - 1)).Format("2006-01-02")
	vendas, err := sobraPorLoja(ctx, tx, de, p.hoje.Format("2006-01-02"), c.Lojas, c.LojasFiltrar)
	if err != nil {
		return ent, err
	}
	for _, v := range vendas {
		ent.Receita, ent.Sobra = ent.Receita.Add(v.receita), ent.Sobra.Add(v.sobra)
	}
	if p.custosFixos != nil {
		ent.CustosFixosMes = *p.custosFixos
		return ent, nil
	}
	e := escopoDespesas{lojas: c.Lojas, filtrar: c.LojasFiltrar}
	ds, err := e.carregar(ctx, tx, primeiroDiaMes(p.hoje).AddDate(0, -(recorrenciaJanela-1), 0), p.hoje)
	if err != nil {
		return ent, err
	}
	for _, r := range recorrentesDespesas(ds, p.hoje) {
		ent.CustosFixosMes = ent.CustosFixosMes.Add(num.DecOuZero(r.MediaMensal))
	}
	return ent, nil
}

// pontosSemanais devolve os índices dos dias que fecham cada semana do horizonte (6, 13, …) e o último dia.
func pontosSemanais(dias int) []int {
	var out []int
	for i := 6; i < dias-1; i += 7 {
		out = append(out, i)
	}
	if dias > 0 {
		out = append(out, dias-1)
	}
	return out
}

func premissaCenario(c CenarioCaixa) string {
	switch c.ID {
	case CenarioOtimista:
		return "Considera o pagamento dos clientes no vencimento e o recebimento hoje dos valores vencidos."
	case CenarioEsperado:
		if c.AtrasoDias == 0 {
			return "Sem atraso médio no histórico: os clientes pagam no vencimento."
		}
		return fmt.Sprintf("Cada recebimento atrasa %s dias após o vencimento (atraso médio dos clientes).", strconv.Itoa(c.AtrasoDias))
	}
	return fmt.Sprintf("Cada recebimento atrasa %d dias após o vencimento e %s%% do valor previsto não é recebido.", c.AtrasoDias, c.PerdaPct.String())
}

func textoHipotese(p paramsProjecoes) string {
	if p.vendasPct.IsZero() && p.despesasPct.IsZero() {
		return "informe as hipóteses"
	}
	sinal := func(d decimal.Decimal) string {
		if d.IsPositive() {
			return "+" + d.String() + "%"
		}
		return d.String() + "%"
	}
	return fmt.Sprintf("vendas %s e despesas %s", sinal(p.vendasPct), sinal(p.despesasPct))
}

func linhaSe(indicador, base, hipotese string, dif decimal.Decimal) map[string]string {
	d := br.Reais(dif)
	if dif.IsPositive() {
		d = "+" + d
	}
	return map[string]string{"indicador": indicador, "base": base, "hipotese": hipotese, "diferenca": d}
}

func folgaTexto(e Equilibrio) string {
	if e.Folga.IsNegative() {
		return fmt.Sprintf("%s abaixo do equilíbrio", br.Reais(e.Folga.Abs()))
	}
	return fmt.Sprintf("%s acima do equilíbrio", br.Reais(e.Folga))
}

func linhasEquilibrio(e Equilibrio, fixosInformados bool) []map[string]string {
	if !e.Possivel {
		return []map[string]string{{"indicador": "Ponto de equilíbrio", "valor": "indisponível", "detalhe": e.Motivo}}
	}
	origem := "média das despesas recorrentes (Despesas recorrentes)"
	if fixosInformados {
		origem = "valor informado"
	}
	return []map[string]string{
		{"indicador": "Receita média por mês", "valor": br.Reais(e.ReceitaMes), "detalhe": "vendas dos últimos 90 dias ÷ 3"},
		{"indicador": "Margem sobre a receita", "valor": br.Moeda(e.MargemPct.StringFixed(2)) + "%", "detalhe": "depois de custo, impostos, comissão e taxas (Margem por pedido)"},
		{"indicador": "Custos fixos por mês", "valor": br.Reais(e.CustosFixosMes), "detalhe": origem},
		{"indicador": "Faturamento de equilíbrio", "valor": br.Reais(e.ReceitaEquilibrio), "detalhe": "custos fixos ÷ margem sobre a receita"},
		{"indicador": "Folga sobre o equilíbrio", "valor": br.Reais(e.Folga), "detalhe": br.Moeda(e.FolgaPct.StringFixed(1)) + "% do faturamento de equilíbrio"},
	}
}

// colunasTexto monta colunas de texto a partir de pares id, título.
func colunasTexto(pares ...string) []RelatorioColuna {
	var out []RelatorioColuna
	for i := 0; i+1 < len(pares); i += 2 {
		out = append(out, RelatorioColuna{ID: pares[i], Titulo: pares[i+1], Tipo: TipoTexto, Padrao: true})
	}
	return out
}

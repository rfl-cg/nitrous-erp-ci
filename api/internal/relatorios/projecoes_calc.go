package relatorios

import (
	"math"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/br"
)

// Projeções (LX-14f): as contas desta página não leem o banco. Recebem o saldo das contas, o que está em aberto a receber e a pagar
// por vencimento (financeiro.LerCaixaBase), o atraso médio de pagamento do aging (LX-14b) e o histórico de vendas, e devolvem o
// fechamento do mês, o caixa de 90 dias em três cenários e o ponto de equilíbrio. Tudo em decimal, sem relógio: a data de partida
// vem de quem chama.

const (
	// projecaoDias é o horizonte do caixa.
	projecaoDias = 90
	// projecaoMesesVendas é a janela, em meses, das vendas que dão a margem e a receita média do ponto de equilíbrio (90 dias).
	projecaoMesesVendas = 3
	// pessimistaAtrasoMinimo é o atraso a mais, em dias, do cenário pessimista sobre o esperado (e o piso dele quando o histórico é pontual).
	pessimistaAtrasoMinimo = 7
	// pessimistaPerdaPct é a parte do que deveria entrar que o cenário pessimista dá por perdida (inadimplência), em %.
	pessimistaPerdaPct = 5
	// previsaoMedia é quantos meses fechados entram na média da estimativa dos próximos meses.
	previsaoMedia = 3
	// previsaoMeses é quantos meses à frente (depois do mês da data de partida) a estimativa cobre.
	previsaoMeses = 3
	// previsaoHistorico é quantos meses fechados se leem; previsaoTestes, em quantas previsões passadas o erro é medido.
	previsaoHistorico = 18
	previsaoTestes    = 12
	// limitePctHipotese é o intervalo aceito nos parâmetros do «E se», em %.
	pctHipoteseMin = -100
	pctHipoteseMax = 500
)

// Cenários do caixa (a ordem das colunas: do pior para o melhor).
const (
	CenarioPessimista = "pessimista"
	CenarioEsperado   = "esperado"
	CenarioOtimista   = "otimista"
)

// CenarioCaixa é uma maneira de a empresa receber: quantos dias os clientes atrasam e que parte do que vence não chega.
type CenarioCaixa struct {
	ID         string
	Rotulo     string
	AtrasoDias int             // dias que cada recebimento demora além do vencimento
	PerdaPct   decimal.Decimal // % dos recebimentos que não chega no horizonte (inadimplência)
}

// CenariosCaixa devolve os três cenários, do pessimista ao otimista, a partir do atraso médio histórico dos clientes (LX-14b, em dias,
// com sinal: negativo = paga antes do vencimento).
//   - Otimista: todo mundo paga no vencimento, e o vencido entra hoje.
//   - Esperado: cada recebimento demora o atraso médio histórico (nunca antes do vencimento).
//   - Pessimista: o atraso é o dobro do esperado (ao menos 7 dias a mais) e 5% do que deveria entrar não entra.
//
// As saídas não mudam de cenário: contas a pagar vencem na data (o vencido sai hoje).
func CenariosCaixa(atrasoMedio decimal.Decimal) [3]CenarioCaixa {
	esperado := max(0, int(atrasoMedio.Round(0).IntPart()))
	pessimista := max(esperado*2, esperado+pessimistaAtrasoMinimo)
	return [3]CenarioCaixa{
		{ID: CenarioPessimista, Rotulo: "Pessimista", AtrasoDias: pessimista, PerdaPct: decimal.NewFromInt(pessimistaPerdaPct)},
		{ID: CenarioEsperado, Rotulo: "Esperado", AtrasoDias: esperado},
		{ID: CenarioOtimista, Rotulo: "Otimista"},
	}
}

// EntradaCaixa é o que a projeção de caixa precisa.
type EntradaCaixa struct {
	Hoje         time.Time // data de partida (o dia 0 do caixa)
	Dias         int
	SaldoInicial decimal.Decimal
	Abertos      []financeiro.CaixaAbertoDia
	// VendasPct e DespesasPct são o «E se»: variação, em %, sobre o que entra e o que sai (0 = sem hipótese).
	VendasPct, DespesasPct decimal.Decimal
}

// PontoCaixa é um dia do caixa projetado.
type PontoCaixa struct {
	Data             time.Time
	Entradas, Saidas decimal.Decimal
	Saldo            decimal.Decimal // no fim do dia
}

// diaUTC é o dia civil de t, à meia-noite UTC: as datas do banco e a de partida só se comparam assim, sem fuso.
func diaUTC(t time.Time) time.Time {
	return br.DiaCivil(t)
}

// diasEntre conta os dias civis de a até b (negativo se b vem antes).
func diasEntre(a, b time.Time) int { return int(math.Round(diaUTC(b).Sub(diaUTC(a)).Hours() / 24)) }

// fatorPct é o multiplicador de uma variação em % (10 → 1,10), sem passar de zero (−100% ou menos zera, não inverte).
func fatorPct(pct decimal.Decimal) decimal.Decimal {
	f := decimal.NewFromInt(1).Add(pct.Div(decimal.NewFromInt(100)))
	if f.IsNegative() {
		return decimal.Zero
	}
	return f
}

// ProjetarCaixa distribui o que está em aberto pelos dias do horizonte e acumula o saldo.
//   - A receber: no vencimento mais o atraso do cenário; o que já estava vencido entra hoje mais o atraso. Passou do horizonte, fica de fora.
//     A perda do cenário reduz o valor; o «E se» de vendas multiplica o que entra.
//   - A pagar (inclusive as faturas de cartão abertas): no vencimento, e o vencido sai hoje. O «E se» de despesas multiplica o que sai.
func ProjetarCaixa(e EntradaCaixa, c CenarioCaixa) []PontoCaixa {
	n := max(e.Dias, 0)
	pontos := make([]PontoCaixa, n)
	for i := range pontos {
		pontos[i].Data = diaUTC(e.Hoje).AddDate(0, 0, i)
	}
	entra := fatorPct(e.VendasPct).Mul(decimal.NewFromInt(100).Sub(c.PerdaPct).Div(decimal.NewFromInt(100)))
	sai := fatorPct(e.DespesasPct)
	for _, a := range e.Abertos {
		base := 0 // vencido (Data zero ou antes da partida): conta do dia 0
		if !a.Data.IsZero() {
			base = max(diasEntre(e.Hoje, a.Data), 0)
		}
		if a.Receber.IsPositive() {
			if i := base + c.AtrasoDias; i >= 0 && i < n {
				pontos[i].Entradas = pontos[i].Entradas.Add(a.Receber.Mul(entra))
			}
		}
		if a.Pagar.IsPositive() && base < n {
			pontos[base].Saidas = pontos[base].Saidas.Add(a.Pagar.Mul(sai))
		}
	}
	saldo := e.SaldoInicial
	for i := range pontos {
		pontos[i].Entradas, pontos[i].Saidas = pontos[i].Entradas.Round(2), pontos[i].Saidas.Round(2)
		saldo = saldo.Add(pontos[i].Entradas).Sub(pontos[i].Saidas)
		pontos[i].Saldo = saldo
	}
	return pontos
}

// MenorSaldo devolve o ponto de menor saldo do caixa (o primeiro, se houver empate) e se existe algum.
func MenorSaldo(pontos []PontoCaixa) (PontoCaixa, bool) {
	if len(pontos) == 0 {
		return PontoCaixa{}, false
	}
	menor := pontos[0]
	for _, p := range pontos[1:] {
		if p.Saldo.LessThan(menor.Saldo) {
			menor = p
		}
	}
	return menor, true
}

// Fechamento é a projeção do fim do mês da data de partida: o que já aconteceu, o que falta (o que está lançado até o último dia) e a soma.
type Fechamento struct {
	DiaDoMes, DiasNoMes int
	ReceitasAteHoje     decimal.Decimal
	DespesasAteHoje     decimal.Decimal
	ReceitasFalta       decimal.Decimal
	DespesasFalta       decimal.Decimal
	ReceitasProjetadas  decimal.Decimal
	DespesasProjetadas  decimal.Decimal
	ResultadoAteHoje    decimal.Decimal
	ResultadoProjetado  decimal.Decimal
	// ReceitaPeloRitmo é a receita do mês se o ritmo dos dias já passados se mantiver até o fim (receita até hoje ÷ dias passados × dias do mês).
	ReceitaPeloRitmo decimal.Decimal
}

// FecharMes junta o que já entrou e saiu no mês (recebido, pago) com o que o caixa projetado ainda traz até o último dia do mês.
func FecharMes(hoje time.Time, recebido, pago decimal.Decimal, pontos []PontoCaixa) Fechamento {
	h := diaUTC(hoje)
	f := Fechamento{DiaDoMes: h.Day(), DiasNoMes: h.AddDate(0, 1, -h.Day()).Day(), ReceitasAteHoje: recebido, DespesasAteHoje: pago}
	fim := h.AddDate(0, 0, f.DiasNoMes-f.DiaDoMes)
	for _, p := range pontos {
		if p.Data.After(fim) {
			break
		}
		f.ReceitasFalta, f.DespesasFalta = f.ReceitasFalta.Add(p.Entradas), f.DespesasFalta.Add(p.Saidas)
	}
	f.ReceitasProjetadas, f.DespesasProjetadas = recebido.Add(f.ReceitasFalta), pago.Add(f.DespesasFalta)
	f.ResultadoAteHoje, f.ResultadoProjetado = recebido.Sub(pago), f.ReceitasProjetadas.Sub(f.DespesasProjetadas)
	f.ReceitaPeloRitmo = recebido.Mul(decimal.NewFromInt(int64(f.DiasNoMes))).Div(decimal.NewFromInt(int64(f.DiaDoMes))).Round(2)
	return f
}

// EntradaEquilibrio é o histórico de vendas e os custos fixos do ponto de equilíbrio.
type EntradaEquilibrio struct {
	// Receita e Sobra são os totais das vendas dos últimos Meses meses (a sobra já desconta custo, impostos, comissão e taxas).
	Receita, Sobra decimal.Decimal
	Meses          int
	// CustosFixosMes são os custos que se repetem todo mês, em reais.
	CustosFixosMes decimal.Decimal
	// VendasPct e DespesasPct são o «E se»: variação, em %, sobre a receita média e sobre os custos fixos.
	VendasPct, DespesasPct decimal.Decimal
}

// Equilibrio é o ponto de equilíbrio mensal: a receita em que a sobra das vendas paga os custos fixos.
type Equilibrio struct {
	Possivel          bool
	Motivo            string          // por que não dá para calcular (quando Possivel é falso)
	ReceitaMes        decimal.Decimal // receita média mensal do histórico (com o «E se»)
	MargemPct         decimal.Decimal // sobra ÷ receita, em %
	CustosFixosMes    decimal.Decimal // com o «E se»
	ReceitaEquilibrio decimal.Decimal
	Folga             decimal.Decimal // receita média − receita de equilíbrio (negativa = abaixo do equilíbrio)
	FolgaPct          decimal.Decimal // folga ÷ receita de equilíbrio, em %
}

// PontoDeEquilibrio calcula o faturamento mensal em que a empresa empata: custos fixos ÷ (sobra ÷ receita).
//   - Sem vendas no histórico não há margem para calcular.
//   - Sobra zero ou negativa: cada venda a mais aumenta o prejuízo, e o equilíbrio não existe.
//   - Sem custos fixos, o equilíbrio é zero (qualquer venda com sobra dá lucro).
func PontoDeEquilibrio(e EntradaEquilibrio) Equilibrio {
	meses := decimal.NewFromInt(int64(max(e.Meses, 1)))
	r := Equilibrio{CustosFixosMes: e.CustosFixosMes.Mul(fatorPct(e.DespesasPct)).Round(2)}
	r.ReceitaMes = e.Receita.Div(meses).Mul(fatorPct(e.VendasPct)).Round(2)
	if !e.Receita.IsPositive() {
		r.Motivo = "Sem vendas nos últimos 90 dias: não há margem para calcular."
		return r
	}
	margem := e.Sobra.Div(e.Receita)
	r.MargemPct = margem.Mul(decimal.NewFromInt(100)).Round(2)
	if !margem.IsPositive() {
		r.Motivo = "A margem das vendas é zero ou negativa: cada venda adicional aumenta o prejuízo e o equilíbrio não existe."
		return r
	}
	r.Possivel = true
	r.ReceitaEquilibrio = r.CustosFixosMes.Div(margem).Round(2)
	r.Folga = r.ReceitaMes.Sub(r.ReceitaEquilibrio)
	if r.ReceitaEquilibrio.IsPositive() {
		r.FolgaPct = r.Folga.Mul(decimal.NewFromInt(100)).Div(r.ReceitaEquilibrio).Round(1)
	}
	return r
}

// ErroPrevisao é o quanto a mesma conta errou no passado: a diferença média, em reais, e em % do valor médio realizado.
type ErroPrevisao struct {
	Medio  decimal.Decimal
	Pct    decimal.Decimal // zero quando o realizado médio não é positivo (TemPct falso)
	TemPct bool
}

// MesPrevisto é a estimativa de um mês à frente, com o erro medido nas previsões passadas da mesma distância.
type MesPrevisto struct {
	Mes                                   time.Time
	Receitas, Despesas, Resultado         decimal.Decimal
	ErroReceitas, ErroDespesas, ErroSaldo ErroPrevisao
	// Testes é quantas previsões passadas entraram no erro (0 = histórico curto demais para medir).
	Testes int
}

// corteDaPrevisao é o dia que limita o histórico: a data de partida, mas nunca depois de hoje. Com uma data de partida no
// futuro, o mês em curso (incompleto) e os que ainda vêm não podem entrar como meses fechados de valor zero.
func corteDaPrevisao(dataBase, hoje time.Time) time.Time {
	if diaUTC(hoje).Before(diaUTC(dataBase)) {
		return hoje
	}
	return dataBase
}

// MesesFechados completa o histórico mês a mês até o mês anterior ao de «hoje» (o corte da previsão): começa no primeiro mês com movimento (antes
// dele não há dado, não é zero) e os meses vazios do meio valem zero.
func MesesFechados(hoje time.Time, lidos []financeiro.CaixaMes) []financeiro.CaixaMes {
	if len(lidos) == 0 {
		return nil
	}
	fim := primeiroDiaMes(diaUTC(hoje))
	porMes := map[time.Time]financeiro.CaixaMes{}
	for _, m := range lidos {
		porMes[primeiroDiaMes(diaUTC(m.Mes))] = m
	}
	var out []financeiro.CaixaMes
	for mes := primeiroDiaMes(diaUTC(lidos[0].Mes)); mes.Before(fim); mes = mes.AddDate(0, 1, 0) {
		m := porMes[mes]
		m.Mes = mes
		out = append(out, m)
	}
	return out
}

// PreverMeses estima os três meses depois do mês da data de partida pela média dos 3 últimos meses fechados (historico: meses
// seguidos) e mede o erro repetindo a conta no passado, na mesma distância do último fechado até o mês previsto (2, 3 e 4 quando
// a partida é o mês em curso; mais quando ela está no futuro). Com menos de 3 meses fechados não há estimativa.
func PreverMeses(hoje time.Time, historico []financeiro.CaixaMes) []MesPrevisto {
	n := len(historico)
	if n < previsaoMedia {
		return nil
	}
	media := func(ate int, valor func(financeiro.CaixaMes) decimal.Decimal) decimal.Decimal { // média dos 3 meses que terminam em ate
		s := decimal.Zero
		for _, m := range historico[ate-previsaoMedia+1 : ate+1] {
			s = s.Add(valor(m))
		}
		return s.Div(decimal.NewFromInt(previsaoMedia)).Round(2)
	}
	receitas := func(m financeiro.CaixaMes) decimal.Decimal { return m.Recebido }
	despesas := func(m financeiro.CaixaMes) decimal.Decimal { return m.Pago }
	saldos := func(m financeiro.CaixaMes) decimal.Decimal { return m.Recebido.Sub(m.Pago) }
	erro := func(distancia int, valor func(financeiro.CaixaMes) decimal.Decimal) (ErroPrevisao, int) {
		soma, real := decimal.Zero, decimal.Zero
		testes := 0
		for alvo := n - 1; alvo-distancia >= previsaoMedia-1 && testes < previsaoTestes; alvo-- {
			soma = soma.Add(media(alvo-distancia, valor).Sub(valor(historico[alvo])).Abs())
			real = real.Add(valor(historico[alvo]))
			testes++
		}
		var e ErroPrevisao
		if testes == 0 {
			return e, 0
		}
		e.Medio = soma.Div(decimal.NewFromInt(int64(testes))).Round(2)
		if real.IsPositive() {
			e.Pct, e.TemPct = soma.Mul(decimal.NewFromInt(100)).Div(real).Round(0), true
		}
		return e, testes
	}
	base := primeiroDiaMes(diaUTC(hoje))
	out := make([]MesPrevisto, previsaoMeses)
	for i := range out {
		p := MesPrevisto{Mes: base.AddDate(0, i+1, 0), Receitas: media(n-1, receitas), Despesas: media(n-1, despesas)}
		p.Resultado = p.Receitas.Sub(p.Despesas)
		ultimo := historico[n-1].Mes
		distancia := (p.Mes.Year()-ultimo.Year())*12 + int(p.Mes.Month()-ultimo.Month())
		p.ErroReceitas, p.Testes = erro(distancia, receitas)
		p.ErroDespesas, _ = erro(distancia, despesas)
		p.ErroSaldo, _ = erro(distancia, saldos)
		out[i] = p
	}
	return out
}

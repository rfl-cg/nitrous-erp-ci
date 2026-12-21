package relatorios

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
)

func TestCenariosCaixa(t *testing.T) {
	casos := []struct {
		nome            string
		atraso          string
		pess, esp, otim int
		perdaPessimista string
	}{
		{"sem histórico (zero)", "0", 7, 0, 0, "5"},
		{"paga antes do vencimento (negativo vira zero)", "-4.2", 7, 0, 0, "5"},
		{"atraso de 3 dias: dobro (6) fica abaixo de +7", "3", 10, 3, 0, "5"},
		{"atraso de 10 dias: o dobro passa de +7", "10", 20, 10, 0, "5"},
		{"arredonda o atraso médio", "9.6", 20, 10, 0, "5"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			cs := CenariosCaixa(dec(c.atraso))
			if cs[0].ID != CenarioPessimista || cs[1].ID != CenarioEsperado || cs[2].ID != CenarioOtimista {
				t.Fatalf("ordem dos cenários: %v", cs)
			}
			if cs[0].AtrasoDias != c.pess || cs[1].AtrasoDias != c.esp || cs[2].AtrasoDias != c.otim {
				t.Errorf("atrasos = %d/%d/%d, quer %d/%d/%d", cs[0].AtrasoDias, cs[1].AtrasoDias, cs[2].AtrasoDias, c.pess, c.esp, c.otim)
			}
			if !cs[0].PerdaPct.Equal(dec(c.perdaPessimista)) || !cs[1].PerdaPct.IsZero() || !cs[2].PerdaPct.IsZero() {
				t.Errorf("perdas = %s/%s/%s", cs[0].PerdaPct, cs[1].PerdaPct, cs[2].PerdaPct)
			}
		})
	}
}

func TestProjetarCaixa(t *testing.T) {
	hoje := dia("2027-03-10")
	abertos := []financeiro.CaixaAbertoDia{
		{Receber: dec("1000"), Pagar: dec("300")},                           // vencido
		{Data: dia("2027-03-10"), Receber: dec("500")},                      // vence hoje
		{Data: dia("2027-03-15"), Receber: dec("2000"), Pagar: dec("800")},  // dia 5
		{Data: dia("2027-06-07"), Receber: dec("700")},                      // dia 89: o último do horizonte
		{Data: dia("2027-06-08"), Receber: dec("9999"), Pagar: dec("9999")}, // dia 90: fora
	}
	base := EntradaCaixa{Hoje: hoje, Dias: 90, SaldoInicial: dec("100"), Abertos: abertos}
	cs := CenariosCaixa(dec("2"))
	somaEntradas := func(ps []PontoCaixa) (decimal.Decimal, decimal.Decimal) {
		e, s := decimal.Zero, decimal.Zero
		for _, p := range ps {
			e, s = e.Add(p.Entradas), s.Add(p.Saidas)
		}
		return e, s
	}
	t.Run("otimista: no vencimento, o vencido entra hoje", func(t *testing.T) {
		ps := ProjetarCaixa(base, cs[2])
		if len(ps) != 90 || ps[0].Data.Format("2006-01-02") != "2027-03-10" || ps[89].Data.Format("2006-01-02") != "2027-06-07" {
			t.Fatalf("janela errada: %d pontos, %s a %s", len(ps), ps[0].Data, ps[89].Data)
		}
		if !ps[0].Entradas.Equal(dec("1500")) || !ps[0].Saidas.Equal(dec("300")) || !ps[0].Saldo.Equal(dec("1300")) {
			t.Errorf("dia 0 = %+v", ps[0])
		}
		if !ps[5].Entradas.Equal(dec("2000")) || !ps[5].Saidas.Equal(dec("800")) || !ps[5].Saldo.Equal(dec("2500")) {
			t.Errorf("dia 5 = %+v", ps[5])
		}
		if !ps[89].Entradas.Equal(dec("700")) || !ps[89].Saldo.Equal(dec("3200")) {
			t.Errorf("dia 89 = %+v", ps[89])
		}
		if e, s := somaEntradas(ps); !e.Equal(dec("4200")) || !s.Equal(dec("1100")) { // o dia 90 fica de fora
			t.Errorf("entradas %s e saídas %s", e, s)
		}
	})
	t.Run("esperado: cada recebimento demora o atraso médio, o pagar não muda", func(t *testing.T) {
		ps := ProjetarCaixa(base, cs[1]) // atraso de 2 dias
		if !ps[0].Entradas.IsZero() || !ps[0].Saidas.Equal(dec("300")) {
			t.Errorf("dia 0 = %+v", ps[0])
		}
		if !ps[2].Entradas.Equal(dec("1500")) { // vencido (hoje + 2) e o que vencia hoje (+ 2)
			t.Errorf("dia 2 = %+v", ps[2])
		}
		if !ps[7].Entradas.Equal(dec("2000")) || !ps[5].Saidas.Equal(dec("800")) {
			t.Errorf("dia 7 = %+v, dia 5 = %+v", ps[7], ps[5])
		}
		if e, _ := somaEntradas(ps); !e.Equal(dec("3500")) { // os 700 do dia 89 passam do horizonte com +2 dias
			t.Errorf("entradas %s", e)
		}
	})
	t.Run("pessimista: atraso maior e 5% de perda", func(t *testing.T) {
		ps := ProjetarCaixa(base, cs[0])        // atraso de 9 dias (o dobro, 4, fica abaixo de 2+7)
		if !ps[9].Entradas.Equal(dec("1425")) { // 1500 × 0,95
			t.Errorf("dia 9 = %+v", ps[9])
		}
		if !ps[14].Entradas.Equal(dec("1900")) { // 2000 × 0,95
			t.Errorf("dia 14 = %+v", ps[14])
		}
	})
	t.Run("ordem: pessimista ≤ esperado ≤ otimista no saldo final", func(t *testing.T) {
		p, e, o := ProjetarCaixa(base, cs[0]), ProjetarCaixa(base, cs[1]), ProjetarCaixa(base, cs[2])
		if !(p[89].Saldo.LessThanOrEqual(e[89].Saldo) && e[89].Saldo.LessThanOrEqual(o[89].Saldo)) {
			t.Errorf("saldos finais %s, %s, %s", p[89].Saldo, e[89].Saldo, o[89].Saldo)
		}
	})
	t.Run("E se: vendas +10% e despesas −50%", func(t *testing.T) {
		e := base
		e.VendasPct, e.DespesasPct = dec("10"), dec("-50")
		ps := ProjetarCaixa(e, cs[2])
		if !ps[0].Entradas.Equal(dec("1650")) || !ps[0].Saidas.Equal(dec("150")) {
			t.Errorf("dia 0 = %+v", ps[0])
		}
	})
	t.Run("E se: −100% e abaixo zera, não inverte", func(t *testing.T) {
		e := base
		e.VendasPct, e.DespesasPct = dec("-100"), dec("-250")
		ps := ProjetarCaixa(e, cs[2])
		if ent, s := somaEntradas(ps); !ent.IsZero() || !s.IsZero() || !ps[89].Saldo.Equal(dec("100")) {
			t.Errorf("entradas %s, saídas %s, saldo %s", ent, s, ps[89].Saldo)
		}
	})
	t.Run("sem nada em aberto: o saldo inicial se mantém", func(t *testing.T) {
		ps := ProjetarCaixa(EntradaCaixa{Hoje: hoje, Dias: 90, SaldoInicial: dec("-50")}, cs[1])
		for _, p := range ps {
			if !p.Saldo.Equal(dec("-50")) {
				t.Fatalf("saldo mudou: %+v", p)
			}
		}
	})
	t.Run("horizonte zero", func(t *testing.T) {
		if ps := ProjetarCaixa(EntradaCaixa{Hoje: hoje, Dias: 0, Abertos: abertos}, cs[1]); len(ps) != 0 {
			t.Errorf("pontos = %d", len(ps))
		}
	})
	t.Run("data com hora e fuso conta como o mesmo dia", func(t *testing.T) {
		brt := time.FixedZone("BRT", -3*3600)
		e := EntradaCaixa{Hoje: time.Date(2027, 3, 10, 21, 30, 0, 0, brt), Dias: 3, Abertos: []financeiro.CaixaAbertoDia{{Data: dia("2027-03-11"), Receber: dec("10")}}}
		if ps := ProjetarCaixa(e, cs[2]); !ps[1].Entradas.Equal(dec("10")) {
			t.Errorf("pontos = %+v", ps)
		}
	})
}

func TestMenorSaldo(t *testing.T) {
	if _, ok := MenorSaldo(nil); ok {
		t.Error("lista vazia não tem menor saldo")
	}
	ps := []PontoCaixa{{Data: dia("2027-03-10"), Saldo: dec("50")}, {Data: dia("2027-03-11"), Saldo: dec("-20")}, {Data: dia("2027-03-12"), Saldo: dec("-20")}, {Data: dia("2027-03-13"), Saldo: dec("10")}}
	m, ok := MenorSaldo(ps)
	if !ok || m.Data.Format("2006-01-02") != "2027-03-11" || !m.Saldo.Equal(dec("-20")) {
		t.Errorf("menor = %+v (%v)", m, ok)
	}
}

func TestFecharMes(t *testing.T) {
	pontos := func() []PontoCaixa {
		var ps []PontoCaixa
		for i := 0; i < 40; i++ {
			p := PontoCaixa{Data: dia("2027-03-10").AddDate(0, 0, i)}
			if i == 3 { // 13/03
				p.Entradas, p.Saidas = dec("200"), dec("50")
			}
			if i == 21 { // 31/03: último dia do mês
				p.Entradas, p.Saidas = dec("100"), dec("30")
			}
			if i == 22 { // 01/04: fora do mês
				p.Entradas, p.Saidas = dec("9999"), dec("9999")
			}
			ps = append(ps, p)
		}
		return ps
	}()
	casos := []struct {
		nome                                string
		hoje                                string
		recebido, pago                      string
		ps                                  []PontoCaixa
		diaMes, diasMes                     int
		recProj, despProj, resultado, ritmo string
	}{
		{"meio do mês", "2027-03-10", "1000", "600", pontos, 10, 31, "1300", "680", "620", "3100"},
		{"último dia: nada falta", "2027-03-31", "3100", "2000", []PontoCaixa{{Data: dia("2027-03-31")}, {Data: dia("2027-04-01"), Entradas: dec("5")}}, 31, 31, "3100", "2000", "1100", "3100"},
		{"fevereiro de ano comum", "2027-02-14", "140", "0", nil, 14, 28, "140", "0", "140", "280"},
		{"fevereiro de ano bissexto", "2028-02-14", "140", "10", nil, 14, 29, "140", "10", "130", "290"},
		{"sem receita nem despesa", "2027-03-01", "0", "0", nil, 1, 31, "0", "0", "0", "0"},
		{"prejuízo", "2027-03-15", "100", "900", nil, 15, 31, "100", "900", "-800", "206.67"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := FecharMes(dia(c.hoje), dec(c.recebido), dec(c.pago), c.ps)
			if f.DiaDoMes != c.diaMes || f.DiasNoMes != c.diasMes {
				t.Errorf("dia %d de %d, quer %d de %d", f.DiaDoMes, f.DiasNoMes, c.diaMes, c.diasMes)
			}
			if !f.ReceitasProjetadas.Equal(dec(c.recProj)) || !f.DespesasProjetadas.Equal(dec(c.despProj)) || !f.ResultadoProjetado.Equal(dec(c.resultado)) {
				t.Errorf("projetado: receitas %s, despesas %s, resultado %s", f.ReceitasProjetadas, f.DespesasProjetadas, f.ResultadoProjetado)
			}
			if !f.ReceitaPeloRitmo.Equal(dec(c.ritmo)) {
				t.Errorf("ritmo = %s, quer %s", f.ReceitaPeloRitmo, c.ritmo)
			}
			if !f.ResultadoAteHoje.Equal(dec(c.recebido).Sub(dec(c.pago))) {
				t.Errorf("resultado até hoje = %s", f.ResultadoAteHoje)
			}
		})
	}
}

func TestPontoDeEquilibrio(t *testing.T) {
	casos := []struct {
		nome     string
		e        EntradaEquilibrio
		possivel bool
		margem   string
		eq       string
		folga    string
		folgaPct string
	}{
		{"margem de 40%: R$ 20 mil de fixos pedem R$ 50 mil", EntradaEquilibrio{Receita: dec("180000"), Sobra: dec("72000"), Meses: 3, CustosFixosMes: dec("20000")}, true, "40.00", "50000.00", "10000.00", "20.0"},
		{"abaixo do equilíbrio", EntradaEquilibrio{Receita: dec("90000"), Sobra: dec("36000"), Meses: 3, CustosFixosMes: dec("20000")}, true, "40.00", "50000.00", "-20000.00", "-40.0"},
		{"sem custos fixos: equilíbrio zero", EntradaEquilibrio{Receita: dec("30000"), Sobra: dec("9000"), Meses: 3}, true, "30.00", "0.00", "10000.00", "0"},
		{"E se: vendas −20% e custos +10%", EntradaEquilibrio{Receita: dec("180000"), Sobra: dec("72000"), Meses: 3, CustosFixosMes: dec("20000"), VendasPct: dec("-20"), DespesasPct: dec("10")}, true, "40.00", "55000.00", "-7000.00", "-12.7"},
		{"sem vendas", EntradaEquilibrio{Receita: decimal.Zero, Sobra: decimal.Zero, Meses: 3, CustosFixosMes: dec("20000")}, false, "0", "0", "0", "0"},
		{"sobra negativa", EntradaEquilibrio{Receita: dec("100000"), Sobra: dec("-5000"), Meses: 3, CustosFixosMes: dec("20000")}, false, "-5.00", "0", "-33333.33", "0"},
		{"sobra zero", EntradaEquilibrio{Receita: dec("100000"), Sobra: decimal.Zero, Meses: 3, CustosFixosMes: dec("1")}, false, "0.00", "0", "0", "0"},
		{"meses zero vale um", EntradaEquilibrio{Receita: dec("1000"), Sobra: dec("500"), Meses: 0, CustosFixosMes: dec("250")}, true, "50.00", "500.00", "500.00", "100.0"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			r := PontoDeEquilibrio(c.e)
			if r.Possivel != c.possivel {
				t.Fatalf("possível = %v (%s)", r.Possivel, r.Motivo)
			}
			if !r.Possivel && r.Motivo == "" {
				t.Error("sem motivo")
			}
			if !r.MargemPct.Equal(dec(c.margem)) {
				t.Errorf("margem = %s, quer %s", r.MargemPct, c.margem)
			}
			if !r.ReceitaEquilibrio.Equal(dec(c.eq)) {
				t.Errorf("equilíbrio = %s, quer %s", r.ReceitaEquilibrio, c.eq)
			}
			if r.Possivel && (!r.Folga.Equal(dec(c.folga)) || !r.FolgaPct.Equal(dec(c.folgaPct))) {
				t.Errorf("folga = %s (%s%%), quer %s (%s%%)", r.Folga, r.FolgaPct, c.folga, c.folgaPct)
			}
		})
	}
}

package condicoes

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/cobranca"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func data(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func emissao(dias int, pct string) ParcelaCond {
	return ParcelaCond{Base: BaseEmissao, Dias: dias, Percentual: d(pct)}
}

func soma(gs []Gerada) decimal.Decimal {
	s := decimal.Zero
	for _, g := range gs {
		s = s.Add(g.Valor)
	}
	return s
}

func TestGerar30_60_90FechaEmCentavos(t *testing.T) {
	c := Cond{Parcelas: []ParcelaCond{emissao(30, "33.33"), emissao(60, "33.33"), emissao(90, "33.34")}}
	for _, total := range []string{"1000.00", "100.01", "0.10", "7.77", "12345.67"} {
		gs, err := Gerar(c, d(total), data("2026-11-18"))
		if err != nil {
			t.Fatalf("%s: %v", total, err)
		}
		if !soma(gs).Equal(d(total)) {
			t.Fatalf("%s: as parcelas somam %s", total, soma(gs))
		}
		if len(gs) != 3 || gs[0].Vencimento != data("2026-12-18") || gs[1].Vencimento != data("2027-01-17") || gs[2].Vencimento != data("2027-02-16") {
			t.Fatalf("%s: vencimentos %v", total, gs)
		}
	}
	gs, _ := Gerar(c, d("1000"), data("2026-11-18"))
	if !gs[0].Valor.Equal(d("333.30")) || !gs[1].Valor.Equal(d("333.30")) || !gs[2].Valor.Equal(d("333.40")) {
		t.Fatalf("valores de 1000,00: %v", gs)
	}
}

func TestGerarRestoVaiNaUltima(t *testing.T) {
	// 1/3 cada, em centésimos de %, não fecha em centavos: o resto cai na última parcela.
	c := Cond{Parcelas: []ParcelaCond{emissao(0, "33.33"), emissao(30, "33.33"), emissao(60, "33.34")}}
	gs, err := Gerar(c, d("100.01"), data("2026-01-31"))
	if err != nil {
		t.Fatal(err)
	}
	if !gs[0].Valor.Equal(d("33.33")) || !gs[1].Valor.Equal(d("33.33")) || !gs[2].Valor.Equal(d("33.35")) {
		t.Fatalf("resto na última: %v", gs)
	}
	if !soma(gs).Equal(d("100.01")) {
		t.Fatalf("soma %s", soma(gs))
	}
}

func TestGerarEntradaEParcelas(t *testing.T) {
	c := Cond{Parcelas: []ParcelaCond{emissao(0, "30"), emissao(30, "35"), emissao(60, "35")}}
	gs, err := Gerar(c, d("1000.00"), data("2026-11-18"))
	if err != nil {
		t.Fatal(err)
	}
	if !gs[0].Valor.Equal(d("300")) || !gs[1].Valor.Equal(d("350")) || !gs[2].Valor.Equal(d("350")) || gs[0].Vencimento != data("2026-11-18") {
		t.Fatalf("entrada 30 + 2x: %v", gs)
	}
}

func TestVencimentoBases(t *testing.T) {
	em := data("2026-11-18")
	casos := []struct {
		nome string
		p    ParcelaCond
		em   time.Time
		quer string
	}{
		{"fora o mês + 28", ParcelaCond{Base: BaseFimMes, Dias: 28}, em, "2026-12-28"},
		{"fim do mês exato", ParcelaCond{Base: BaseFimMes}, em, "2026-11-30"},
		{"fim de fevereiro", ParcelaCond{Base: BaseFimMes}, data("2027-02-03"), "2027-02-28"},
		{"dia 10 do mês seguinte", ParcelaCond{Base: BaseDiaFixo, Dias: 10, Meses: 1}, em, "2026-12-10"},
		{"dia 10 virando o ano", ParcelaCond{Base: BaseDiaFixo, Dias: 10, Meses: 2}, em, "2027-01-10"},
		{"dia 31 em fevereiro cai no último dia", ParcelaCond{Base: BaseDiaFixo, Dias: 31, Meses: 1}, data("2027-01-20"), "2027-02-28"},
		{"dia 29 em fevereiro bissexto", ParcelaCond{Base: BaseDiaFixo, Dias: 29, Meses: 1}, data("2028-01-20"), "2028-02-29"},
		{"dia 15 do mês seguinte em dezembro", ParcelaCond{Base: BaseDiaFixo, Dias: 15, Meses: 1}, data("2026-12-31"), "2027-01-15"},
		{"emissão + 30 atravessa o mês", ParcelaCond{Base: BaseEmissao, Dias: 30}, data("2027-01-31"), "2027-03-02"},
	}
	for _, c := range casos {
		if got := Vencimento(c.p, c.em); got != data(c.quer) {
			t.Errorf("%s: %s, queria %s", c.nome, got.Format(time.DateOnly), c.quer)
		}
	}
}

func TestGerarRecusa(t *testing.T) {
	if _, err := Gerar(Cond{}, d("10"), data("2026-11-18")); err == nil {
		t.Error("condição sem parcelas")
	}
	c := Cond{Parcelas: []ParcelaCond{emissao(0, "50"), emissao(30, "45")}}
	if _, err := Gerar(c, d("100"), data("2026-11-18")); err == nil || err.Error() == "" {
		t.Error("percentuais em 95 %")
	}
	c = Cond{Parcelas: []ParcelaCond{emissao(30, "33.33"), emissao(60, "33.33"), emissao(90, "33.34")}}
	if _, err := Gerar(c, d("0.02"), data("2026-11-18")); err == nil {
		t.Error("R$ 0,02 em 3 parcelas deixaria parcela sem valor")
	}
	if _, err := Gerar(c, d("0"), data("2026-11-18")); err == nil {
		t.Error("total zero")
	}
}

func TestGerarDescontoPorAntecipacao(t *testing.T) {
	base := Cond{DescontoPct: d("5"), DescontoDias: 0, DescontoParcelas: DescTodas,
		Parcelas: []ParcelaCond{emissao(0, "30"), emissao(30, "35"), emissao(60, "35")}}
	gs, _ := Gerar(base, d("1000"), data("2026-11-18"))
	if gs[0].DescontoPct.IsPositive() {
		t.Errorf("a entrada (vence na emissão) não tem o que antecipar em 'todas': %v", gs[0])
	}
	if !gs[1].DescontoPct.Equal(d("5")) || gs[1].DescontoAte != data("2026-12-18") || gs[2].DescontoAte != data("2027-01-17") {
		t.Errorf("'até o vencimento': %v", gs)
	}

	base.DescontoDias = 5
	gs, _ = Gerar(base, d("1000"), data("2026-11-18"))
	if gs[1].DescontoAte != data("2026-12-13") {
		t.Errorf("5 dias antes: %v", gs[1])
	}

	// só as marcadas: vale o que foi marcado, inclusive a entrada (o dia da emissão ainda cabe na janela)
	base.DescontoDias, base.DescontoParcelas = 0, DescMarcadas
	base.Parcelas = []ParcelaCond{{Base: BaseEmissao, Percentual: d("30"), ComDesconto: true}, emissao(30, "35"), {Base: BaseEmissao, Dias: 60, Percentual: d("35"), ComDesconto: true}}
	gs, _ = Gerar(base, d("1000"), data("2026-11-18"))
	if !gs[0].DescontoPct.IsPositive() || gs[1].DescontoPct.IsPositive() || !gs[2].DescontoPct.IsPositive() {
		t.Errorf("só as marcadas: %v", gs)
	}

	// a janela que já passou na emissão não vira desconto (30 dias de prazo, desconto até 40 dias antes)
	base.DescontoDias, base.DescontoParcelas = 40, DescTodas
	gs, _ = Gerar(base, d("1000"), data("2026-11-18"))
	if gs[1].DescontoPct.IsPositive() {
		t.Errorf("janela anterior à emissão: %v", gs[1])
	}
}

func TestDescontoDeJanela(t *testing.T) {
	ate := data("2026-12-18")
	casos := []struct {
		pago, quer string
	}{
		{"2026-11-18", "17.50"}, {"2026-12-17", "17.50"}, {"2026-12-18", "17.50"}, // até o último dia, inclusive
		{"2026-12-19", "0"}, {"2027-01-30", "0"},
	}
	for _, c := range casos {
		if got := DescontoDe(d("350"), d("5"), ate, data(c.pago)); !got.Equal(d(c.quer)) {
			t.Errorf("pago em %s: %s, queria %s", c.pago, got, c.quer)
		}
	}
	// meio centavo para cima, como as outras contas do sistema
	if got := DescontoDe(d("0.50"), d("5"), ate, ate); !got.Equal(d("0.03")) {
		t.Errorf("arredondamento: %s", got)
	}
	if !DescontoDe(d("0"), d("5"), ate, ate).IsZero() || !DescontoDe(d("10"), d("0"), ate, ate).IsZero() || !DescontoDe(d("10"), d("5"), time.Time{}, ate).IsZero() {
		t.Error("sem base, sem percentual ou sem data não há desconto")
	}
}

func TestJanelaNuncaPassaDoVencimento(t *testing.T) {
	if got := Janela(data("2026-12-18"), data("2026-12-10")); got != data("2026-12-10") {
		t.Errorf("vencimento antecipado depois de gerada a parcela: %s", got)
	}
	if got := Janela(data("2026-12-05"), data("2026-12-10")); got != data("2026-12-05") {
		t.Errorf("janela dentro do prazo: %s", got)
	}
}

// Desconto (até o vencimento) e multa/juros (depois do vencimento) nunca andam juntos: em nenhum dia, com qualquer carência.
func TestDescontoEEncargosNuncaJuntos(t *testing.T) {
	venc := data("2026-12-18")
	pct := d("5")
	for _, dias := range []int{0, 3, 10} { // dias antes do vencimento em que a janela fecha
		ate := Janela(venc.AddDate(0, 0, -dias), venc)
		for _, car := range []int{0, 2} {
			p := cobranca.Politica{Ativa: true, MultaPct: d("2"), JurosMesPct: d("1"), Carencia: car, TetoPct: d("100")}
			for off := -20; off <= 20; off++ {
				pago := venc.AddDate(0, 0, off)
				desc := DescontoDe(d("350"), pct, ate, pago)
				enc := cobranca.Calcular(d("350"), venc, pago, p)
				if desc.IsPositive() && enc.Total().IsPositive() {
					t.Fatalf("janela %d dias, carência %d, pago %+d dia(s) do vencimento: desconto %s e encargos %s juntos", dias, car, off, desc, enc.Total())
				}
				if off > 0 && desc.IsPositive() {
					t.Fatalf("desconto depois do vencimento (%+d dia(s))", off)
				}
			}
		}
	}
}

func TestSugerir(t *testing.T) {
	venc, pct, ate := data("2026-12-18"), d("5"), data("2026-12-18")
	// dentro da janela
	r := sugerir(venc, &pct, &ate, d("350"), false, decimal.Zero, data("2026-12-10"))
	if !r.Aplicavel || r.Desconto != "17.50" || r.ValorAPagar != "332.50" || r.DiasRestantes != 8 {
		t.Errorf("dentro: %+v", r)
	}
	// baixa parcial: o desconto é proporcional ao valor pago
	r = sugerir(venc, &pct, &ate, d("350"), false, d("100"), data("2026-12-18"))
	if !r.Aplicavel || r.Desconto != "5.00" || r.DiasRestantes != 0 {
		t.Errorf("parcial no último dia: %+v", r)
	}
	// depois do prazo: sem desconto, e diz por quê
	r = sugerir(venc, &pct, &ate, d("350"), false, decimal.Zero, data("2026-12-19"))
	if r.Aplicavel || r.Desconto != "0.00" || r.Motivo == "" {
		t.Errorf("depois: %+v", r)
	}
	// vencimento antecipado depois: a janela encolhe junto
	cedo := data("2026-12-10")
	r = sugerir(cedo, &pct, &ate, d("350"), false, decimal.Zero, data("2026-12-11"))
	if r.Aplicavel || r.Ate != "2026-12-10" {
		t.Errorf("vencimento antecipado: %+v", r)
	}
	// conta sem desconto, cancelada, quitada
	if r = sugerir(venc, nil, nil, d("350"), false, decimal.Zero, data("2026-12-10")); r.Aplicavel || r.Motivo == "" {
		t.Errorf("sem desconto: %+v", r)
	}
	if r = sugerir(venc, &pct, &ate, d("350"), true, decimal.Zero, data("2026-12-10")); r.Aplicavel {
		t.Errorf("cancelada: %+v", r)
	}
	if r = sugerir(venc, &pct, &ate, d("0"), false, decimal.Zero, data("2026-12-10")); r.Aplicavel {
		t.Errorf("quitada: %+v", r)
	}
}

package cobranca

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func data(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func pol(multa, juros string, carencia int, teto string) Politica {
	return Politica{Ativa: true, MultaPct: d(multa), JurosMesPct: d(juros), Carencia: carencia, TetoPct: d(teto)}
}

func TestCalcularProRataEArredondamento(t *testing.T) {
	casos := []struct {
		nome, base, venc, pago string
		p                      Politica
		dias                   int
		multa, juros           string
		teto                   bool
	}{
		{"10 dias", "1000", "2026-11-01", "2026-11-11", pol("2", "1", 0, "100"), 10, "20.00", "3.33", false},
		{"um mês inteiro (30 dias)", "1000", "2026-11-01", "2026-12-01", pol("2", "1", 0, "100"), 30, "20.00", "10.00", false},
		{"arredonda meio centavo para cima", "10.50", "2026-11-01", "2026-11-04", pol("0", "5", 0, "100"), 3, "0.00", "0.05", false}, // 10,50 × 5% × 3/30 = 0,0525
		{"multa arredonda", "33.33", "2026-11-01", "2026-11-02", pol("2", "0", 0, "100"), 1, "0.67", "0.00", false},                  // 0,6666
		{"multa meio centavo", "0.25", "2026-11-01", "2026-11-02", pol("2", "0", 0, "100"), 1, "0.01", "0.00", false},                // 0,005 → 0,01
		{"no vencimento não cobra", "1000", "2026-11-01", "2026-11-01", pol("2", "1", 0, "100"), 0, "0.00", "0.00", false},
		{"antes do vencimento não cobra", "1000", "2026-11-10", "2026-11-01", pol("2", "1", 0, "100"), 0, "0.00", "0.00", false},
		{"na carência não cobra", "1000", "2026-11-01", "2026-11-04", pol("2", "1", 3, "100"), 3, "0.00", "0.00", false},
		{"passou a carência: multa inteira e juros de todos os dias", "1000", "2026-11-01", "2026-11-05", pol("2", "1", 3, "100"), 4, "20.00", "1.33", false},
		{"teto limita os juros", "1000", "2026-01-01", "2026-12-31", pol("2", "10", 0, "50"), 364, "20.00", "500.00", true},
		{"teto zero: só a multa", "1000", "2026-11-01", "2026-11-11", pol("2", "1", 0, "0"), 10, "20.00", "0.00", true},
		{"política desligada", "1000", "2026-11-01", "2026-12-01", Politica{MultaPct: d("2"), JurosMesPct: d("1"), TetoPct: d("100")}, 30, "0.00", "0.00", false},
		{"base zero", "0", "2026-11-01", "2026-12-01", pol("2", "1", 0, "100"), 30, "0.00", "0.00", false},
		{"vira o ano", "200", "2026-12-25", "2027-01-04", pol("2", "3", 0, "100"), 10, "4.00", "2.00", false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			r := Calcular(d(c.base), data(c.venc), data(c.pago), c.p)
			if r.DiasAtraso != c.dias || r.Multa.StringFixed(2) != c.multa || r.Juros.StringFixed(2) != c.juros || r.Teto != c.teto {
				t.Fatalf("%+v; esperava dias=%d multa=%s juros=%s teto=%v", r, c.dias, c.multa, c.juros, c.teto)
			}
			if r.Total().StringFixed(2) != d(c.multa).Add(d(c.juros)).StringFixed(2) {
				t.Fatalf("total %s", r.Total())
			}
		})
	}
}

// Só o dia conta: a hora de uma das datas não muda o atraso.
func TestCalcularIgnoraHora(t *testing.T) {
	venc := time.Date(2026, 11, 1, 23, 59, 0, 0, time.UTC)
	pago := time.Date(2026, 11, 2, 0, 1, 0, 0, time.UTC)
	if r := Calcular(d("100"), venc, pago, pol("2", "1", 0, "100")); r.DiasAtraso != 1 {
		t.Fatalf("dias: %d", r.DiasAtraso)
	}
}

func TestMontarMensagemEFormato(t *testing.T) {
	m := DadosMensagem{Cliente: "Ana", Loja: "Loja Centro", Numero: "42", Vencimento: "2026-11-05", Valor: d("1234.5"), Multa: d("24.69"), Juros: d("3.1"), Atraso: 7}
	got := m.Montar("{cliente}|{loja}|{numero}|{vencimento}|{valor}|{atraso}|{multa}|{juros}|{total}|{outra}")
	if want := "Ana|Loja Centro|42|05/11/2026|R$ 1.234,50|7|R$ 24,69|R$ 3,10|R$ 1.262,29|{outra}"; got != want {
		t.Fatalf("\n got %s\nwant %s", got, want)
	}
	if brl(d("0.5")) != "R$ 0,50" || brl(d("1000000")) != "R$ 1.000.000,00" || brl(d("-12.3")) != "-R$ 12,30" {
		t.Fatal("formato de reais")
	}
	if (DadosMensagem{Atraso: -3}).Montar("{atraso}") != "0" {
		t.Fatal("atraso negativo vira 0")
	}
}

func TestLinkWhatsApp(t *testing.T) {
	casos := map[string]string{
		"(75) 99999-0000":    "https://wa.me/5575999990000?text=Oi+Ana%21",
		"75 3221-6181":       "https://wa.me/557532216181?text=Oi+Ana%21",
		"+55 75 99999-0000":  "https://wa.me/5575999990000?text=Oi+Ana%21",
		"99999-0000":         "",
		"":                   "",
		"(75) 99999-0000 ra": "https://wa.me/5575999990000?text=Oi+Ana%21",
	}
	for tel, want := range casos {
		if got := LinkWhatsApp(tel, "Oi Ana!"); got != want {
			t.Errorf("%q: %q, esperava %q", tel, got, want)
		}
	}
}

func TestSugestaoUsaSoVariaveisConhecidas(t *testing.T) {
	ps := Sugestao()
	if len(ps) != 4 || ps[0].Dias != -3 || ps[3].Dias != 15 {
		t.Fatalf("sugestão: %+v", ps)
	}
	for _, p := range ps {
		out := DadosMensagem{Cliente: "x", Loja: "y", Numero: "1", Vencimento: "2026-01-01", Valor: d("1")}.Montar(p.Assunto + p.Mensagem)
		if strings.Contains(out, "{") {
			t.Errorf("variável sem troca em %d: %s", p.Dias, out)
		}
	}
	if m, ok := passoDe(ps, 9); !ok || m.Dias != 7 {
		t.Fatalf("passo de 9 dias de atraso: %+v", m)
	}
	if m, ok := passoDe(ps, -2); !ok || m.Dias != -3 {
		t.Fatalf("passo antes do vencimento: %+v", m)
	}
	if _, ok := passoDe(ps, -10); ok {
		t.Fatal("nenhum passo alcançado")
	}
}

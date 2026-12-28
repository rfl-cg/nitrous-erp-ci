package financeiro

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// TEST-116: o rateio do lançamento entre as categorias do orçamento de despesas, em centavos. Sem banco.

func orcMes(m int) time.Time { return time.Date(2026, time.Month(m), 1, 0, 0, 0, 0, time.UTC) }

func orcRateio(plano uuid.UUID, pct string) linhaRateio {
	return linhaRateio{plano: plano, pct: decimal.RequireFromString(pct)}
}

func orcValores(ps []parteOrc) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.valor.StringFixed(2)
	}
	return out
}

func orcIgual(t *testing.T, got []string, quer ...string) {
	t.Helper()
	if len(got) != len(quer) {
		t.Fatalf("%q, queria %q", got, quer)
	}
	for i := range quer {
		if got[i] != quer[i] {
			t.Fatalf("%q, queria %q", got, quer)
		}
	}
}

func TestOrcamentoCentavos(t *testing.T) {
	casos := []struct {
		d    string
		quer int64
	}{
		{"0", 0},
		{"0.01", 1},
		{"33.33", 3333},
		{"100", 10000},
		{"1234.56", 123456},
		{"99999999.99", 9999999999},
		{"-12.34", -1234},
		{"0.005", 1},   // meio centavo arredonda para longe do zero
		{"-0.005", -1}, // idem, no sinal negativo
		{"0.004", 0},   // abaixo de meio centavo some
		{"1234.567", 123457},
	}
	for _, c := range casos {
		if got := centavos(decimal.RequireFromString(c.d)); got != c.quer {
			t.Errorf("centavos(%s) = %d, queria %d", c.d, got, c.quer)
		}
	}
}

func TestOrcamentoPartesDoLancamentoSemRateioUsaAContaUnica(t *testing.T) {
	plano := uuid.New()
	d := dados{plano: plano, competencia: orcMes(3)}
	ps := partesDoLancamento(d, decimal.RequireFromString("250.50"))
	if len(ps) != 1 || ps[0].categoria != plano || !ps[0].competencia.Equal(orcMes(3)) || ps[0].valor.StringFixed(2) != "250.50" {
		t.Errorf("partes %+v", ps)
	}
	// total zero também gera a parte (o orçamento ignora o que não soma)
	if ps := partesDoLancamento(d, decimal.Zero); len(ps) != 1 || !ps[0].valor.IsZero() {
		t.Errorf("total zero: %+v", ps)
	}
}

// Três partes iguais de 100,00: a regra de hoje (RatearTruncado, a de `repartir`) trunca e a última leva o centavo.
// O QUAL-54 confere os comentários de rateio contra o código; o centavo do lançamento cai na ÚLTIMA parte (33,33 · 33,33 · 33,34),
// ao contrário do `RatearAcumulado` das promoções (33,33 · 33,34 · 33,33).
func TestOrcamentoPartesDoLancamentoTresPartesIguaisCentavoNaUltima(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	total := decimal.RequireFromString("100.00")
	for nome, rateio := range map[string][]linhaRateio{
		"pesos 1:1:1":          {orcRateio(a, "1"), orcRateio(b, "1"), orcRateio(c, "1")},
		"percentuais 33,33...": {orcRateio(a, "33.33"), orcRateio(b, "33.33"), orcRateio(c, "33.34")},
	} {
		ps := partesDoLancamento(dados{competencia: orcMes(5), rateio: rateio}, total)
		orcIgual(t, orcValores(ps), "33.33", "33.33", "33.34")
		if ps[0].categoria != a || ps[1].categoria != b || ps[2].categoria != c {
			t.Errorf("%s: a ordem das categorias muda: %+v", nome, ps)
		}
		for _, p := range ps {
			if !p.competencia.Equal(orcMes(5)) {
				t.Errorf("%s: competência %v", nome, p.competencia)
			}
		}
	}
}

func TestOrcamentoPartesDoLancamentoSomaSempreOTotal(t *testing.T) {
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	casos := []struct {
		nome   string
		total  string
		pesos  []string
		partes []string
	}{
		{"50/30/20", "200.01", []string{"50", "30", "20"}, []string{"100.00", "60.00", "40.01"}},
		{"duas partes de 0,01", "0.01", []string{"50", "50"}, []string{"0.00", "0.01"}},
		{"uma parte só", "99.99", []string{"100"}, []string{"99.99"}},
		{"quatro iguais de 10,00", "10.00", []string{"25", "25", "25", "25"}, []string{"2.50", "2.50", "2.50", "2.50"}},
		{"pesos zerados: a última leva tudo", "10.00", []string{"0", "0", "0"}, []string{"0.00", "0.00", "10.00"}},
		{"total negativo (estorno)", "-100.00", []string{"1", "1", "1"}, []string{"-33.33", "-33.33", "-33.34"}},
	}
	for _, c := range casos {
		rateio := make([]linhaRateio, len(c.pesos))
		for i, p := range c.pesos {
			rateio[i] = orcRateio(ids[i], p)
		}
		total := decimal.RequireFromString(c.total)
		ps := partesDoLancamento(dados{competencia: orcMes(1), rateio: rateio}, total)
		orcIgual(t, orcValores(ps), c.partes...)
		soma := decimal.Zero
		for _, p := range ps {
			soma = soma.Add(p.valor)
		}
		if !soma.Equal(total) {
			t.Errorf("%s: soma %s != total %s", c.nome, soma, total)
		}
	}
}

func TestOrcamentoPartesQueCresceramIgualOuMenorNaoBarra(t *testing.T) {
	cat := uuid.New()
	antes := []parteOrc{{cat, orcMes(3), decimal.RequireFromString("100.00")}}
	for nome, novas := range map[string][]parteOrc{
		"igual":    {{cat, orcMes(3), decimal.RequireFromString("100.00")}},
		"menor":    {{cat, orcMes(3), decimal.RequireFromString("99.99")}},
		"zerada":   {{cat, orcMes(3), decimal.Zero}},
		"sem nada": nil,
	} {
		if got := partesQueCresceram(antes, novas); len(got) != 0 {
			t.Errorf("%s: %+v", nome, got)
		}
	}
	// só editar a descrição (partes iguais, sem partes antes) de um lançamento sem valor
	if got := partesQueCresceram(nil, []parteOrc{{cat, orcMes(3), decimal.Zero}}); len(got) != 0 {
		t.Errorf("nova parte de valor zero não cresce: %+v", got)
	}
}

func TestOrcamentoPartesQueCresceramDevolveSoACategoriaEMesQueCresceu(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	d := decimal.RequireFromString
	antes := []parteOrc{{a, orcMes(3), d("100.00")}, {b, orcMes(3), d("50.00")}}
	novas := []parteOrc{{a, orcMes(3), d("100.00")}, {b, orcMes(3), d("50.01")}}
	got := partesQueCresceram(antes, novas)
	if len(got) != 1 || got[0].categoria != b || got[0].valor.StringFixed(2) != "50.01" {
		t.Errorf("só b cresceu: %+v", got)
	}
	// parte que some (a deixou de existir) não é devolvida; parte nova na mesma chamada é
	c := uuid.New()
	got = partesQueCresceram(antes, []parteOrc{{b, orcMes(3), d("50.00")}, {c, orcMes(3), d("1.00")}})
	if len(got) != 1 || got[0].categoria != c {
		t.Errorf("a que some não volta, a nova volta: %+v", got)
	}
	// o mesmo valor em outro mês de competência é uma chave nova e cresce
	got = partesQueCresceram(antes[:1], []parteOrc{{a, orcMes(4), d("100.00")}})
	if len(got) != 1 || !got[0].competencia.Equal(orcMes(4)) {
		t.Errorf("mudar o mês cresce o mês novo: %+v", got)
	}
	// a chave é ano+mês: o dia da competência não separa as partes
	dia := time.Date(2026, 3, 17, 0, 0, 0, 0, time.UTC)
	if got := partesQueCresceram(antes[:1], []parteOrc{{a, dia, d("100.00")}}); len(got) != 0 {
		t.Errorf("mesmo mês, dia diferente: %+v", got)
	}
	// o mesmo mês de anos diferentes são chaves diferentes
	got = partesQueCresceram(antes[:1], []parteOrc{{a, time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC), d("100.00")}})
	if len(got) != 1 {
		t.Errorf("março de outro ano cresce: %+v", got)
	}
}

// A comparação é por categoria e mês somados: duas linhas do rateio na mesma categoria crescem juntas, e as duas voltam.
func TestOrcamentoPartesQueCresceramSomaAsLinhasDaMesmaCategoria(t *testing.T) {
	a := uuid.New()
	d := decimal.RequireFromString
	antes := []parteOrc{{a, orcMes(3), d("60.00")}, {a, orcMes(3), d("40.00")}}
	if got := partesQueCresceram(antes, []parteOrc{{a, orcMes(3), d("70.00")}, {a, orcMes(3), d("30.00")}}); len(got) != 0 {
		t.Errorf("a soma não mudou: %+v", got)
	}
	got := partesQueCresceram(antes, []parteOrc{{a, orcMes(3), d("70.00")}, {a, orcMes(3), d("40.00")}})
	if len(got) != 2 {
		t.Errorf("a soma cresceu: as duas partes voltam (o que se confere depois é o total por chave): %+v", got)
	}
	// categoria que encolhe numa linha e cresce em outra: só a que cresceu
	b := uuid.New()
	got = partesQueCresceram([]parteOrc{{a, orcMes(3), d("100.00")}}, []parteOrc{{a, orcMes(3), d("40.00")}, {b, orcMes(3), d("60.00")}})
	if len(got) != 1 || got[0].categoria != b {
		t.Errorf("remanejar entre categorias: %+v", got)
	}
}

package vendas

import (
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
)

// TEST-111: as parcelas do pedido depois de devolução ou de promoção. Sem banco.

func parcelasOrigemTeste(t *testing.T, valores ...string) []financeiro.ParcelaOrigem {
	t.Helper()
	out := make([]financeiro.ParcelaOrigem, len(valores))
	for i, v := range valores {
		out[i] = financeiro.ParcelaOrigem{Vencimento: time.Date(2026, 12, 10+i, 0, 0, 0, 0, time.UTC), Valor: decimal.RequireFromString(v)}
	}
	return out
}

func valoresOrigem(ps []financeiro.ParcelaOrigem) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.Valor.StringFixed(2)
	}
	return out
}

func TestAbaterParcelasDaUltimaParaAPrimeira(t *testing.T) {
	casos := []struct {
		nome, abate string
		quer        []string
	}{
		{"menos que a última", "30.00", []string{"100.00", "100.00", "70.00"}},
		{"exatamente a última", "100.00", []string{"100.00", "100.00", "0.00"}},
		{"passa para a do meio", "150.00", []string{"100.00", "50.00", "0.00"}},
		{"tudo", "300.00", []string{"0.00", "0.00", "0.00"}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			got := valoresOrigem(abaterParcelas(parcelasOrigemTeste(t, "100.00", "100.00", "100.00"), decimal.RequireFromString(c.abate)))
			if !slices.Equal(got, c.quer) {
				t.Fatalf("abater %s = %v, queria %v", c.abate, got, c.quer)
			}
		})
	}
}

func TestAbaterParcelasValorMaiorQueASomaZeraEIgnoraOResto(t *testing.T) {
	// Abater mais do que existe zera tudo; o excesso some sem erro (quem chama já conferiu o limite).
	got := valoresOrigem(abaterParcelas(parcelasOrigemTeste(t, "40.00", "60.00"), decimal.RequireFromString("500.00")))
	if !slices.Equal(got, []string{"0.00", "0.00"}) {
		t.Fatalf("got %v", got)
	}
}

func TestAbaterParcelasValorZeroOuNegativoNaoMuda(t *testing.T) {
	for _, v := range []string{"0", "-10.00"} {
		got := valoresOrigem(abaterParcelas(parcelasOrigemTeste(t, "40.00", "60.00"), decimal.RequireFromString(v)))
		if !slices.Equal(got, []string{"40.00", "60.00"}) {
			t.Fatalf("abater %s: got %v", v, got)
		}
	}
}

func TestAbaterParcelasUmaSoParcela(t *testing.T) {
	got := valoresOrigem(abaterParcelas(parcelasOrigemTeste(t, "100.00"), decimal.RequireFromString("25.50")))
	if !slices.Equal(got, []string{"74.50"}) {
		t.Fatalf("got %v", got)
	}
}

func TestAbaterParcelasSemParcelas(t *testing.T) {
	if got := abaterParcelas(nil, decimal.RequireFromString("10.00")); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestAbaterParcelasNaoMudaOSliceDeEntrada(t *testing.T) {
	entrada := parcelasOrigemTeste(t, "100.00", "100.00")
	saida := abaterParcelas(entrada, decimal.RequireFromString("150.00"))
	if !slices.Equal(valoresOrigem(entrada), []string{"100.00", "100.00"}) {
		t.Fatalf("a entrada mudou: %v", valoresOrigem(entrada))
	}
	if !slices.Equal(valoresOrigem(saida), []string{"50.00", "0.00"}) {
		t.Fatalf("saída: %v", valoresOrigem(saida))
	}
	if len(saida) == 0 || &saida[0] == &entrada[0] {
		t.Fatal("a saída deve ser uma cópia")
	}
	if !saida[0].Vencimento.Equal(entrada[0].Vencimento) {
		t.Fatal("o resto da parcela (vencimento) segue igual")
	}
}

func parcelasInputTeste(valores ...string) []ParcelaPedidoInput {
	out := make([]ParcelaPedidoInput, len(valores))
	for i, v := range valores {
		out[i] = ParcelaPedidoInput{Vencimento: "2026-12-10", Valor: v}
	}
	return out
}

func valoresInput(ps []ParcelaPedidoInput) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.Valor
	}
	return out
}

func TestAjustarParcelasSomaIgualTotalMaisDescontoRateiaParaFecharOTotal(t *testing.T) {
	// Cliente antigo mandou 3 parcelas que somam 110,00 (total do servidor 100,00 + desconto promocional 10,00).
	ps := parcelasInputTeste("36.67", "36.67", "36.66")
	if !ajustarParcelasDeClienteAntigo(ps, decimal.RequireFromString("100.00"), decimal.RequireFromString("10.00")) {
		t.Fatal("devia ajustar")
	}
	soma := decimal.Zero
	for _, p := range ps {
		soma = soma.Add(decimal.RequireFromString(p.Valor))
	}
	if !soma.Equal(decimal.RequireFromString("100.00")) {
		t.Fatalf("as parcelas devem fechar o total: %v somam %s", valoresInput(ps), soma)
	}
	// Rateio por acumulado (num.RatearAcumulado): o arredondamento acompanha a soma corrida, então o centavo a mais cai onde o acumulado
	// pede (aqui na primeira), e não necessariamente na última (o comentário da função já diz isso, QUAL-54).
	if !slices.Equal(valoresInput(ps), []string{"33.34", "33.33", "33.33"}) {
		t.Fatalf("parcelas = %v", valoresInput(ps))
	}
}

func TestAjustarParcelasDuasParcelasIguais(t *testing.T) {
	ps := parcelasInputTeste("55.00", "55.00")
	if !ajustarParcelasDeClienteAntigo(ps, decimal.RequireFromString("100.00"), decimal.RequireFromString("10.00")) {
		t.Fatal("devia ajustar")
	}
	if !slices.Equal(valoresInput(ps), []string{"50.00", "50.00"}) {
		t.Fatalf("parcelas = %v", valoresInput(ps))
	}
}

func TestAjustarParcelasUmaParcelaViraOTotal(t *testing.T) {
	ps := parcelasInputTeste("90.00")
	if !ajustarParcelasDeClienteAntigo(ps, decimal.RequireFromString("80.00"), decimal.RequireFromString("10.00")) {
		t.Fatal("devia ajustar")
	}
	if !slices.Equal(valoresInput(ps), []string{"80.00"}) {
		t.Fatalf("parcelas = %v", valoresInput(ps))
	}
}

func TestAjustarParcelasAceitaVirgula(t *testing.T) {
	ps := parcelasInputTeste("55,00", "55,00")
	if !ajustarParcelasDeClienteAntigo(ps, decimal.RequireFromString("100.00"), decimal.RequireFromString("10.00")) {
		t.Fatal("devia ajustar")
	}
	if !slices.Equal(valoresInput(ps), []string{"50.00", "50.00"}) {
		t.Fatalf("parcelas = %v", valoresInput(ps))
	}
}

func TestAjustarParcelasSomaDiferenteNaoMexe(t *testing.T) {
	casos := []struct{ nome, total, desconto string }{
		{"já soma o total do servidor", "110.00", "10.00"},
		{"soma outra coisa", "100.00", "5.00"},
		{"soma passa de total + desconto", "90.00", "10.00"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			ps := parcelasInputTeste("55.00", "55.00")
			if ajustarParcelasDeClienteAntigo(ps, decimal.RequireFromString(c.total), decimal.RequireFromString(c.desconto)) {
				t.Fatal("não devia ajustar")
			}
			if !slices.Equal(valoresInput(ps), []string{"55.00", "55.00"}) {
				t.Fatalf("parcelas mudaram: %v", valoresInput(ps))
			}
		})
	}
}

func TestAjustarParcelasValorInvalidoNaoMexe(t *testing.T) {
	// Texto que não é número e valor com fração de centavo: a conferência de sempre é que reclama, aqui nada muda.
	for _, ruim := range []string{"abc", "10.005", ""} {
		ps := parcelasInputTeste("55.00", ruim)
		if ajustarParcelasDeClienteAntigo(ps, decimal.RequireFromString("100.00"), decimal.RequireFromString("10.00")) {
			t.Fatalf("valor %q: não devia ajustar", ruim)
		}
		if ps[0].Valor != "55.00" || ps[1].Valor != ruim {
			t.Fatalf("valor %q: parcelas mudaram: %v", ruim, valoresInput(ps))
		}
	}
}

func TestAjustarParcelasSemDescontoOuSemTotalOuSemParcelas(t *testing.T) {
	ps := parcelasInputTeste("100.00")
	casos := []struct {
		nome            string
		ps              []ParcelaPedidoInput
		total, desconto string
	}{
		{"sem desconto", ps, "100.00", "0"},
		{"desconto negativo", ps, "100.00", "-10.00"},
		{"total zero", parcelasInputTeste("10.00"), "0", "10.00"},
		{"total negativo", parcelasInputTeste("10.00"), "-5.00", "15.00"},
		{"sem parcelas", nil, "100.00", "10.00"},
	}
	for _, c := range casos {
		if ajustarParcelasDeClienteAntigo(c.ps, decimal.RequireFromString(c.total), decimal.RequireFromString(c.desconto)) {
			t.Errorf("%s: não devia ajustar", c.nome)
		}
	}
	if ps[0].Valor != "100.00" {
		t.Fatalf("parcela mudou: %v", ps[0].Valor)
	}
}

func TestAjustarParcelasNaoMexeNoQueNaoEValor(t *testing.T) {
	ps := []ParcelaPedidoInput{{Vencimento: "2026-12-10", Valor: "55.00", Observacao: "entrada", DescontoPct: "2", DescontoAte: "2026-12-09"}, {Vencimento: "2027-01-10", Valor: "55.00"}}
	if !ajustarParcelasDeClienteAntigo(ps, decimal.RequireFromString("100.00"), decimal.RequireFromString("10.00")) {
		t.Fatal("devia ajustar")
	}
	if ps[0].Vencimento != "2026-12-10" || ps[0].Observacao != "entrada" || ps[0].DescontoPct != "2" || ps[0].DescontoAte != "2026-12-09" || ps[1].Vencimento != "2027-01-10" {
		t.Fatalf("só o valor muda: %+v", ps)
	}
}

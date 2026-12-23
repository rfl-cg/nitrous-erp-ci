package financeiro

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// TEST-105: montarParcelas decide quantas parcelas saem, os vencimentos, o desconto e o juros de cada uma e a mensagem que a
// pessoa lê. Sem banco: a função recebe os campos já lidos e a forma de pagamento por valor; o relógio é o vencimento da entrada.

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func diaBR(a, m, d int) time.Time { return time.Date(a, time.Month(m), d, 0, 0, 0, 0, br.Fuso) }

func formaTeste(max, intervalo int) FinFormaPagamento {
	return FinFormaPagamento{Nome: "Cartão", MaxParcelas: max, IntervaloDias: intervalo}
}

// itensParcela monta as parcelas digitadas: pares «AAAA-MM-DD», «valor».
func itensParcela(pares ...string) []LancamentoParcelaInput {
	out := make([]LancamentoParcelaInput, 0, len(pares)/2)
	for i := 0; i+1 < len(pares); i += 2 {
		out = append(out, LancamentoParcelaInput{Vencimento: pares[i], Valor: pares[i+1]})
	}
	return out
}

func textos(ds []decimal.Decimal) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.StringFixed(2)
	}
	return out
}

func TestMontarParcelas(t *testing.T) {
	venc := diaBR(2026, 3, 10)
	casos := []struct {
		nome  string
		p     *LancamentoParcelamentoInput
		d     dados
		forma FinFormaPagamento
		// erro é a mensagem do campo «parcelamento» (vazio: sem erro); vazio com nulo=true é o retorno nil sem mensagem própria.
		erro  string
		nulo  bool
		venc  []string
		valor []string
		desc  []string
		juros []string
	}{
		{
			nome: "sem parcelamento (nil) devolve uma parcela com tudo do lançamento",
			p:    nil, d: dados{valor: dec("100.00"), desconto: dec("5.00"), juros: dec("2.50"), vencimento: venc}, forma: formaTeste(12, 30),
			venc: []string{"2026-03-10"}, valor: []string{"100.00"}, desc: []string{"5.00"}, juros: []string{"2.50"},
		},
		{
			nome: "quantidade 1 sem itens é uma parcela só",
			p:    &LancamentoParcelamentoInput{Quantidade: 1, IntervaloDias: 30}, d: dados{valor: dec("80.00"), vencimento: venc}, forma: formaTeste(12, 30),
			venc: []string{"2026-03-10"}, valor: []string{"80.00"}, desc: []string{"0.00"}, juros: []string{"0.00"},
		},
		{
			nome: "quantidade 0 sem itens é uma parcela só",
			p:    &LancamentoParcelamentoInput{}, d: dados{valor: dec("80.00"), vencimento: venc}, forma: formaTeste(12, 30),
			venc: []string{"2026-03-10"}, valor: []string{"80.00"}, desc: []string{"0.00"}, juros: []string{"0.00"},
		},
		{
			nome: "100,00 em 3: 33,33 / 33,33 / 33,34, vencendo a cada intervalo",
			p:    &LancamentoParcelamentoInput{Quantidade: 3, IntervaloDias: 10}, d: dados{valor: dec("100.00"), vencimento: venc}, forma: formaTeste(12, 30),
			venc: []string{"2026-03-10", "2026-03-20", "2026-03-30"}, valor: []string{"33.33", "33.33", "33.34"},
			desc: []string{"0.00", "0.00", "0.00"}, juros: []string{"0.00", "0.00", "0.00"},
		},
		{
			nome: "intervalo zero usa o da forma de pagamento",
			p:    &LancamentoParcelamentoInput{Quantidade: 3}, d: dados{valor: dec("90.00"), vencimento: venc}, forma: formaTeste(12, 15),
			venc: []string{"2026-03-10", "2026-03-25", "2026-04-09"}, valor: []string{"30.00", "30.00", "30.00"},
			desc: []string{"0.00", "0.00", "0.00"}, juros: []string{"0.00", "0.00", "0.00"},
		},
		{
			nome: "intervalo negativo também cai no da forma",
			p:    &LancamentoParcelamentoInput{Quantidade: 2, IntervaloDias: -5}, d: dados{valor: dec("10.00"), vencimento: venc}, forma: formaTeste(12, 7),
			venc: []string{"2026-03-10", "2026-03-17"}, valor: []string{"5.00", "5.00"},
			desc: []string{"0.00", "0.00"}, juros: []string{"0.00", "0.00"},
		},
		{
			nome: "forma sem intervalo e parcela sem intervalo: as parcelas vencem no mesmo dia",
			p:    &LancamentoParcelamentoInput{Quantidade: 2}, d: dados{valor: dec("10.00"), vencimento: venc}, forma: formaTeste(12, 0),
			venc: []string{"2026-03-10", "2026-03-10"}, valor: []string{"5.00", "5.00"},
			desc: []string{"0.00", "0.00"}, juros: []string{"0.00", "0.00"},
		},
		{
			nome: "31/01 + 30 dias: a virada de mês soma dias corridos (28/02 não existe em março)",
			p:    &LancamentoParcelamentoInput{Quantidade: 3, IntervaloDias: 30}, d: dados{valor: dec("300.00"), vencimento: diaBR(2026, 1, 31)}, forma: formaTeste(12, 30),
			venc: []string{"2026-01-31", "2026-03-02", "2026-04-01"}, valor: []string{"100.00", "100.00", "100.00"},
			desc: []string{"0.00", "0.00", "0.00"}, juros: []string{"0.00", "0.00", "0.00"},
		},
		{
			nome: "virada de ano em ano bissexto",
			p:    &LancamentoParcelamentoInput{Quantidade: 2, IntervaloDias: 30}, d: dados{valor: dec("10.00"), vencimento: diaBR(2027, 12, 31)}, forma: formaTeste(12, 30),
			venc: []string{"2027-12-31", "2028-01-30"}, valor: []string{"5.00", "5.00"},
			desc: []string{"0.00", "0.00"}, juros: []string{"0.00", "0.00"},
		},
		{
			nome: "0,02 em 3: pequeno demais",
			p:    &LancamentoParcelamentoInput{Quantidade: 3, IntervaloDias: 30}, d: dados{valor: dec("0.02"), vencimento: venc}, forma: formaTeste(12, 30),
			erro: "O valor é pequeno demais para tantas parcelas.", nulo: true,
		},
		{
			nome: "0,03 em 3 cabe: 0,01 cada",
			p:    &LancamentoParcelamentoInput{Quantidade: 3, IntervaloDias: 30}, d: dados{valor: dec("0.03"), vencimento: venc}, forma: formaTeste(12, 30),
			venc: []string{"2026-03-10", "2026-04-09", "2026-05-09"}, valor: []string{"0.01", "0.01", "0.01"},
			desc: []string{"0.00", "0.00", "0.00"}, juros: []string{"0.00", "0.00", "0.00"},
		},
		{
			nome: "itens digitados valem pelos próprios vencimentos e valores (a quantidade é ignorada)",
			p:    &LancamentoParcelamentoInput{Quantidade: 5, Itens: itensParcela("2026-03-15", "70.00", "2026-05-01", "30.00")}, d: dados{valor: dec("100.00"), vencimento: venc}, forma: formaTeste(12, 30),
			venc: []string{"2026-03-15", "2026-05-01"}, valor: []string{"70.00", "30.00"},
			desc: []string{"0.00", "0.00"}, juros: []string{"0.00", "0.00"},
		},
		{
			nome: "itens digitados repartem desconto e juros pela proporção das parcelas",
			p:    &LancamentoParcelamentoInput{Itens: itensParcela("2026-03-15", "70.00", "2026-05-01", "30.00")}, d: dados{valor: dec("100.00"), desconto: dec("10.00"), juros: dec("5.00"), vencimento: venc}, forma: formaTeste(12, 30),
			venc: []string{"2026-03-15", "2026-05-01"}, valor: []string{"70.00", "30.00"},
			desc: []string{"7.00", "3.00"}, juros: []string{"3.50", "1.50"},
		},
		{
			nome: "itens cuja soma difere do valor: a mensagem traz os dois valores",
			p:    &LancamentoParcelamentoInput{Itens: itensParcela("2026-03-15", "60.00", "2026-05-01", "30.00")}, d: dados{valor: dec("100.00"), vencimento: venc}, forma: formaTeste(12, 30),
			erro: "As parcelas somam R$ 90,00, mas o valor é R$ 100,00.", nulo: true,
		},
		{
			nome: "itens que somam a mais que o valor",
			p:    &LancamentoParcelamentoInput{Itens: itensParcela("2026-03-15", "60.01", "2026-05-01", "40.00")}, d: dados{valor: dec("100.00"), vencimento: venc}, forma: formaTeste(12, 30),
			erro: "As parcelas somam R$ 100,01, mas o valor é R$ 100,00.", nulo: true,
		},
		{
			nome: "item com valor zero",
			p:    &LancamentoParcelamentoInput{Itens: itensParcela("2026-03-15", "100.00", "2026-05-01", "0.00")}, d: dados{valor: dec("100.00"), vencimento: venc}, forma: formaTeste(12, 30),
			erro: "O valor de cada parcela precisa ser maior que zero.", nulo: true,
		},
		{
			nome: "item com valor negativo que fecha a soma",
			p:    &LancamentoParcelamentoInput{Itens: itensParcela("2026-03-15", "110.00", "2026-05-01", "-10.00")}, d: dados{valor: dec("100.00"), vencimento: venc}, forma: formaTeste(12, 30),
			erro: "O valor de cada parcela precisa ser maior que zero.", nulo: true,
		},
		{
			nome: "mais parcelas que o máximo da forma",
			p:    &LancamentoParcelamentoInput{Quantidade: 4, IntervaloDias: 30}, d: dados{valor: dec("100.00"), vencimento: venc}, forma: formaTeste(3, 30),
			erro: "A forma Cartão aceita até 3 parcelas.", nulo: true,
		},
		{
			nome: "itens digitados também respeitam o máximo da forma",
			p:    &LancamentoParcelamentoInput{Itens: itensParcela("2026-03-15", "50.00", "2026-04-15", "30.00", "2026-05-15", "20.00")}, d: dados{valor: dec("100.00"), vencimento: venc}, forma: formaTeste(2, 30),
			erro: "A forma Cartão aceita até 2 parcelas.", nulo: true,
		},
		{
			nome: "exatamente o máximo da forma passa",
			p:    &LancamentoParcelamentoInput{Quantidade: 3, IntervaloDias: 30}, d: dados{valor: dec("30.00"), vencimento: venc}, forma: formaTeste(3, 30),
			venc: []string{"2026-03-10", "2026-04-09", "2026-05-09"}, valor: []string{"10.00", "10.00", "10.00"},
			desc: []string{"0.00", "0.00", "0.00"}, juros: []string{"0.00", "0.00", "0.00"},
		},
		{
			nome: "121 parcelas: o limite de 120 vale mesmo com a forma permitindo mais",
			p:    &LancamentoParcelamentoInput{Quantidade: 121, IntervaloDias: 1}, d: dados{valor: dec("1210.00"), vencimento: venc}, forma: formaTeste(200, 30),
			erro: "O máximo é 120 parcelas.", nulo: true,
		},
		{
			nome: "desconto de 10,00 em 3 parcelas: a soma dos descontos é 10,00 e nenhuma passa da parcela",
			p:    &LancamentoParcelamentoInput{Quantidade: 3, IntervaloDias: 30}, d: dados{valor: dec("100.00"), desconto: dec("10.00"), vencimento: venc}, forma: formaTeste(12, 30),
			venc: []string{"2026-03-10", "2026-04-09", "2026-05-09"}, valor: []string{"33.33", "33.33", "33.34"},
			desc: []string{"3.33", "3.33", "3.34"}, juros: []string{"0.00", "0.00", "0.00"},
		},
		{
			nome: "desconto igual à parcela: sem valor",
			p:    &LancamentoParcelamentoInput{Quantidade: 3, IntervaloDias: 30}, d: dados{valor: dec("30.00"), desconto: dec("30.00"), vencimento: venc}, forma: formaTeste(12, 30),
			erro: "O desconto deixaria uma parcela sem valor.", nulo: false,
		},
		{
			nome: "desconto maior que a parcela: sem valor",
			p:    &LancamentoParcelamentoInput{Quantidade: 2, IntervaloDias: 30}, d: dados{valor: dec("100.00"), desconto: dec("120.00"), vencimento: venc}, forma: formaTeste(12, 30),
			erro: "O desconto deixaria uma parcela sem valor.", nulo: false,
		},
		{
			nome: "desconto de um centavo a menos que a parcela passa",
			p:    &LancamentoParcelamentoInput{Quantidade: 3, IntervaloDias: 30}, d: dados{valor: dec("30.00"), desconto: dec("29.97"), vencimento: venc}, forma: formaTeste(12, 30),
			venc: []string{"2026-03-10", "2026-04-09", "2026-05-09"}, valor: []string{"10.00", "10.00", "10.00"},
			desc: []string{"9.99", "9.99", "9.99"}, juros: []string{"0.00", "0.00", "0.00"},
		},
		{
			nome: "juros de uma parcela cobrem o desconto dela",
			p:    &LancamentoParcelamentoInput{Quantidade: 2, IntervaloDias: 30}, d: dados{valor: dec("100.00"), desconto: dec("60.00"), juros: dec("20.00"), vencimento: venc}, forma: formaTeste(12, 30),
			venc: []string{"2026-03-10", "2026-04-09"}, valor: []string{"50.00", "50.00"},
			desc: []string{"30.00", "30.00"}, juros: []string{"10.00", "10.00"},
		},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := apperr.Fields{}
			out := montarParcelas(f, c.p, c.d, c.forma)
			if c.erro != "" {
				if f["parcelamento"] != c.erro {
					t.Fatalf("mensagem %q; esperava %q (campos: %v)", f["parcelamento"], c.erro, f)
				}
				if c.nulo && out != nil {
					t.Fatalf("com erro devolve nil, veio %d parcela(s)", len(out))
				}
				if !c.nulo && len(out) == 0 { // o erro do desconto sai depois de montar as parcelas; o f barra a gravação
					t.Fatal("o erro de desconto ainda devolve as parcelas calculadas")
				}
				return
			}
			if len(f) != 0 {
				t.Fatalf("erro inesperado: %v", f)
			}
			var venc, valor, desc, juros []string
			for _, p := range out {
				venc = append(venc, p.vencimento.Format(time.DateOnly))
				valor = append(valor, p.valor.StringFixed(2))
				desc = append(desc, p.desconto.StringFixed(2))
				juros = append(juros, p.juros.StringFixed(2))
			}
			for nome, par := range map[string][2][]string{"vencimentos": {venc, c.venc}, "valores": {valor, c.valor}, "descontos": {desc, c.desc}, "juros": {juros, c.juros}} {
				if strings.Join(par[0], "|") != strings.Join(par[1], "|") {
					t.Errorf("%s %v; esperava %v", nome, par[0], par[1])
				}
			}
			// O que vale para qualquer parcelamento: a soma bate com o lançamento e nenhuma parcela fica sem valor.
			somaV, somaD, somaJ := decimal.Zero, decimal.Zero, decimal.Zero
			for _, p := range out {
				somaV, somaD, somaJ = somaV.Add(p.valor), somaD.Add(p.desconto), somaJ.Add(p.juros)
				if p.valor.Add(p.juros).Sub(p.desconto).Sign() <= 0 {
					t.Errorf("parcela sem valor: %+v", p)
				}
			}
			if !somaV.Equal(c.d.valor) || !somaD.Equal(c.d.desconto) || !somaJ.Equal(c.d.juros) {
				t.Errorf("somas %s/%s/%s; esperava %s/%s/%s", somaV, somaD, somaJ, c.d.valor, c.d.desconto, c.d.juros)
			}
		})
	}
}

// Itens com data ilegível ou valor com mais de 2 casas: o erro é do campo do item e nada é devolvido.
func TestMontarParcelasItemInvalido(t *testing.T) {
	d := dados{valor: dec("100.00"), vencimento: diaBR(2026, 3, 10)}
	casos := []struct {
		nome, campo string
		nulo        bool // a data ilegível devolve nil; o valor com 3 casas ainda monta as parcelas (o f barra a gravação)
		p           *LancamentoParcelamentoInput
	}{
		{"data inválida", "parcelamento.itens[1].vencimento", true, &LancamentoParcelamentoInput{Itens: itensParcela("2026-03-15", "50.00", "15/05/2026", "50.00")}},
		{"data vazia", "parcelamento.itens[0].vencimento", true, &LancamentoParcelamentoInput{Itens: itensParcela("", "50.00", "2026-05-15", "50.00")}},
		{"valor com 3 casas", "parcelamento.itens[0].valor", false, &LancamentoParcelamentoInput{Itens: itensParcela("2026-03-15", "33.333", "2026-05-15", "66.667")}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := apperr.Fields{}
			out := montarParcelas(f, c.p, d, formaTeste(12, 30))
			if f[c.campo] == "" {
				t.Fatalf("faltou o erro de %s: %v", c.campo, f)
			}
			if c.nulo && out != nil {
				t.Fatalf("data ilegível devolve nil, veio %d parcela(s)", len(out))
			}
		})
	}
}

// 121 itens: o maxItems da API não vale aqui (o teste chama direto), então a guarda é o texto.CabeLista. Devolve a parcela única
// e deixa o erro no campo da lista, que barra a gravação.
func TestMontarParcelasListaLongaDemais(t *testing.T) {
	itens := make([]LancamentoParcelaInput, texto.MaxParcelas+1)
	for i := range itens {
		itens[i] = LancamentoParcelaInput{Vencimento: "2026-03-15", Valor: "1.00"}
	}
	d := dados{valor: dec("121.00"), vencimento: diaBR(2026, 3, 10)}
	f := apperr.Fields{}
	out := montarParcelas(f, &LancamentoParcelamentoInput{Itens: itens}, d, formaTeste(200, 30))
	if want := "A lista de parcelas passa de 120 itens."; f["parcelamento.itens"] != want {
		t.Fatalf("mensagem %q; esperava %q", f["parcelamento.itens"], want)
	}
	if len(out) != 1 || !out[0].valor.Equal(d.valor) || out[0].vencimento != d.vencimento {
		t.Fatalf("esperava a parcela única do lançamento, veio %+v", out)
	}
}

// 120 é o limite: passa, e cada parcela fica com a sua fração. Os 120 itens digitados também passam.
func TestMontarParcelasNoLimiteDe120(t *testing.T) {
	d := dados{valor: dec("1200.00"), vencimento: diaBR(2026, 3, 10)}
	f := apperr.Fields{}
	out := montarParcelas(f, &LancamentoParcelamentoInput{Quantidade: 120, IntervaloDias: 1}, d, formaTeste(120, 30))
	if len(f) != 0 || len(out) != 120 {
		t.Fatalf("120 parcelas: erro %v, %d parcelas", f, len(out))
	}
	if got := out[119].vencimento.Format(time.DateOnly); got != "2026-07-07" {
		t.Fatalf("a 120ª vence em %s; esperava 2026-07-07", got)
	}
	itens := make([]LancamentoParcelaInput, 120)
	for i := range itens {
		itens[i] = LancamentoParcelaInput{Vencimento: "2026-03-15", Valor: "10.00"}
	}
	f = apperr.Fields{}
	if out = montarParcelas(f, &LancamentoParcelamentoInput{Itens: itens}, d, formaTeste(120, 30)); len(f) != 0 || len(out) != 120 {
		t.Fatalf("120 itens: erro %v, %d parcelas", f, len(out))
	}
}

// A soma das parcelas é sempre o valor e a dos descontos (e dos juros) é sempre o do lançamento, para qualquer quantidade.
func TestMontarParcelasSomasBatem(t *testing.T) {
	for _, valor := range []string{"0.99", "1.00", "10.00", "99.99", "100.00", "1234.56", "100000.07"} {
		for n := 2; n <= 24; n++ {
			d := dados{valor: dec(valor), desconto: dec("0.01"), juros: dec("0.07"), vencimento: diaBR(2026, 3, 10)}
			f := apperr.Fields{}
			out := montarParcelas(f, &LancamentoParcelamentoInput{Quantidade: n, IntervaloDias: 30}, d, formaTeste(120, 30))
			if f["parcelamento"] != "" {
				continue // valor pequeno demais para tantas parcelas, coberto na tabela
			}
			if len(out) != n {
				t.Fatalf("%s em %d: %d parcelas", valor, n, len(out))
			}
			somaV, somaD, somaJ := decimal.Zero, decimal.Zero, decimal.Zero
			for i, p := range out {
				somaV, somaD, somaJ = somaV.Add(p.valor), somaD.Add(p.desconto), somaJ.Add(p.juros)
				if p.valor.IsNegative() || p.desconto.IsNegative() || p.juros.IsNegative() {
					t.Fatalf("%s em %d: parcela %d negativa: %+v", valor, n, i, p)
				}
			}
			if !somaV.Equal(d.valor) || !somaD.Equal(d.desconto) || !somaJ.Equal(d.juros) {
				t.Fatalf("%s em %d: somas %s/%s/%s", valor, n, somaV, somaD, somaJ)
			}
		}
	}
}

func TestIguais(t *testing.T) {
	for _, n := range []int{0, 1, 2, 7} {
		got := iguais(n)
		if len(got) != n {
			t.Fatalf("iguais(%d) tem %d pesos", n, len(got))
		}
		for _, p := range got {
			if !p.Equal(decimal.NewFromInt(1)) {
				t.Fatalf("iguais(%d): peso %s", n, p)
			}
		}
	}
}

// Divisão do centavo em duas parcelas: no parcelamento do financeiro o centavo que sobra fica na ÚLTIMA parcela (0,02 / 0,03).
// O recebível de cartão (num.RatearIgual) faz o contrário (0,03 / 0,02): o teste dele fixa o outro lado
// (adquirentes/rateio_test.go) e a diferença está em PENDENCIAS.md (TEST-105).
func TestRepartirIguaisCentavoSobraNaUltima(t *testing.T) {
	casos := []struct {
		total string
		n     int
		want  []string
	}{
		{"0.05", 2, []string{"0.02", "0.03"}},
		{"100.00", 3, []string{"33.33", "33.33", "33.34"}},
		{"0.01", 2, []string{"0.00", "0.01"}},
		{"0.02", 3, []string{"0.00", "0.00", "0.02"}},
		{"10.00", 4, []string{"2.50", "2.50", "2.50", "2.50"}},
	}
	for _, c := range casos {
		t.Run(fmt.Sprintf("%s em %d", c.total, c.n), func(t *testing.T) {
			got := textos(repartir(dec(c.total), iguais(c.n)))
			if strings.Join(got, "|") != strings.Join(c.want, "|") {
				t.Fatalf("%v; esperava %v", got, c.want)
			}
		})
	}
}

// ROB-130: a quantidade é recusada antes de alocar uma posição por parcela. Com a conferência depois, os números enormes daqui
// derrubavam o processo (makeslice ou falta de memória) em vez de devolver a mensagem.
func TestMontarParcelasQuantidadeEnorme(t *testing.T) {
	d := dados{valor: dec("100.00"), vencimento: diaBR(2026, 3, 10)}
	casos := []struct {
		n, maxForma int
		erro        string
	}{
		{121, 120, "A forma Cartão aceita até 120 parcelas."},
		{121, 200, "O máximo é 120 parcelas."},
		{1 << 40, 12, "A forma Cartão aceita até 12 parcelas."},
		{math.MaxInt, 200, "A forma Cartão aceita até 200 parcelas."},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		forma := formaTeste(c.maxForma, 30)
		forma.Nome = "Cartão"
		out := montarParcelas(f, &LancamentoParcelamentoInput{Quantidade: c.n}, d, forma)
		if out != nil || f["parcelamento"] != c.erro {
			t.Errorf("%d parcelas: mensagem %q (esperava %q), %d parcela(s)", c.n, f["parcelamento"], c.erro, len(out))
		}
	}
}

package devolucao

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

// linha serve aos dois lados: na venda, base = vendido; na compra, base = comprado e recebido limita o disponível.
type linha struct {
	ordem                              int
	nome                               string
	servico                            bool
	base, recebido, jaQtd, jaValor, li decimal.Decimal
}

// ---- cópia do laço antigo da venda (vendas/devolucoes.go, antes do DUP-185) ----

func (l linha) dispVenda() decimal.Decimal { return l.base.Sub(l.jaQtd) }
func (l linha) valorVendaAntigo(q decimal.Decimal) decimal.Decimal {
	resto := l.li.Sub(l.jaValor)
	if q.Equal(l.dispVenda()) {
		return resto
	}
	v := l.li.Mul(q).Div(l.base).Round(2)
	return decimal.Min(v, resto)
}

func laçoVendaAntigo(f apperr.Fields, itens []ItemDevolver, linhas []linha, casas *int32) ([]Escolha[linha], decimal.Decimal) {
	escolhas := []Escolha[linha]{}
	vistos := map[int]bool{}
	total := decimal.Zero
	for i, it := range itens {
		campo := fmt.Sprintf("itens.%d.", i)
		if it.Ordem < 1 || it.Ordem > len(linhas) {
			f.Add(campo+"ordem", "Esta linha não existe na venda.")
			continue
		}
		if vistos[it.Ordem] {
			f.Add(campo+"ordem", "Esta linha foi informada duas vezes.")
			continue
		}
		vistos[it.Ordem] = true
		l := linhas[it.Ordem-1]
		q := num.DecimalOperacional(f, campo+"quantidade", it.Quantidade)
		if casas != nil && !q.Equal(l.dispVenda()) && !q.Equal(q.Truncate(*casas)) {
			f.Add(campo+"quantidade", fmt.Sprintf("Informe um número com no máximo %d casas decimais.", *casas))
			continue
		}
		if !q.IsPositive() {
			f.Add(campo+"quantidade", "Informe uma quantidade maior que zero.")
			continue
		}
		if q.GreaterThan(l.dispVenda()) {
			f.Add(campo+"quantidade", fmt.Sprintf("%s: é possível devolver no máximo %s (vendido %s, já devolvido %s).", l.nome, l.dispVenda().String(), l.base.String(), l.jaQtd.String()))
			continue
		}
		v := l.valorVendaAntigo(q)
		escolhas = append(escolhas, Escolha[linha]{l, q, v})
		total = total.Add(v)
	}
	return escolhas, total
}

func regraVenda() Regra[linha] {
	return Regra[linha]{
		NaoExiste:  "Esta linha não existe na venda.",
		Disponivel: linha.dispVenda,
		Excede: func(l linha, _ decimal.Decimal) string {
			return fmt.Sprintf("%s: é possível devolver no máximo %s (vendido %s, já devolvido %s).", l.nome, l.dispVenda().String(), l.base.String(), l.jaQtd.String())
		},
		Valor: func(l linha, q decimal.Decimal) decimal.Decimal {
			return ValorProporcional(l.li, l.jaValor, l.base, q, q.Equal(l.dispVenda()))
		},
	}
}

// ---- cópia do laço antigo da compra (estoque/devolucoes_compra.go, antes do DUP-185) ----

func (l linha) dispCompra() decimal.Decimal { return l.recebido.Sub(l.jaQtd) }
func (l linha) valorCompraAntigo(q decimal.Decimal) decimal.Decimal {
	resto := l.li.Sub(l.jaValor)
	if q.Equal(l.base.Sub(l.jaQtd)) {
		return resto
	}
	return decimal.Min(l.li.Mul(q).Div(l.base).Round(2), resto)
}

func laçoCompraAntigo(f apperr.Fields, itens []ItemDevolver, linhas []linha, casas *int32, oculta bool) ([]Escolha[linha], decimal.Decimal) {
	escolhas := []Escolha[linha]{}
	vistos := map[int]bool{}
	total := decimal.Zero
	for i, it := range itens {
		campo := fmt.Sprintf("itens.%d.", i)
		if it.Ordem < 1 || it.Ordem > len(linhas) {
			f.Add(campo+"ordem", "Esta linha não existe na compra.")
			continue
		}
		if vistos[it.Ordem] {
			f.Add(campo+"ordem", "Esta linha foi informada duas vezes.")
			continue
		}
		vistos[it.Ordem] = true
		l := linhas[it.Ordem-1]
		q := num.DecimalOperacional(f, campo+"quantidade", it.Quantidade)
		if casas != nil && !q.Equal(l.dispCompra()) && !q.Equal(q.Truncate(*casas)) {
			f.Add(campo+"quantidade", fmt.Sprintf("Informe um número com no máximo %d casas decimais.", *casas))
			continue
		}
		if !q.IsPositive() {
			f.Add(campo+"quantidade", "Informe uma quantidade maior que zero.")
			continue
		}
		if l.servico {
			f.Add(campo+"ordem", fmt.Sprintf("%s é um serviço: não há mercadoria para devolver.", l.nome))
			continue
		}
		if q.GreaterThan(l.dispCompra()) {
			if l.recebido.Equal(l.base) {
				f.Add(campo+"quantidade", fmt.Sprintf("%s: é possível devolver no máximo %s (comprado %s, já devolvido %s).", l.nome, l.dispCompra().String(), l.base.String(), l.jaQtd.String()))
			} else {
				if oculta {
					f.Add(campo+"quantidade", fmt.Sprintf("%s: é possível devolver no máximo %s (o recebido, menos o já devolvido).", l.nome, l.dispCompra().String()))
				} else {
					f.Add(campo+"quantidade", fmt.Sprintf("%s: é possível devolver no máximo %s (comprado %s, recebido %s, já devolvido %s).", l.nome, l.dispCompra().String(), l.base.String(), l.recebido.String(), l.jaQtd.String()))
				}
			}
			continue
		}
		v := l.valorCompraAntigo(q)
		escolhas = append(escolhas, Escolha[linha]{l, q, v})
		total = total.Add(v)
	}
	return escolhas, total
}

func regraCompra(oculta bool) Regra[linha] {
	return Regra[linha]{
		NaoExiste:  "Esta linha não existe na compra.",
		Disponivel: linha.dispCompra,
		Recusa: func(l linha, _ decimal.Decimal) string {
			if l.servico {
				return fmt.Sprintf("%s é um serviço: não há mercadoria para devolver.", l.nome)
			}
			return ""
		},
		Excede: func(l linha, _ decimal.Decimal) string {
			switch {
			case l.recebido.Equal(l.base):
				return fmt.Sprintf("%s: é possível devolver no máximo %s (comprado %s, já devolvido %s).", l.nome, l.dispCompra().String(), l.base.String(), l.jaQtd.String())
			case oculta:
				return fmt.Sprintf("%s: é possível devolver no máximo %s (o recebido, menos o já devolvido).", l.nome, l.dispCompra().String())
			default:
				return fmt.Sprintf("%s: é possível devolver no máximo %s (comprado %s, recebido %s, já devolvido %s).", l.nome, l.dispCompra().String(), l.base.String(), l.recebido.String(), l.jaQtd.String())
			}
		},
		Valor: func(l linha, q decimal.Decimal) decimal.Decimal {
			return ValorProporcional(l.li, l.jaValor, l.base, q, q.Equal(l.base.Sub(l.jaQtd)))
		},
	}
}

// ---- tabela de entradas ----

func linhasTeste() []linha {
	return []linha{
		{1, "Caneta", false, d("3"), d("3"), d("0"), d("0"), d("10.00")},        // dízima: 10/3
		{2, "Caderno", false, d("3"), d("3"), d("1"), d("3.33"), d("10.00")},    // já devolveu 1, resto 6.67
		{3, "Consultoria", true, d("1"), d("1"), d("0"), d("0"), d("100.00")},   // serviço
		{4, "Resma", false, d("10"), d("4"), d("1"), d("0.99"), d("99.99")},     // só 4 chegaram (compra), 3 disponíveis
		{5, "Lápis", false, d("2.5"), d("2.5"), d("0"), d("0"), d("0.07")},      // valor pequeno, resíduo
		{6, "Esgotada", false, d("5"), d("5"), d("5"), d("50.00"), d("50.00")},  // nada disponível
		{7, "Fração", false, d("0.333"), d("0.333"), d("0"), d("0"), d("1.00")}, // 3 casas
		{8, "Grátis", false, d("4"), d("4"), d("0"), d("0"), d("0")},            // valor zero
		{9, "Já passou", false, d("3"), d("3"), d("2"), d("9.00"), d("10.00")},  // resto 1.00, q=1 fecha
	}
}

func TestEscolherLinhasIgualAoLaçoAntigo(t *testing.T) {
	linhas := linhasTeste()
	duas := int32(2)
	zero := int32(0)
	entradas := map[string][]ItemDevolver{
		"vazio":                 nil,
		"linha inexistente":     {{0, "1"}, {10, "1"}, {-1, "1"}, {99, "1"}},
		"repetida":              {{1, "1"}, {1, "1"}, {1, "abc"}},
		"inteira":               {{1, "3"}, {2, "2"}, {9, "1"}},
		"parcial com dízima":    {{1, "1"}, {1, "2"}, {2, "1"}, {5, "1"}},
		"casas a mais":          {{1, "1.234"}, {5, "0.5"}, {7, "0.333"}, {7, "0.3331"}},
		"zero e negativa":       {{1, "0"}, {2, "-1"}, {5, "0.00"}},
		"texto inválido":        {{1, "abc"}, {2, ""}, {5, "1,5"}, {8, "1e3"}},
		"acima do disponível":   {{1, "3.01"}, {2, "3"}, {4, "4"}, {5, "2.51"}},
		"serviço":               {{3, "1"}, {3, "0"}, {3, "2"}},
		"nada disponível":       {{6, "1"}, {6, "5"}},
		"disponível exato":      {{4, "3"}, {6, "0"}, {1, "3"}},
		"valor zero":            {{8, "1"}, {8, "4"}},
		"resto da linha":        {{2, "2"}, {9, "1"}, {5, "2.5"}},
		"mistura":               {{1, "1"}, {99, "1"}, {2, "3"}, {3, "1"}, {4, "5"}, {5, "0.1"}, {7, "0.5"}},
		"muitas casas na sobra": {{7, "0.333"}, {1, "3"}},
		"espaços":               {{1, " 1 "}, {2, "1 "}},
		"ponto final e vírgula": {{1, "1."}, {2, "1,0"}},
		"número grande":         {{1, "999999999999999999"}, {5, "0.0000000001"}},
	}
	for nome, itens := range entradas {
		for _, casas := range []*int32{nil, &duas, &zero} {
			rot := "sem limite"
			if casas != nil {
				rot = fmt.Sprintf("casas=%d", *casas)
			}
			t.Run("venda/"+nome+"/"+rot, func(t *testing.T) {
				fa, fn := apperr.Fields{}, apperr.Fields{}
				ea, ta := laçoVendaAntigo(fa, itens, linhas, casas)
				en, tn := EscolherLinhas(fn, itens, linhas, regraVenda(), casas)
				confere(t, fa, fn, ea, en, ta, tn)
			})
			for _, oculta := range []bool{false, true} {
				t.Run(fmt.Sprintf("compra/%s/%s/oculta=%v", nome, rot, oculta), func(t *testing.T) {
					fa, fn := apperr.Fields{}, apperr.Fields{}
					ea, ta := laçoCompraAntigo(fa, itens, linhas, casas, oculta)
					en, tn := EscolherLinhas(fn, itens, linhas, regraCompra(oculta), casas)
					confere(t, fa, fn, ea, en, ta, tn)
				})
			}
		}
	}
}

func confere(t *testing.T, fa, fn apperr.Fields, ea, en []Escolha[linha], ta, tn decimal.Decimal) {
	t.Helper()
	if !reflect.DeepEqual(map[string]string(fa), map[string]string(fn)) {
		t.Fatalf("erros diferentes:\nantigo %v\nnovo   %v", fa, fn)
	}
	if len(ea) != len(en) {
		t.Fatalf("escolhas: antigo %d, novo %d", len(ea), len(en))
	}
	for i := range ea {
		if ea[i].Linha.ordem != en[i].Linha.ordem || ea[i].Qtd.String() != en[i].Qtd.String() || ea[i].Valor.String() != en[i].Valor.String() {
			t.Fatalf("escolha %d: antigo %+v, novo %+v", i, ea[i], en[i])
		}
	}
	if ta.String() != tn.String() {
		t.Fatalf("total: antigo %s, novo %s", ta, tn)
	}
	if en == nil {
		t.Fatal("escolhas nunca é nil (o chamador faz range e len)")
	}
}

func TestValorProporcional(t *testing.T) {
	casos := []struct {
		liq, ja, tot, q string
		fecha           bool
		quer            string
	}{
		{"10.00", "0", "3", "1", false, "3.33"},
		{"10.00", "3.33", "3", "1", false, "3.33"},
		{"10.00", "6.66", "3", "1", true, "3.34"},  // a última leva o resíduo
		{"10.00", "9.99", "3", "2", false, "0.01"}, // nunca acima do que falta
		{"0.07", "0", "2.5", "1", false, "0.03"},   // 0,028 → 0,03
		{"0", "0", "4", "1", false, "0"},
		{"0.25", "0", "2", "1", false, "0.13"}, // meio arredonda para cima
	}
	for _, c := range casos {
		got := ValorProporcional(d(c.liq), d(c.ja), d(c.tot), d(c.q), c.fecha)
		if !got.Equal(d(c.quer)) {
			t.Errorf("ValorProporcional(%s,%s,%s,%s,%v) = %s, quer %s", c.liq, c.ja, c.tot, c.q, c.fecha, got, c.quer)
		}
	}
}

// ROB-123: linha sem unidades (total zero) não divide por zero; com total positivo nada mudou (casos acima).
func TestValorProporcionalTotalZero(t *testing.T) {
	casos := []struct {
		nome            string
		liq, ja, tot, q string
		fecha           bool
		quer            string
	}{
		{"total zero, não fecha", "10.00", "0", "0", "1", false, "0"},
		{"total zero, fecha a linha: sai o resto", "10.00", "3.00", "0", "1", true, "7.00"},
		{"total negativo, não fecha", "10.00", "0", "-1", "1", false, "0"},
		{"q acima do total, não fecha: limita no resto", "10.00", "0", "3", "5", false, "10.00"},
		{"resto menor que a proporção", "10.00", "9.99", "3", "2", false, "0.01"},
	}
	for _, c := range casos {
		got := ValorProporcional(d(c.liq), d(c.ja), d(c.tot), d(c.q), c.fecha)
		if !got.Equal(d(c.quer)) {
			t.Errorf("%s: ValorProporcional(%s,%s,%s,%s,%v) = %s, quer %s", c.nome, c.liq, c.ja, c.tot, c.q, c.fecha, got, c.quer)
		}
	}
}

func TestValorUnitario(t *testing.T) {
	casos := []struct{ liq, tot, quer string }{
		{"10.00", "3", "3.3333"},
		{"10.00", "4", "2.5"},
		{"0", "4", "0"},
		{"10.00", "0", "0"},  // quantidade que arredondou para 0,0000
		{"10.00", "-1", "0"}, // total inválido não vira valor negativo
		{"0.07", "2.5", "0.028"},
	}
	for _, c := range casos {
		if got := ValorUnitario(d(c.liq), d(c.tot)); !got.Equal(d(c.quer)) {
			t.Errorf("ValorUnitario(%s,%s) = %s, quer %s", c.liq, c.tot, got, c.quer)
		}
	}
}

// A soma das devoluções parciais fecha com o valor líquido da linha.
func TestSomaDasDevolucoesFechaALinha(t *testing.T) {
	liq, tot := d("10.00"), d("3")
	ja, jaQ := decimal.Zero, decimal.Zero
	soma := decimal.Zero
	for i := 0; i < 3; i++ {
		q := d("1")
		v := ValorProporcional(liq, ja, tot, q, q.Equal(tot.Sub(jaQ)))
		ja, jaQ, soma = ja.Add(v), jaQ.Add(q), soma.Add(v)
	}
	if !soma.Equal(liq) {
		t.Fatalf("soma %s, quer %s", soma, liq)
	}
}

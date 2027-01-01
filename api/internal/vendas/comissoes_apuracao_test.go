package vendas

import (
	"testing"

	"github.com/shopspring/decimal"
)

// ROB-140: a comissão «ao receber» quando a devolução abate contas a receber. Sem banco: venda de 31,20 (2 × 15,60) em duas
// parcelas, vendedor a 10 % (comissão da venda 3,12), valores calculados à mão.

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func baixaDe(v string) eventoComissao { return eventoComissao{valor: dec(v)} }

// devolucaoDe: a base e a comissão dos itens devolvidos e quanto a devolução abateu das contas a receber.
func devolucaoDe(base, com, abatido string) eventoComissao {
	return eventoComissao{base: dec(base), comissao: dec(com), abatido: dec(abatido), devolucao: &ComissaoDevolucao{}}
}

// passoComissao é um evento e o que se espera depois dele: o acumulado (base e comissão) e o que segue pendente.
type passoComissao struct {
	evento                             eventoComissao
	base, com, pendenteBase, pendenteC string
}

func conferirApuracao(t *testing.T, a apuracaoComissao, passos []passoComissao) {
	t.Helper()
	for i, p := range passos {
		a.aplicar(p.evento)
		falta := decimal.NewFromInt(1).Sub(a.fracao())
		got := [4]string{a.base.StringFixed(2), a.com.StringFixed(2), a.restanteBase.Mul(falta).StringFixed(2), a.restanteCom.Mul(falta).StringFixed(2)}
		if quer := [4]string{p.base, p.com, p.pendenteBase, p.pendenteC}; got != quer {
			t.Fatalf("passo %d: base, comissão e pendentes = %v, queria %v", i+1, got, quer)
		}
	}
}

func TestApuracaoComissaoAoReceberComDevolucao(t *testing.T) {
	// devolver 1 das 2 unidades tira 15,60 de base e 1,56 de comissão
	umaUnidade := devolucaoDe("15.60", "1.56", "15.60")
	casos := []struct {
		nome               string
		lancado, base, com string
		passos             []passoComissao
	}{
		{"TEST-114: devolve 1 (abate a 2ª parcela) e recebe a 1ª: fecha", "31.20", "31.20", "3.12", []passoComissao{
			{umaUnidade, "0.00", "0.00", "15.60", "1.56"},
			{baixaDe("15.60"), "15.60", "1.56", "0.00", "0.00"},
		}},
		{"recebe a 1ª e depois devolve: a devolução fecha a comissão, sem baixa nova", "31.20", "31.20", "3.12", []passoComissao{
			{baixaDe("15.60"), "15.60", "1.56", "15.60", "1.56"},
			{umaUnidade, "15.60", "1.56", "0.00", "0.00"},
		}},
		{"devolução depois de receber tudo: nada a abater, volta a comissão do item", "31.20", "31.20", "3.12", []passoComissao{
			{baixaDe("15.60"), "15.60", "1.56", "15.60", "1.56"},
			{baixaDe("15.60"), "31.20", "3.12", "0.00", "0.00"},
			{devolucaoDe("15.60", "1.56", "0"), "15.60", "1.56", "0.00", "0.00"},
		}},
		// 3 unidades (46,80) em 3 parcelas de 15,60: cada devolução tira uma parcela do que há a receber
		{"duas devoluções", "46.80", "46.80", "4.68", []passoComissao{
			{baixaDe("15.60"), "15.60", "1.56", "31.20", "3.12"},
			{umaUnidade, "15.60", "1.56", "15.60", "1.56"}, // 31,20 que restou × 15,60 ÷ 31,20
			{umaUnidade, "15.60", "1.56", "0.00", "0.00"},  // 15,60 que restou × 15,60 ÷ 15,60
		}},
		{"devolução total sem nada recebido", "31.20", "31.20", "3.12", []passoComissao{
			{devolucaoDe("31.20", "3.12", "31.20"), "0.00", "0.00", "0.00", "0.00"},
		}},
		{"devolução total com a 1ª parcela recebida (o dinheiro volta ao cliente)", "31.20", "31.20", "3.12", []passoComissao{
			{baixaDe("15.60"), "15.60", "1.56", "15.60", "1.56"},
			{devolucaoDe("31.20", "3.12", "15.60"), "0.00", "0.00", "0.00", "0.00"},
		}},
		// devolve 1,5 unidade: abate os 15,60 em aberto e volta 7,80 em dinheiro; o cliente fica com 7,80 pagos
		{"parte abatida e parte devolvida em dinheiro", "31.20", "31.20", "3.12", []passoComissao{
			{baixaDe("15.60"), "15.60", "1.56", "15.60", "1.56"},
			{devolucaoDe("23.40", "2.34", "15.60"), "7.80", "0.78", "0.00", "0.00"},
		}},
		// o item devolvido não dava comissão (0 %): o que o cliente ficou e pagou libera inteiro, e a comissão do evento é positiva
		{"devolve item sem comissão", "31.20", "31.20", "1.56", []passoComissao{
			{baixaDe("15.60"), "15.60", "0.78", "15.60", "0.78"},
			{devolucaoDe("15.60", "0", "15.60"), "15.60", "1.56", "0.00", "0.00"},
		}},
		{"abatido maior que as parcelas (juros na conta) com algo recebido", "31.20", "31.20", "3.12", []passoComissao{
			{baixaDe("15.60"), "15.60", "1.56", "15.60", "1.56"},
			{devolucaoDe("15.60", "1.56", "35.60"), "15.60", "1.56", "0.00", "0.00"},
		}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			conferirApuracao(t, novaApuracaoComissao(false, dec(c.lancado), dec(c.base), dec(c.com)), c.passos)
		})
	}
}

func TestApuracaoComissaoIntegralNaoDependeDoFinanceiro(t *testing.T) {
	a := novaApuracaoComissao(true, dec("31.20"), dec("31.20"), dec("3.12"))
	if a.base.StringFixed(2) != "31.20" || a.com.StringFixed(2) != "3.12" {
		t.Fatalf("integral nasce inteira: %s / %s", a.base, a.com)
	}
	for _, e := range []eventoComissao{baixaDe("15.60"), devolucaoDe("15.60", "1.56", "15.60")} {
		a.aplicar(e)
	}
	if a.base.StringFixed(2) != "15.60" || a.com.StringFixed(2) != "1.56" {
		t.Fatalf("integral depois da devolução: %s / %s", a.base, a.com)
	}
}

// Regra 11: sem abatimento a conta é a de antes do ROB-140, sem um centavo (nem uma casa) de diferença. A conta antiga somava a
// cada baixa «restante × variação da fração» e, na devolução, tirava «devolvido × fração».
func TestApuracaoComissaoSemAbatimentoIgualAContaAntiga(t *testing.T) {
	// devolução depois de recebido (abatido 0): o dinheiro volta ao cliente e as parcelas seguem as mesmas
	semAbater := devolucaoDe("10.00", "0.333", "0")
	sequencias := map[string]struct {
		lancado, base, com string
		eventos            []eventoComissao
	}{
		"três baixas com dízima":     {"100.00", "97.00", "3.395", []eventoComissao{baixaDe("33.33"), baixaDe("33.33"), baixaDe("33.34")}},
		"um terço":                   {"3.00", "3.00", "0.15", []eventoComissao{baixaDe("1.00"), baixaDe("1.00")}},
		"recebe a mais (juros)":      {"100.00", "90.00", "9.00", []eventoComissao{baixaDe("70.00"), baixaDe("70.00")}},
		"sem parcelas":               {"0", "50.00", "5.00", []eventoComissao{baixaDe("50.00")}},
		"devolução que não abate":    {"70.00", "70.00", "2.331", []eventoComissao{baixaDe("23.33"), semAbater, baixaDe("23.33"), semAbater, baixaDe("23.34")}},
		"devolução antes de receber": {"70.00", "70.00", "2.331", []eventoComissao{semAbater, baixaDe("70.00")}},
	}
	for nome, s := range sequencias {
		for _, integral := range []bool{false, true} {
			a := novaApuracaoComissao(integral, dec(s.lancado), dec(s.base), dec(s.com))
			base, com, recebido := decimal.Zero, decimal.Zero, decimal.Zero
			restanteBase, restanteCom := dec(s.base), dec(s.com)
			if integral {
				base, com = restanteBase, restanteCom
			}
			for i, e := range s.eventos {
				if e.devolucao == nil {
					antes := fracaoRecebida(dec(s.lancado), recebido)
					recebido = recebido.Add(e.valor)
					if !integral {
						fracao := fracaoRecebida(dec(s.lancado), recebido).Sub(antes)
						base, com = base.Add(restanteBase.Mul(fracao)), com.Add(restanteCom.Mul(fracao))
					}
				} else {
					restanteBase, restanteCom = restanteBase.Sub(e.base), restanteCom.Sub(e.comissao)
					fator := decimal.NewFromInt(1)
					if !integral {
						fator = fracaoRecebida(dec(s.lancado), recebido)
					}
					base, com = base.Sub(e.base.Mul(fator)), com.Sub(e.comissao.Mul(fator))
				}
				a.aplicar(e)
				if !a.base.Equal(base) || !a.com.Equal(com) || !a.fracao().Equal(fracaoRecebida(dec(s.lancado), recebido)) {
					t.Fatalf("%s (integral %v), evento %d: base %s e comissão %s, a conta antiga dava %s e %s", nome, integral, i+1, a.base, a.com, base, com)
				}
			}
		}
	}
}

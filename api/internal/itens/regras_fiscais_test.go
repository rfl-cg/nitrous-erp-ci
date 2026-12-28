package itens

import "testing"

func TestCFOPDeVenda(t *testing.T) {
	for _, c := range []string{"5101", "5102", "5103", "5115", "5117", "5123", "5125", "5129", "6107", "6108", "7101", "7102",
		"5401", "5402", "5403", "5405", "6404", "5651", "5656", "5667", "6667", " 5102 "} {
		if !CFOPDeVenda(c) {
			t.Errorf("%q é venda", c)
		}
	}
	for _, c := range []string{"", "510", "51020", "5.102", "1102", "2102", "1202", "1411", "3102", "4102",
		"5126", "5131", "5151", "5152", "6152", "5201", "5202", "6202", "5251", "5351", "5406", "5408", "5409", "5410", "5411", "5414", "5415",
		"5501", "5551", "5657", "5658", "5661", "5901", "5910", "5915", "5922", "5949", "6949"} {
		if CFOPDeVenda(c) {
			t.Errorf("%q não é venda", c)
		}
	}
}

func TestRegraDaNaturezaECFOP(t *testing.T) {
	geral := RegraFiscal{GrupoTributacao: "Geral", CFOPInterno: "5405"}
	balcao := RegraFiscal{GrupoTributacao: "Balcão", CFOPInterno: "5401", Natureza: " Venda balcão "}
	transf := RegraFiscal{GrupoTributacao: "Transf", CFOPInterno: "5409", Natureza: "Transferência entre lojas"}
	regras := []RegraFiscal{geral, balcao, transf}
	for natureza, grupo := range map[string]string{"Venda balcão": "Balcão", "  VENDA BALCÃO ": "Balcão", "transferência entre lojas": "Transf", "Outra": "Geral", "": "Geral"} {
		if r := RegraDaNatureza(regras, natureza); r == nil || r.GrupoTributacao != grupo {
			t.Errorf("natureza %q: %+v", natureza, r)
		}
	}
	if r := RegraDaNatureza([]RegraFiscal{transf}, "Venda balcão"); r != nil {
		t.Errorf("outra natureza: %+v", r)
	}
	vendas := []string{"Venda balcão"}
	for _, c := range []struct {
		regras []RegraFiscal
		grupo  string
	}{{regras, "Geral"}, {[]RegraFiscal{transf, balcao}, "Balcão"}, {[]RegraFiscal{transf}, ""}, {nil, ""}} {
		grupo := ""
		if r := RegraDeVenda(c.regras, vendas); r != nil {
			grupo = r.GrupoTributacao
		}
		if grupo != c.grupo {
			t.Errorf("RegraDeVenda(%+v) = %q, esperado %q", c.regras, grupo, c.grupo)
		}
	}
	for _, c := range []struct {
		regra                     RegraFiscal
		daRegra, daNatureza, quer string
	}{{geral, "5405", "5102", "5405"}, {geral, "6404", "6108", "6404"}, {geral, "5405", "5152", "5152"}, {geral, "5405", "1202", "1202"},
		{geral, "", "5102", "5102"}, {transf, "5409", "5152", "5409"}} {
		if got := CFOPDaRegra(c.regra, c.daRegra, c.daNatureza); got != c.quer {
			t.Errorf("CFOPDaRegra(%q, %q) = %q, esperado %q", c.daRegra, c.daNatureza, got, c.quer)
		}
	}
}

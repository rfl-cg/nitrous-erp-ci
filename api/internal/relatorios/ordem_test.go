package relatorios

import "testing"

// A ordem padrão pode ser uma coluna de custo: sem relatorios.custos.ver cai na primeira coluna visível que ordena.
func TestOrdemSQLPadraoOcultaCaiNaPrimeiraVisivel(t *testing.T) {
	d := &Def{Info: RelatorioInfo{OrdemPadrao: "valor", Colunas: colunasDe([]colunaDef{
		{"produto", "Produto", TipoTexto, "lower(produto)", true, false}, {"unidade", "Unidade", TipoTexto, "", false, false}, {"valor", "Valor", TipoDinheiro, "valor", true, true},
	})}}
	if o, err := ordemSQL(d, "", true); err != nil || o != "valor" {
		t.Errorf("com custos: %q %v", o, err)
	}
	if o, err := ordemSQL(d, "", false); err != nil || o != "lower(produto)" {
		t.Errorf("sem custos: %q %v", o, err)
	}
	if _, err := ordemSQL(d, "valor", false); err == nil {
		t.Errorf("ordenar explicitamente por custo sem permissão deve continuar recusado")
	}
}

package notasservico

import "testing"

// TestConsumoPessoal (ROB-134): só o CPF marca consumo pessoal na DPS. O CNPJ com 3 letras deixa 11 números e não é CPF.
func TestConsumoPessoal(t *testing.T) {
	for doc, quer := range map[string]bool{
		"52998224725":        true,
		"529.982.247-25":     true,
		"11222333000181":     false,
		"12AHD345000198":     false,
		"12.ABC.345/01DE-35": false,
		"":                   false,
	} {
		if got := consumoPessoal(&TomadorServico{Documento: doc}); got != quer {
			t.Errorf("%q: %v, quer %v", doc, got, quer)
		}
	}
	if consumoPessoal(nil) {
		t.Error("nota sem tomador não é consumo pessoal")
	}
}

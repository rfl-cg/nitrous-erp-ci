package br

import "testing"

// ROB-138: só a letra no meio do documento faz o CPF ser recusado; rótulo e texto solto continuam aceitos.
func TestCPFComLetra(t *testing.T) {
	for _, c := range []struct {
		in   string
		quer bool
	}{
		{"", false},
		{"isento", false},
		{"529.982.247-25", false},
		{"CPF: 529.982.247-25", false},
		{"cpf 529.982.247-25", false},
		{"CPF:529.982.247-25", false},
		{"meu CPF: 529.982.247-25", false},
		{"529.982.247-25 (meu)", false},
		{"nº 529.982.247-25", false},
		{"123.456.789-09a", false},
		{"12.AHD.345/0001-98", true},
		{"12.ahd.345/0001-98", true},
		{"CNPJ: 12.ABC.345/01DE-35", true},
		{"12.ABC.345/01DE-35 (matriz)", true},
		{"12 XYZ 345/0001-56", true},
		{"AB.CDE.345/0001-35", true},
		{"529.982.a47-25", true},
	} {
		if got := CPFComLetra(c.in); got != c.quer {
			t.Errorf("CPFComLetra(%q) = %v, queria %v", c.in, got, c.quer)
		}
	}
}

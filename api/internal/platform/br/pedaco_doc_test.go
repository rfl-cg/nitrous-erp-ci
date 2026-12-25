package br

import "testing"

// ROB-136/137: o texto de uma busca só se compara com o CPF/CNPJ quando é um pedaço de documento, com as letras do alfanumérico.
func TestPedacoDeDoc(t *testing.T) {
	for q, want := range map[string]string{
		"529.982.247-25":            "52998224725",
		"11.222.333/0001-81":        "11222333000181",
		"12.abc.345/01de-35":        "12ABC34501DE35",
		"12ABC":                     "12ABC",
		"222 333":                   "222333",
		"":                          "",
		"./-":                       "",
		"padaria":                   "",
		"zzz-nao-existe-6ab":        "",
		"zzz-nao-existe-0123456789": "",
		"loja nº 2":                 "",
		"123456789012345":           "",
	} {
		if got := PedacoDeDoc(q); got != want {
			t.Errorf("PedacoDeDoc(%q) = %q, esperado %q", q, got, want)
		}
	}
}

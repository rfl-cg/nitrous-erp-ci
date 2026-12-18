package cadastros

import "testing"

// ROB-137: no desempate da lista os números continuam valendo; documento com letras compara também com as letras.
func TestDocumentoDaBusca(t *testing.T) {
	for q, want := range map[string][2]string{ // números, pedaço com letras
		// sem letras: o mesmo de antes (os números do texto)
		"529.982.247-25":     {"52998224725", ""},
		"11.222.333/0001-81": {"11222333000181", ""},
		"0001-81":            {"000181", ""},
		"1234":               {"1234", ""},
		"(11) 98888-7777":    {"11988887777", ""},
		"Maria 1234":         {"1234", ""},
		"João 1234":          {"1234", ""},
		"padaria":            {"", ""},
		// com letras
		"12.abc.345/01de-35":       {"123450135", "12ABC34501DE35"},
		"CNPJ: 12.ABC.345/01DE-35": {"123450135", "12ABC34501DE35"},
		"01DE-35":                  {"0135", "01DE35"},
		"loja2024":                 {"2024", "LOJA2024"},
	} {
		if n, l := documentoDaBusca(q); n != want[0] || l != want[1] {
			t.Errorf("documentoDaBusca(%q) = %q, %q, esperado %q", q, n, l, want)
		}
	}
}

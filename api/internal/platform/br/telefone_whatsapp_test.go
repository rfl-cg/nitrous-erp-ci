package br

import "testing"

// NumeroWhatsApp é a regra única de marketing, cobrança e CRM de campo: DDD + número ganha o 55, com o 55 fica como está, o resto não serve.
func TestNumeroWhatsApp(t *testing.T) {
	casos := map[string]string{
		"(11) 98765-4321":   "5511987654321",
		"11 3456-7890":      "551134567890",
		"+55 11 98765-4321": "5511987654321",
		"55 11 3456-7890":   "551134567890",
		"0800 123 4567":     "5508001234567", // só o tamanho conta, como antes de a regra ser única
		"":                  "",
		"98765-4321":        "", // sem DDD
		"44 11 98765-4321":  "", // 13 dígitos que não começam por 55
		"(11) 3456-789":     "", // 9 dígitos
		"sem número":        "",
	}
	for in, quer := range casos {
		if got := NumeroWhatsApp(in); got != quer {
			t.Errorf("NumeroWhatsApp(%q) = %q, quer %q", in, got, quer)
		}
	}
}

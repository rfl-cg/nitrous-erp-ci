package iam

import "testing"

func TestChaveEmail(t *testing.T) {
	for entrada, want := range map[string]string{
		"Ana@Nitrous.test":        "ana@nitrous.test",
		" ana+loja@nitrous.test ": "ana@nitrous.test",
		"a.n.a@gmail.com":         "ana@gmail.com",
		"A.na+x@GoogleMail.com":   "ana@gmail.com",
		"a.na@empresa.com.br":     "a.na@empresa.com.br", // só o Gmail ignora pontos
		"+tag@nitrous.test":       "+tag@nitrous.test",   // sem parte antes do «+», não corta
		"sem-arroba":              "sem-arroba",
	} {
		if got := ChaveEmail(entrada); got != want {
			t.Errorf("ChaveEmail(%q) = %q; esperado %q", entrada, got, want)
		}
	}
}

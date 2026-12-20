package texto

import (
	"strings"
	"testing"
)

func TestEmailValido(t *testing.T) {
	longo := strings.Repeat("a", 255-len("@b.com")) + "@b.com"
	limite := longo[1:]
	casos := []struct {
		in   string
		quer bool
	}{
		{"a@b.com", true},
		{"A@B.COM", true},
		{"nome.sobrenome+tag@empresa.com.br", true},
		{limite, true}, // 254 bytes
		{"", false},
		{"Fulano <a@b.com>", false},
		{"<a@b.com>", false},
		{"a@b", false},
		{"a@.b", false},
		{"a@b.", false},
		{"a b@c.com", false},
		{" a@b.com", false},
		{"a@b.com\n", false},
		{"a@b.com\r\nBcc: x@y.com", false},
		{`"a b"@c.com`, false},
		{"a@b.com, c@d.com", false},
		{"a@b.com;c@d.com", false},
		{"semarroba.com", false},
		{longo, false}, // 255 bytes
	}
	for _, c := range casos {
		if got := EmailValido(c.in); got != c.quer {
			t.Errorf("EmailValido(%q) = %v, queria %v", c.in, got, c.quer)
		}
	}
	if len(longo) != 255 || len(limite) != 254 {
		t.Fatalf("tamanhos errados: %d, %d", len(longo), len(limite))
	}
}

func TestEnderecoEmail(t *testing.T) {
	casos := []struct {
		in, quer string
		ok       bool
	}{
		{"a@b.com", "a@b.com", true},
		{"  a@b.com \n", "a@b.com", true},
		{"Fulano <a@b.com>", "a@b.com", true},
		{"\"Fulano, Loja\" <vendas@loja.com.br>", "vendas@loja.com.br", true},
		{"<a@b.com>", "a@b.com", true},
		{"", "", false},
		{"Fulano <a@b>", "", false},
		{"a@b", "", false},
		{"a@b.com, c@d.com", "", false},
		{"lixo", "", false},
		{"Fulano <a@b.com>\r\nBcc: x@y.com", "", false},
	}
	for _, c := range casos {
		got, ok := EnderecoEmail(c.in)
		if got != c.quer || ok != c.ok {
			t.Errorf("EnderecoEmail(%q) = %q, %v; queria %q, %v", c.in, got, ok, c.quer, c.ok)
		}
	}
}

func TestNormalizarEmail(t *testing.T) {
	for in, quer := range map[string]string{" A@B.Com \n": "a@b.com", "x@y.com": "x@y.com", "  ": ""} {
		if got := NormalizarEmail(in); got != quer {
			t.Errorf("NormalizarEmail(%q) = %q, queria %q", in, got, quer)
		}
	}
}

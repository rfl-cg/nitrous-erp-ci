package br

import (
	"strings"
	"testing"
)

// Cada caso é o SQL escrito à mão que existia antes da DUP-37; o helper tem de gerar a mesma regra (as cópias de
// «coalesce(nullif(c,”), tel, ”)» equivalem à forma com nullif também no telefone: ” vira ” nos dois casos).
func TestSQLCelularOuTelefone(t *testing.T) {
	tab := []struct{ site, cel, tel, antigo string }{
		{"entregas/acompanhamento", "c.celular", "c.telefone", "coalesce(nullif(c.celular, ''), nullif(c.telefone, ''), '')"},
		{"estoque/espera", "c.celular", "c.telefone", "coalesce(nullif(c.celular, ''), nullif(c.telefone, ''), '')"},
		{"vendas/envio_mensagens", "celular", "telefone", "coalesce(nullif(celular, ''), nullif(telefone, ''), '')"},
		{"cobranca/lancamento", "p.celular", "p.telefone", "coalesce(nullif(p.celular, ''), nullif(p.telefone, ''), '')"},
		{"estoque/lotes_rastreio", "c.celular", "c.telefone", "coalesce(nullif(c.celular, ''), nullif(c.telefone, ''), '')"},
		{"marketing/render", "f.celular", "f.telefone", "coalesce(nullif(f.celular, ''), nullif(f.telefone, ''), '')"},
		{"portal/service", "celular", "telefone", "coalesce(nullif(celular, ''), nullif(telefone, ''), '')"},
	}
	for _, c := range tab {
		if got := SQLCelularOuTelefone(c.cel, c.tel); got != c.antigo {
			t.Errorf("%s: %q != %q", c.site, got, c.antigo)
		}
	}
}

func TestCelularOuTelefoneFunc(t *testing.T) {
	for _, c := range []struct{ cel, tel, want string }{
		{"", "", ""},
		{"", "1133334444", "1133334444"},
		{"   ", "1133334444", "1133334444"},
		{"11999998888", "", "11999998888"},
		{"11999998888", "1133334444", "11999998888"},
		{" 11999998888 ", "1133334444", "11999998888"},
	} {
		if got := CelularOuTelefoneFunc(strings.TrimSpace, c.cel, c.tel); got != c.want {
			t.Errorf("(%q,%q) = %q, quer %q", c.cel, c.tel, got, c.want)
		}
	}
}

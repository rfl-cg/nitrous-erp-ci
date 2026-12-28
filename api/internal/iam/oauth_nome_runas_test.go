package iam

import (
	"strings"
	"testing"
)

// TestNomeDoClienteOAuthContaCaracteres: o nome do cliente tem de 1 a 120 caracteres (ROB-118), não bytes.
func TestNomeDoClienteOAuthContaCaracteres(t *testing.T) {
	for _, c := range []struct {
		nome string
		ok   bool
	}{
		{strings.Repeat("ã", 120), true},
		{strings.Repeat("ã", 121), false},
		{strings.Repeat("a", 120), true},
		{strings.Repeat("a", 121), false},
		{"", false},
	} {
		got := metadadosClienteValidos(OAuthClient{Nome: c.nome, Redirects: []string{"https://exemplo.nitrous.test/cb"}})
		if got != c.ok {
			t.Errorf("nome com %d bytes: válido = %v, quer %v", len(c.nome), got, c.ok)
		}
	}
}

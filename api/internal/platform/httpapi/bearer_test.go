package httpapi

import "testing"

// TestBearerDoCabecalho: o esquema não diferencia maiúsculas (RFC 7235) e token vazio é recusado (DUP-247).
func TestBearerDoCabecalho(t *testing.T) {
	casos := []struct {
		nome, cab, token string
		ok               bool
	}{
		{"padrão", "Bearer x", "x", true},
		{"minúsculo", "bearer x", "x", true},
		{"maiúsculo", "BEARER x", "x", true},
		{"outro esquema", "Basic x", "", false},
		{"sem token", "Bearer", "", false},
		{"só espaço", "Bearer ", "", false},
		{"vários espaços sem token", "Bearer    ", "", false},
		{"vazio", "", "", false},
		{"token aparado", "Bearer  x ", "x", true},
		{"espaço no meio vai inteiro ao verificador", "Bearer a b", "a b", true},
		{"sem esquema", "x", "", false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			tok, ok := BearerDoCabecalho(c.cab)
			if tok != c.token || ok != c.ok {
				t.Fatalf("BearerDoCabecalho(%q) = (%q, %v), quer (%q, %v)", c.cab, tok, ok, c.token, c.ok)
			}
		})
	}
}

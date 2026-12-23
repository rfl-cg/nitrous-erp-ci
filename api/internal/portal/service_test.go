package portal

import (
	"testing"
	"time"
	"unicode/utf8"

	"nitrous/api/internal/platform/texto"
)

// TEST-20: as funções puras do portal, de perto e sem banco (molde de platform/texto/texto_test.go).

// DUP-78 + DUP-105: o destino por e-mail é o endereço que texto.EnderecoEmail devolve, mascarado como nas outras telas
// (texto.MascararEmail). Aqui, só o que é do portal: o nome na frente do endereço some e o acento da primeira letra não corta a runa ao meio
// (o resultado é UTF-8 válido; o Postgres recusaria o destino). A parte local entre aspas com «@» já não passa pelo EnderecoEmail.
func TestDestinoEmailMascarado(t *testing.T) {
	casos := []struct{ in, want string }{
		{"Cliente <cliente@nitrous.test>", "c•••@nitrous.test"},
		{"élida@nitrous.test", "é•••@nitrous.test"},
	}
	for _, c := range casos {
		end, ok := texto.EnderecoEmail(c.in)
		if !ok {
			t.Fatalf("EnderecoEmail(%q) recusou", c.in)
		}
		got := texto.MascararEmail(end)
		if got != c.want || !utf8.ValidString(got) {
			t.Errorf("destino de %q = %q, esperava %q (UTF-8 válido: o Postgres recusaria o destino)", c.in, got, c.want)
		}
	}
}

func TestSituacaoLink(t *testing.T) {
	agora := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	rev := agora.Add(-time.Hour)
	casos := []struct {
		nome   string
		rev    *time.Time
		expira time.Time
		want   string
	}{
		{"válido", nil, agora.Add(24 * time.Hour), "ativo"},
		{"válido por um nanossegundo", nil, agora.Add(time.Nanosecond), "ativo"},
		{"vence exatamente agora", nil, agora, "expirado"}, // na borda já não vale
		{"vencido", nil, agora.Add(-time.Nanosecond), "expirado"},
		{"revogado e ainda no prazo", &rev, agora.Add(24 * time.Hour), "revogado"},
		{"revogado e vencido: revogado manda", &rev, agora.Add(-24 * time.Hour), "revogado"},
	}
	for _, c := range casos {
		if got := situacaoLink(c.rev, c.expira, agora); got != c.want {
			t.Errorf("%s: situacaoLink=%q, esperava %q", c.nome, got, c.want)
		}
	}
}

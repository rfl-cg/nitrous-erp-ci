package iam

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"testing"

	"nitrous/api/internal/platform/token"
)

// TestComparacaoDeSegredoMesmaResposta (DUP-123): as entradas das comparações de iam (hash de chave e de token OAuth,
// PKCE, saída do Argon2) aceitas e recusadas são as mesmas que subtle.ConstantTimeCompare aceitava e recusava.
func TestComparacaoDeSegredoMesmaResposta(t *testing.T) {
	pkce := func(v string) string {
		h := sha256.Sum256([]byte(v))
		return base64.RawURLEncoding.EncodeToString(h[:])
	}
	casos := []struct{ nome, a, b string }{
		{"hash igual", sha("nk_abc_segredo"), sha("nk_abc_segredo")},
		{"hash de outra chave", sha("nk_abc_segredo"), sha("nk_abc_outro")},
		{"hash guardado vazio (ErrNoRows)", "", sha("nk_abc_segredo")},
		{"PKCE certo", pkce("verificador-de-43-caracteres-ou-mais-aaaaaaaaaa"), pkce("verificador-de-43-caracteres-ou-mais-aaaaaaaaaa")},
		{"PKCE errado", pkce("verificador-de-43-caracteres-ou-mais-aaaaaaaaaa"), pkce("outro-verificador-de-43-caracteres-ou-mais-bbbb")},
		{"saída Argon2 igual", string([]byte{0, 1, 255}), string([]byte{0, 1, 255})},
		{"saída Argon2 com byte diferente", string([]byte{0, 1, 255}), string([]byte{0, 1, 254})},
		{"dois vazios", "", ""},
	}
	for _, c := range casos {
		quer := subtle.ConstantTimeCompare([]byte(c.a), []byte(c.b)) == 1
		if got := token.Igual(c.a, c.b); got != quer {
			t.Errorf("%s: Igual=%v, ConstantTimeCompare=%v", c.nome, got, quer)
		}
	}
}

// TestConfereSenhaArgon2 (DUP-123): ConfereSenha (a comparação da saída do Argon2) aceita a senha certa e recusa a errada e
// o hash malformado, sem banco.
func TestConfereSenhaArgon2(t *testing.T) {
	h, err := HashSenha(t.Context(), "senha-de-teste-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		nome, hash, senha string
		quer              bool
	}{
		{"senha certa", h, "senha-de-teste-1", true},
		{"senha errada", h, "senha-de-teste-2", false},
		{"senha vazia", h, "", false},
		{"hash malformado", "$argon2id$x", "senha-de-teste-1", false},
	} {
		got, err := ConfereSenha(t.Context(), c.hash, c.senha)
		if err != nil || got != c.quer {
			t.Errorf("%s: ok=%v err=%v, quer %v", c.nome, got, err, c.quer)
		}
	}
}

// TestConfereSenhaHashSemDigestRecusaTudo (DUP-123, decisão do orquestrador): um hash com a parte do digest vazia não deixa
// passar nenhuma senha, nem a vazia. Antes a comparação de dois vazios dava verdadeiro.
func TestConfereSenhaHashSemDigestRecusaTudo(t *testing.T) {
	salt := base64.RawStdEncoding.EncodeToString(token.Bytes(16))
	vazio := "$argon2id$v=19$m=19456,t=2,p=1$" + salt + "$"
	for _, senha := range []string{"", "qualquer-senha", "senha-de-teste-1"} {
		got, err := ConfereSenha(t.Context(), vazio, senha)
		if err != nil || got {
			t.Errorf("senha %q com hash sem digest: ok=%v err=%v, quer recusar", senha, got, err)
		}
	}
}

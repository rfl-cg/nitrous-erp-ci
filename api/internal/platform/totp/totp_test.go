package totp

import (
	"strings"
	"testing"
	"time"
)

// Vetores da RFC 6238 (Apêndice B), SHA-1, segredo ASCII "12345678901234567890"; os códigos de 8 dígitos reduzidos a 6.
func TestCodigoVetoresRFC6238(t *testing.T) {
	segredo := b32.EncodeToString([]byte("12345678901234567890"))
	casos := []struct {
		unix int64
		want string
	}{{59, "287082"}, {1111111109, "081804"}, {1111111111, "050471"}, {1234567890, "005924"}, {2000000000, "279037"}, {20000000000, "353130"}}
	for _, c := range casos {
		got, err := Codigo(segredo, PassoDe(time.Unix(c.unix, 0)))
		if err != nil || got != c.want {
			t.Errorf("t=%d: %q (%v), esperava %q", c.unix, got, err, c.want)
		}
	}
}

func TestConferirJanelaEUsoUnico(t *testing.T) {
	seg, err := NovoSegredo()
	if err != nil {
		t.Fatal(err)
	}
	agora := time.Unix(1_700_000_000, 0)
	p := PassoDe(agora)
	for _, d := range []int64{-1, 0, 1} {
		c, _ := Codigo(seg, p+d)
		if got, ok := Conferir(seg, c, agora); !ok || got != p+d {
			t.Errorf("desvio %d: ok=%v passo=%d", d, ok, got)
		}
	}
	longe, _ := Codigo(seg, p+3)
	if _, ok := Conferir(seg, longe, agora); ok {
		t.Error("um código de 3 passos adiante não deveria valer")
	}
	for _, ruim := range []string{"", "12345", "abcdef", "1234567"} {
		if _, ok := Conferir(seg, ruim, agora); ok {
			t.Errorf("%q não deveria valer", ruim)
		}
	}
	// o segredo digitado com espaços e minúsculas vale igual
	c, _ := Codigo(seg, p)
	if _, ok := Conferir(strings.ToLower(Formatar(seg)), c, agora); !ok {
		t.Error("o segredo formatado deveria valer")
	}
}

func TestURI(t *testing.T) {
	u := URI("Nitrous", "ana@nitrous.test", "JBSWY3DPEHPK3PXP")
	if !strings.HasPrefix(u, "otpauth://totp/Nitrous:ana@nitrous.test?") && !strings.HasPrefix(u, "otpauth://totp/Nitrous:ana%40nitrous.test?") {
		t.Fatalf("URI inesperada: %s", u)
	}
	if !strings.Contains(u, "secret=JBSWY3DPEHPK3PXP") || !strings.Contains(u, "issuer=Nitrous") {
		t.Fatalf("URI sem os parâmetros: %s", u)
	}
}

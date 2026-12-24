package token

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"testing"
)

func TestNovo(t *testing.T) {
	re := regexp.MustCompile(`^[a-z2-7]{26}$`) // 128 bits em base32 minúsculo, sem «=»
	vistos := map[string]bool{}
	for i := 0; i < 200; i++ {
		tk := Novo()
		if !re.MatchString(tk) {
			t.Fatalf("formato inesperado: %q", tk)
		}
		if vistos[tk] {
			t.Fatalf("token repetido: %q", tk)
		}
		vistos[tk] = true
	}
}

// Funções antigas, copiadas como estavam, para provar que o hash guardado no banco continua o mesmo.
func shaAntigo(s string) string       { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func hashBytesAntigo(n string) []byte { h := sha256.Sum256([]byte(n)); return h[:] }

func TestHashHex(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"},
		{"abc", "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"},
	} {
		if got := HashHex(c.in); got != c.want {
			t.Errorf("HashHex(%q) = %s", c.in, got)
		}
		if hex.EncodeToString(Hash(c.in)) != c.want {
			t.Errorf("Hash(%q) difere", c.in)
		}
	}
	for _, s := range []string{"", "abc", "tok-ção", strings.Repeat("x", 500), URL(32), Hex(24)} {
		if HashHex(s) != shaAntigo(s) || !bytes.Equal(Hash(s), hashBytesAntigo(s)) {
			t.Errorf("hash difere da função antiga para %q", s)
		}
		// seguranca/service.go hash16: 8 primeiros bytes = 16 primeiros caracteres hex.
		h := sha256.Sum256([]byte(s))
		if HashHex(s)[:16] != hex.EncodeToString(h[:8]) {
			t.Errorf("prefixo de 16 difere para %q", s)
		}
	}
}

func TestFormatos(t *testing.T) {
	cases := []struct {
		nome string
		got  string
		re   string
	}{
		{"URL(16)", URL(16), `^[A-Za-z0-9_-]{22}$`},
		{"URL(24)", URL(24), `^[A-Za-z0-9_-]{32}$`},
		{"URL(32)", URL(32), `^[A-Za-z0-9_-]{43}$`},
		{"Hex(8)", Hex(8), `^[0-9a-f]{16}$`},
		{"Hex(12)", Hex(12), `^[0-9a-f]{24}$`},
		{"Hex(32)", Hex(32), `^[0-9a-f]{64}$`},
		{"Codigo vale", Codigo(8, "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"), `^[2-9A-HJ-NP-Z]{8}$`},
		{"Codigo recuperação", Codigo(8, "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"), `^[A-HJ-NP-Z2-9]{8}$`},
		{"Codigo numérico de 6 dígitos (e-mail e celular)", Codigo(6, "0123456789"), `^[0-9]{6}$`},
		{"Codigo numérico de 8 dígitos (cNF)", Codigo(8, "0123456789"), `^[0-9]{8}$`},
	}
	for _, c := range cases {
		if !regexp.MustCompile(c.re).MatchString(c.got) {
			t.Errorf("%s: %q fora do formato", c.nome, c.got)
		}
	}
	if len(Bytes(5)) != 5 || len(Codigo(0, "ab")) != 0 {
		t.Error("tamanhos")
	}
}

func TestCodigoUniforme(t *testing.T) {
	const alf = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	const n = 64000
	cont := map[rune]int{}
	for _, r := range Codigo(n, alf) {
		cont[r]++
	}
	if len(cont) != len(alf) {
		t.Fatalf("símbolos vistos: %d", len(cont))
	}
	esp := float64(n) / float64(len(alf))
	var chi float64
	for _, r := range alf {
		d := float64(cont[r]) - esp
		chi += d * d / esp
	}
	// 31 graus de liberdade: p=0,0001 em ~65; limite frouxo de 100 não falha por acaso.
	if chi > 100 {
		t.Errorf("chi-quadrado alto: %.1f", chi)
	}
	// alfabeto que não divide 256 (viés clássico do módulo): 10 símbolos.
	cont = map[rune]int{}
	for _, r := range Codigo(n, "0123456789") {
		cont[r]++
	}
	esp = float64(n) / 10
	chi = 0
	for _, r := range "0123456789" {
		d := float64(cont[r]) - esp
		chi += d * d / esp
	}
	if chi > 50 { // 9 gl
		t.Errorf("chi-quadrado alto (10 símbolos): %.1f", chi)
	}
}

// TestIgual: os mesmos 4 casos do antigo conector.IgualSeguro (DUP-118), mais os dois vazios.
func TestIgual(t *testing.T) {
	casos := []struct {
		a, b string
		quer bool
	}{
		{"abc", "abc", true},   // iguais
		{"abc", "abd", false},  // diferentes
		{"abc", "abcd", false}, // tamanhos diferentes
		{"", "x", false},       // vazio contra texto
		{"x", "", false},
		{"", "", true}, // quem chama recusa o segredo configurado vazio antes de comparar
	}
	for _, c := range casos {
		if got := Igual(c.a, c.b); got != c.quer {
			t.Errorf("Igual(%q, %q) = %v, quer %v", c.a, c.b, got, c.quer)
		}
	}
}

package idempotencia

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

func TestValidarChave(t *testing.T) {
	casos := []struct {
		nome  string
		chave string
		ok    bool
	}{
		{"um caractere", "a", true},
		{"uuid", "3f2b8c1e-9d4a-4c7e-8b21-5a6f0e9d1c33", true},
		{"64 caracteres", strings.Repeat("a", 64), true},
		{"simbolos visiveis", "!~#$%&'()*+,-./:;<=>?@[]^_`{|}", true},
		{"vazio", "", false},
		{"65 caracteres", strings.Repeat("a", 65), false},
		{"espaco no meio", "a b", false},
		{"espaco no fim", "abc ", false},
		{"tab", "a\tb", false},
		{"quebra de linha no fim", "abc\n", false},
		{"acento", "chavé", false},
		{"nul", "a\x00b", false},
		{"delete", "a\x7fb", false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			err := ValidarChave(c.chave)
			if c.ok != (err == nil) {
				t.Fatalf("ValidarChave(%q) = %v, esperava ok=%v", c.chave, err, c.ok)
			}
			if err != nil {
				if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindInvalid {
					t.Fatalf("esperava erro de domínio inválido, veio %v", err)
				}
			}
		})
	}
}

func TestHashJSON(t *testing.T) {
	hash := func(t *testing.T, s string) string {
		t.Helper()
		h, err := HashJSON([]byte(s))
		if err != nil {
			t.Fatalf("HashJSON(%q): %v", s, err)
		}
		if len(h) != 64 {
			t.Fatalf("hash com %d caracteres", len(h))
		}
		return h
	}
	iguais := [][2]string{
		{`{"a":1,"b":[1,2],"c":{"x":true,"y":null}}`, "{ \"c\" : {\"y\":null, \"x\":true},\n\"b\":[1, 2], \"a\": 1 }"},
		{`[1,2,3]`, " [ 1 , 2 , 3 ] "},
		{`"texto"`, ` "texto" `},
		{`{"n":1.50}`, `{ "n" : 1.50 }`},
		{`{"a":1}`, `{"a":1,"codigo_gerente":"7070"}`}, // o código autoriza o pedido e não o muda
	}
	for _, p := range iguais {
		if hash(t, p[0]) != hash(t, p[1]) {
			t.Errorf("deveria ser o mesmo hash: %q e %q", p[0], p[1])
		}
	}
	diferentes := [][2]string{
		{`[1,2,3]`, `[3,2,1]`},
		{`{"a":1}`, `{"a":2}`},
		{`{"a":1}`, `{"A":1}`},
		{`{"a":1}`, `{"a":"1"}`},
	}
	for _, p := range diferentes {
		if hash(t, p[0]) == hash(t, p[1]) {
			t.Errorf("deveria ser hash diferente: %q e %q", p[0], p[1])
		}
	}

	t.Run("nao e JSON entra como veio", func(t *testing.T) {
		a, b := hash(t, `nao e json`), hash(t, `nao e json `)
		if a == b {
			t.Fatal("corpo que não é JSON deve ser hasheado byte a byte")
		}
		if hash(t, ``) == "" {
			t.Fatal("corpo vazio deve ter hash")
		}
	})
	t.Run("lixo depois do valor entra como veio", func(t *testing.T) {
		if hash(t, `{"a":1} x`) == hash(t, `{"a":1}`) {
			t.Fatal("lixo depois do valor não pode ser ignorado")
		}
		if hash(t, `{"a":1}{"a":1}`) == hash(t, `{"a":1}`) {
			t.Fatal("dois valores não são o mesmo corpo que um")
		}
	})

	repetidos := []string{
		`{"a":1,"a":2}`,
		`{"a":1,"A":2}`,
		`{"k":1,"K":2}`,
		`{"x":{"b":1,"B":1}}`,
		`[{"a":1,"a":1}]`,
		`{"s":"ß","ẞ":1,"ß":2}`,
		`{"k":1,"\u212a":2}`,
		`{"a":1,"\u0061":2}`,
	}
	for _, s := range repetidos {
		t.Run("repetido "+s, func(t *testing.T) {
			_, err := HashJSON([]byte(s))
			if err == nil {
				t.Fatal("esperava erro de membro repetido")
			}
			if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindInvalid {
				t.Fatalf("esperava erro de domínio inválido, veio %v", err)
			}
		})
	}
	naoRepetidos := []string{
		`{"a":{"a":1},"b":{"a":1}}`,
		`{"a":1,"b":1}`,
		`[{"a":1},{"a":2}]`,
	}
	for _, s := range naoRepetidos {
		if _, err := HashJSON([]byte(s)); err != nil {
			t.Errorf("HashJSON(%q) não devia falhar: %v", s, err)
		}
	}
}

func FuzzHashJSON(f *testing.F) {
	f.Add([]byte(`{"a":1,"b":[1,2],"c":{"x":true}}`), "um", "dois")
	f.Add([]byte(`{"a":1,"A":2}`), "", "x")
	f.Add([]byte(`[1,2,3]`), "\u212a", "k")
	f.Add([]byte(`nao e json`), "ß", "ẞ")
	f.Add([]byte(`{"a":1} x`), "a", "a")
	f.Add([]byte(``), "", "")
	f.Fuzz(func(t *testing.T, corpo []byte, v1, v2 string) {
		if len(corpo) > 4096 || len(v1) > 256 || len(v2) > 256 {
			return
		}
		// Qualquer corpo: sem pânico e determinístico.
		h1, err1 := HashJSON(corpo)
		h2, err2 := HashJSON(corpo)
		if (err1 == nil) != (err2 == nil) || h1 != h2 {
			t.Fatal("HashJSON não é determinístico")
		}
		if err1 == nil && len(h1) != 64 {
			t.Fatalf("hash com tamanho %d", len(h1))
		}
		// Mesmos membros em outra ordem e com outros espaços: mesmo hash.
		q1, _ := json.Marshal(v1)
		q2, _ := json.Marshal(v2)
		ab := fmt.Sprintf(`{"alfa":%s,"beta":%s}`, q1, q2)
		ba := fmt.Sprintf("{ \"beta\" : %s ,\n \"alfa\":%s }", q2, q1)
		ha, err := HashJSON([]byte(ab))
		if err != nil {
			t.Fatal(err)
		}
		hb, err := HashJSON([]byte(ba))
		if err != nil {
			t.Fatal(err)
		}
		if ha != hb {
			t.Fatalf("reordenar membros mudou o hash: %s e %s", ab, ba)
		}
	})
}

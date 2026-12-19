package conector

import (
	"encoding/json"
	"testing"
)

// DUP-237: IDFlex é o leitor único do id que os canais mandam ora como número, ora como texto (Mercado Livre, Shopee, Shopify,
// Nuvemshop e Tray). O número fica como veio; o texto perde os espaços das pontas; objeto e lista são erro.
func TestIDFlexUnmarshal(t *testing.T) {
	casos := []struct {
		nome, bruto, quer string
		erro              bool
	}{
		{"inteiro", "123", "123", false},
		{"negativo", "-5", "-5", false},
		{"zero a esquerda mantém o zero", "0012", "0012", false},
		{"acima de 2^53 mantém todos os dígitos", "9007199254740993", "9007199254740993", false},
		{"decimal", "12.50", "12.50", false},
		{"expoente", "1e3", "1e3", false},
		{"booleano", "true", "true", false},
		{"espaços em volta do número", " 42 ", "42", false},
		{"texto", `"abc"`, "abc", false},
		{"texto com escape", `"é"`, "é", false},
		{"texto numérico mantém o zero", `"007"`, "007", false},
		{"texto vazio", `""`, "", false},
		{"texto sem os espaços das pontas", `" 42 "`, "42", false},
		{"texto só com espaços", `"   "`, "", false},
		{"texto quebrado", `"abc`, "", true},
		{"null", "null", "", false},
		{"vazio", "", "", false},
		{"só espaços", "  ", "", false},
		{"objeto vazio", "{}", "", true},
		{"lista vazia", "[]", "", true},
		{"objeto com conteúdo", `{"a":1}`, "", true},
		{"lista com conteúdo", `[1,2]`, "", true},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			var id IDFlex
			err := id.UnmarshalJSON([]byte(c.bruto))
			if (err != nil) != c.erro || string(id) != c.quer {
				t.Fatalf("UnmarshalJSON(%q) = %q, %v; quer %q (erro %v)", c.bruto, id, err, c.quer, c.erro)
			}
		})
	}
}

// Pela estrutura, como os canais o usam: campo ausente, número, texto, null, e o erro de objeto e lista.
func TestIDFlexEmEstrutura(t *testing.T) {
	var s struct{ A, B, C, D IDFlex }
	if err := json.Unmarshal([]byte(`{"A":9007199254740993,"B":" x ","D":null}`), &s); err != nil || s.A != "9007199254740993" || s.B != "x" || s.C != "" || s.D != "" {
		t.Fatalf("estrutura: %+v %v", s, err)
	}
	for _, ruim := range []string{`{"A":0012}`, `{"A":{}}`, `{"A":[]}`} {
		if err := json.Unmarshal([]byte(ruim), &s); err == nil {
			t.Fatalf("%s deveria dar erro", ruim)
		}
	}
}

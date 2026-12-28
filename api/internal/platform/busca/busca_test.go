package busca

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestTermosLimitaConsulta(t *testing.T) {
	got := Termos("a b c d e f g h i j k")
	if len(got) != MaxPalavras {
		t.Fatalf("palavras: %d", len(got))
	}
	got = Termos(strings.Repeat("ã", 200) + " x")
	if len(got) != 2 || len([]rune(got[0])) != MaxTamanhoPalavra {
		t.Fatalf("tamanho: %v", got)
	}
}

func TestNormTiraTodosOsAcentosDoBanco(t *testing.T) {
	if got := Norm("Pò Zoë ÌÏ ùû"); got != "po zoe ii uu" {
		t.Fatalf("Norm = %q", got)
	}
}

// DUP-20: Norm tem que casar com app_norm do banco (migration 0380: translate dessas 48 letras + lower). As listas do Go são
// lidas da migration, então um desvio entre as duas reprova aqui.
func TestNormCasaComAppNormDaMigration(t *testing.T) {
	b, err := os.ReadFile("../../../migrations/0380_busca_motor.sql")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`translate\(t,\s*'([^']+)',\s*'([^']+)'\)`).FindStringSubmatch(string(b))
	if m == nil {
		t.Fatal("translate de app_norm não achado na migration")
	}
	if m[1] != AcentosDe || m[2] != AcentosPara {
		t.Fatalf("AcentosDe/AcentosPara diferem do app_norm da migration:\n%s\n%s", m[1], m[2])
	}
	de, para := []rune(m[1]), []rune(m[2])
	for i := range de {
		want := strings.ToLower(string(para[i]))
		if got := Norm(string(de[i])); got != want {
			t.Errorf("Norm(%q) = %q, app_norm daria %q", de[i], got, want)
		}
	}
}

// SEG-12: %, _ e \ digitados são texto, não curinga do LIKE.
func TestPalavraEscapaCuringa(t *testing.T) {
	for termo, quer := range map[string]string{"50%": `%50\%%`, "a_b": `%a\_b%`, `a\b`: `%a\\b%`, "%%%%": `%\%\%\%\%%`, "arroz": "%arroz%"} {
		_, args := Palavra("busca", termo, false, nil)
		if got := args[0].(string); got != quer {
			t.Errorf("Palavra(%q) = %q, quer %q", termo, got, quer)
		}
		if got := Contem(termo); got != quer {
			t.Errorf("Contem(%q) = %q, quer %q", termo, got, quer)
		}
	}
	_, args := Rank("busca", "", []string{"a_b"}, nil)
	if args[0] != `a\_b%` || args[2] != `% a\_b%` {
		t.Errorf("Rank sem escape: %v", args)
	}
}

// Literal é o que deixa um resultado só ser escolhido sem perguntar: parte do nome, sem acento, e códigos; nunca som ou erro.
func TestLiteralSoOQueFoiEscrito(t *testing.T) {
	campos := []string{"Cera Líquida Incolor", "A-10", "7891234567890"}
	for _, q := range []string{"cera", "CERA LIQ", "liquida cera", "a-10", "7891234567890", "cera 500"} {
		if !Literal(q, campos...) {
			t.Errorf("%q deveria contar como escrito", q)
		}
	}
	for _, q := range []string{"", "   ", "serra", "sera", "cera serra", "incolr"} {
		if Literal(q, campos...) {
			t.Errorf("%q não foi escrito", q)
		}
	}
}

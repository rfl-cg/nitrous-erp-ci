package itens

import (
	"reflect"
	"strings"
	"testing"
)

// TEST-122: o filtro da busca de itens. O texto cru do código exato é sempre o $1 (quem chama o põe em args antes); as palavras do
// índice `busca` entram a partir do $2.
func TestFiltroBuscaTolerante(t *testing.T) {
	const exato = "(i.codigo = $1 OR i.codigo_barras = $1 OR EXISTS (SELECT 1 FROM item_embalagens eb WHERE eb.item_id = i.id AND eb.codigo_barras = $1)"
	casos := []struct {
		nome      string
		texto     string
		modo      string
		fuzzy     bool
		args      []any
		sql       string
		argsFinal []any
	}{
		{"texto vazio", "", BuscaQualquer, false, []any{""}, exato + ")", []any{""}},
		{"só espaços", "   ", BuscaTodas, true, []any{"   "}, exato + ")", []any{"   "}},
		{"uma palavra", "Arroz", BuscaQualquer, false, []any{"Arroz"}, exato + " OR (i.busca LIKE $2))", []any{"Arroz", "%arroz%"}},
		{"uma palavra com acento e maiúscula", "AÇÚCAR", BuscaTodas, false, []any{"AÇÚCAR"}, exato + " OR (i.busca LIKE $2))", []any{"AÇÚCAR", "%acucar%"}},
		{"várias, todas", "arroz  integral 5kg", BuscaTodas, false, []any{"x"},
			exato + " OR (i.busca LIKE $2 AND i.busca LIKE $3 AND i.busca LIKE $4))", []any{"x", "%arroz%", "%integral%", "%5kg%"}},
		{"várias, qualquer", "arroz integral", BuscaQualquer, false, []any{"x"},
			exato + " OR (i.busca LIKE $2 OR i.busca LIKE $3))", []any{"x", "%arroz%", "%integral%"}},
		{"modo vazio é qualquer", "arroz integral", "", false, []any{"x"},
			exato + " OR (i.busca LIKE $2 OR i.busca LIKE $3))", []any{"x", "%arroz%", "%integral%"}},
		{"modo desconhecido é qualquer", "arroz integral", "xyz", false, []any{"x"},
			exato + " OR (i.busca LIKE $2 OR i.busca LIKE $3))", []any{"x", "%arroz%", "%integral%"}},
		{"fuzzy: palavra de letras ganha a rodada tolerante (limiar de 5 letras)", "arroz", BuscaTodas, true, []any{"arroz"},
			exato + " OR ((i.busca LIKE $2 OR ($3::text <% i.busca AND word_similarity($3::text, i.busca) >= 0.45))))", []any{"arroz", "%arroz%", "arroz"}},
		{"fuzzy: número e palavra curta ficam exatos", "12 ab", BuscaTodas, true, []any{"12 ab"},
			exato + " OR (i.busca LIKE $2 AND i.busca LIKE $3))", []any{"12 ab", "%12%", "%ab%"}},
		{"fuzzy: mistura, só a palavra de letras é tolerante (limiar de 4 letras)", "10 cafe", BuscaQualquer, true, []any{"x"},
			exato + " OR (i.busca LIKE $2 OR (i.busca LIKE $3 OR ($4::text <% i.busca AND word_similarity($4::text, i.busca) >= 0.4))))", []any{"x", "%10%", "%cafe%", "cafe"}},
		{"curinga digitado é literal", "50%", BuscaTodas, false, []any{"x"}, exato + " OR (i.busca LIKE $2))", []any{"x", `%50\%%`}},
		{"outros argumentos antes: os termos começam depois deles", "arroz", BuscaTodas, false, []any{"arroz", "extra"},
			exato + " OR (i.busca LIKE $3))", []any{"arroz", "extra", "%arroz%"}},
	}
	for _, c := range casos {
		sql, args := FiltroBuscaTolerante("i", c.texto, c.modo, c.fuzzy, c.args)
		if sql != c.sql {
			t.Errorf("%s: SQL\n  obteve    %s\n  esperava  %s", c.nome, sql, c.sql)
		}
		if !reflect.DeepEqual(args, c.argsFinal) {
			t.Errorf("%s: args = %#v, esperava %#v", c.nome, args, c.argsFinal)
		}
	}
}

// O alias entra em todas as colunas; o código exato é o $1 mesmo com várias palavras; FiltroBusca é a rodada exata (sem fuzzy).
func TestFiltroBuscaAliasEExato(t *testing.T) {
	sql, args := FiltroBusca("it", "arroz integral", BuscaTodas, []any{"arroz integral"})
	for _, col := range []string{"it.codigo = $1", "it.codigo_barras = $1", "eb.item_id = it.id AND eb.codigo_barras = $1", "it.busca LIKE $2", "it.busca LIKE $3"} {
		if !strings.Contains(sql, col) {
			t.Errorf("SQL sem %q: %s", col, sql)
		}
	}
	if strings.Contains(sql, "word_similarity") {
		t.Errorf("FiltroBusca não é tolerante: %s", sql)
	}
	if len(args) != 3 || args[0] != "arroz integral" {
		t.Errorf("o texto inteiro fica como $1 (código exato): %#v", args)
	}
	// Mais de 8 palavras: só as 8 primeiras viram condição (o texto gigante não vira consulta gigante).
	_, args = FiltroBuscaTolerante("i", "a1 b2 c3 d4 e5 f6 g7 h8 i9 j0", BuscaQualquer, false, []any{"x"})
	if len(args) != 1+8 {
		t.Errorf("%d args, esperava 9 (o $1 e 8 palavras)", len(args))
	}
}

// O código do cupom é guardado e comparado em maiúsculas, sem espaços nas pontas (e só nas pontas).
func TestNormalizarCupom(t *testing.T) {
	casos := map[string]string{
		"verao10":        "VERAO10",
		"  Verao10 \t":   "VERAO10",
		"VERAO 10":       "VERAO 10",
		"":               "",
		"   ":            "",
		"promoção-ç":     "PROMOÇÃO-Ç",
		"\nblack-friday": "BLACK-FRIDAY",
	}
	for in, want := range casos {
		if got := NormalizarCupom(in); got != want {
			t.Errorf("NormalizarCupom(%q) = %q, esperava %q", in, got, want)
		}
	}
}

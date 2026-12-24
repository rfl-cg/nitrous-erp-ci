package aprovacaomcp

import (
	"reflect"
	"strings"
	"testing"
)

func TestAchatar(t *testing.T) {
	casos := []struct {
		nome string
		raw  string
		want []par
	}{
		{"vazio", "", nil},
		{"espacos", "  \n", nil},
		{"json invalido", `{"a":`, nil},
		{"objeto aninhado em ordem", `{"b":{"y":2,"x":"s"},"a":true}`,
			[]par{{"a", "sim"}, {"b.x", "s"}, {"b.y", "2"}}},
		{"lista simples numa linha", `{"t":["a",1,null,false]}`, []par{{"t", "a, 1, —, não"}}},
		{"lista de objetos", `{"i":[{"q":1},{"q":2}]}`, []par{{"i[1].q", "1"}, {"i[2].q", "2"}}},
		{"lista longa de objetos vira contagem", `{"i":[` + strings.Repeat(`{"q":1},`, 12) + `{"q":1}]}`, []par{{"i", "13 itens"}}},
		{"nulo", `{"a":null}`, []par{{"a", "—"}}},
		{"numero grande sem notacao", `{"n":12345678901234567890123}`, []par{{"n", "12345678901234567890123"}}},
		{"texto em branco", `{"a":"   "}`, []par{{"a", "—"}}},
		{"escalar na raiz", `5`, []par{{"", "5"}}},
	}
	for _, c := range casos {
		if got := achatar([]byte(c.raw)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: achatar=%v, esperava %v", c.nome, got, c.want)
		}
	}
}

func TestAchatarLimitaLinhas(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("{")
	for i := 0; i < 200; i++ {
		if i > 0 {
			sb.WriteString(",")
		}
		sb.WriteString(`"k` + string(rune('a'+i%26)) + string(rune('a'+i/26)) + `":1`)
	}
	sb.WriteString("}")
	if got := len(achatar([]byte(sb.String()))); got != maxLinhas {
		t.Errorf("achatar devolveu %d linhas, esperava %d", got, maxLinhas)
	}
}

func TestTextoLimitaTamanho(t *testing.T) {
	longo := strings.Repeat("ç", maxValor+50)
	got := texto(longo)
	if n := len([]rune(got)); n != maxValor+1 || !strings.HasSuffix(got, "…") {
		t.Errorf("texto longo: %d runas, esperava %d com reticências", n, maxValor+1)
	}
	if got := texto(strings.Repeat("a", maxValor)); strings.HasSuffix(got, "…") {
		t.Error("texto no limite exato não deve ganhar reticências")
	}
	if got := texto(1.5); got != "1.5" {
		t.Errorf("texto(1.5)=%q", got)
	}
	if got := texto(map[string]any{"a": 1}); got != `{"a":1}` {
		t.Errorf("texto(mapa)=%q", got)
	}
}

func TestRotulo(t *testing.T) {
	casos := map[string]string{
		"campos.tipo_pessoa":          "Tipo pessoa",
		"nome":                        "Nome",
		"endereco.cidade":             "Endereco › cidade",
		"campos.":                     "campos.",
		"":                            "",
		"campos.ação":                 "Ação",
		"caminho_desconhecido[2].x_y": "Caminho desconhecido[2] › x y",
	}
	for in, want := range casos {
		if got := rotulo(in); got != want {
			t.Errorf("rotulo(%q)=%q, esperava %q", in, got, want)
		}
	}
}

func TestDetalhesCriacao(t *testing.T) {
	got := Detalhes([]byte(`{"nome":"Ana","cidade":null}`), nil, nil)
	want := []McpDetalhe{{"Cidade", "—", "—"}, {"Nome", "—", "Ana"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Detalhes(criação)=%v, esperava %v", got, want)
	}
	if got := Detalhes(nil, nil, nil); got == nil || len(got) != 0 {
		t.Errorf("sem argumentos deve devolver lista vazia não nula, veio %#v", got)
	}
}

func TestDetalhesAlteracaoSoMostraOQueMudou(t *testing.T) {
	antes := []byte(`{"id":"1","nome":"Ana","fone":"111","tags":["a","b"],"fim":"x"}`)
	args := []byte(`{"id":"1","campos":{"nome":"Ana","fone":"222","novo":"v","tags":["a","c"]}}`)
	got := Detalhes(args, antes, nil)
	want := []McpDetalhe{
		{"Fone", "111", "222"},
		{"Novo", "—", "v"},
		{"Tags", "a, b", "a, c"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Detalhes(alteração)=%v, esperava %v", got, want)
	}
	// nada mudou: lista vazia
	if got := Detalhes([]byte(`{"id":"1","nome":"Ana"}`), []byte(`{"id":"1","nome":"Ana"}`), nil); len(got) != 0 {
		t.Errorf("sem mudança deveria ser vazio, veio %v", got)
	}
	// o id só some em alteração
	if got := Detalhes([]byte(`{"id":"9"}`), nil, nil); len(got) != 1 {
		t.Errorf("em criação o id aparece: %v", got)
	}
}

func TestResumo(t *testing.T) {
	got := resumo([]byte(`{"cliente_id":"x","id":"1","a":"1","b":null,"c":"3","d":"4","e":"5","f":"6"}`))
	if want := "A: 1 · C: 3 · D: 4 · E: 5"; got != want {
		t.Errorf("resumo=%q, esperava %q", got, want)
	}
	if got := resumo(nil); got != "" {
		t.Errorf("resumo vazio=%q", got)
	}
	longo := resumo([]byte(`{"a":"` + strings.Repeat("x", 290) + `","b":"` + strings.Repeat("y", 290) + `"}`))
	if n := len([]rune(longo)); n != 221 || !strings.HasSuffix(longo, "…") {
		t.Errorf("resumo longo com %d runas", n)
	}
}

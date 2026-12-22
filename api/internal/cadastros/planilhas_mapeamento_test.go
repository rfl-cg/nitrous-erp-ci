package cadastros

import (
	"reflect"
	"testing"

	"nitrous/api/internal/platform/br"
)

// sugerirMapeamentoAntigo é a cópia de cadastros/planilhas.go antes do DUP-187,
// guardada para provar que SugerirMapeamento dá o mesmo resultado.
func sugerirMapeamentoAntigo(colunas []string) map[string]string {
	m := map[string]string{}
	usados := map[string]bool{}
	for _, c := range colunas {
		n := br.Normalize(c)
		for _, ci := range camposImport {
			if usados[ci.Chave] {
				continue
			}
			for _, s := range ci.sinonimos {
				if n == s {
					m[c] = ci.Chave
					usados[ci.Chave] = true
				}
			}
		}
	}
	return m
}

func TestSugerirMapeamentoIgualAoAntigo(t *testing.T) {
	var todos []string
	for _, c := range camposImport {
		todos = append(todos, c.Nome)
		todos = append(todos, c.sinonimos...)
	}
	casos := map[string][]string{
		"cabecalhos dos campos e sinonimos": todos,
		"sinonimo repetido":                 {"Nome", "NOME", "Fantasia", "nome fantasia"},
		"campo ja usado":                    {"CPF", "CNPJ", "Documento", "E-mail", "Correio"},
		"sem correspondencia":               {"xyz", "", "coluna qualquer"},
		"acento e caixa":                    {"Razão Social", "INSCRIÇÃO ESTADUAL", "Móvel", "Aniversário"},
		"vazio":                             {},
	}
	for nome, cols := range casos {
		t.Run(nome, func(t *testing.T) {
			if novo, antigo := sugerirMapeamento(cols), sugerirMapeamentoAntigo(cols); !reflect.DeepEqual(novo, antigo) {
				t.Fatalf("mapeamento mudou:\nnovo   %v\nantigo %v", novo, antigo)
			}
		})
	}
}

func TestSugerirMapeamentoRegras(t *testing.T) {
	campos := []CampoComSinonimos{
		{Chave: "a", Sinonimos: []string{"x", "y"}},
		{Chave: "b", Sinonimos: []string{"y", "z"}},
	}
	// primeira coluna ganha: a segunda "x" não repete a chave "a".
	if got := SugerirMapeamento([]string{"X", "x"}, campos, nil); !reflect.DeepEqual(got, map[string]string{"X": "a"}) {
		t.Fatalf("chave usada uma vez: %v", got)
	}
	// aceita filtra as chaves; sem "a", "y" cai em "b".
	got := SugerirMapeamento([]string{"y"}, campos, func(k string) bool { return k != "a" })
	if !reflect.DeepEqual(got, map[string]string{"y": "b"}) {
		t.Fatalf("aceita: %v", got)
	}
}

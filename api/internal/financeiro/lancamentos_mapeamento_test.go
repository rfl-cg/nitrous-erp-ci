package financeiro

import (
	"reflect"
	"testing"

	"nitrous/api/internal/platform/br"
)

// sugerirMapeamentoLancAntigo é a cópia de lancamentos_importacao.go antes do DUP-187.
func sugerirMapeamentoLancAntigo(colunas []string) map[string]string {
	m := map[string]string{}
	usados := map[string]bool{}
	for _, c := range colunas {
		n := br.Normalize(c)
		for _, ci := range camposLancImport {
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

func TestSugerirMapeamentoLancIgualAoAntigo(t *testing.T) {
	var todos []string
	for _, c := range camposLancImport {
		todos = append(todos, c.Nome)
		todos = append(todos, c.sinonimos...)
	}
	casos := map[string][]string{
		"cabecalhos dos campos e sinonimos": todos,
		"sinonimo repetido":                 {"Valor", "valor total", "Valor do título"},
		"campo ja usado":                    {"Fornecedor", "Cliente", "CPF/CNPJ", "Favorecido"},
		"sem correspondencia":               {"xyz", "", "coluna qualquer"},
		"acento e caixa":                    {"HISTÓRICO", "Data de Competência", "Número da Nota", "Observações"},
		"vazio":                             {},
	}
	for nome, cols := range casos {
		t.Run(nome, func(t *testing.T) {
			if novo, antigo := sugerirMapeamentoLanc(cols), sugerirMapeamentoLancAntigo(cols); !reflect.DeepEqual(novo, antigo) {
				t.Fatalf("mapeamento mudou:\nnovo   %v\nantigo %v", novo, antigo)
			}
		})
	}
}

package itens

import (
	"reflect"
	"testing"

	"nitrous/api/internal/platform/br"
)

// sugerirMapeamentoAntigo é a cópia de itens/planilhas.go antes do DUP-187.
func sugerirMapeamentoAntigo(tipo Tipo, colunas []string) map[string]string {
	m := map[string]string{}
	usados := map[string]bool{}
	validos := map[string]bool{}
	for _, c := range camposPara(tipo) {
		validos[c.Chave] = true
	}
	for _, c := range colunas {
		n := br.Normalize(c)
		for _, ci := range camposImport {
			if usados[ci.Chave] || !validos[ci.Chave] {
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
		"sinonimo repetido":                 {"Preço", "Valor", "Preço de venda", "Venda"},
		"campo ja usado":                    {"Nome", "Produto", "Serviço", "EAN", "GTIN"},
		"sem correspondencia":               {"xyz", "", "coluna qualquer"},
		"acento e caixa":                    {"Código de Barras", "FAMÍLIA", "Descrição do Produto", "Observações"},
		"vazio":                             {},
	}
	for nome, cols := range casos {
		for _, tipo := range []Tipo{Produto, Servico} {
			t.Run(nome+"/"+string(tipo), func(t *testing.T) {
				if novo, antigo := sugerirMapeamento(tipo, cols), sugerirMapeamentoAntigo(tipo, cols); !reflect.DeepEqual(novo, antigo) {
					t.Fatalf("mapeamento mudou:\nnovo   %v\nantigo %v", novo, antigo)
				}
			})
		}
	}
	// serviço não recebe campos só de produto (o filtro de válidos continua valendo).
	if _, ok := sugerirMapeamento(Servico, []string{"EAN"})["EAN"]; ok {
		t.Fatal("serviço não aceita código de barras")
	}
}

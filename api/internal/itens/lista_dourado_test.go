package itens

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/dourado"
)

// DUP-197: o laço `add := func(cond, v)` à mão de montarBusca saiu para db.Condicoes. testdata/lista_dourado.txt é a saída (FROM com o
// WHERE e argumentos) de montarBusca no branch do DUP-196 (90c4459b1), antes da troca: o SQL tem de continuar byte a byte o mesmo
// (regra 11). Cada linha: caso|sql|args. Gere de novo só se a regra mudar de propósito: NITROUS_GERAR_DOURADO=1 go test -run MesmoSQLDeAntes.
func TestListaItensMesmoSQLDeAntes(t *testing.T) {
	a := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	b := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	casos := []struct {
		nome string
		f    Filtro
	}{
		{"vazio", Filtro{}},
		{"loja", Filtro{LojaID: a.String()}},
		{"lojas_usuario", Filtro{Lojas: []uuid.UUID{a, b}}},
		{"texto", Filtro{Q: "Camiseta azul"}},
		{"texto_um", Filtro{Q: "abc"}},
		{"ativo", Filtro{Ativo: "true"}},
		{"inativo", Filtro{Ativo: "false"}},
		{"grupo", Filtro{GrupoID: a.String()}},
		{"fornecedor", Filtro{FornecedorID: b.String()}},
		{"tag", Filtro{TagID: a.String()}},
		{"campo_extra", Filtro{CampoExtraID: "cor", CampoExtraValor: "azul"}},
		{"ids", Filtro{IDs: []uuid.UUID{a, b}}},
		{"abaixo_minimo", Filtro{SituacaoEstoque: "abaixo_minimo"}},
		{"zerado", Filtro{SituacaoEstoque: "zerado"}},
		{"negativo", Filtro{SituacaoEstoque: "negativo"}},
		{"acima_maximo", Filtro{SituacaoEstoque: "acima_maximo"}},
		{"com_estoque", Filtro{SituacaoEstoque: "com_estoque"}},
		{"sem_estoque", Filtro{SituacaoEstoque: "sem_estoque"}},
		{"minimo_alcancado", Filtro{SituacaoEstoque: "minimo_alcancado"}},
		{"maximo_alcancado", Filtro{SituacaoEstoque: "maximo_alcancado"}},
		{"combo", Filtro{Q: "tênis 42", LojaID: b.String(), Lojas: []uuid.UUID{a}, Ativo: "true", GrupoID: a.String(), FornecedorID: b.String(),
			TagID: a.String(), CampoExtraID: "cor", CampoExtraValor: "azul", IDs: []uuid.UUID{b}, SituacaoEstoque: "zerado"}},
	}
	var obtido []string
	s := &Service{}
	for _, c := range casos {
		for _, tipo := range []Tipo{"produto", "servico"} {
			for _, comSit := range []bool{false, true} {
				for _, fuzzy := range []bool{false, true} {
					sql, args := s.montarBusca(tipo, c.f, comSit, fuzzy, nil)
					obtido = append(obtido, fmt.Sprintf("%s/%s/%v/%v|%q|%v", c.nome, tipo, comSit, fuzzy, sql, args))
				}
			}
		}
	}
	dourado.Confere(t, "testdata/lista_dourado.txt", obtido)
}

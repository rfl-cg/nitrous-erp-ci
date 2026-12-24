package itens

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/dourado"
)

// DUP-212: o `$n` da tabela de preço do reajuste saiu de fmt.Sprint(len(args)) e foi para db.Condicoes (Param). testdata/reajuste_dourado.txt
// é a consulta dos candidatos (texto e argumentos) gerada antes da troca (NITROUS_GERAR_DOURADO=1): tem de continuar byte a byte a mesma
// (regra 11), com e sem os filtros opcionais e com e sem a tabela de preço. Sem banco.
func TestReajusteCandidatosMesmoSQLDeAntes(t *testing.T) {
	a := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	b := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	nao := false
	casos := []struct {
		nome string
		f    FiltroReajuste
	}{
		{"vazio", FiltroReajuste{}},
		{"grupo", FiltroReajuste{GrupoID: &a}},
		{"fornecedor", FiltroReajuste{FornecedorID: &b}},
		{"marca", FiltroReajuste{CampoMarcaID: "marca", Marca: " acme "}},
		{"texto", FiltroReajuste{Q: "camiseta azul"}},
		{"inativos", FiltroReajuste{SomenteAtivos: &nao}},
		{"ids", FiltroReajuste{IDs: []uuid.UUID{a, b}}},
		{"combo", FiltroReajuste{GrupoID: &a, FornecedorID: &b, CampoMarcaID: "marca", Marca: "acme", Q: "tênis 42", SomenteAtivos: &nao, IDs: []uuid.UUID{b}}},
	}
	s := &Service{}
	var obtido []string
	for _, c := range casos {
		for _, tabela := range []*uuid.UUID{nil, &a} {
			from, args := s.montar(Produto, c.f.comum(), false)
			sql, args := consultaCandidatosReajuste(from, args, tabela)
			obtido = append(obtido, fmt.Sprintf("%s/%v|%q|%v", c.nome, tabela != nil, sql, args))
		}
	}
	dourado.Confere(t, "testdata/reajuste_dourado.txt", obtido)
}

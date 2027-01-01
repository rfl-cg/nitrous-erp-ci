package marketing

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/dourado"
)

// DUP-200: o `$n` de consultaCandidatos saiu de arg() com len(args) e foi para db.Condicoes.Param. testdata/param_dourado.txt é o SQL e os
// argumentos de antes da troca: tem de continuar byte a byte o mesmo (regra 11). A data de hoje vira «<HOJE>».
func TestParamMarketingMesmoSQLDeAntes(t *testing.T) {
	id := uuid.MustParse("33333333-3333-3333-3333-333333333333")
	loja := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	grupos := map[string][]CondicaoPublicoMarketing{
		"nenhuma":    nil,
		"inativos":   {{Tipo: "inativos", Dias: 90}},
		"produto":    {{Tipo: "produto", ID: &id, Meses: 6}},
		"grupo":      {{Tipo: "grupo", ID: &id, Meses: 3}},
		"tag":        {{Tipo: "tag_produto", ID: &id, Meses: 12}},
		"lote":       {{Tipo: "lote", ID: &id}},
		"aniversari": {{Tipo: "aniversario", Mes: 5}},
		"cidade":     {{Tipo: "cidade", Cidade: " Recife ", UF: "pe"}},
		"etiqueta":   {{Tipo: "etiqueta", ID: &id}},
		"loja":       {{Tipo: "loja", ID: &id}},
		"todas": {{Tipo: "inativos", Dias: 30}, {Tipo: "produto", ID: &id, Meses: 2}, {Tipo: "aniversario"}, {Tipo: "cidade", Cidade: "Olinda"},
			{Tipo: "etiqueta", ID: &id}, {Tipo: "loja", ID: &id}, {Tipo: "lote", ID: &id}, {Tipo: "tag_produto", ID: &id, Meses: 1}},
	}
	var obtido []string
	for _, nome := range []string{"nenhuma", "inativos", "produto", "grupo", "tag", "lote", "aniversari", "cidade", "etiqueta", "loja", "todas"} {
		for _, combinar := range []string{"e", "ou"} {
			for _, restrito := range []bool{false, true} {
				sql, args := consultaCandidatos(CondicoesPublicoMarketing{Condicoes: grupos[nome], Combinar: combinar}, []uuid.UUID{loja}, restrito)
				obtido = append(obtido, strings.ReplaceAll(fmt.Sprintf("%s/%s/%v|%q|%v", nome, combinar, restrito, sql, args), br.Hoje(), "<HOJE>"))
			}
		}
	}
	dourado.Confere(t, "testdata/param_dourado.txt", obtido)
}

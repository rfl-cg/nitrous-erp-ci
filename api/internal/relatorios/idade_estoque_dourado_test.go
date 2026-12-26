package relatorios

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/dourado"
)

// DUP-212: o `$n` dos dias parados de rodarEstoqueParado saiu de fmt.Sprint(len(args)) e foi para db.Condicoes (Param). testdata/idade_estoque_dourado.txt
// é a primeira consulta de cada caso (texto e argumentos) gerada antes da troca (NITROUS_GERAR_DOURADO=1): tem de continuar byte a byte a mesma
// (regra 11), com e sem os filtros opcionais (loja, grupo, fornecedor, marca) e com os dias padrão e informados. A data de hoje vira «<HOJE>».
func TestIdadeEstoqueMesmoSQLDeAntes(t *testing.T) {
	ctx := context.Background()
	consultas := douradoConsultas()
	extra := map[string]Consulta{
		"vazio-dias":   {OrdemSQL: "nome", Limite: 10, F: map[string]string{"dias_parado": "45"}},
		"ids-dias":     {OrdemSQL: "nome", Limite: 10, Lojas: consultas["lojas"].Lojas, LojasFiltrar: true, F: map[string]string{"grupo_id": douradoIDX, "fornecedor_id": douradoIDY, "marca": "acme", "dias_parado": "7"}},
		"exportar":     {OrdemSQL: "nome", Limite: 10, Exportar: true, F: map[string]string{"dias_parado": "90", "marca": "acme"}},
		"sem-loja-ids": {OrdemSQL: "nome", Limite: 10, F: map[string]string{"grupo_id": douradoIDY}},
	}
	for k, v := range extra {
		consultas[k] = v
	}
	nomes := []string{"vazio", "lojas", "ids", "vazio-dias", "ids-dias", "exportar", "sem-loja-ids"}
	var obtido []string
	for _, cs := range []struct {
		nome string
		roda func(context.Context, *dourado.Gravador, Consulta) error
	}{
		{"idade-estoque", douradoRunner(rodarIdadeEstoque)},
		{"estoque-parado", douradoRunner(rodarEstoqueParado)},
	} {
		for _, nc := range nomes {
			g := &dourado.Gravador{ExisteSempre: true, SemLinhas: true}
			var avisos []string
			func() {
				defer func() {
					if r := recover(); r != nil {
						avisos = append(avisos, fmt.Sprintf("pânico: %v", r))
					}
				}()
				_ = cs.roda(ctx, g, consultas[nc])
			}()
			obtido = append(obtido, strings.ReplaceAll(g.Linha(cs.nome+"/"+nc, avisos...), br.Hoje(), "<HOJE>"))
		}
	}
	for _, l := range obtido {
		if strings.HasSuffix(l, "|") || strings.Contains(l, "pânico") {
			t.Errorf("sem consulta: %.120s", l)
		}
	}
	dourado.Confere(t, "testdata/idade_estoque_dourado.txt", obtido)
}

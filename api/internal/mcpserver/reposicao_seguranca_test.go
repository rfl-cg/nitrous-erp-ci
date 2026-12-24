package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"nitrous/api/internal/platform/authctx"
)

// ROB-124: as duas ferramentas de reposição recusam segurança negativa (ou acima de 365) pelo service, o mesmo do HTTP, antes de
// tocar no banco; por isso roda sem banco.
func TestFerramentasDeReposicaoRecusamSegurancaNegativa(t *testing.T) {
	_, defs := Build(depsComTudo())
	ctx := authctx.With(context.Background(), authctx.Principal{Perms: []string{"*"}})
	achadas := 0
	for _, d := range defs {
		if d.Tool.Name != "sugestao_reposicao" && d.Tool.Name != "gerar_compras_reposicao" {
			continue
		}
		achadas++
		for _, seg := range []int{-4, 366} {
			args, _ := json.Marshal(map[string]any{"dias_seguranca": seg})
			_, err := d.Run(ctx, args)
			if err == nil || !strings.Contains(err.Error(), "0 a 365") {
				t.Errorf("%s com dias_seguranca %d: %v, queria recusa pelo intervalo", d.Tool.Name, seg, err)
			}
		}
	}
	if achadas != 2 {
		t.Fatalf("achei %d das 2 ferramentas de reposição", achadas)
	}
}

// SEG-50: o assistente do ERP chama o service sem passar pelo esquema do MCP; a recusa de média, prazo e janela do desempenho
// vem do service, o mesmo do HTTP, também sem tocar no banco.
func TestFerramentasRecusamFiltroForaDaFaixaSemBanco(t *testing.T) {
	_, defs := Build(depsComTudo())
	ctx := authctx.With(context.Background(), authctx.Principal{Perms: []string{"*"}})
	const forn = "00000000-0000-0000-0000-000000000001"
	casos := map[string][]struct {
		args   map[string]any
		recusa string
	}{
		"sugestao_reposicao":              {{map[string]any{"dias_media": 1_000_000_000}, "0 a 365"}, {map[string]any{"prazo_padrao": -1}, "0 a 365"}},
		"gerar_compras_reposicao":         {{map[string]any{"dias_media": -1}, "0 a 365"}, {map[string]any{"prazo_padrao": 366}, "0 a 365"}},
		"consultar_desempenho_fornecedor": {{map[string]any{"fornecedor_id": forn, "meses": 3}, "6 ou 12"}},
		"listar_desempenho_fornecedores":  {{map[string]any{"meses": 24}, "6 ou 12"}},
	}
	achadas := 0
	for _, d := range defs {
		lista, ok := casos[d.Tool.Name]
		if !ok {
			continue
		}
		achadas++
		for _, c := range lista {
			args, _ := json.Marshal(c.args)
			if _, err := d.Run(ctx, args); err == nil || !strings.Contains(err.Error(), c.recusa) {
				t.Errorf("%s %s: %v, queria recusa com «%s»", d.Tool.Name, args, err, c.recusa)
			}
		}
	}
	if achadas != len(casos) {
		t.Fatalf("achei %d das %d ferramentas", achadas, len(casos))
	}
}

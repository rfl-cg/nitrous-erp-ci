package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// campo-54: as ferramentas que faltavam no CRM de campo (frequência, etapas, oportunidade, campanhas e visitas do dia), pelo mesmo service.
func TestCRMCampo54MCP(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM campo-54 MCP")
	s := h.sessaoMCPNome(t, c.x.admin, "Agente campo-54", "mcp:read", "mcp:write")
	ctx := context.Background()
	chama := func(nome string, args map[string]any) string {
		t.Helper()
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		if res.IsError {
			t.Fatalf("%s: %s", nome, textoMCP(res))
		}
		return textoMCP(res)
	}
	obj := func(txt string) map[string]any {
		t.Helper()
		var m map[string]any
		if err := json.Unmarshal([]byte(txt), &m); err != nil {
			t.Fatalf("resposta não é JSON: %v %s", err, txt)
		}
		return m
	}
	cli, cli2 := c.clientes[0], c.clientes[1]

	// frequência de visita
	if txt := chama("definir_frequencia_visita", map[string]any{"cliente_id": cli, "frequencia": "semanal", "dia_semana": 2}); !strings.Contains(txt, "semanal") {
		t.Fatalf("definir_frequencia_visita: %s", txt)
	}
	if txt := chama("listar_frequencias_visita", nil); !strings.Contains(txt, cli) {
		t.Fatalf("listar_frequencias_visita: %s", txt)
	}
	chama("remover_frequencia_visita", map[string]any{"cliente_id": cli})
	chama("aplicar_sugestoes_frequencia_visita", map[string]any{"vendedor_id": c.vendID})

	// etapas do funil
	etapa := obj(chama("criar_etapa_oportunidade", map[string]any{"nome": "Amostra"}))["id"].(string)
	if txt := chama("salvar_etapa_oportunidade", map[string]any{"id": etapa, "nome": "Amostra enviada", "probabilidade": 30}); !strings.Contains(txt, "Amostra enviada") {
		t.Fatalf("salvar_etapa_oportunidade: %s", txt)
	}
	chama("excluir_etapa_oportunidade", map[string]any{"id": etapa})

	// oportunidade: editar mantém o que não vem
	op := obj(chama("criar_oportunidade", map[string]any{"titulo": "Gôndola 54", "cliente_id": cli, "vendedor_id": c.vendID, "valor": "1500,00", "observacoes": "levar catálogo"}))["id"].(string)
	o := obj(chama("atualizar_oportunidade", map[string]any{"id": op, "proxima_acao": "Ligar"}))
	if o["titulo"] != "Gôndola 54" || o["valor"] != "1500.00" || o["observacoes"] != "levar catálogo" || o["proxima_acao"] != "Ligar" {
		t.Fatalf("atualizar_oportunidade perdeu campo: %v", o)
	}
	if txt := chama("ver_oportunidade", map[string]any{"id": op}); !strings.Contains(txt, "Ligar") {
		t.Fatalf("ver_oportunidade: %s", txt)
	}
	// com a versão lida antes da última alteração, recusa em vez de apagar o que mudou
	velha, atual := o["atualizada_em"], obj(chama("atualizar_oportunidade", map[string]any{"id": op, "observacoes": "mudou"}))["atualizada_em"]
	antiga, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "atualizar_oportunidade", Arguments: map[string]any{"id": op, "proxima_acao": "Visitar", "versao": velha}})
	if err != nil || !antiga.IsError || !strings.Contains(textoMCP(antiga), "mudou desde que") {
		t.Fatalf("versão velha: %v %s", err, textoMCP(antiga))
	}
	chama("atualizar_oportunidade", map[string]any{"id": op, "proxima_acao": "Ligar", "versao": atual})
	// ligar pedido a oportunidade aberta é recusado pelo service
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "vincular_pedido_oportunidade", Arguments: map[string]any{"id": op, "pedido_id": op}})
	if err != nil || !res.IsError {
		t.Fatalf("vincular_pedido_oportunidade em aberta: %v %s", err, textoMCP(res))
	}
	chama("excluir_oportunidade", map[string]any{"id": op})

	// campanhas de execução
	camp := obj(chama("criar_campanha_execucao", map[string]any{"nome": "Ponta de gôndola", "itens": []any{map[string]any{"tipo": "presenca", "texto": "Café 500 g"}}}))["id"].(string)
	chama("salvar_campanha_execucao", map[string]any{"id": camp, "nome": "Ponta de gôndola 2", "itens": []any{map[string]any{"tipo": "sim_nao", "texto": "Tem cartaz?"}}})
	if txt := chama("listar_campanhas_execucao", nil); !strings.Contains(txt, "Ponta de gôndola 2") || !strings.Contains(txt, "Tem cartaz?") {
		t.Fatalf("listar_campanhas_execucao: %s", txt)
	}
	chama("excluir_campanha_execucao", map[string]any{"id": camp})

	// visitas do dia
	dia := diaMais(1)
	chama("adicionar_visita_roteiro", map[string]any{"vendedor_id": c.vendID, "data": dia, "cliente_id": cli})
	txt := chama("adicionar_visita_roteiro", map[string]any{"vendedor_id": c.vendID, "data": dia, "cliente_id": cli2, "posicao": "fim"})
	if strings.Contains(txt, `"telefone":"(`) {
		t.Fatalf("telefone na resposta: %s", txt)
	}
	rota := obj(txt)["rota_id"].(string)
	d := obj(chama("reordenar_visitas_roteiro", map[string]any{"rota_id": rota, "cliente_ids": []any{cli2, cli}}))
	if p := d["paradas"].([]any); len(p) != 2 || p[0].(map[string]any)["cliente_id"] != cli2 {
		t.Fatalf("reordenar_visitas_roteiro: %v", d)
	}
	chama("otimizar_roteiro_dia", map[string]any{"rota_id": rota})

	// a chave só de leitura não grava
	s2 := h.sessaoMCPNome(t, c.x.admin, "Leitura campo-54", "mcp:read")
	res, _ = s2.CallTool(ctx, &mcp.CallToolParams{Name: "definir_frequencia_visita", Arguments: map[string]any{"cliente_id": cli, "frequencia": "mensal"}})
	if res == nil || !res.IsError {
		t.Fatal("a chave só de leitura definiu frequência")
	}
}

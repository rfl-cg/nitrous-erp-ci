package app_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP-41: as duas ferramentas novas das entregas (ver_config_entregas e reordenar_entrega). Mesmo service do HTTP; a resposta de
// reordenar não leva endereço, telefone nem ponto no mapa; a escrita passa pela fila de aprovação e cada empresa só mexe nas suas cargas.
// Usa os ajudantes de entregas_test.go (novoCenarioEntrega), mcp_aprovacao_test.go e mcp_leitura_dominios_test.go.

func semDadoPessoalDaParada(t *testing.T, v any) {
	t.Helper()
	txt := jsonString(v)
	for _, proibido := range []string{`"endereco"`, `"cliente_telefone"`, `"navegar_url"`, `"porta_lat"`, `"rota_lat"`, `"lat"`, `"lng"`} {
		if strings.Contains(txt, proibido) {
			t.Fatalf("a resposta vazou %s: %s", proibido, txt)
		}
	}
}

func TestEntregasMCPParidade(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas MCP Paridade A")
	regrasMCP(t, k.c, true, map[string]string{"vendas_compras": "liberar"})
	ag, _ := novoAgente(t, h, k.c, "Agente entregas")

	// ver_config_entregas = GET /entregas/config, sem o que só serve para desenhar o mapa na tela (peças raster, arquivo PMTiles, crédito)
	got := mapaMCP(t, ag, "ver_config_entregas", map[string]any{})
	want := jsonHTTP(t, k.c, "/v1/entregas/config").(map[string]any)
	delete(want, "tiles_url")
	delete(want, "pmtiles_url")
	delete(want, "atribuicao")
	if !reflect.DeepEqual(normalizaJSON(got), normalizaJSON(want)) || got["situacao_entregue_id"] != k.entregue || len(got["entregadores"].([]any)) != 1 {
		t.Fatalf("ver_config_entregas difere do HTTP:\nmcp:  %v\nhttp: %v", got, want)
	}

	// reordenar_entrega: a lista inteira na nova ordem; o HTTP vê a mesma ordem
	r := k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "paradas": []map[string]any{
		{"pedido_id": k.venda(t), "receber": true}, {"pedido_id": k.venda(t), "receber": true}, {"pedido_id": k.venda(t), "receber": true}}})
	expect(t, r, 201)
	carga := r.M()["id"].(string)
	var ids []string
	for _, p := range r.M()["paradas"].([]any) {
		ids = append(ids, p.(map[string]any)["id"].(string))
	}
	nova := []string{ids[2], ids[0], ids[1]}
	m := mapaMCP(t, ag, "reordenar_entrega", map[string]any{"id": carga, "paradas": nova})
	ps := m["paradas"].([]any)
	if m["id"] != carga || len(ps) != 3 {
		t.Fatalf("reordenar_entrega: %v", m)
	}
	for i, p := range ps {
		if p.(map[string]any)["parada_id"] != nova[i] || p.(map[string]any)["ordem"] != float64(i+1) {
			t.Fatalf("a ordem da parada %d não é a pedida: %v", i, ps)
		}
	}
	semDadoPessoalDaParada(t, m)
	hm := jsonHTTP(t, k.c, "/v1/entregas/"+carga).(map[string]any)
	for i, p := range hm["paradas"].([]any) {
		if p.(map[string]any)["id"] != nova[i] {
			t.Fatalf("o HTTP não vê a ordem do MCP: %v", hm["paradas"])
		}
	}
	mapaMCP(t, ag, "reordenar_entrega", map[string]any{"id": carga, "paradas": nova}) // repetir é seguro

	// entradas inválidas: id ruim, parada que falta, parada repetida, parada de outra carga e lista vazia
	for nome, args := range map[string]map[string]any{
		"id inválido":     {"id": "nao-e-uuid", "paradas": nova},
		"parada faltando": {"id": carga, "paradas": nova[:2]},
		"parada repetida": {"id": carga, "paradas": []string{ids[0], ids[0], ids[1]}},
		"parada inválida": {"id": carga, "paradas": []string{"nao-e-uuid", ids[0], ids[1]}},
		"sem paradas":     {"id": carga, "paradas": []string{}},
	} {
		if res := ag.chama("reordenar_entrega", args); !res.IsError {
			t.Errorf("reordenar_entrega (%s) devia ser recusado", nome)
		}
	}

	// carga cancelada não se reordena; outra empresa não enxerga a carga
	outra := novoCenarioEntrega(t, h, "Entregas MCP Paridade B")
	regrasMCP(t, outra.c, true, map[string]string{"vendas_compras": "liberar"})
	agB, _ := novoAgente(t, h, outra.c, "Agente entregas B")
	if res := agB.chama("reordenar_entrega", map[string]any{"id": carga, "paradas": nova}); !res.IsError {
		t.Fatal("outra empresa reordenou a carga")
	}
	if cfg := mapaMCP(t, agB, "ver_config_entregas", map[string]any{}); cfg["situacao_entregue_id"] == k.entregue || strings.Contains(jsonString(cfg), k.diegoFunc) {
		t.Fatalf("a configuração de outra empresa vazou: %v", cfg)
	}
	expect(t, k.c.do("POST", "/v1/entregas/"+carga+"/cancelar", nil), 200)
	if res := ag.chama("reordenar_entrega", map[string]any{"id": carga, "paradas": ids}); !res.IsError {
		t.Fatal("carga cancelada não se reordena")
	}
}

// A escrita espera uma pessoa quando a classe está em «pedir»; a chave só de leitura lê a configuração, mas não reordena.
func TestEntregasMCPAprovacaoEPermissao(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas MCP Aprovação")
	r := k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "paradas": []map[string]any{
		{"pedido_id": k.venda(t), "receber": true}, {"pedido_id": k.venda(t), "receber": true}}})
	expect(t, r, 201)
	carga := r.M()["id"].(string)
	p := r.M()["paradas"].([]any)
	a, b := p[0].(map[string]any)["id"].(string), p[1].(map[string]any)["id"].(string)

	regrasMCP(t, k.c, true, map[string]string{"vendas_compras": "pedir"})
	ag, _ := novoAgente(t, h, k.c, "Agente entregas pede")
	pid := pendenteDe(t, ag.chama("reordenar_entrega", map[string]any{"id": carga, "paradas": []string{b, a}}))
	if hm := jsonHTTP(t, k.c, "/v1/entregas/"+carga).(map[string]any); hm["paradas"].([]any)[0].(map[string]any)["id"] != a {
		t.Fatalf("a reordenação pendente já valeu: %v", hm["paradas"])
	}
	expect(t, k.c.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}), 200)
	if hm := jsonHTTP(t, k.c, "/v1/entregas/"+carga).(map[string]any); hm["paradas"].([]any)[0].(map[string]any)["id"] != b {
		t.Fatalf("a reordenação aprovada não valeu: %v", hm["paradas"])
	}

	leitor, _ := novoAgente(t, h, k.c, "Leitor entregas", "mcp:read")
	if _, err := chamarMCP(leitor.s, "ver_config_entregas", map[string]any{}); err != nil {
		t.Fatalf("a chave de leitura devia ler a configuração: %v", err)
	}
	if res, err := leitor.s.CallTool(t.Context(), &mcp.CallToolParams{Name: "reordenar_entrega", Arguments: map[string]any{"id": carga, "paradas": []string{a, b}}}); err == nil && !res.IsError {
		t.Error("reordenar_entrega: a chave só de leitura chamou uma escrita")
	}
}

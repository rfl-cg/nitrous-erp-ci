package app_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// jsonString é o texto JSON do valor, para procurar o que não pode sair pelo MCP.
func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// MCP-40: as ferramentas novas das rotas de visita e do modo campo. As leituras devolvem o que o HTTP devolve (é o mesmo service),
// sem endereço, coordenadas nem telefone; editar e cancelar passam pela fila de aprovação do MCP e cada empresa só vê as suas coisas.
// Usa os ajudantes de rotas_visita_test.go, campo_catalogo_test.go, campo_pedido_test.go, mcp_aprovacao_test.go e mcp_leitura_dominios_test.go.

func TestRotasMCPParidade(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Rotas MCP Paridade A")
	c.ancora(t, c.clientes[0], pontoBase)
	adm := c.x.admin
	regrasMCP(t, adm, true, map[string]string{"vendas_compras": "liberar"})
	ag, _ := novoAgente(t, h, adm, "Agente rotas")

	// clientes_para_rota_visita = GET /rotas-visita/clientes, sem endereço e sem coordenadas
	got, err := chamarMCP(ag.s, "clientes_para_rota_visita", map[string]any{"vendedor_id": c.vendID})
	if err != nil {
		t.Fatal(err)
	}
	want := jsonHTTP(t, adm, "/v1/rotas-visita/clientes?vendedor_id="+c.vendID).(map[string]any)
	for _, it := range want["items"].([]any) {
		m := it.(map[string]any)
		m["endereco"], m["lat"], m["lng"] = "", nil, nil
	}
	if !reflect.DeepEqual(normalizaJSON(got), normalizaJSON(want)) || len(want["items"].([]any)) != 3 {
		t.Fatalf("clientes_para_rota_visita difere do HTTP (sem endereço e coordenadas):\nmcp:  %v\nhttp: %v", got, want)
	}
	if txt := jsonString(got); strings.Contains(txt, "Rua Teste") || strings.Contains(txt, "-12.97") {
		t.Fatalf("a carteira vazou endereço ou coordenada: %s", txt)
	}
	if _, err := chamarMCP(ag.s, "clientes_para_rota_visita", map[string]any{"vendedor_id": "nao-e-uuid"}); err == nil {
		t.Fatal("vendedor_id inválido devia ser recusado")
	}
	got, err = chamarMCP(ag.s, "clientes_para_rota_visita", map[string]any{"q": "Padaria"})
	if err != nil || got.(map[string]any)["total"].(float64) != 1 {
		t.Fatalf("filtro q: %v %v", got, err)
	}

	// ver_config_rotas_visita = GET /rotas-visita/config
	got, err = chamarMCP(ag.s, "ver_config_rotas_visita", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if want := jsonHTTP(t, adm, "/v1/rotas-visita/config"); !reflect.DeepEqual(normalizaJSON(got), normalizaJSON(want)) {
		t.Fatalf("ver_config_rotas_visita difere do HTTP:\nmcp:  %v\nhttp: %v", got, want)
	}

	// editar_rota_visita: lista inteira na nova ordem, com minutos; sem endereço nem coordenadas na resposta
	rota := c.montar(t, diaRelogio(0), c.clientes[0], c.clientes[1])["rota"].(map[string]any)["id"].(string)
	m := mapaMCP(t, ag, "editar_rota_visita", map[string]any{"id": rota, "nome": "Rota da manhã",
		"paradas": []map[string]any{{"cliente_id": c.clientes[2]}, {"cliente_id": c.clientes[1], "minutos": 45}, {"cliente_id": c.clientes[0]}}})
	ps := m["paradas"].([]any)
	if m["nome"] != "Rota da manhã" || len(ps) != 3 || ps[0].(map[string]any)["cliente_id"] != c.clientes[2] || ps[1].(map[string]any)["minutos"] != float64(45) || ps[0].(map[string]any)["ordem"] != float64(1) {
		t.Fatalf("editar_rota_visita: %v", m)
	}
	if txt := jsonString(m); strings.Contains(txt, "Rua Teste") || strings.Contains(txt, "-12.97") || strings.Contains(txt, "-38.50") {
		t.Fatalf("editar_rota_visita vazou endereço ou coordenada: %s", txt)
	}
	if hm := jsonHTTP(t, adm, "/v1/rotas-visita/"+rota).(map[string]any); hm["nome"] != "Rota da manhã" || len(hm["paradas"].([]any)) != 3 {
		t.Fatalf("o HTTP não vê a edição do MCP: %v", hm)
	}
	for nome, args := range map[string]map[string]any{
		"id inválido":      {"id": "nao-e-uuid", "paradas": []map[string]any{{"cliente_id": c.clientes[0]}}},
		"cliente inválido": {"id": rota, "paradas": []map[string]any{{"cliente_id": "nao-e-uuid"}}},
		"sem clientes":     {"id": rota, "paradas": []map[string]any{}},
	} {
		if _, err := chamarMCP(ag.s, "editar_rota_visita", args); err == nil {
			t.Errorf("editar_rota_visita (%s) devia ser recusado", nome)
		}
	}

	if _, err := chamarMCP(ag.s, "montar_rota_visita", map[string]any{"vendedor_id": c.vendID, "data": diaRelogio(1), "cliente_ids": []string{}}); err == nil {
		t.Error("montar_rota_visita sem clientes devia ser recusado")
	}
	if hm := jsonHTTP(t, adm, "/v1/rotas-visita/"+rota).(map[string]any); len(hm["paradas"].([]any)) != 3 {
		t.Fatalf("as recusas não podem mexer nas paradas: %v", hm)
	}

	// cancelar_rota_visita: a rota sai, a visita já feita fica no histórico e editar uma rota cancelada é recusado
	vis := c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], nil, 0, nil))
	expect(t, vis, 200)
	if m = mapaMCP(t, ag, "cancelar_rota_visita", map[string]any{"id": rota}); m["cancelada"] != true || m["id"] != rota {
		t.Fatalf("cancelar_rota_visita: %v", m)
	}
	mapaMCP(t, ag, "cancelar_rota_visita", map[string]any{"id": rota}) // repetir não faz mal
	if _, err := chamarMCP(ag.s, "editar_rota_visita", map[string]any{"id": rota, "paradas": []map[string]any{{"cliente_id": c.clientes[0]}}}); err == nil {
		t.Fatal("rota cancelada não se edita")
	}
	var feitas int
	if err := h.db.Sys.QueryRow(t.Context(), `SELECT count(*) FROM visitas WHERE id = $1`, vis.M()["id"]).Scan(&feitas); err != nil || feitas != 1 {
		t.Fatalf("o cancelamento apagou a visita feita: %d %v", feitas, err)
	}
	if _, err := chamarMCP(ag.s, "cancelar_rota_visita", map[string]any{"id": "nao-e-uuid"}); err == nil {
		t.Fatal("id inválido devia ser recusado")
	}
}

// As escritas esperam uma pessoa quando a classe está em «pedir»; a chave só de leitura nem chama, e a permissão é a do dono da chave.
func TestRotasMCPAprovacaoEPermissao(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Rotas MCP Aprovação")
	adm := c.x.admin
	rota := c.montar(t, diaRelogio(0), c.clientes[0], c.clientes[1])["rota"].(map[string]any)["id"].(string)

	regrasMCP(t, adm, true, map[string]string{"vendas_compras": "pedir"})
	ag, _ := novoAgente(t, h, adm, "Agente rotas pede")
	pendenteDe(t, ag.chama("editar_rota_visita", map[string]any{"id": rota, "paradas": []map[string]any{{"cliente_id": c.clientes[1]}}}))
	pid := pendenteDe(t, ag.chama("cancelar_rota_visita", map[string]any{"id": rota}))
	if ps := jsonHTTP(t, adm, "/v1/rotas-visita/"+rota).(map[string]any)["paradas"].([]any); len(ps) != 2 {
		t.Fatalf("a edição pendente já valeu: %v", ps)
	}
	expect(t, adm.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}), 200)
	if hm := jsonHTTP(t, adm, "/v1/rotas-visita/"+rota).(map[string]any); hm["cancelada"] != true {
		t.Fatalf("o cancelamento aprovado não valeu: %v", hm)
	}
	expect(t, c.ger.do("PUT", "/v1/rotas-visita/"+rota, map[string]any{"paradas": []map[string]any{{"cliente_id": c.clientes[1]}}}), 409)

	// a chave só de leitura lê (rotas.ver está no mcp:read), mas não edita nem cancela
	leitor, _ := novoAgente(t, h, adm, "Leitor rotas", "mcp:read")
	if _, err := chamarMCP(leitor.s, "ver_config_rotas_visita", map[string]any{}); err != nil {
		t.Fatalf("a chave de leitura devia ler a configuração: %v", err)
	}
	if _, err := chamarMCP(leitor.s, "clientes_para_rota_visita", map[string]any{}); err != nil {
		t.Fatalf("a chave de leitura devia ler a carteira: %v", err)
	}
	for _, n := range []string{"editar_rota_visita", "cancelar_rota_visita"} {
		if res, err := leitor.s.CallTool(t.Context(), &mcp.CallToolParams{Name: n, Arguments: map[string]any{"id": rota, "paradas": []map[string]any{{"cliente_id": c.clientes[0]}}}}); err == nil && !res.IsError {
			t.Errorf("%s: a chave só de leitura chamou uma escrita", n)
		}
	}
}

// Cada empresa só vê as suas rotas e clientes.
func TestRotasMCPIsolamento(t *testing.T) {
	h := setup(t)
	a := novoCenarioRotas(t, h, "Rotas MCP Isolamento A")
	b := novoCenarioRotas(t, h, "Rotas MCP Isolamento B")
	rotaA := a.montar(t, diaRelogio(0), a.clientes[0])["rota"].(map[string]any)["id"].(string)
	regrasMCP(t, b.x.admin, true, map[string]string{"vendas_compras": "liberar"})
	ag, _ := novoAgente(t, h, b.x.admin, "Agente rotas B")

	if _, err := chamarMCP(ag.s, "editar_rota_visita", map[string]any{"id": rotaA, "paradas": []map[string]any{{"cliente_id": b.clientes[0]}}}); err == nil {
		t.Fatal("a empresa B editou a rota da A")
	}
	if _, err := chamarMCP(ag.s, "cancelar_rota_visita", map[string]any{"id": rotaA}); err == nil {
		t.Fatal("a empresa B cancelou a rota da A")
	}
	if hm := jsonHTTP(t, a.x.admin, "/v1/rotas-visita/"+rotaA).(map[string]any); len(hm["paradas"].([]any)) != 1 {
		t.Fatalf("a rota da A mudou: %v", hm)
	}
	got, err := chamarMCP(ag.s, "clientes_para_rota_visita", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range got.(map[string]any)["items"].([]any) {
		if id := it.(map[string]any)["id"]; id == a.clientes[0] || id == a.clientes[1] || id == a.clientes[2] {
			t.Fatalf("a carteira da B trouxe um cliente da A: %v", it)
		}
	}
}

func TestCampoMCPParidade(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo MCP Paridade A")
	dono := k.dono
	regrasMCP(t, dono, true, map[string]string{"vendas_compras": "liberar"})
	ag, _ := novoAgente(t, h, dono, "Agente campo")

	// ver_config_campo = GET /campo/config e regras_do_campo = GET /campo/regras
	for ferr, rota := range map[string]string{"ver_config_campo": "/v1/campo/config", "regras_do_campo": "/v1/campo/regras"} {
		got, err := chamarMCP(ag.s, ferr, map[string]any{})
		if err != nil {
			t.Fatalf("%s: %v", ferr, err)
		}
		if want := jsonHTTP(t, dono, rota); !reflect.DeepEqual(normalizaJSON(got), normalizaJSON(want)) {
			t.Fatalf("%s difere do HTTP:\nmcp:  %v\nhttp: %v", ferr, got, want)
		}
	}

	// listar_perfis_percentuais exige ver custos, que nenhum escopo MCP leva (PENDENCIAS.md, «MCP: a chave mcp:read não inclui
	// relatorios.custos.ver»): a chave é recusada, como em simular_conta_item, mesmo quando quem a criou tem a permissão
	expect(t, dono.do("GET", "/v1/campo/perfis-percentuais", nil), 200)
	if _, err := chamarMCP(ag.s, "listar_perfis_percentuais", map[string]any{}); err == nil {
		t.Fatal("a chave de API listou perfis sem a permissão de custos")
	}

	// conferir_pedido_campo = POST /campo/conferir: devolve o total, recusa pelas regras e não grava nem consome número
	numeracao := func() any { return dono.do("GET", "/v1/vendas-numeracao", nil).M()["orcamentos"] }
	antes := numeracao()
	corpo := func(desc string) map[string]any {
		return map[string]any{"cliente_id": k.x.cliente, "data": "2026-11-08", "condicao": "avista",
			"itens": []map[string]any{{"item_id": k.x.arroz, "quantidade": "2", "desconto": desc, "desconto_tipo": "percentual"}}}
	}
	m := mapaMCP(t, ag, "conferir_pedido_campo", corpo("5"))
	if m["total"] != "29.64" || m["desconto_pct"] != "5.00" {
		t.Fatalf("conferir_pedido_campo: %v", m)
	}
	r := dono.do("POST", "/v1/campo/conferir", corpo("5"))
	expect(t, r, 200)
	if r.M()["total"] != m["total"] || r.M()["desconto_pct"] != m["desconto_pct"] {
		t.Fatalf("a conferência do MCP difere da do HTTP: %v %s", m, r.Body)
	}
	semCliente := corpo("0")
	delete(semCliente, "cliente_id")
	if _, err := chamarMCP(ag.s, "conferir_pedido_campo", semCliente); err == nil {
		t.Fatal("pedido sem cliente devia ser recusado")
	}
	if depois := numeracao(); depois != antes {
		t.Fatalf("a conferência pelo MCP consumiu número: %v → %v", antes, depois)
	}
	if lista := dono.do("GET", "/v1/orcamentos", nil); lista.M()["total"].(float64) != 0 {
		t.Fatalf("a conferência pelo MCP gravou orçamento: %s", lista.Body)
	}

	// a chave só de leitura lê as regras e a configuração, mas não confere pedido (exige vendas.orcamentos.criar, do mcp:write)
	leitor, _ := novoAgente(t, h, dono, "Leitor campo", "mcp:read")
	for _, n := range []string{"ver_config_campo", "regras_do_campo"} {
		if _, err := chamarMCP(leitor.s, n, map[string]any{}); err != nil {
			t.Errorf("%s com a chave de leitura: %v", n, err)
		}
	}
	if _, err := chamarMCP(leitor.s, "conferir_pedido_campo", corpo("5")); err == nil {
		t.Error("conferir_pedido_campo com a chave só de leitura devia ser recusado")
	}
}

// Cada empresa confere o pedido com os seus clientes e itens.
func TestCampoMCPIsolamento(t *testing.T) {
	h := setup(t)
	a := montarCampo(t, h, "Campo MCP Isolamento A")
	// só o cadastro de vendas: um segundo montarCampo repetiria o e-mail dos vendedores, que é único no sistema
	dono, _ := h.empresa("Campo MCP Isolamento B")
	bx := montarVendas(t, dono)
	ag, _ := novoAgente(t, h, dono, "Agente campo B")
	// controle: a empresa B confere o pedido dela; sem isto as duas recusas abaixo poderiam ser por outro motivo
	if _, err := chamarMCP(ag.s, "conferir_pedido_campo", map[string]any{"cliente_id": bx.cliente, "data": "2026-11-08", "condicao": "avista",
		"itens": []map[string]any{{"item_id": bx.arroz, "quantidade": "1"}}}); err != nil {
		t.Fatalf("a empresa B devia conferir o próprio pedido: %v", err)
	}
	corpo := map[string]any{"cliente_id": a.x.cliente, "data": "2026-11-08", "condicao": "avista",
		"itens": []map[string]any{{"item_id": bx.arroz, "quantidade": "1"}}}
	if _, err := chamarMCP(ag.s, "conferir_pedido_campo", corpo); err == nil {
		t.Fatal("a empresa B conferiu um pedido com cliente da A")
	}
	corpo = map[string]any{"cliente_id": bx.cliente, "data": "2026-11-08", "condicao": "avista",
		"itens": []map[string]any{{"item_id": a.x.arroz, "quantidade": "1"}}}
	if _, err := chamarMCP(ag.s, "conferir_pedido_campo", corpo); err == nil {
		t.Fatal("a empresa B conferiu um pedido com item da A")
	}
}

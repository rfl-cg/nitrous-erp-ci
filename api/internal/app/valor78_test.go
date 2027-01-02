package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// VALOR-78: o crédito e o link vistos como o servidor os aplica. Dados inventados.

// O MCP aceita o mesmo «sem_pedido» do HTTP (o pedido em edição fica fora do crédito usado).
func TestValor78VerClienteSemPedidoNoMCP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Credito Sem Pedido MCP")
	x := montarVendas(t, c)
	execSys(t, h, `UPDATE pessoas SET limite_credito = 1000 WHERE id = $1`, x.cliente)
	r := c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Aprovada a faturar", "cor": "verde", "lanca_estoque": true})
	expect(t, r, 201)
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": diaRelogio(0), "situacao_id": r.M()["id"],
		"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "6", "valor_unit": "100.00"}},
		"parcelas": []map[string]any{{"vencimento": diaRelogio(30), "valor": "600.00", "forma_id": x.formaDinheiro}}})
	expect(t, r, 201)
	pedido := r.M()["id"].(string)
	s := h.sessaoMCP(t, c, "mcp:read")
	comprometido := func(extra map[string]any) any {
		t.Helper()
		args := map[string]any{"id": x.cliente}
		for k, v := range extra {
			args[k] = v
		}
		res, err := chamarMCP(s, "ver_cliente", args)
		if err != nil {
			t.Fatal(err)
		}
		return normalizaJSON(res).(map[string]any)["limite_comprometido"]
	}
	if v := comprometido(nil); v != "600.00" {
		t.Fatalf("na ficha pelo MCP: %v", v)
	}
	if v := comprometido(map[string]any{"sem_pedido": pedido}); v != "0.00" {
		t.Fatalf("editando o pedido pelo MCP: %v", v)
	}
	if v := c.do("GET", "/v1/clientes/"+x.cliente+"?sem_pedido="+pedido, nil).M()["limite_comprometido"]; v != "0.00" {
		t.Fatalf("editando o pedido pelo HTTP: %v", v)
	}
}

// Limite cadastrado zero no Cliente 360: com a política ativa é R$ 0,00; sem ela é «sem limite»; sem ver o crédito, nada vem.
func TestValor78LimiteZeroNoCliente360(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Zero No 360")
	cli := c.clientes[0]
	execSys(t, h, `UPDATE pessoas SET limite_credito = 0 WHERE id = $1`, cli)
	g := c.x.admin.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Campo Com Teto", "permissoes": []string{"rotas.ver", "cadastros.clientes.ver", "config.chaves_api"}})
	expect(t, g, 201)
	grupo := g.M()["id"].(string)
	expect(t, c.x.admin.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vendedor Zero", "email": "vendedor.zero@nitrous.test", "lojas": []string{c.x.lojaA},
		"acesso": map[string]any{"permitir": true, "grupo_id": grupo, "senha": "vendedor-123"}}), 201)
	vendedor := login(t, h, "vendedor.zero@nitrous.test", "vendedor-123")
	expect(t, limites8(c.x.admin, "grupo", grupo, linha8("credito.exceder_limite_valor", "valor", "0", "")), 200)
	rota := "/v1/crm-campo/clientes/" + cli + "/360"
	agente := h.sessaoMCP(t, vendedor, "mcp:read")
	creditos := func() (http, mcpVisto map[string]any, alertas []any) {
		t.Helper()
		r := vendedor.do("GET", rota, nil)
		expect(t, r, 200)
		res, err := agente.CallTool(context.Background(), &mcp.CallToolParams{Name: "ver_cliente_360", Arguments: map[string]any{"cliente_id": cli}})
		if err != nil || res.IsError {
			t.Fatalf("ver_cliente_360: %v %s", err, textoMCP(res))
		}
		m := normalizaJSON(res.StructuredContent).(map[string]any)
		return r.M()["credito"].(map[string]any), m["credito"].(map[string]any), r.M()["alertas"].([]any)
	}
	esgotado := func(alertas []any) bool {
		for _, a := range alertas {
			if a.(map[string]any)["tipo"] == "credito_esgotado" {
				return true
			}
		}
		return false
	}

	// sem a política ativa: sem limite
	web, ag, alertas := creditos()
	if web["limite"] != nil || ag["limite"] != nil || esgotado(alertas) {
		t.Fatalf("sem política: %v %v %v", web, ag, alertas)
	}
	execSys(t, h, `UPDATE acesso_config SET modo = '{"*":"ativo"}'::jsonb WHERE tenant_id = (SELECT tenant_id FROM pessoas WHERE id = $1)`, cli)
	web, ag, alertas = creditos()
	for onde, cr := range map[string]map[string]any{"HTTP": web, "MCP": ag} {
		if cr["limite"] != "0.00" || cr["disponivel"] != "0.00" || cr["uso_pct"] != nil {
			t.Fatalf("%s com política: %v", onde, cr)
		}
	}
	if !esgotado(alertas) {
		t.Fatalf("limite zero sem o aviso: %v", alertas)
	}

	// quem não vê o crédito continua sem nada
	expect(t, campos17(c.x.admin, "empresa", "", map[string]string{"credito": "ocultar"}), 200)
	web, ag, alertas = creditos()
	for onde, cr := range map[string]map[string]any{"HTTP": web, "MCP": ag} {
		if cr["limite"] != nil && cr["limite"] != "" || cr["disponivel"] != nil && cr["disponivel"] != "" {
			t.Fatalf("%s sem acesso ao crédito: %v", onde, cr)
		}
	}
	if esgotado(alertas) {
		t.Fatalf("sem acesso ao crédito com aviso: %v", alertas)
	}
}

// LINK-01: a resposta guardada para repetição não tem o token do link público; a repetição ainda devolve o link, e a resposta
// guardada antes disto (com o token) continua valendo até vencer.
func TestValor78RespostaGuardadaSemTokenDoLink(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Link Na Repeticao")
	x := montarVendas(t, c)
	corpo := map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}
	r := c.doChave("POST", "/v1/orcamentos", "link-0001", corpo)
	expect(t, r, 201)
	token, link := r.M()["token"].(string), r.M()["link"].(string)
	if token == "" || link == "" {
		t.Fatalf("criação sem link: %s", r.Body)
	}
	guardada := func() map[string]any {
		t.Helper()
		var b []byte
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT resposta FROM chaves_idempotencia WHERE chave = 'link-0001'`).Scan(&b); err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	g := guardada()
	if g["token"] != "" || g["link"] != "" {
		t.Fatal("o link público ficou em claro na resposta guardada")
	}
	repete := func(quando string) {
		t.Helper()
		r := c.doChave("POST", "/v1/orcamentos", "link-0001", corpo)
		expect(t, r, 201)
		if r.M()["token"] != token || r.M()["link"] != link {
			t.Fatalf("%s: a repetição não devolveu o link", quando)
		}
	}
	repete("resposta sem token")

	// resposta antiga, com o token dentro
	g["token"], g["link"] = token, link
	b, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	execSys(t, h, `UPDATE chaves_idempotencia SET resposta = $1 WHERE chave = 'link-0001'`, b)
	repete("resposta antiga")

	// MCP: a mesma regra
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	args := map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "idempotency_key": "link-mcp-1",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}
	var links []string
	for range 2 {
		res, err := chamarMCP(s, "criar_orcamento", args)
		if err != nil {
			t.Fatal(err)
		}
		links = append(links, fmt.Sprint(normalizaJSON(res).(map[string]any)["link"]))
	}
	if links[0] == "" || links[0] != links[1] {
		t.Fatalf("MCP: links %d e %d caracteres", len(links[0]), len(links[1]))
	}
	var comToken int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM chaves_idempotencia WHERE chave = 'link-mcp-1'
		AND convert_from(resposta, 'UTF8')::jsonb->>'token' <> ''`).Scan(&comToken); err != nil {
		t.Fatal(err)
	}
	if comToken != 0 {
		t.Fatal("MCP: o token ficou na resposta guardada")
	}
}

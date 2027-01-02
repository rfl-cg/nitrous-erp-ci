package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// REGRAS-78: regras confirmadas pelo dono em 02/01/2027. Dados inventados.

// Regra 1: em loja com preço próprio, a promoção em percentual da tabela padrão vale sobre o preço da loja e o preço promocional fixo
// não vale. Produto sem preço na loja segue a tabela padrão, inclusive no preço fixo.
func TestRegras78PromocaoSobreOPrecoDaLoja(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promocao Por Loja")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial B", "cnpj": "11222333000181"})
	expect(t, r, 201)
	lojaB := r.M()["id"].(string)
	var tabelas []map[string]any
	c.do("GET", "/v1/tabelas-preco", nil).JSON(&tabelas)
	padrao := ""
	for _, tb := range tabelas {
		if tb["padrao"] == true {
			padrao = tb["id"].(string)
		}
	}
	// arroz e copo valem 15,60 na padrão; só o arroz tem preço próprio (20,00) na primeira loja
	execSys(t, h, `UPDATE item_precos SET valor = 15.60 WHERE item_id = ANY($1::uuid[])`, []string{x.arroz, x.copo})
	tabelaPropriaNoBanco(t, h, tenantDoItem(t, h, x.arroz), x.b.loja, x.arroz, "20.00")
	propria := ""
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tabela_id::text FROM tabela_preco_lojas WHERE loja_id = $1 AND tabela_id <> $2`, x.b.loja, padrao).Scan(&propria); err != nil {
		t.Fatal(err)
	}
	regra := func(corpo map[string]any) {
		t.Helper()
		expect(t, c.do("POST", "/v1/tabelas-preco/"+padrao+"/regras", corpo), 201)
	}
	// 10% na tabela padrão e preço fixo, mais específico, nos dois produtos
	regra(map[string]any{"escopo": "geral", "tipo_ajuste": "percentual", "valor": "-10"})
	regra(map[string]any{"escopo": "item", "item_id": x.arroz, "tipo_ajuste": "valor", "valor": "12,00"})
	regra(map[string]any{"escopo": "item", "item_id": x.copo, "tipo_ajuste": "valor", "valor": "5,00"})

	resolve := func(item, extra string) any {
		t.Helper()
		r := c.do("GET", "/v1/precos/resolver?item_id="+item+extra, nil)
		expect(t, r, 200)
		return r.M()["valor"]
	}
	igualPreco(t, "loja com preço próprio", resolve(x.arroz, "&loja_id="+x.b.loja), "18.00")
	igualPreco(t, "loja com preço próprio, tabela da loja escolhida", resolve(x.arroz, "&loja_id="+x.b.loja+"&tabela_id="+propria), "18.00")
	igualPreco(t, "loja da tabela padrão", resolve(x.arroz, "&loja_id="+lojaB), "12.00")
	igualPreco(t, "produto sem preço na loja", resolve(x.copo, "&loja_id="+x.b.loja), "5.00")

	// orçamento: o preço que o sistema põe e o mesmo preço devolvido pela tela, sem virar «manual»
	item := func(extra map[string]any) map[string]any {
		t.Helper()
		linha := map[string]any{"item_id": x.arroz, "quantidade": "1"}
		for k, v := range extra {
			linha[k] = v
		}
		r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{linha}})
		expect(t, r, 201)
		return r.M()["itens"].([]any)[0].(map[string]any)
	}
	igualPreco(t, "orçamento", item(nil)["valor_unit"], "18.00")
	devolvido := item(map[string]any{"valor_unit": "18.00", "tabela_id": propria})
	igualPreco(t, "orçamento com o preço da tela", devolvido["valor_unit"], "18.00")
	if devolvido["preco_origem"] == "manual" || devolvido["preco_origem"] == "" {
		t.Fatalf("o preço da promoção não é manual: %v", devolvido["preco_origem"])
	}

	// simulação («Vender» e a tela do pedido) e catálogo para o cliente
	r = c.do("POST", "/v1/promocoes/simular", map[string]any{"loja_id": x.b.loja, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 200)
	igualPreco(t, "simulação", r.M()["total"], "18.00")
	k := c.do("POST", "/v1/catalogos", map[string]any{"nome": "Catálogo da loja", "filtros": map[string]any{"loja_id": x.b.loja}})
	expect(t, k, 201)
	publico := h.anon().do("GET", "/v1/publico/catalogo/"+k.M()["token"].(string), nil)
	expect(t, publico, 200)
	arroz := itemDo(publico.M(), "Arroz 5 kg")
	if arroz == nil {
		t.Fatalf("catálogo sem o arroz: %s", publico.Body)
	}
	igualPreco(t, "catálogo", arroz["preco"], "18.00")

	res, err := h.sessaoMCP(t, c, "mcp:read").CallTool(context.Background(), &mcp.CallToolParams{Name: "preco_resolvido", Arguments: map[string]any{"item_id": x.arroz, "loja_id": x.b.loja}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"valor":"18.00"`) {
		t.Fatalf("preco_resolvido no MCP: %v %s", err, textoMCP(res))
	}
}

// Regra 2: o crédito disponível considera as compras do cliente em todas as lojas; os títulos e o saldo em aberto seguem por loja.
func TestRegras78CreditoDisponivelDeTodasAsLojas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Credito Todas As Lojas")
	b := montarFin(t, x.admin)
	dados := clientePJ("11444777000161", "Cliente Das Duas Lojas")
	dados["limite_credito"] = "1000,00"
	r := x.admin.do("POST", "/v1/clientes", dados)
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pessoa_id": cli, "competencia": "2026-11-02", "valor": "100,00"})), 201)
	bB := b
	bB.conta = contaNaLoja(t, x.adminB, "Banco Loja B")
	expect(t, x.adminB.do("POST", "/v1/financeiro/contas-a-receber", bB.receber(map[string]any{"pessoa_id": cli, "competencia": "2026-11-03", "valor": "70,00"})), 201)

	confere := func(onde string, m map[string]any) {
		t.Helper()
		igualPreco(t, onde+": usado no limite", m["limite_em_uso"], "170.00")
		// o saldo em aberto continua o das lojas da pessoa: é a soma dos títulos que ela pode abrir
		igualPreco(t, onde+": saldo em aberto", m["em_aberto"], "100.00")
	}
	f := x.soA.do("GET", "/v1/clientes/"+cli, nil)
	expect(t, f, 200)
	confere("ficha", f.M())
	res, err := h.sessaoMCP(t, x.soA, "mcp:read").CallTool(context.Background(), &mcp.CallToolParams{Name: "ver_cliente", Arguments: map[string]any{"id": cli}})
	if err != nil || res.IsError {
		t.Fatalf("ver_cliente: %v %s", err, textoMCP(res))
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(textoMCP(res)), &m); err != nil {
		t.Fatalf("ver_cliente: %v %s", err, textoMCP(res))
	}
	confere("MCP", m)
	// a resposta não diz de qual loja vem a diferença
	if strings.Contains(string(f.Body), x.lojaB) || strings.Contains(textoMCP(res), x.lojaB) {
		t.Fatalf("a outra loja apareceu: %s", f.Body)
	}
}

// Regra 3: quem não vê o crédito do cliente não abre o extrato dele (tela, PDF, CSV, e-mail e MCP). O de fornecedor não muda.
func TestRegras78ExtratoExigeVerOCredito(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Extrato Sem Credito")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/fornecedores", clientePJ("11444777000161", "Fornecedor Extrato"))
	expect(t, r, 201)
	forn := r.M()["id"].(string)
	extratos := []string{
		"/v1/pessoas/" + x.cliente + "/extrato",
		"/v1/pessoas/" + x.cliente + "/extrato/arquivo?formato=pdf",
		"/v1/pessoas/" + x.cliente + "/extrato/arquivo?formato=csv",
		"/v1/financeiro/clientes/" + x.cliente + "/credito",
		"/v1/financeiro/creditos-cliente?cliente_id=" + x.cliente,
		"/v1/financeiro/creditos-cliente",
	}
	for _, rota := range extratos {
		expect(t, c.do("GET", rota, nil), 200)
	}
	s := h.sessaoMCP(t, c, "mcp:read")
	ferramentas := map[string]map[string]any{
		"extrato_pessoa":          {"pessoa_id": x.cliente},
		"extrato_credito_cliente": {"cliente_id": x.cliente},
		"credito_cliente":         {"cliente_id": x.cliente},
	}

	expect(t, campos17(c, "empresa", "", map[string]string{"credito": "ocultar"}), 200)
	execSys(t, h, `UPDATE acesso_config SET modo = '{"*":"ativo"}'::jsonb WHERE tenant_id = (SELECT tenant_id FROM pessoas WHERE id = $1)`, x.cliente)

	recusa := func(onde string, r resp) {
		t.Helper()
		if r.Status != 403 || !strings.Contains(string(r.Body), "consultar dados de crédito") {
			t.Errorf("%s: esperava a recusa por crédito, veio %d %s", onde, r.Status, r.Body)
		}
	}
	for _, rota := range extratos {
		recusa(rota, c.do("GET", rota, nil))
	}
	recusa("e-mail", c.do("POST", "/v1/pessoas/"+x.cliente+"/extrato/email", map[string]any{}))
	for nome, args := range ferramentas {
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil || !res.IsError || !strings.Contains(textoMCP(res), "consultar dados de crédito") {
			t.Errorf("%s no MCP: %v %s", nome, err, textoMCP(res))
		}
	}
	expect(t, c.do("GET", "/v1/pessoas/"+forn+"/extrato", nil), 200)
	expect(t, c.do("GET", "/v1/pessoas/"+forn+"/extrato/arquivo?formato=csv", nil), 200)
}

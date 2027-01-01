package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/br"
)

// PRECO-76 (gestaoclick-63b): a lista de variações do chat, a sugestão de pedido do CRM e os alternativos mostram o preço da loja.
// Dados inventados.

func TestPrecoNaLojaVariacoesDoChat(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Preço Loja Chat")
	x := montarVendas(t, c)
	opcoes := func() map[string]string {
		t.Helper()
		escolha := tipoCartao(falarVivo(t, c, "adiciona sabonete"), "escolha")
		if escolha == nil {
			t.Fatal("o chat deveria perguntar a variação")
		}
		out := map[string]string{}
		for _, o := range escolha["opcoes"].([]any) {
			m := o.(map[string]any)
			out[m["id"].(string)] = m["detalhe"].(string)
		}
		return out
	}

	// variação só com preço em tabela (produto não tem preço de venda no cadastro): nunca R$ 0,00
	antes := opcoes()
	if antes[x.coco] == "R$ 0,00" || antes[x.coco] == "" || antes[x.limao] != "R$ 20,00" {
		t.Fatalf("sem tabela própria: %v", antes)
	}
	tabelaPropriaNoBanco(t, h, tenantDoItem(t, h, x.coco), x.b.loja, x.coco, "17.00")
	depois := opcoes()
	if depois[x.coco] != "R$ 17,00" || depois[x.limao] != "R$ 20,00" {
		t.Fatalf("com tabela própria: %v", depois)
	}
}

func TestPrecoNaLojaSugestaoEAlternativos(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Preço Loja CRM")
	p := c.produtos(t, "Café Loja", "Chá Loja")
	cafe, cha := p[0], p[1]
	execSys(t, h, `UPDATE item_precos SET valor = 10 WHERE item_id = ANY($1::uuid[])`, p)
	// saldo nas duas lojas, para o alternativo ser oferecido na venda em qualquer uma
	for _, loja := range []string{c.x.lojaA, c.x.lojaB} {
		execSys(t, h, `INSERT INTO item_lojas (tenant_id, item_id, loja_id) SELECT tenant_id, id, $2 FROM itens WHERE id = ANY($1::uuid[]) ON CONFLICT DO NOTHING`, p, loja)
		execSys(t, h, `UPDATE item_lojas SET atual = 5 WHERE item_id = ANY($1::uuid[]) AND loja_id = $2`, p, loja)
	}
	cli := c.clientes[0]
	// o café saiu em dois pedidos e ficou fora do último: entra na sugestão
	c.venda(t, h, cli, 901, 20, "20.00", cafe)
	c.venda(t, h, cli, 902, 13, "20.00", cafe)
	c.venda(t, h, cli, 903, 6, "10.00", cha)
	expect(t, c.x.admin.do("POST", "/v1/produtos/"+cafe+"/alternativos", map[string]any{"alternativo_id": cha}), 201)

	confere := func(onde string, sessao *client, doCafe, doCha string) {
		t.Helper()
		r := sessao.do("GET", "/v1/crm-campo/clientes/"+cli+"/sugestao-pedido", nil)
		expect(t, r, 200)
		igualPreco(t, onde+": sugestão", itemDa(t, r.M(), "Café Loja")["preco"], doCafe)
		igualPreco(t, onde+": catálogo de campo", precoDaLinha(t, "campo", objetoDaResposta(t, sessao, "/v1/campo/catalogo?per_page=100", cafe)), doCafe)
		igualPreco(t, onde+": alternativos na ficha", alternativosDe(t, sessao, cafe)[0]["preco"], doCha)
		alts := comSaldoDe(t, sessao, cafe, "100")["alternativas"].([]any)
		igualPreco(t, onde+": alternativos na venda", alts[0].(map[string]any)["preco"], doCha)
	}
	confere("sem tabela própria", c.x.admin, "10.00", "10.00")

	tabelaPropriaNoBanco(t, h, tenantDoItem(t, h, cafe), c.x.lojaA, cafe, "7.00")
	execSys(t, h, `INSERT INTO item_precos (tenant_id, item_id, tabela_id, valor) SELECT tenant_id, $2, tabela_id, 8 FROM item_precos WHERE item_id = $1 AND valor = 7`, cafe, cha)
	confere("na loja com preço próprio", sessaoNaLoja(t, h, c.x.admin, c.x.lojaA), "7.00", "8.00")
	confere("na outra loja", sessaoNaLoja(t, h, c.x.admin, c.x.lojaB), "10.00", "10.00")

	s := h.sessaoMCP(t, sessaoNaLoja(t, h, c.x.admin, c.x.lojaA), "mcp:read")
	for nome, caso := range map[string]struct {
		args map[string]any
		quer string
	}{
		"sugestao_pedido_cliente":  {map[string]any{"cliente_id": cli}, `"preco":"7.00"`},
		"listar_alternativos_item": {map[string]any{"produto_id": cafe}, `"preco":"8.00"`},
	} {
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: caso.args})
		if err != nil || res.IsError || !strings.Contains(textoMCP(res), caso.quer) {
			t.Fatalf("%s no MCP: %v %s", nome, err, textoMCP(res))
		}
	}
}

// PRECO-76 (CEL-DEPOIS, cel-04): quem não vê o crédito do cliente não recebe do Cliente 360 os títulos vencidos, o total nem o aviso.
func TestCliente360SemCreditoNaoEnviaTitulos(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "360 Sem Credito")
	cli := c.clientes[0]
	execSys(t, h, `INSERT INTO lancamentos(id,tenant_id,loja_id,numero,tipo,descricao,competencia,vencimento,valor,pessoa_id,plano_conta_id,forma_pagamento_id,conta_bancaria_id,situacao_id,origem)
		SELECT gen_random_uuid(), l.tenant_id, l.id, 9101, 'receber', 'Duplicata 7001', current_date - 40, current_date - 30, 640.40, $2,
		       (SELECT id FROM plano_contas WHERE tenant_id = l.tenant_id ORDER BY id LIMIT 1), (SELECT id FROM formas_pagamento WHERE tenant_id = l.tenant_id ORDER BY id LIMIT 1),
		       (SELECT id FROM contas_bancarias WHERE tenant_id = l.tenant_id ORDER BY id LIMIT 1),
		       (SELECT id FROM situacoes_financeiro WHERE tenant_id = l.tenant_id AND NOT quitado ORDER BY ordem LIMIT 1), 'manual'
		FROM lojas l WHERE l.id = $1`, c.x.lojaA, cli)
	vendedor, _ := funcionarioComAcesso(t, h, c.x.admin, "Agente Sem Credito", []string{"rotas.ver", "cadastros.clientes.ver", "config.chaves_api"}, []string{c.x.lojaA})
	rota := "/v1/crm-campo/clientes/" + cli + "/360"
	antes := vendedor.do("GET", rota, nil)
	expect(t, antes, 200)
	if antes.M()["total_vencido"] != "640.40" || len(antes.M()["titulos_vencidos"].([]any)) != 1 {
		t.Fatalf("com acesso ao crédito: %s", antes.Body)
	}

	expect(t, campos17(c.x.admin, "empresa", "", map[string]string{"credito": "ocultar"}), 200)
	execSys(t, h, `UPDATE acesso_config SET modo = '{"*":"ativo"}'::jsonb WHERE tenant_id = (SELECT tenant_id FROM pessoas WHERE id = $1)`, cli)
	confere := func(onde, corpo string) {
		t.Helper()
		if strings.Contains(corpo, "640.40") || strings.Contains(corpo, "640,40") || strings.Contains(corpo, "Duplicata 7001") {
			t.Fatalf("%s: os valores vencidos foram enviados: %s", onde, corpo)
		}
	}
	r := vendedor.do("GET", rota, nil)
	expect(t, r, 200)
	confere("HTTP", string(r.Body))
	if r.M()["total_vencido"] != "" || len(r.M()["titulos_vencidos"].([]any)) != 0 {
		t.Fatalf("sem acesso ao crédito: %s", r.Body)
	}
	res, err := h.sessaoMCP(t, vendedor, "mcp:read").CallTool(context.Background(), &mcp.CallToolParams{Name: "ver_cliente_360", Arguments: map[string]any{"cliente_id": cli}})
	if err != nil || res.IsError {
		t.Fatalf("ver_cliente_360: %v %s", err, textoMCP(res))
	}
	confere("MCP", textoMCP(res))
}

// N1: a ficha do produto recebe o preço da loja atual em campo à parte; as tabelas, que a edição lê e grava, não mudam.
func TestPrecoNaLojaNaFichaDoProduto(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Preço Loja Ficha")
	cafe := c.produtos(t, "Café Ficha")[0]
	execSys(t, h, `UPDATE item_precos SET valor = 10 WHERE item_id = $1`, cafe)
	x := montarVendas(t, c.x.admin)
	execSys(t, h, `UPDATE item_precos SET valor = 20 WHERE item_id = $1`, x.coco)
	tabelaPropriaNoBanco(t, h, tenantDoItem(t, h, cafe), c.x.lojaA, cafe, "7.00")
	execSys(t, h, `INSERT INTO item_precos (tenant_id, item_id, tabela_id, valor) SELECT tenant_id, $2, tabela_id, 17 FROM item_precos WHERE item_id = $1 AND valor = 7`, cafe, x.coco)
	pai := ""
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT pai_id::text FROM itens WHERE id = $1`, x.coco).Scan(&pai); err != nil {
		t.Fatal(err)
	}
	ficha := func(loja, id string) map[string]any {
		t.Helper()
		r := sessaoNaLoja(t, h, c.x.admin, loja).do("GET", "/v1/produtos/"+id, nil)
		expect(t, r, 200)
		return r.M()
	}
	variacao := func(m map[string]any, id string) map[string]any {
		t.Helper()
		for _, v := range m["variacoes"].([]any) {
			if v.(map[string]any)["id"] == id {
				return v.(map[string]any)
			}
		}
		t.Fatalf("variação ausente: %v", m["variacoes"])
		return nil
	}

	a := ficha(c.x.lojaA, cafe)
	igualPreco(t, "loja com preço próprio", a["preco_na_loja"], "7.00")
	if a["preco_loja_nome"] == "" || a["preco_loja_nome"] == nil {
		t.Fatalf("sem o nome da loja: %v", a)
	}
	padrao := a["precos"].([]any)[0].(map[string]any)
	igualPreco(t, "a tabela padrão não muda", padrao["valor"], "10.00")
	if b := ficha(c.x.lojaB, cafe); b["preco_na_loja"] != nil || b["preco_loja_nome"] != nil {
		t.Fatalf("na outra loja: %v %v", b["preco_na_loja"], b["preco_loja_nome"])
	}
	va := variacao(ficha(c.x.lojaA, pai), x.coco)
	igualPreco(t, "variação na loja", va["preco_na_loja"], "17.00")
	igualPreco(t, "variação na tabela padrão", va["valor"], "20.00")
	if vb := variacao(ficha(c.x.lojaB, pai), x.coco); vb["preco_na_loja"] != nil {
		t.Fatalf("variação na outra loja: %v", vb)
	}

	s := h.sessaoMCP(t, sessaoNaLoja(t, h, c.x.admin, c.x.lojaA), "mcp:read")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "ver_produto", Arguments: map[string]any{"id": cafe}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"preco_na_loja":"7.00"`) {
		t.Fatalf("ver_produto no MCP: %v %s", err, textoMCP(res))
	}
}

// N2: o pedido em edição fica fora do crédito usado (limite 1000, venda de 600), como na conferência ao salvar.
func TestCreditoSemOPedidoEmEdicao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Credito Em Edicao")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Mercearia Edição", "documento": "52998224725", "limite_credito": "1000.00"})
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	r = c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Aprovada a faturar", "cor": "verde", "lanca_estoque": true})
	expect(t, r, 201)
	vence := br.DataEm(time.Now().AddDate(0, 0, 30))
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": cli, "data": br.Hoje(), "situacao_id": r.M()["id"],
		"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "6", "valor_unit": "100.00"}},
		"parcelas": []map[string]any{{"vencimento": vence, "valor": "600.00", "forma_id": x.formaDinheiro}}})
	expect(t, r, 201)
	pedido := r.M()["id"].(string)
	comprometido := func(query string) any {
		t.Helper()
		r := c.do("GET", "/v1/clientes/"+cli+query, nil)
		expect(t, r, 200)
		return r.M()["limite_comprometido"]
	}
	if v := comprometido(""); v != "600.00" {
		t.Fatalf("na ficha: %v", v)
	}
	if v := comprometido("?sem_pedido=" + pedido); v != "0.00" {
		t.Fatalf("editando o pedido: %v", v)
	}
}

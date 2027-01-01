package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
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

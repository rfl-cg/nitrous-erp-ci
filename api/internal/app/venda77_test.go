package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/br"
)

// VENDA-77: quem não vê o crédito não recebe os títulos na linha do tempo; a ficha do cliente na conversa informa limite e
// disponível; o total da contagem de quem conta não depende das 200 leituras devolvidas. Dados inventados.

// tituloAReceber grava direto uma conta a receber em aberto do cliente, com vencimento a `dias` de hoje.
func tituloAReceber(t *testing.T, h *harness, loja, cliente string, numero, dias int, valor string) {
	t.Helper()
	execSys(t, h, `INSERT INTO lancamentos(id,tenant_id,loja_id,numero,tipo,descricao,competencia,vencimento,valor,pessoa_id,plano_conta_id,forma_pagamento_id,conta_bancaria_id,situacao_id,origem)
		SELECT gen_random_uuid(), l.tenant_id, l.id, $3::int, 'receber', 'Duplicata ' || $3::int, current_date - 40, current_date + $4::int, $5::numeric, $2,
		       (SELECT id FROM plano_contas WHERE tenant_id = l.tenant_id ORDER BY id LIMIT 1), (SELECT id FROM formas_pagamento WHERE tenant_id = l.tenant_id ORDER BY id LIMIT 1),
		       (SELECT id FROM contas_bancarias WHERE tenant_id = l.tenant_id ORDER BY id LIMIT 1),
		       (SELECT id FROM situacoes_financeiro WHERE tenant_id = l.tenant_id AND NOT quitado ORDER BY ordem LIMIT 1), 'manual'
		FROM lojas l WHERE l.id = $1`, loja, cliente, numero, dias, valor)
}

func TestLinhaDoTempoSemCreditoNaoEnviaTitulos(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Linha Sem Credito")
	cli := c.clientes[0]
	tituloAReceber(t, h, c.x.lojaA, cli, 9201, -30, "640.40")
	usuario, _ := funcionarioComAcesso(t, h, c.x.admin, "Agente Linha", []string{"financeiro.receber.ver", "cadastros.clientes.ver", "config.chaves_api"}, []string{c.x.lojaA})

	antes := linhaTempo(t, usuario, cli, "", 200)
	if !antes.tem("financeiro", "vencido") {
		t.Fatalf("com acesso ao crédito: %+v", antes.Itens)
	}

	expect(t, campos17(c.x.admin, "empresa", "", map[string]string{"credito": "ocultar"}), 200)
	execSys(t, h, `UPDATE acesso_config SET modo = '{"*":"ativo"}'::jsonb WHERE tenant_id = (SELECT tenant_id FROM pessoas WHERE id = $1)`, cli)
	confere := func(onde, corpo string) {
		t.Helper()
		for _, x := range []string{"640.40", "640,40", "9201", `"chave":"financeiro"`} {
			if strings.Contains(corpo, x) {
				t.Fatalf("%s: dado financeiro enviado (%s): %s", onde, x, corpo)
			}
		}
	}
	for _, q := range []string{"", "?tipos=financeiro"} {
		r := usuario.do("GET", "/v1/clientes/"+cli+"/linha-do-tempo"+q, nil)
		expect(t, r, 200)
		confere("HTTP"+q, string(r.Body))
	}
	res, err := h.sessaoMCP(t, usuario, "mcp:read").CallTool(context.Background(), &mcp.CallToolParams{Name: "linha_do_tempo_cliente", Arguments: map[string]any{"cliente_id": cli}})
	if err != nil || res.IsError {
		t.Fatalf("linha_do_tempo_cliente: %v %s", err, textoMCP(res))
	}
	confere("MCP", textoMCP(res))
}

func TestFichaDoClienteNaConversaInformaLimiteEDisponivel(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Credito Na Conversa")
	x := montarVendas(t, c)
	execSys(t, h, `UPDATE pessoas SET limite_credito = 1000 WHERE id = $1`, x.cliente)
	tituloAReceber(t, h, x.b.loja, x.cliente, 9301, 10, "150.00")
	// venda aprovada que ainda não lançou financeiro: também ocupa o limite
	r := c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Aprovada a faturar", "cor": "verde", "lanca_estoque": true})
	expect(t, r, 201)
	vence := br.DataEm(time.Now().AddDate(0, 0, 30))
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": br.Hoje(), "situacao_id": r.M()["id"],
		"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "6", "valor_unit": "100.00"}},
		"parcelas": []map[string]any{{"vencimento": vence, "valor": "600.00", "forma_id": x.formaDinheiro}}})
	expect(t, r, 201)

	perg := func(quem *client) string {
		t.Helper()
		return falarVivo(t, quem, "o mercado serra esta devendo")["mensagem"].(string)
	}
	msg := perg(c)
	for _, quer := range []string{"saldo devedor de R$ 150,00", "Limite de crédito: R$ 1.000,00", "Crédito disponível: R$ 250,00"} {
		if !strings.Contains(msg, quer) {
			t.Fatalf("com acesso, falta %q: %q", quer, msg)
		}
	}

	vendedor, _ := funcionarioComAcesso(t, h, c, "Agente Conversa", []string{"vendas.orcamentos.criar", "cadastros.clientes.ver"}, []string{x.b.loja})
	expect(t, campos17(c, "empresa", "", map[string]string{"credito": "ocultar"}), 200)
	execSys(t, h, `UPDATE acesso_config SET modo = '{"*":"ativo"}'::jsonb WHERE tenant_id = (SELECT tenant_id FROM pessoas WHERE id = $1)`, x.cliente)
	msg = perg(vendedor)
	for _, nao := range []string{"150,00", "1.000,00", "250,00"} {
		if strings.Contains(msg, nao) {
			t.Fatalf("sem acesso ao crédito, veio %q: %q", nao, msg)
		}
	}
}

func TestContagemMinhasContaTodosOsProdutosAcimaDe200Leituras(t *testing.T) {
	h := setup(t)
	x := montarContagem(t, h, "Contagem 201")
	outro := x.produto(t, "Feijão 201", "5", "1")
	id := x.abrir(t, "Grande")
	expect(t, x.ler(t, x.contador, id, x.arroz, "1", nil), 201)
	expect(t, x.ler(t, x.contador, id, outro, "1", nil), 201)
	// mais 200 leituras do segundo produto: a do primeiro sai das 200 devolvidas
	execSys(t, h, `INSERT INTO contagem_leituras (id, tenant_id, contagem_id, item_id, quantidade, modo, lida_em, contador_id, contador_nome, chave)
		SELECT gen_random_uuid(), tenant_id, contagem_id, item_id, 1, 'somar', lida_em + g * interval '1 second', contador_id, contador_nome, 'lote-' || g
		FROM contagem_leituras, generate_series(1, 200) g WHERE contagem_id = $1 AND item_id = $2`, id, outro)

	r := x.contador.do("GET", "/v1/contagens/"+id+"/minhas", nil)
	expect(t, r, 200)
	if n := len(r.M()["leituras"].([]any)); n != 200 {
		t.Fatalf("leituras devolvidas: %d", n)
	}
	contados, _ := r.M()["contados"].([]any)
	if len(contados) != 2 {
		t.Fatalf("produtos contados: %v", r.M()["contados"])
	}
	semSaldo(t, "minhas", r.Body)
	// a chave só vê o que ela mesma contou; o campo com o total vai junto no MCP
	res, err := h.sessaoMCP(t, x.c, "mcp:read", "mcp:write").CallTool(context.Background(), &mcp.CallToolParams{Name: "minhas_leituras_contagem", Arguments: map[string]any{"contagem_id": id}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"contados":[]`) {
		t.Fatalf("minhas_leituras_contagem: %v %s", err, textoMCP(res))
	}
}

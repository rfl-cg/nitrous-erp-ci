package app_test

import (
	"strings"
	"testing"
)

// MCP-59: as ferramentas novas de bancos, boletos e conciliação chamam o mesmo service das rotas HTTP. Excluir o extrato e desfazer a conciliação de uma linha
// (dinheiro e histórico) só passam pela fila de aprovação, mesmo com a classe em «liberar»; a chave Pix da conta e o que mais o service esconde de quem não tem
// a permissão continuam escondidos pelo MCP. Nenhuma chamada real a banco: o extrato é um OFX de teste e nenhuma conta é conectada pela API.
func TestBancosMCPParidadePorOperacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Bancos MCP paridade")
	fin := montarFin(t, c)
	regrasMCP(t, c, true, map[string]string{"financeiro": "liberar", "sistema": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente paridade bancos")

	// Leituras de boletos: passam pelo service (permissão, loja e filtros são os dele).
	for _, ferr := range []string{"listar_bancos_boleto", "listar_remessas_boleto", "listar_retornos_boleto", "listar_recebimentos_para_boleto"} {
		if res := ag.chama(ferr, map[string]any{}); res.IsError {
			t.Fatalf("%s: %s", ferr, textoMCP(res))
		}
	}
	if res := ag.chama("eventos_boleto", map[string]any{"id": "nao-e-uuid"}); !res.IsError {
		t.Fatalf("id malformado deve ser recusado: %s", textoMCP(res))
	}

	// O extrato: ler, ignorar a linha (risco baixo, classe liberada) e a fila para desfazer e excluir.
	extrato, _ := importarOFX(t, c, fin.conta,
		lancOFX{"20261117", "-49.90", "MCP59-T1", "TARIFA PACOTE SERV"},
		lancOFX{"20261118", "150.00", "MCP59-P1", "PIX RECEBIDO CLIENTE EXEMPLO"})
	if res := ag.chama("ver_extrato_bancario", map[string]any{"id": extrato}); res.IsError || !strings.Contains(textoMCP(res), extrato) {
		t.Fatalf("ver_extrato_bancario deve devolver o extrato: %s", textoMCP(res))
	}
	if res := ag.chama("listar_lotes_conciliacao", map[string]any{"id": extrato}); res.IsError {
		t.Fatalf("listar_lotes_conciliacao: %s", textoMCP(res))
	}
	tarifa := linhasDe(t, c, extrato)["MCP59-T1"].ID
	if res := ag.chama("candidatos_linha_extrato", map[string]any{"extrato_id": extrato, "linha_id": tarifa}); res.IsError {
		t.Fatalf("candidatos_linha_extrato: %s", textoMCP(res))
	}
	if res := ag.chama("ignorar_linha_extrato", map[string]any{"extrato_id": extrato, "linha_id": tarifa}); res.IsError {
		t.Fatalf("ignorar_linha_extrato: %s", textoMCP(res))
	}
	if sit := linhasDe(t, c, extrato)["MCP59-T1"].Situacao; sit != "ignorada" {
		t.Fatalf("a linha deveria estar ignorada, está %q", sit)
	}

	// Desfazer a linha só pela fila: o pedido fica pendente, a linha segue ignorada até uma pessoa aprovar, e rejeitar não desfaz.
	pedido := pendenteDe(t, ag.chama("desfazer_linha_extrato", map[string]any{"extrato_id": extrato, "linha_id": tarifa}))
	if sit := linhasDe(t, c, extrato)["MCP59-T1"].Situacao; sit != "ignorada" {
		t.Fatalf("antes da aprovação a linha continua ignorada, está %q", sit)
	}
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/rejeitar", map[string]any{"motivo": "Teste sem desfazer"}), 200)
	if sit := linhasDe(t, c, extrato)["MCP59-T1"].Situacao; sit != "ignorada" {
		t.Fatalf("pedido rejeitado não desfaz a linha, está %q", sit)
	}
	pedido = pendenteDe(t, ag.chama("desfazer_linha_extrato", map[string]any{"extrato_id": extrato, "linha_id": tarifa}))
	aprovarPedidoMCP(t, c, pedido)
	if sit := linhasDe(t, c, extrato)["MCP59-T1"].Situacao; sit != "pendente" {
		t.Fatalf("aprovado, a linha volta a pendente, está %q", sit)
	}

	// Excluir o extrato só pela fila: o extrato existe até a aprovação.
	pedido = pendenteDe(t, ag.chama("excluir_extrato_bancario", map[string]any{"id": extrato}))
	expect(t, c.do("GET", "/v1/financeiro/extratos/"+extrato, nil), 200)
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/rejeitar", map[string]any{"motivo": "Teste sem excluir"}), 200)
	expect(t, c.do("GET", "/v1/financeiro/extratos/"+extrato, nil), 200)
	pedido = pendenteDe(t, ag.chama("excluir_extrato_bancario", map[string]any{"id": extrato}))
	aprovarPedidoMCP(t, c, pedido)
	expect(t, c.do("GET", "/v1/financeiro/extratos/"+extrato, nil), 404)
}

// MCP-59: a leitura da conta passa pelo service, então a chave Pix inteira só aparece para quem tem financeiro.auxiliares.ver: o agente de quem só vê contas a
// pagar recebe a chave mascarada, igual à tela. Nenhuma ferramenta monta o JSON da conta por conta própria.
func TestBancosMCPChavePixContinuaEscondida(t *testing.T) {
	const chavePix = "pix-secreto-59@nitrous.test"
	h := setup(t)
	c, _ := h.empresa("Bancos MCP pix")
	r := c.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Conta com Pix", "banco": "Banco Teste", "saldo_inicial": "0,00", "pix_tipo": "email", "pix_chave": chavePix})
	expect(t, r, 201)
	conta := r.M()["id"].(string)

	// O dono (tem as opções auxiliares): o agente dele vê a chave inteira.
	dono, _ := novoAgente(t, h, c, "Agente dono pix", "mcp:read")
	if res := dono.chama("ver_conta_bancaria", map[string]any{"id": conta}); res.IsError || !strings.Contains(textoMCP(res), chavePix) {
		t.Fatalf("o agente de quem vê as opções auxiliares deve ver a chave Pix: %s", textoMCP(res))
	}

	// Uma funcionária que só vê contas a pagar (e pode criar chave de API): o agente dela recebe a chave mascarada.
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	r = c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Só contas a pagar", "permissoes": []string{"financeiro.pagar.ver", "config.chaves_api"}})
	expect(t, r, 201)
	grupo := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Analista pix", "email": "analista@pix.nitrous.test", "lojas": []string{loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": grupo, "senha": "analista-123"}}), 201)
	r = h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "analista@pix.nitrous.test", "senha": "analista-123"})
	expect(t, r, 200)
	u := &client{h: h, token: r.M()["access_token"].(string)}
	limitado, _ := novoAgente(t, h, u, "Agente analista pix", "mcp:read")
	res := limitado.chama("ver_conta_bancaria", map[string]any{"id": conta})
	if res.IsError {
		t.Fatalf("ver_conta_bancaria pelo agente de quem vê contas a pagar: %s", textoMCP(res))
	}
	if txt := textoMCP(res); strings.Contains(txt, chavePix) {
		t.Fatalf("a chave Pix inteira vazou para o agente sem financeiro.auxiliares.ver: %s", txt)
	}
	if res := limitado.chama("listar_contas_bancarias", map[string]any{}); res.IsError || strings.Contains(textoMCP(res), chavePix) {
		t.Fatalf("listar_contas_bancarias não pode trazer a chave inteira para quem não vê as opções auxiliares: %s", textoMCP(res))
	}
}

// MCP-61: emitir e cancelar boleto pelo agente só passam pela fila de aprovação, mesmo com a classe em «liberar» (financeiro.boletos.criar e editar entram em mcp:write).
// O banco é o simulado em memória (setupInter): nenhuma chamada real. Antes da aprovação nada muda no boleto nem no banco; rejeitar não cancela; aprovado, a pessoa que
// aprovou executa o mesmo service das rotas.
func TestBoletosMCPSoPelaFilaDeAprovacao(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Boletos MCP fila")
	regrasMCP(t, e.c, true, map[string]string{"financeiro": "liberar", "sistema": "liberar"})
	ag, _ := novoAgente(t, h, e.c, "Agente boletos")

	// Emitir: o pedido espera uma pessoa e nenhum boleto nasce até lá.
	ids := e.receber(t, nil)
	pedido := pendenteDe(t, ag.chama("emitir_boleto_inter", map[string]any{"lancamento_id": ids[0]}))
	if s := e.situacoesDoLancamento(t, h, ids[0]); s != "" {
		t.Fatalf("antes da aprovação não existe boleto do lançamento, mas há %q", s)
	}
	expect(t, e.c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/rejeitar", map[string]any{"motivo": "Teste sem emitir"}), 200)
	if s := e.situacoesDoLancamento(t, h, ids[0]); s != "" {
		t.Fatalf("pedido rejeitado não emite boleto, mas há %q", s)
	}
	pedido = pendenteDe(t, ag.chama("emitir_boleto_inter", map[string]any{"lancamento_id": ids[0]}))
	aprovarPedidoMCP(t, e.c, pedido)
	if s := e.situacoesDoLancamento(t, h, ids[0]); s == "" {
		t.Fatal("aprovado, o boleto deve ser emitido")
	}

	// Cancelar: o boleto emitido só cancela depois da aprovação.
	_, bol := e.emitir(t)
	id := bol["id"].(string)
	pedido = pendenteDe(t, ag.chama("cancelar_boleto", map[string]any{"id": id}))
	if sit := e.boleto(t, id)["situacao"]; sit == "cancelado" {
		t.Fatalf("antes da aprovação o boleto não está cancelado, está %q", sit)
	}
	expect(t, e.c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/rejeitar", map[string]any{"motivo": "Teste sem cancelar"}), 200)
	if sit := e.boleto(t, id)["situacao"]; sit == "cancelado" {
		t.Fatalf("pedido rejeitado não cancela o boleto, está %q", sit)
	}
	pedido = pendenteDe(t, ag.chama("cancelar_boleto", map[string]any{"id": id}))
	aprovarPedidoMCP(t, e.c, pedido)
	if sit := e.boleto(t, id)["situacao"]; sit != "cancelado" {
		t.Fatalf("aprovado, o boleto fica cancelado, está %q", sit)
	}

	// Desfazer o lote de conciliação (estorna baixas): com a classe em «liberar» também não executa direto, só vira pedido (decisão do orquestrador, como desfazer_linha_extrato).
	pedido = pendenteDe(t, ag.chama("desfazer_lote_conciliacao", map[string]any{"extrato_id": "00000000-0000-0000-0000-000000000002", "lote_id": "00000000-0000-0000-0000-000000000001"}))
	expect(t, e.c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/rejeitar", map[string]any{"motivo": "Teste sem desfazer"}), 200)
}

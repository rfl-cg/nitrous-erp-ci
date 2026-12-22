package app_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// agentesDeGrupo devolve como criar o agente de uma pessoa só com as permissões dadas (chave mcp:read e mcp:write) e como contar os
// pedidos de aprovação da empresa.
func agentesDeGrupo(t *testing.T, h *harness, dono *client) (agente func(grupo string, perms ...string) *agenteMCP, pedidos func() int) {
	agente = func(grupo string, perms ...string) *agenteMCP {
		t.Helper()
		u, _ := usuarioNoGrupo(t, h, dono, grupo, append([]string{"config.chaves_api"}, perms...))
		a, _ := novoAgente(t, h, u, "Agente "+grupo)
		return a
	}
	pedidos = func() int {
		t.Helper()
		var l struct{ Total int }
		dono.do("GET", "/v1/aprovacoes-mcp", nil).JSON(&l)
		return l.Total
	}
	return agente, pedidos
}

// SEG-52: baixar, emitir e gerar notas em lote pelo agente. A aprovação roda com as permissões de quem aprova, então a chave sem o
// que o service confere não abre pedido (a ferramenta recusa na hora); com tudo, o pedido nasce como antes. No lote, «emitir» decide.
func TestMCPPedidoDeBaixaEDeNotaExigePermissaoDaChave(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("SEG52 Pedidos")
	regrasMCP(t, c, true, map[string]string{"fiscal": "pedir", "financeiro": "pedir"})
	agente, pedidos := agentesDeGrupo(t, h, c)
	id := uuid.NewString()
	baixa := map[string]any{"tipo": "pagar", "id": id, "campos": map[string]any{}}
	emissao := map[string]any{"id": id}
	lote := map[string]any{"modelo": 65, "pedido_ids": []string{id}}
	rascunhos := map[string]any{"modelo": 65, "pedido_ids": []string{id}, "emitir": false}

	soVer := agente("Só ver SEG52", "financeiro.pagar.ver", "financeiro.receber.ver", "fiscal.notas.ver", "vendas.vendas.ver")
	rascunhista := agente("Rascunho SEG52", "fiscal.notas.ver", "fiscal.notas.criar", "vendas.vendas.ver")
	soPagar := agente("Baixa a pagar SEG52", "financeiro.baixar", "financeiro.pagar.ver")
	semVerNota := agente("Sem ver nota SEG52", "fiscal.notas.emitir")
	for nome, caso := range map[string]struct {
		a    *agenteMCP
		tool string
		args map[string]any
	}{
		"baixa sem financeiro.baixar":         {soVer, "baixar_lancamento", baixa},
		"baixa a receber vendo só a pagar":    {soPagar, "baixar_lancamento", map[string]any{"tipo": "receber", "id": id, "campos": map[string]any{}}},
		"em massa a receber vendo só a pagar": {soPagar, "baixar_lancamentos_em_massa", map[string]any{"tipo": "receber", "ids": []string{id}}},
		"emissão sem fiscal.notas.emitir":     {soVer, "emitir_nfe", emissao},
		"emissão sem fiscal.notas.ver":        {semVerNota, "emitir_nfe", emissao},
		"lote sem fiscal.notas.criar":         {soVer, "gerar_notas_em_lote", rascunhos},
		"lote que emite sem emitir":           {rascunhista, "gerar_notas_em_lote", lote},
		"lote «emitir» true sem permissão":    {rascunhista, "gerar_notas_em_lote", map[string]any{"modelo": 65, "pedido_ids": []string{id}, "emitir": true}},
	} {
		if res := caso.a.chama(caso.tool, caso.args); !res.IsError || strings.Contains(textoMCP(res), "aguardando_aprovacao") {
			t.Errorf("%s: a ferramenta deve recusar na hora: %s", nome, textoMCP(res))
		}
	}
	if n := pedidos(); n != 0 {
		t.Fatalf("chave recusada não abre pedido: %d", n)
	}

	// quem tem o que o service confere continua abrindo o pedido, inclusive o lote só de rascunhos sem fiscal.notas.emitir
	pendenteDe(t, rascunhista.chama("gerar_notas_em_lote", rascunhos))
	completo := agente("Completo SEG52", "financeiro.pagar.ver", "financeiro.baixar", "fiscal.notas.ver", "fiscal.notas.criar", "fiscal.notas.emitir", "vendas.vendas.ver")
	pendenteDe(t, completo.chama("baixar_lancamento", baixa))
	pendenteDe(t, completo.chama("emitir_nfe", emissao))
	pendenteDe(t, completo.chama("gerar_notas_em_lote", lote))
	if n := pedidos(); n != 4 {
		t.Fatalf("esperava 4 pedidos, veio %d", n)
	}
}

// SEG-52: o envio de recibo ou fatura recusado (sem «ver», recibo de lançamento aberto) não gasta o teto de envios do lançamento.
func TestEnvioDocumentoRecusadoNaoGastaTeto(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("SEG52 Teto Envio")
	b := montarFin(t, c)
	id := novoLanc(t, c, "receber", b.receber(nil))
	url := "/v1/financeiro/contas-a-receber/" + id + "/"
	para := map[string]any{"para": "teto.seg52@nitrous.test"}
	semVer, _ := usuarioNoGrupo(t, h, c, "Edita sem ver SEG52", []string{"financeiro.receber.editar"})

	for range 11 { // mais que o teto de 10 por lançamento
		expect(t, semVer.do("POST", url+"fatura/email", para), 403)
		expect(t, c.do("POST", url+"recibo/email", para), 409)
	}
	// SEG-53: destinatário inválido também é recusa e não gasta o teto
	for range 11 {
		expect(t, c.do("POST", url+"fatura/email", map[string]any{"para": "sem-arroba"}), 422)
	}
	for range 10 {
		expect(t, c.do("POST", url+"fatura/email", para), 200)
	}
	expect(t, c.do("POST", url+"fatura/email", para), 429)
	if l := enviosLanc(t, c, "contas-a-receber", id); len(l) != 10 {
		t.Fatalf("esperava os 10 envios feitos: %d", len(l))
	}
}

// SEG-53: as demais escritas de risco alto só viram pedido com a permissão do service; nas de lançamento, a do lado dado em «tipo».
func TestMCPPedidoDeRiscoAltoExigePermissaoDaChave(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("SEG53 Pedidos")
	regrasMCP(t, c, true, map[string]string{"fiscal": "pedir", "financeiro": "pedir", "estoque": "pedir", "cadastros": "pedir", "vendas_compras": "pedir"})
	agente, pedidos := agentesDeGrupo(t, h, c)
	id := uuid.NewString()
	cancelarNFe := map[string]any{"id": id, "justificativa": "Cancelamento de teste do SEG-53"}
	soVer := agente("Só ver SEG53", "financeiro.pagar.ver", "financeiro.receber.ver", "fiscal.notas.ver", "vendas.vendas.ver", "estoque.compras.ver")
	soPagar := agente("Financeiro a pagar SEG53", "financeiro.pagar.ver", "financeiro.pagar.excluir", "financeiro.baixar")
	for nome, caso := range map[string]struct {
		a    *agenteMCP
		tool string
		args map[string]any
	}{
		"cancelar nota sem cancelar":   {soVer, "cancelar_nfe", cancelarNFe},
		"excluir compras sem excluir":  {soVer, "excluir_compras", map[string]any{"ids": []string{id}}},
		"excluir a receber só a pagar": {soPagar, "excluir_lancamentos", map[string]any{"tipo": "receber", "ids": []string{id}}},
		"estorno a receber só a pagar": {soPagar, "cancelar_confirmacao_lancamento", map[string]any{"tipo": "receber", "id": id}},
		"link sem cobrar no MP":        {soVer, "criar_link_pagamento", map[string]any{"lancamento_id": id}},
		"tabela de preço sem excluir":  {soVer, "excluir_tabela_preco", map[string]any{"id": id}},
	} {
		if res := caso.a.chama(caso.tool, caso.args); !res.IsError || strings.Contains(textoMCP(res), "aguardando_aprovacao") {
			t.Errorf("%s: a ferramenta deve recusar na hora: %s", nome, textoMCP(res))
		}
	}
	if n := pedidos(); n != 0 {
		t.Fatalf("chave recusada não abre pedido: %d", n)
	}
	pendenteDe(t, soPagar.chama("excluir_lancamentos", map[string]any{"tipo": "pagar", "ids": []string{id}}))
	completo := agente("Cancela nota SEG53", "fiscal.notas.ver", "fiscal.notas.cancelar")
	pendenteDe(t, completo.chama("cancelar_nfe", cancelarNFe))
	if n := pedidos(); n != 2 {
		t.Fatalf("esperava 2 pedidos, veio %d", n)
	}
}

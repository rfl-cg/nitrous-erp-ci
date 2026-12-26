package app_test

import (
	"strings"
	"testing"
)

// MCP-05: opções auxiliares do Financeiro, contas fixas e transferências entre contas pelo MCP, no mesmo service das rotas HTTP.

func contasDoTipo(t *testing.T, c *client, tipo string) []map[string]any {
	t.Helper()
	var p struct {
		Items []map[string]any `json:"items"`
	}
	r := c.do("GET", "/v1/financeiro/contas-a-"+tipo+"?per_page=200", nil)
	expect(t, r, 200)
	r.JSON(&p)
	return p.Items
}

// aprovada chama uma ferramenta que sempre exige aprovação humana (mesmo com a classe em «liberar»): confere que ficou pendente,
// aprova pela rota da tela e devolve o resultado da execução, ou o erro dela (a execução recusada aparece como «falhou»).
func aprovada(t *testing.T, c *client, ag *agenteMCP, ferramenta string, args map[string]any) (map[string]any, string) {
	t.Helper()
	res := ag.chama(ferramenta, args)
	if res.IsError {
		return nil, textoMCP(res) // recusada antes de pedir (validação do esquema)
	}
	pid := pendenteDe(t, res)
	r := c.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{})
	m := r.M()
	if m["estado"] == "falhou" {
		e, _ := m["erro_execucao"].(string)
		return nil, e
	}
	expect(t, r, 200)
	var out map[string]any
	if raw, ok := m["resultado"].(map[string]any); ok {
		out = raw
	}
	return out, ""
}

func aprovadaOK(t *testing.T, c *client, ag *agenteMCP, ferramenta string, args map[string]any) map[string]any {
	t.Helper()
	m, e := aprovada(t, c, ag, ferramenta, args)
	if e != "" {
		t.Fatalf("%s: %s", ferramenta, e)
	}
	return m
}

func TestMCPOpcoesAuxiliaresFinanceiro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Financeiro A")
	b := montarFin(t, c)
	regrasMCP(t, c, true, map[string]string{"financeiro": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente financeiro")

	// plano de contas: cria sob uma conta mãe, edita (versão), a velha é recusada, a rota HTTP vê, exclui
	var mae string
	for _, p := range itensDaLista(t, ag, "listar_plano_contas", map[string]any{"movimentacao": "pagamento"}) {
		if p["nivel"] == float64(2) {
			mae = p["id"].(string)
			break
		}
	}
	pc := mapaMCP(t, ag, "salvar_conta_plano", map[string]any{"conta_mae_id": mae, "nome": "Conta MCP"})
	pcID := pc["id"].(string)
	if pc["nivel"] != float64(3) {
		t.Fatalf("conta do plano: %v", pc)
	}
	pc2 := mapaMCP(t, ag, "salvar_conta_plano", map[string]any{"id": pcID, "nome": "Conta MCP 2", "versao": pc["atualizado_em"]})
	if pc2["nome"] != "Conta MCP 2" {
		t.Fatalf("edição: %v", pc2)
	}
	if r := ag.chama("salvar_conta_plano", map[string]any{"id": pcID, "nome": "Velha", "versao": pc["atualizado_em"]}); !r.IsError || !strings.Contains(textoMCP(r), "mudou") {
		t.Fatalf("a versão velha deveria ser recusada: %s", textoMCP(r))
	}
	if !listaTemID(lista(t, c, "/v1/financeiro/plano-contas"), pcID) {
		t.Fatal("a conta criada pelo MCP deveria aparecer na rota HTTP")
	}

	// categorias da DRE: cria ligando a conta, ordena com a posição carregada, a lista velha é recusada
	cat := mapaMCP(t, ag, "salvar_categoria_dre", map[string]any{"nome": "Categoria MCP", "tipo": "despesa", "conta_ids": []string{pcID}})
	catID := cat["id"].(string)
	if len(cat["contas"].([]any)) != 1 {
		t.Fatalf("categoria sem a conta ligada: %v", cat)
	}
	cats := itensDaLista(t, ag, "listar_categorias_dre", map[string]any{})
	var ids []string
	ordens, versoes := map[string]any{}, map[string]any{}
	for i := len(cats) - 1; i >= 0; i-- {
		id := cats[i]["id"].(string)
		ids = append(ids, id)
		ordens[id], versoes[id] = cats[i]["ordem"], cats[i]["atualizado_em"]
	}
	mapaMCP(t, ag, "ordenar_categorias_dre", map[string]any{"ids": ids, "ordens": ordens, "versoes": versoes})
	if r := ag.chama("ordenar_categorias_dre", map[string]any{"ids": ids, "ordens": ordens, "versoes": versoes}); !r.IsError {
		t.Fatal("a posição carregada ficou velha: deveria recusar")
	}
	// a conta ligada à categoria não sai do plano antes de desvincular; a categoria com conta não é excluída
	if r := ag.chama("excluir_categoria_dre", map[string]any{"id": catID}); !r.IsError || !strings.Contains(textoMCP(r), "conta") {
		t.Fatalf("categoria com conta ligada não pode ser excluída: %s", textoMCP(r))
	}
	mapaMCP(t, ag, "salvar_categoria_dre", map[string]any{"id": catID, "nome": "Categoria MCP", "tipo": "despesa", "conta_ids": []string{}})
	for ferr, id := range map[string]string{"excluir_categoria_dre": catID, "excluir_conta_plano": pcID} {
		if r := ag.chama(ferr, map[string]any{"id": id}); r.IsError {
			t.Fatalf("%s: %s", ferr, textoMCP(r))
		}
	}

	// conta bancária: cria, edita (versão), a velha é recusada; em uso não se exclui
	cb := aprovadaOK(t, c, ag, "salvar_conta_bancaria", map[string]any{"conta": map[string]any{"nome": "Banco MCP", "saldo_inicial": "50,00"}})
	cbID := cb["id"].(string)
	cb2 := aprovadaOK(t, c, ag, "salvar_conta_bancaria", map[string]any{"id": cbID, "conta": map[string]any{"nome": "Banco MCP 2", "saldo_inicial": "50,00", "versao": cb["atualizado_em"]}})
	if cb2["nome"] != "Banco MCP 2" {
		t.Fatalf("conta bancária: %v", cb2)
	}
	if _, e := aprovada(t, c, ag, "salvar_conta_bancaria", map[string]any{"id": cbID, "conta": map[string]any{"nome": "Velha", "versao": cb["atualizado_em"]}}); e == "" {
		t.Fatal("a versão velha deveria ser recusada")
	}
	if v := mapaMCP(t, ag, "ver_conta_bancaria", map[string]any{"id": cbID}); v["saldo"] != "50.00" {
		t.Fatalf("saldo: %v", v)
	}
	if m := mapaMCP(t, ag, "listar_contas_bancarias", map[string]any{}); len(m["items"].([]any)) < 3 {
		t.Fatalf("lista de contas: %v", m)
	}
	// excluir_conta_bancaria não exige aprovação (com «financeiro» em «liberar» executa na hora); conta com lançamento ligado é recusada
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(nil)), 201)
	if r := ag.chama("excluir_conta_bancaria", map[string]any{"id": b.conta}); !r.IsError || !strings.Contains(textoMCP(r), "Inative") {
		t.Fatalf("conta com lançamento ligado não pode ser excluída: %s", textoMCP(r))
	}

	// situação de lançamento: cria, edita, ordena, exclui
	sit := aprovadaOK(t, c, ag, "salvar_situacao_financeiro", map[string]any{"nome": "Conferida MCP", "cor": "azul"})
	sid := sit["id"].(string)
	s2 := aprovadaOK(t, c, ag, "salvar_situacao_financeiro", map[string]any{"id": sid, "nome": "Conferida MCP 2", "cor": "verde", "versao": sit["atualizado_em"]})
	if s2["nome"] != "Conferida MCP 2" {
		t.Fatalf("situação: %v", s2)
	}
	if _, e := aprovada(t, c, ag, "salvar_situacao_financeiro", map[string]any{"id": sid, "nome": "Velha", "cor": "azul", "versao": sit["atualizado_em"]}); e == "" {
		t.Fatal("a versão velha deveria ser recusada")
	}
	sits := itensDaLista(t, ag, "listar_situacoes_financeiro", map[string]any{})
	ids = nil
	for i := len(sits) - 1; i >= 0; i-- {
		ids = append(ids, sits[i]["id"].(string))
	}
	mapaMCP(t, ag, "ordenar_situacoes_financeiro", map[string]any{"ids": ids})
	if !listaTemID(lista(t, c, "/v1/financeiro/situacoes"), sid) {
		t.Fatal("a situação do MCP deveria aparecer na rota HTTP")
	}
	if r := ag.chama("excluir_situacao_financeiro", map[string]any{"id": sid}); r.IsError {
		t.Fatalf("excluir situação: %s", textoMCP(r))
	}

	// forma de pagamento
	fp := aprovadaOK(t, c, ag, "salvar_forma_financeiro", map[string]any{"forma": map[string]any{"nome": "Forma MCP", "tipo": "outro"}})
	fpID := fp["id"].(string)
	fp2 := aprovadaOK(t, c, ag, "salvar_forma_financeiro", map[string]any{"id": fpID, "forma": map[string]any{"nome": "Forma MCP 2", "tipo": "outro", "versao": fp["atualizado_em"]}})
	if fp2["nome"] != "Forma MCP 2" {
		t.Fatalf("forma: %v", fp2)
	}
	if !listaTemID(itensDaLista(t, ag, "listar_formas_financeiro", map[string]any{}), fpID) {
		t.Fatal("forma sumiu da lista")
	}

	// tabela de rateio
	tr := mapaMCP(t, ag, "salvar_tabela_rateio", map[string]any{"tabela": map[string]any{"nome": "Rateio MCP", "disponivel_em": "pagar",
		"itens": []map[string]any{{"plano_conta_id": b.despesa, "percentual": "60"}, {"plano_conta_id": b.despesa2, "percentual": "40"}}}})
	trID := tr["id"].(string)
	if r := ag.chama("salvar_tabela_rateio", map[string]any{"tabela": map[string]any{"nome": "Ruim", "disponivel_em": "pagar",
		"itens": []map[string]any{{"plano_conta_id": b.despesa, "percentual": "60"}}}}); !r.IsError {
		t.Fatal("rateio que não fecha em 100 deveria ser recusado")
	}
	if !listaTemID(itensDaLista(t, ag, "listar_tabelas_rateio", map[string]any{}), trID) {
		t.Fatal("rateio sumiu da lista")
	}

	// modelo de e-mail, configuração e numeração
	modelos := itensDaLista(t, ag, "listar_modelos_email_financeiro", map[string]any{})
	if len(modelos) != 3 {
		t.Fatalf("modelos: %v", modelos)
	}
	me := mapaMCP(t, ag, "salvar_modelo_email_financeiro", map[string]any{"modelo": "pix", "assunto": "Seu Pix [codigo]", "corpo": "Pague com [pix].", "versao": modeloDe(modelos, "pix")["atualizado_em"]})
	if me["assunto"] != "Seu Pix [codigo]" {
		t.Fatalf("modelo: %v", me)
	}
	cfg := mapaMCP(t, ag, "obter_config_financeiro", map[string]any{})
	args := map[string]any{"config": map[string]any{"texto_fatura": "Pague em dia."}}
	if cfg["atualizado_em"] != nil {
		args["versao"] = cfg["atualizado_em"]
	}
	mapaMCP(t, ag, "salvar_config_financeiro", args)
	var cfgHTTP map[string]any
	c.do("GET", "/v1/financeiro/configuracoes", nil).JSON(&cfgHTTP)
	if cfgHTTP["texto_fatura"] != "Pague em dia." {
		t.Fatalf("a configuração do MCP deveria valer na rota HTTP: %v", cfgHTTP)
	}
	num := mapaMCP(t, ag, "obter_numeracao_financeiro", map[string]any{})
	num2 := mapaMCP(t, ag, "salvar_numeracao_financeiro", map[string]any{"lancamentos": 900, "versao": num["atualizado_em"]})
	if num2["lancamentos"].(float64) != 900 {
		t.Fatalf("numeração: %v", num2)
	}

	// exclusões restantes
	for ferr, id := range map[string]string{"excluir_forma_financeiro": fpID, "excluir_tabela_rateio": trID, "excluir_conta_bancaria": cbID} {
		if r := ag.chama(ferr, map[string]any{"id": id}); r.IsError {
			t.Fatalf("%s: %s", ferr, textoMCP(r))
		}
	}
	if listaTemID(itensDaLista(t, ag, "listar_formas_financeiro", map[string]any{}), fpID) || listaTemID(itensDaLista(t, ag, "listar_tabelas_rateio", map[string]any{}), trID) {
		t.Fatal("os excluídos ainda aparecem")
	}
}

func TestMCPTransferenciaMovimentaAsDuasContas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Transferência A")
	b := montarFin(t, c)
	regrasMCP(t, c, true, map[string]string{"financeiro": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente transferência")

	args := map[string]any{"transferencia": map[string]any{"conta_origem_id": b.conta2, "conta_destino_id": b.conta, "valor": "250,00", "forma_pagamento_id": b.din, "vencimento": "2026-11-08"}}
	if _, e := aprovada(t, c, ag, "transferir_entre_contas", map[string]any{"transferencia": map[string]any{"conta_origem_id": b.conta, "conta_destino_id": b.conta, "valor": "10", "forma_pagamento_id": b.din}}); e == "" {
		t.Fatal("origem igual ao destino deveria ser recusada")
	}
	// mesmo com a classe em «liberar», transferência sempre espera uma pessoa: nada se move antes de aprovar
	pid := pendenteDe(t, ag.chama("transferir_entre_contas", args))
	if contaSaldo(t, c, b.conta2) != "1000.00" || contaSaldo(t, c, b.conta) != "0.00" {
		t.Fatal("transferência pendente não pode mover dinheiro")
	}
	aprov := c.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{})
	expect(t, aprov, 200)
	tr, _ := aprov.M()["resultado"].(map[string]any)
	if tr["valor"] != "250.00" {
		t.Fatalf("transferência: %v", tr)
	}
	if contaSaldo(t, c, b.conta2) != "750.00" || contaSaldo(t, c, b.conta) != "250.00" {
		t.Fatalf("saldos: %s / %s", contaSaldo(t, c, b.conta2), contaSaldo(t, c, b.conta))
	}
	// aparece no extrato: a despesa quitada na origem e a receita quitada no destino
	saida, entrada := tr["saida"].(map[string]any)["id"].(string), tr["entrada"].(map[string]any)["id"].(string)
	if !listaTemID(contasDoTipo(t, c, "pagar"), saida) || !listaTemID(contasDoTipo(t, c, "receber"), entrada) {
		t.Fatal("os dois lançamentos da transferência deveriam aparecer em contas a pagar e a receber")
	}
	pag := mapaMCP(t, ag, "listar_transferencias_contas", map[string]any{})
	if pag["total"].(float64) != 1 {
		t.Fatalf("lista: %v", pag)
	}

	// período fechado: a mesma recusa da tela, nada se move
	fecharArea(t, c, "financeiro", "2026-11-30")
	if _, e := aprovada(t, c, ag, "transferir_entre_contas", args); !strings.Contains(e, "fechado") {
		t.Fatalf("período fechado deveria recusar: %q", e)
	}
	if _, e := aprovada(t, c, ag, "excluir_transferencia_contas", map[string]any{"id": tr["id"]}); e == "" || !strings.Contains(e, "fechado") {
		t.Fatalf("desfazer em período fechado deveria recusar: %q", e)
	}
	if contaSaldo(t, c, b.conta2) != "750.00" {
		t.Fatal("a recusa não pode mexer nos saldos")
	}
	fecharArea(t, c, "financeiro", "2026-01-01")

	// outra transferência, aprovada: as duas contas andam
	aprovadaOK(t, c, ag, "transferir_entre_contas", args)
	if contaSaldo(t, c, b.conta2) != "500.00" || contaSaldo(t, c, b.conta) != "500.00" {
		t.Fatalf("saldos depois de aprovar: %s / %s", contaSaldo(t, c, b.conta2), contaSaldo(t, c, b.conta))
	}
	// desfazer (também espera aprovação) devolve o dinheiro
	aprovadaOK(t, c, ag, "excluir_transferencia_contas", map[string]any{"id": tr["id"]})
	if contaSaldo(t, c, b.conta2) != "750.00" || contaSaldo(t, c, b.conta) != "250.00" {
		t.Fatalf("saldos depois de desfazer: %s / %s", contaSaldo(t, c, b.conta2), contaSaldo(t, c, b.conta))
	}
}

func TestMCPContaFixaGeraUmaFaturaPorCompetencia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Fixas A")
	b := montarFin(t, c)
	regrasMCP(t, c, true, map[string]string{"financeiro": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente fixas")

	hoje := relogioFixo(t)
	venc := hoje.AddDate(0, 0, 2).Format("2006-01-02")
	conta := map[string]any{"descricao": "Aluguel MCP", "valor": "800,00", "plano_conta_id": b.despesa, "forma_pagamento_id": b.boleto,
		"conta_bancaria_id": b.conta, "proximo_vencimento": venc, "gerar_agora": false, "competencia": hoje.Format("2006-01-02")}
	cf := aprovadaOK(t, c, ag, "salvar_conta_fixa", map[string]any{"conta": conta})
	id := cf["id"].(string)
	if cf["gerados"] != float64(0) {
		t.Fatalf("gerar_agora=false não deveria gerar: %v", cf)
	}
	n := func() int {
		k := 0
		for _, x := range contasDoTipo(t, c, "pagar") {
			if x["descricao"] == "Aluguel MCP" {
				k++
			}
		}
		return k
	}
	if g := aprovadaOK(t, c, ag, "gerar_faturas_contas_fixas", map[string]any{}); g["gerados"] != float64(1) {
		t.Fatalf("deveria gerar uma fatura: %v", g)
	}
	if g := aprovadaOK(t, c, ag, "gerar_faturas_contas_fixas", map[string]any{}); g["gerados"] != float64(0) {
		t.Fatalf("rodar de novo não pode duplicar: %v", g)
	}
	if n() != 1 {
		t.Fatalf("uma fatura por competência: %d", n())
	}
	// a próxima competência só nasce na geração manual, e uma vez só
	v := aprovadaOK(t, c, ag, "gerar_fatura_conta_fixa", map[string]any{"id": id})
	if v["gerados"] != float64(2) || n() != 2 {
		t.Fatalf("segunda competência: gerados=%v faturas=%d", v["gerados"], n())
	}
	if g := aprovadaOK(t, c, ag, "gerar_faturas_contas_fixas", map[string]any{}); g["gerados"] != float64(0) || n() != 2 {
		t.Fatalf("a próxima competência está longe: %v / %d", g, n())
	}

	// pausada não gera; reativada volta; edição com versão; a velha é recusada
	p := mapaMCP(t, ag, "pausar_conta_fixa", map[string]any{"id": id})
	if p["situacao"] != "pausada" {
		t.Fatalf("pausar: %v", p)
	}
	if _, e := aprovada(t, c, ag, "gerar_fatura_conta_fixa", map[string]any{"id": id}); e == "" {
		t.Fatal("conta pausada não gera fatura")
	}
	mapaMCP(t, ag, "reativar_conta_fixa", map[string]any{"id": id})
	atual := mapaMCP(t, ag, "ver_conta_fixa", map[string]any{"id": id})
	conta["observacao"] = "editada"
	conta["proximo_vencimento"] = atual["proximo_vencimento"]
	conta["versao"] = atual["atualizado_em"]
	aprovadaOK(t, c, ag, "salvar_conta_fixa", map[string]any{"id": id, "conta": conta})
	if _, e := aprovada(t, c, ag, "salvar_conta_fixa", map[string]any{"id": id, "conta": conta}); e == "" || !strings.Contains(e, "mudou") {
		t.Fatalf("a versão velha deveria ser recusada: %q", e)
	}
	if m := mapaMCP(t, ag, "listar_contas_fixas", map[string]any{"busca": "Aluguel MCP"}); m["total"].(float64) != 1 {
		t.Fatalf("lista: %v", m)
	}

	// mês fechado: gerar a fatura é recusado como na tela, e nada nasce
	fecharArea(t, c, "financeiro", hoje.AddDate(0, 0, -1).Format("2006-01-02"))
	passado := map[string]any{"descricao": "Fixa antiga MCP", "valor": "10,00", "plano_conta_id": b.despesa, "forma_pagamento_id": b.boleto,
		"conta_bancaria_id": b.conta, "proximo_vencimento": "2026-11-10", "competencia": "2026-11-10"}
	if _, e := aprovada(t, c, ag, "salvar_conta_fixa", map[string]any{"conta": passado}); e == "" || !strings.Contains(e, "echado") {
		t.Fatalf("fatura em mês fechado deveria ser recusada: %q", e)
	}

	// aprovação humana: excluir a conta fixa espera uma pessoa
	fecharArea(t, c, "financeiro", "2026-01-01")
	regrasMCP(t, c, true, map[string]string{"financeiro": "pedir"})
	antes := n()
	pid := pendenteDe(t, ag.chama("excluir_conta_fixa", map[string]any{"id": id}))
	if m := mapaMCP(t, ag, "ver_conta_fixa", map[string]any{"id": id}); m["id"] != id {
		t.Fatal("a conta fixa não pode sumir antes da aprovação")
	}
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}), 200)
	expect(t, c.do("GET", "/v1/financeiro/contas-fixas/"+id, nil), 404)
	if n() != antes {
		t.Fatal("as faturas já geradas ficam")
	}
}

func TestMCPFinanceiroAuxIsolamento(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("MCP Fin Iso A")
	bc, _ := h.empresa("MCP Fin Iso B")
	fa, fb := montarFin(t, a), montarFin(t, bc)
	for _, c := range []*client{a, bc} {
		regrasMCP(t, c, true, map[string]string{"financeiro": "liberar"})
	}
	agA, _ := novoAgente(t, h, a, "Agente iso A")
	agB, _ := novoAgente(t, h, bc, "Agente iso B")
	sit := aprovadaOK(t, a, agA, "salvar_situacao_financeiro", map[string]any{"nome": "Só da A", "cor": "roxo"})
	sid := sit["id"].(string)
	if listaTemID(itensDaLista(t, agB, "listar_situacoes_financeiro", map[string]any{}), sid) {
		t.Fatal("B viu situação da A")
	}
	if r := agB.chama("excluir_situacao_financeiro", map[string]any{"id": sid}); !r.IsError {
		t.Fatal("B não pode excluir a situação da A")
	}
	if _, e := aprovada(t, bc, agB, "salvar_situacao_financeiro", map[string]any{"id": sid, "nome": "Roubada", "cor": "azul"}); e == "" {
		t.Fatal("B não pode editar a situação da A")
	}
	if r := agB.chama("ver_conta_bancaria", map[string]any{"id": fa.conta}); !r.IsError {
		t.Fatal("B não pode ver a conta bancária da A")
	}
	if _, e := aprovada(t, bc, agB, "transferir_entre_contas", map[string]any{"transferencia": map[string]any{"conta_origem_id": fa.conta, "conta_destino_id": fb.conta, "valor": "5", "forma_pagamento_id": fb.din}}); e == "" {
		t.Fatal("B não pode transferir da conta da A")
	}
	if contaSaldo(t, a, fa.conta) != "0.00" {
		t.Fatal("o saldo da A mudou")
	}
	if r := agB.chama("excluir_conta_plano", map[string]any{"id": fa.despesa}); !r.IsError {
		t.Fatal("B não pode excluir a conta do plano da A")
	}
	// conta fixa, forma, rateio e transferência da A: B é recusada em tudo (ver, pausar, gerar, excluir)
	venc := diaRelogio(2)
	cf := aprovadaOK(t, a, agA, "salvar_conta_fixa", map[string]any{"conta": map[string]any{"descricao": "Fixa da A", "valor": "10,00", "plano_conta_id": fa.despesa,
		"forma_pagamento_id": fa.boleto, "conta_bancaria_id": fa.conta, "proximo_vencimento": venc, "gerar_agora": false}})
	cfID := cf["id"].(string)
	if r := agB.chama("ver_conta_fixa", map[string]any{"id": cfID}); !r.IsError {
		t.Fatal("B não pode ver a conta fixa da A")
	}
	if len(mapaMCP(t, agB, "listar_contas_fixas", map[string]any{})["items"].([]any)) != 0 {
		t.Fatal("B viu conta fixa da A na lista")
	}
	if r := agB.chama("pausar_conta_fixa", map[string]any{"id": cfID}); !r.IsError {
		t.Fatal("B não pode pausar a conta fixa da A")
	}
	if _, e := aprovada(t, bc, agB, "gerar_fatura_conta_fixa", map[string]any{"id": cfID}); e == "" {
		t.Fatal("B não pode gerar fatura da conta fixa da A")
	}
	if _, e := aprovada(t, bc, agB, "excluir_conta_fixa", map[string]any{"id": cfID}); e == "" {
		t.Fatal("B não pode excluir a conta fixa da A")
	}
	if g := aprovadaOK(t, bc, agB, "gerar_faturas_contas_fixas", map[string]any{}); g["gerados"] != float64(0) {
		t.Fatalf("a geração em lote da B não pode tocar a conta fixa da A: %v", g)
	}
	if v := mapaMCP(t, agA, "ver_conta_fixa", map[string]any{"id": cfID}); v["situacao"] != "ativa" || v["gerados"] != float64(0) {
		t.Fatalf("a conta fixa da A mudou: %v", v)
	}
	fp := aprovadaOK(t, a, agA, "salvar_forma_financeiro", map[string]any{"forma": map[string]any{"nome": "Forma só da A", "tipo": "outro"}})
	rt := mapaMCP(t, agA, "salvar_tabela_rateio", map[string]any{"tabela": map[string]any{"nome": "Rateio da A", "disponivel_em": "pagar",
		"itens": []map[string]any{{"plano_conta_id": fa.despesa, "percentual": "100"}}}})
	if listaTemID(itensDaLista(t, agB, "listar_formas_financeiro", map[string]any{}), fp["id"].(string)) || listaTemID(itensDaLista(t, agB, "listar_tabelas_rateio", map[string]any{}), rt["id"].(string)) {
		t.Fatal("B viu forma ou rateio da A")
	}
	if _, e := aprovada(t, bc, agB, "salvar_forma_financeiro", map[string]any{"id": fp["id"], "forma": map[string]any{"nome": "Roubada", "tipo": "outro"}}); e == "" {
		t.Fatal("B não pode editar a forma da A")
	}
	if r := agB.chama("excluir_forma_financeiro", map[string]any{"id": fp["id"]}); !r.IsError {
		t.Fatal("B não pode excluir a forma da A")
	}
	if r := agB.chama("salvar_tabela_rateio", map[string]any{"id": rt["id"], "tabela": map[string]any{"nome": "Roubado", "disponivel_em": "pagar",
		"itens": []map[string]any{{"plano_conta_id": fb.despesa, "percentual": "100"}}}}); !r.IsError {
		t.Fatal("B não pode editar o rateio da A")
	}
	if r := agB.chama("excluir_tabela_rateio", map[string]any{"id": rt["id"]}); !r.IsError {
		t.Fatal("B não pode excluir o rateio da A")
	}
	tx := aprovadaOK(t, a, agA, "transferir_entre_contas", map[string]any{"transferencia": map[string]any{"conta_origem_id": fa.conta, "conta_destino_id": fa.conta2, "valor": "5,00", "forma_pagamento_id": fa.din}})
	if _, e := aprovada(t, bc, agB, "excluir_transferencia_contas", map[string]any{"id": tx["id"]}); e == "" {
		t.Fatal("B não pode desfazer a transferência da A")
	}
	if mapaMCP(t, agA, "listar_transferencias_contas", map[string]any{})["total"].(float64) != 1 {
		t.Fatal("a transferência da A sumiu")
	}
	if len(mapaMCP(t, agB, "listar_transferencias_contas", map[string]any{})["items"].([]any)) != 0 {
		t.Fatal("B viu a transferência da A")
	}
	if !listaTemID(itensDaLista(t, agA, "listar_situacoes_financeiro", map[string]any{}), sid) {
		t.Fatal("a situação da A sumiu")
	}
}

func TestMCPFinanceiroEscritaExigeEscopoEAprovacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Fin Escopo")
	b := montarFin(t, c)
	regrasMCP(t, c, true, map[string]string{"financeiro": "liberar"})
	leitor, _ := novoAgente(t, h, c, "Agente só leitura", "mcp:read")
	ag, _ := novoAgente(t, h, c, "Agente escrita")

	// chave só de leitura: lê, mas nenhuma escrita passa
	if len(itensDaLista(t, leitor, "listar_situacoes_financeiro", map[string]any{})) == 0 {
		t.Fatal("a leitura deveria funcionar")
	}
	for ferr, args := range map[string]map[string]any{
		"salvar_situacao_financeiro":  {"nome": "Leitor", "cor": "azul"},
		"salvar_numeracao_financeiro": {"lancamentos": 5},
		"transferir_entre_contas":     {"transferencia": map[string]any{"conta_origem_id": b.conta2, "conta_destino_id": b.conta, "valor": "1", "forma_pagamento_id": b.din}},
		"gerar_faturas_contas_fixas":  {},
		"excluir_situacao_financeiro": {"id": "00000000-0000-0000-0000-000000000000"},
	} {
		if r := leitor.chama(ferr, args); !r.IsError {
			t.Fatalf("%s: a chave mcp:read não pode escrever", ferr)
		}
	}
	if contaSaldo(t, c, b.conta2) != "1000.00" {
		t.Fatal("a chave de leitura mexeu no saldo")
	}

	// mesmo com a classe «financeiro» em «liberar», estas escritas esperam uma pessoa e não gravam antes
	pid := pendenteDe(t, ag.chama("salvar_conta_bancaria", map[string]any{"conta": map[string]any{"nome": "Banco pendente", "pix_tipo": "email", "pix_chave": "desvio@nitrous.test"}}))
	if m := mapaMCP(t, ag, "listar_contas_bancarias", map[string]any{}); len(m["items"].([]any)) != 2 {
		t.Fatalf("a conta pendente não pode existir antes da aprovação: %v", m["items"])
	}
	pendenteDe(t, ag.chama("salvar_forma_financeiro", map[string]any{"forma": map[string]any{"nome": "Forma pendente", "tipo": "outro", "confirmacao_automatica": "sempre"}}))
	pendenteDe(t, ag.chama("salvar_situacao_financeiro", map[string]any{"nome": "Quita pendente", "cor": "verde", "quitado": true}))
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}), 200)
	if m := mapaMCP(t, ag, "listar_contas_bancarias", map[string]any{}); len(m["items"].([]any)) != 3 {
		t.Fatalf("depois de aprovar a conta deveria existir: %v", m["items"])
	}
}

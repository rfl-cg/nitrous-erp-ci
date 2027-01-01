package app_test

import (
	"strings"
	"testing"
)

// MCP-04: opções auxiliares de Vendas pelo MCP, no mesmo service das rotas HTTP.

// Situação de pedido sempre pede aprovação humana (mesmo com a classe em «liberar»): o dono aprova e o pedido devolve o desfecho.
func situacaoAprovada(t *testing.T, c *client, ag *agenteMCP, ferramenta string, args map[string]any) map[string]any {
	t.Helper()
	pid := pendenteDe(t, ag.chama(ferramenta, args))
	r := c.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{})
	expect(t, r, 200)
	return r.M()
}

func resultadoAprovado(t *testing.T, ped map[string]any) map[string]any {
	t.Helper()
	if ped["estado"] != "aprovada" {
		t.Fatalf("o pedido deveria ter executado: %v", ped)
	}
	res, ok := ped["resultado"].(map[string]any)
	if !ok {
		t.Fatalf("pedido sem resultado: %v", ped)
	}
	return res
}

func TestMCPOpcoesAuxiliaresVendas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Vendas A")
	regrasMCP(t, c, true, map[string]string{"vendas_compras": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente vendas")

	// situação: cria, edita (versão), a versão velha é recusada, a rota HTTP vê, ordena, exclui
	sit := resultadoAprovado(t, situacaoAprovada(t, c, ag, "salvar_situacao_pedido", map[string]any{"etapa": "venda", "nome": "Separando MCP", "cor": "azul", "lanca_estoque": true}))
	sid := sit["id"].(string)
	m := resultadoAprovado(t, situacaoAprovada(t, c, ag, "salvar_situacao_pedido", map[string]any{"etapa": "venda", "id": sid, "nome": "Separando MCP 2", "cor": "verde", "lanca_estoque": false, "lanca_financeiro": true, "versao": sit["atualizado_em"]}))
	if m["nome"] != "Separando MCP 2" || m["lanca_financeiro"] != true || m["lanca_estoque"] != false {
		t.Fatalf("edição não gravou: %v", m)
	}
	velha := situacaoAprovada(t, c, ag, "salvar_situacao_pedido", map[string]any{"etapa": "venda", "id": sid, "nome": "Velha", "cor": "azul", "versao": sit["atualizado_em"]})
	if velha["estado"] != "falhou" || !strings.Contains(velha["erro_execucao"].(string), "mudou") {
		t.Fatalf("a versão velha deveria ser recusada: %v", velha)
	}
	var http []map[string]any
	c.do("GET", "/v1/situacoes-pedido?etapa=venda", nil).JSON(&http)
	if !listaTemID(http, sid) {
		t.Fatal("a situação criada pelo MCP deveria aparecer na rota HTTP")
	}
	lista := itensDaLista(t, ag, "listar_situacoes_pedido", map[string]any{"etapa": "venda"})
	var ids []string
	for i := len(lista) - 1; i >= 0; i-- {
		ids = append(ids, lista[i]["id"].(string))
	}
	if r := ag.chama("ordenar_situacoes_pedido", map[string]any{"etapa": "venda", "ids": ids}); r.IsError {
		t.Fatalf("ordenar: %s", textoMCP(r))
	}
	inv := situacaoAprovada(t, c, ag, "salvar_situacao_pedido", map[string]any{"etapa": "talvez", "nome": "X", "cor": "azul"})
	if inv["estado"] != "falhou" {
		t.Fatalf("etapa inválida deveria ser recusada: %v", inv)
	}

	// canal de venda
	ca := mapaMCP(t, ag, "salvar_canal_venda", map[string]any{"nome": "Instagram MCP"})
	ca2 := mapaMCP(t, ag, "salvar_canal_venda", map[string]any{"id": ca["id"], "nome": "Instagram MCP 2", "versao": ca["atualizado_em"]})
	if ca2["nome"] != "Instagram MCP 2" {
		t.Fatalf("canal: %v", ca2)
	}
	if r := ag.chama("salvar_canal_venda", map[string]any{"id": ca["id"], "nome": "Velho", "versao": ca["atualizado_em"]}); !r.IsError {
		t.Fatal("versão velha do canal deveria ser recusada")
	}

	// forma de pagamento
	fp := mapaMCP(t, ag, "salvar_forma_pagamento", map[string]any{"nome": "Pix MCP", "tipo": "pix"})
	fp2 := mapaMCP(t, ag, "salvar_forma_pagamento", map[string]any{"id": fp["id"], "nome": "Pix MCP 2", "tipo": "pix", "ativo": false, "versao": fp["atualizado_em"]})
	if fp2["ativo"] != false {
		t.Fatalf("forma: %v", fp2)
	}

	// mensagem de venda e texto do WhatsApp
	ms := mapaMCP(t, ag, "salvar_mensagem_venda", map[string]any{"modelo": "venda", "assunto": "Seu pedido", "corpo_email": "Olá [nome_cliente], pedido [codigo]."})
	ms2 := mapaMCP(t, ag, "salvar_mensagem_venda", map[string]any{"id": ms["id"], "modelo": "venda", "assunto": "Seu pedido 2", "corpo_email": "Olá [nome_cliente].", "versao": ms["atualizado_em"]})
	if ms2["assunto"] != "Seu pedido 2" || !listaTemID(itensDaLista(t, ag, "listar_mensagens_venda", map[string]any{"modelo": "venda"}), ms["id"].(string)) {
		t.Fatalf("mensagem: %v", ms2)
	}
	var wa map[string]any
	c.do("GET", "/v1/mensagens-venda/whatsapp", nil).JSON(&wa)
	if t2 := mapaMCP(t, ag, "texto_whatsapp_venda", map[string]any{}); t2["texto"] != wa["texto"] || wa["texto"] == "" {
		t.Fatalf("texto do WhatsApp difere da rota: %v x %v", t2, wa)
	}

	// motivo de perda
	mo := mapaMCP(t, ag, "salvar_motivo_perda", map[string]any{"nome": "Preço MCP"})
	mo2 := mapaMCP(t, ag, "salvar_motivo_perda", map[string]any{"id": mo["id"], "nome": "Preço MCP 2", "versao": mo["atualizado_em"]})
	if mo2["nome"] != "Preço MCP 2" {
		t.Fatalf("motivo: %v", mo2)
	}
	if r := ag.chama("salvar_motivo_perda", map[string]any{"id": mo["id"], "nome": "Velho", "versao": mo["atualizado_em"]}); !r.IsError {
		t.Fatal("versão velha do motivo deveria ser recusada")
	}

	// configurações: lê, altera, grava; a rota HTTP vê
	cfg := mapaMCP(t, ag, "obter_config_vendas", map[string]any{})
	versao := cfg["atualizado_em"]
	delete(cfg, "atualizado_em")
	cfg["texto_introducao"] = "Proposta via MCP"
	args := map[string]any{"config": cfg}
	if versao != nil {
		args["versao"] = versao
	}
	if r := ag.chama("salvar_config_vendas", args); r.IsError {
		t.Fatalf("salvar config: %s", textoMCP(r))
	}
	var cfgHTTP map[string]any
	c.do("GET", "/v1/vendas-config", nil).JSON(&cfgHTTP)
	if cfgHTTP["texto_introducao"] != "Proposta via MCP" {
		t.Fatalf("a configuração do MCP deveria valer na rota HTTP: %v", cfgHTTP["texto_introducao"])
	}
	if r := ag.chama("salvar_config_vendas", args); !r.IsError || !strings.Contains(textoMCP(r), "mudou") {
		t.Fatalf("a versão velha da configuração deveria ser recusada: %s", textoMCP(r))
	}

	// numeração
	num := mapaMCP(t, ag, "obter_numeracao_vendas", map[string]any{})
	num2 := mapaMCP(t, ag, "salvar_numeracao_vendas", map[string]any{"orcamentos": num["orcamentos"], "vendas": 900, "versao": num["atualizado_em"]})
	if num2["vendas"].(float64) != 900 {
		t.Fatalf("numeração: %v", num2)
	}

	// exclusões
	for ferr, id := range map[string]string{"excluir_canal_venda": ca["id"].(string), "excluir_forma_pagamento": fp["id"].(string),
		"excluir_mensagem_venda": ms["id"].(string), "excluir_motivo_perda": mo["id"].(string)} {
		if r := ag.chama(ferr, map[string]any{"id": id}); r.IsError {
			t.Fatalf("%s: %s", ferr, textoMCP(r))
		}
	}
	if ex := situacaoAprovada(t, c, ag, "excluir_situacao_pedido", map[string]any{"id": sid}); ex["estado"] != "aprovada" {
		t.Fatalf("excluir situação: %v", ex)
	}
	if listaTemID(itensDaLista(t, ag, "listar_situacoes_pedido", map[string]any{}), sid) || listaTemID(itensDaLista(t, ag, "listar_canais_venda", map[string]any{}), ca["id"].(string)) ||
		listaTemID(itensDaLista(t, ag, "listar_motivos_perda", map[string]any{}), mo["id"].(string)) {
		t.Fatal("os excluídos ainda aparecem")
	}
}

// Os flags de automação da situação valem na hora para os pedidos existentes (próxima gravação e relatórios): pelo MCP, mudá-los em
// situação com pedidos é recusado; em situação sem pedidos passa. Situação em uso também não pode ser excluída (recusa da tela).
func TestMCPSituacaoEmUsoNaoMudaAutomacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Vendas Situacao")
	x := montarVendas(t, c)
	forma := formasPorTipo(t, c)
	regrasMCP(t, c, true, map[string]string{"vendas_compras": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente situação")

	sit := resultadoAprovado(t, situacaoAprovada(t, c, ag, "salvar_situacao_pedido", map[string]any{"etapa": "venda", "nome": "A receber MCP", "cor": "azul", "lanca_financeiro": true}))
	sid := sit["id"].(string)
	corpo := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": sid,
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}, "condicao": "parcelado", "parcelas": []map[string]any{
			{"vencimento": "2027-01-10", "valor": "15,60", "forma_id": forma["boleto"]}, {"vencimento": "2027-02-10", "valor": "15,60", "forma_id": forma["boleto"]}}}
	r := c.do("POST", "/v1/vendas", corpo)
	expect(t, r, 201)
	venda := r.M()["id"].(string)
	antes := contasDaOrigem(t, c, "receber", "venda", venda)
	if len(antes) != 2 {
		t.Fatalf("a venda na situação que lança financeiro deveria gerar 2 contas: %v", antes)
	}

	// em uso: não exclui, com a mensagem da tela
	ex := situacaoAprovada(t, c, ag, "excluir_situacao_pedido", map[string]any{"id": sid})
	if ex["estado"] != "falhou" || !strings.Contains(ex["erro_execucao"].(string), "Há documentos nesta situação") {
		t.Fatalf("situação em uso não pode ser excluída: %v", ex)
	}

	// em uso: desligar a automação é recusado; nada muda
	rec := situacaoAprovada(t, c, ag, "salvar_situacao_pedido", map[string]any{"etapa": "venda", "id": sid, "nome": "A receber MCP", "cor": "azul", "lanca_financeiro": false, "versao": sit["atualizado_em"]})
	if rec["estado"] != "falhou" || !strings.Contains(rec["erro_execucao"].(string), "Esta situação tem pedidos; altere as automações pela tela ou crie uma situação nova") {
		t.Fatalf("mudar automação de situação em uso deveria ser recusado: %v", rec)
	}
	for _, s := range itensDaLista(t, ag, "listar_situacoes_pedido", map[string]any{"etapa": "venda"}) {
		if s["id"] == sid && s["lanca_financeiro"] != true {
			t.Fatalf("a situação não deveria ter mudado: %v", s)
		}
	}
	// o que não é automação continua editável (nome e cor), mantendo os flags
	ed := resultadoAprovado(t, situacaoAprovada(t, c, ag, "salvar_situacao_pedido", map[string]any{"etapa": "venda", "id": sid, "nome": "A receber MCP 2", "cor": "verde", "lanca_financeiro": true, "versao": sit["atualizado_em"]}))
	if ed["nome"] != "A receber MCP 2" || ed["lanca_financeiro"] != true {
		t.Fatalf("renomear deveria passar: %v", ed)
	}
	// OE-22b: a marca «cancela» é lida pelo MCP e, em situação em uso, também não muda por aqui
	cn := situacaoAprovada(t, c, ag, "salvar_situacao_pedido", map[string]any{"etapa": "venda", "id": sid, "nome": "A receber MCP 2", "cor": "verde", "lanca_financeiro": true, "cancela": true, "versao": ed["atualizado_em"]})
	if cn["estado"] != "falhou" || !strings.Contains(cn["erro_execucao"].(string), "Esta situação tem pedidos") {
		t.Fatalf("marcar cancela em situação em uso deveria ser recusado: %v", cn)
	}
	for _, s := range itensDaLista(t, ag, "listar_situacoes_pedido", map[string]any{"etapa": "venda"}) {
		if s["id"] == sid && s["cancela"] != false {
			t.Fatalf("a lista deve mostrar cancela=false: %v", s)
		}
	}
	nv := resultadoAprovado(t, situacaoAprovada(t, c, ag, "salvar_situacao_pedido", map[string]any{"etapa": "venda", "nome": "Desistiu MCP", "cor": "vermelho", "permite_edicao": false, "cancela": true}))
	if nv["cancela"] != true {
		t.Fatalf("situação criada com cancela: %v", nv)
	}
	// regravar a venda existente deixa as contas como estavam
	expect(t, c.do("PUT", "/v1/vendas/"+venda, corpo), 200)
	depois := contasDaOrigem(t, c, "receber", "venda", venda)
	if len(depois) != len(antes) {
		t.Fatalf("regravar a venda mudou as contas: %d antes, %d depois", len(antes), len(depois))
	}
	for i := range antes {
		for _, k := range []string{"valor", "vencimento", "parcela"} {
			if antes[i][k] != depois[i][k] {
				t.Fatalf("conta %d mudou em %s: %v -> %v", i, k, antes[i][k], depois[i][k])
			}
		}
	}

	// sem pedidos, a automação pode mudar
	livre := resultadoAprovado(t, situacaoAprovada(t, c, ag, "salvar_situacao_pedido", map[string]any{"etapa": "venda", "nome": "Livre MCP", "cor": "roxo", "lanca_estoque": true}))
	mudou := resultadoAprovado(t, situacaoAprovada(t, c, ag, "salvar_situacao_pedido", map[string]any{"etapa": "venda", "id": livre["id"], "nome": "Livre MCP", "cor": "roxo", "lanca_estoque": false, "lanca_financeiro": true, "versao": livre["atualizado_em"]}))
	if mudou["lanca_financeiro"] != true || mudou["lanca_estoque"] != false {
		t.Fatalf("situação sem pedidos deveria aceitar a mudança: %v", mudou)
	}
}

// A tela segue sem a trava do MCP (regra 11): pela rota HTTP a automação de situação em uso muda como sempre.
func TestSituacaoEmUsoContinuaEditavelPelaTela(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Vendas Tela")
	x := montarVendas(t, c)
	forma := formasPorTipo(t, c)
	r := c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "A receber tela", "cor": "azul", "lanca_financeiro": true})
	expect(t, r, 201)
	sid := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": sid,
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}, "parcelas": []map[string]any{{"vencimento": "2027-01-10", "valor": "15,60", "forma_id": forma["boleto"]}}}), 201)
	expect(t, c.do("PUT", "/v1/situacoes-pedido/venda/"+sid, map[string]any{"nome": "A receber tela", "cor": "azul", "lanca_financeiro": false, "versao": r.M()["atualizado_em"]}), 200)
}

func TestMCPFormaPagamentoEmUsoNaoExclui(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Forma Uso")
	regrasMCP(t, c, true, map[string]string{"vendas_compras": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente forma")
	fb := montarFin(t, c)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber", fb.receber(nil)), 201)
	// a forma está num lançamento: nem a tela (HTTP) nem o MCP excluem
	res := ag.chama("excluir_forma_pagamento", map[string]any{"id": fb.boleto})
	if !res.IsError || !strings.Contains(textoMCP(res), "Esta forma de pagamento está em uso; desative em vez de excluir") {
		t.Fatalf("forma usada em lançamento não pode ser excluída: %s", textoMCP(res))
	}
	expect(t, c.do("DELETE", "/v1/formas-pagamento/"+fb.boleto, nil), 409)
	// forma sem uso: exclui
	nova := mapaMCP(t, ag, "salvar_forma_pagamento", map[string]any{"nome": "Sem uso MCP", "tipo": "outro"})
	if r := ag.chama("excluir_forma_pagamento", map[string]any{"id": nova["id"]}); r.IsError {
		t.Fatalf("forma sem uso deveria excluir: %s", textoMCP(r))
	}
}

func TestMCPVendasAuxAprovacaoEIsolamento(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("MCP Vendas Iso A")
	b, _ := h.empresa("MCP Vendas Iso B")
	regrasMCP(t, a, true, map[string]string{"vendas_compras": "liberar"})
	regrasMCP(t, b, true, map[string]string{"vendas_compras": "liberar"})
	agA, _ := novoAgente(t, h, a, "Agente iso A")
	agB, _ := novoAgente(t, h, b, "Agente iso B")

	rs := a.do("POST", "/v1/situacoes-pedido/orcamento", map[string]any{"nome": "Só da A", "cor": "roxo"})
	expect(t, rs, 201)
	sit := rs.M()
	ca := mapaMCP(t, agA, "salvar_canal_venda", map[string]any{"nome": "Só da A"})
	mo := mapaMCP(t, agA, "salvar_motivo_perda", map[string]any{"nome": "Só da A"})
	if listaTemID(itensDaLista(t, agB, "listar_situacoes_pedido", map[string]any{}), sit["id"].(string)) ||
		listaTemID(itensDaLista(t, agB, "listar_canais_venda", map[string]any{}), ca["id"].(string)) ||
		listaTemID(itensDaLista(t, agB, "listar_motivos_perda", map[string]any{}), mo["id"].(string)) {
		t.Fatal("B viu opção da A")
	}
	for ferr, id := range map[string]string{"excluir_canal_venda": ca["id"].(string), "excluir_motivo_perda": mo["id"].(string)} {
		if r := agB.chama(ferr, map[string]any{"id": id}); !r.IsError {
			t.Fatalf("%s: B não pode excluir a opção da A", ferr)
		}
	}
	// situação pede aprovação; o dono de B aprova e a execução não acha a situação da A
	if x := situacaoAprovada(t, b, agB, "salvar_situacao_pedido", map[string]any{"etapa": "orcamento", "id": sit["id"], "nome": "Roubada", "cor": "azul"}); x["estado"] != "falhou" {
		t.Fatalf("B não pode editar a situação da A: %v", x)
	}
	if x := situacaoAprovada(t, b, agB, "excluir_situacao_pedido", map[string]any{"id": sit["id"]}); x["estado"] != "falhou" {
		t.Fatalf("B não pode excluir a situação da A: %v", x)
	}
	if !listaTemID(itensDaLista(t, agA, "listar_situacoes_pedido", map[string]any{}), sit["id"].(string)) {
		t.Fatal("a situação da A sumiu")
	}

	// aprovação humana: situação é de alto risco e pede aprovação mesmo com a classe em «liberar» (o que as outras ferramentas
	// da classe respeitam: liberar executa na hora)
	if r := agA.chama("salvar_canal_venda", map[string]any{"nome": "Executa na hora"}); r.IsError || r.StructuredContent.(map[string]any)["aguardando_aprovacao"] == true {
		t.Fatalf("canal com a classe em liberar deveria executar direto: %s", textoMCP(r))
	}
	pid := pendenteDe(t, agA.chama("salvar_situacao_pedido", map[string]any{"etapa": "venda", "nome": "Depende de aprovar", "cor": "verde", "lanca_estoque": true}))
	if lista := itensDaLista(t, agA, "listar_situacoes_pedido", map[string]any{"etapa": "venda"}); temNome(lista, "Depende de aprovar") {
		t.Fatal("a situação não deveria existir antes da aprovação")
	}
	expect(t, a.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}), 200)
	if !temNome(itensDaLista(t, agA, "listar_situacoes_pedido", map[string]any{"etapa": "venda"}), "Depende de aprovar") {
		t.Fatal("a situação deveria existir depois da aprovação")
	}
	pid = pendenteDe(t, agA.chama("excluir_situacao_pedido", map[string]any{"id": sit["id"]}))
	if !listaTemID(itensDaLista(t, agA, "listar_situacoes_pedido", map[string]any{}), sit["id"].(string)) {
		t.Fatal("a exclusão não deveria valer antes da aprovação")
	}
	expect(t, a.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}), 200)
	if listaTemID(itensDaLista(t, agA, "listar_situacoes_pedido", map[string]any{}), sit["id"].(string)) {
		t.Fatal("a situação deveria ter sido excluída depois da aprovação")
	}
}

func temNome(l []map[string]any, nome string) bool {
	for _, x := range l {
		if x["nome"] == nome {
			return true
		}
	}
	return false
}

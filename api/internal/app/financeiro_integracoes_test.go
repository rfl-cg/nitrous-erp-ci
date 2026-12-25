package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// contasDaOrigem lista os lançamentos (a receber ou a pagar) de uma venda, compra ou caixa, ordenados por parcela.
func contasDaOrigem(t *testing.T, c *client, tipo, origem, id string) []map[string]any {
	t.Helper()
	var l struct {
		Items []map[string]any `json:"items"`
	}
	r := c.do("GET", "/v1/financeiro/contas-a-"+tipo+"?origem="+origem+"&origem_id="+id+"&per_page=100", nil)
	expect(t, r, 200)
	r.JSON(&l)
	return l.Items
}

func formasPorTipo(t *testing.T, c *client) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, f := range lista(t, c, "/v1/financeiro/formas-pagamento") {
		out[f["tipo"].(string)] = f["id"].(string)
	}
	return out
}

// A venda que entra numa situação com "lança financeiro" gera uma conta a receber por parcela; sair da situação,
// editar ou excluir estorna, a não ser que alguém já tenha recebido.
func TestVendaGeraEEstornaContasAReceber(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Receber")
	x := montarVendas(t, c)
	forma := formasPorTipo(t, c)

	venc1, venc2 := diaRelogio(10), diaRelogio(40) // a partir de hoje: conta vencida viraria «atrasado»
	venda := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": x.sitVen["Em aberto"],
		"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}, // 31,20
		"condicao": "parcelado", "parcelas": []map[string]any{
			{"vencimento": venc1, "valor": "15,60", "forma_id": forma["boleto"]},
			{"vencimento": venc2, "valor": "15,60", "forma_id": forma["pix"]},
		}}
	r := c.do("POST", "/v1/vendas", venda)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if n := len(contasDaOrigem(t, c, "receber", "venda", id)); n != 0 {
		t.Fatalf("situação que não lança financeiro não pode gerar contas: %d", n)
	}

	// entrar na situação que lança: uma conta por parcela
	expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
	cs := contasDaOrigem(t, c, "receber", "venda", id)
	if len(cs) != 2 {
		t.Fatalf("contas da venda: %v", cs)
	}
	a, b := cs[0], cs[1]
	if a["valor"] != "15.60" || a["vencimento"] != venc1 || a["forma_nome"] != "Boleto bancário" || a["plano_conta_codigo"] != "2.1.1" || a["origem"] != "venda" ||
		a["parcela"].(float64) != 1 || a["parcelas"].(float64) != 2 || a["status"] != "em_aberto" || a["entidade_id"] != x.cliente || a["competencia"] != "2026-11-08" {
		t.Fatalf("primeira conta: %v", a)
	}
	if b["forma_nome"] != "Pix" || b["vencimento"] != venc2 {
		t.Fatalf("segunda conta: %v", b)
	}
	if !strings.HasPrefix(a["descricao"].(string), "A venda nº") && !strings.Contains(a["descricao"].(string), "nº") {
		t.Fatalf("descrição: %v", a["descricao"])
	}

	// sair da situação estorna; voltar gera de novo
	expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 200)
	if n := len(contasDaOrigem(t, c, "receber", "venda", id)); n != 0 {
		t.Fatalf("cancelar a venda estorna as contas: %d", n)
	}
	expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
	cs = contasDaOrigem(t, c, "receber", "venda", id)
	if len(cs) != 2 {
		t.Fatalf("voltou à situação: %d contas", len(cs))
	}
	idConta := cs[0]["id"].(string)

	// recebimento feito por uma pessoa bloqueia mudar a situação e excluir
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+idConta+"/baixas", map[string]any{}), 200)
	r = c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Em aberto"]})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "já baixado no financeiro") || !strings.Contains(string(r.Body), "Cancele a confirmação") {
		t.Fatalf("mensagem do bloqueio: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/vendas/excluir", map[string]any{"ids": []string{id}}), 409)
	if n := len(contasDaOrigem(t, c, "receber", "venda", id)); n != 2 {
		t.Fatalf("o bloqueio não pode mexer nas contas: %d", n)
	}
	// a conta da venda não se exclui nem se edita pelo financeiro
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/excluir", map[string]any{"ids": []string{cs[1]["id"].(string)}}), 409)

	// cancelando a confirmação, a venda volta a poder mudar e ser excluída (as contas somem)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+idConta+"/cancelar-confirmacao", map[string]any{}), 200)
	expect(t, c.do("POST", "/v1/vendas/excluir", map[string]any{"ids": []string{id}}), 200)
	if n := len(contasDaOrigem(t, c, "receber", "venda", id)); n != 0 {
		t.Fatalf("excluir a venda remove as contas: %d", n)
	}
}

// Forma com confirmação automática nasce confirmada; a baixa do sistema é desfeita junto com a venda.
func TestVendaConfirmacaoAutomaticaDaForma(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Auto")
	x := montarVendas(t, c)
	forma := formasPorTipo(t, c)
	expect(t, c.do("PUT", "/v1/financeiro/formas-pagamento/"+forma["transferencia"], map[string]any{"nome": "Transferência", "tipo": "transferencia", "confirmacao_automatica": "sempre"}), 200)

	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}},
		"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "15,60", "forma_id": forma["transferencia"]}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	cs := contasDaOrigem(t, c, "receber", "venda", id)
	if len(cs) != 1 || cs[0]["status"] != "confirmado" || cs[0]["saldo"] != "0.00" {
		t.Fatalf("conta confirmada automaticamente: %v", cs)
	}
	// o recebimento automático não trava a venda
	expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 200)
	if n := len(contasDaOrigem(t, c, "receber", "venda", id)); n != 0 {
		t.Fatalf("estorno da baixa automática: %d", n)
	}
}

// A compra lança contas a pagar enquanto a situação lança financeiro; a forma (texto) vira a forma de pagamento.
func TestCompraGeraEEstornaContasAPagar(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Atacado Pagar")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Espumil")
	r := c.do("POST", "/v1/produtos", produto(b, "Esponja", nil))
	expect(t, r, 201)
	esponja := r.M()["id"].(string)
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	emAberto, confirmada := sits[0]["id"].(string), sits[2]["id"].(string)

	compra := map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05", "nfe_numero": "21101", "situacao_id": emAberto,
		"itens":           []map[string]any{{"item_id": esponja, "quantidade": "10", "custo_unit": "5,00"}}, // 50
		"forma_pagamento": "parcelado", "parcelas": []map[string]any{
			{"vencimento": "2026-12-05", "valor": "20", "forma": "pix"},
			{"vencimento": "2027-01-05", "valor": "30", "forma": "cartao"},
		}}
	r = c.do("POST", "/v1/compras-produtos", compra)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if n := len(contasDaOrigem(t, c, "pagar", "compra", id)); n != 0 {
		t.Fatalf("situação sem financeiro: %d contas", n)
	}
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": confirmada}), 200)
	cs := contasDaOrigem(t, c, "pagar", "compra", id)
	if len(cs) != 2 {
		t.Fatalf("contas da compra: %v", cs)
	}
	if cs[0]["valor"] != "20.00" || cs[0]["forma_nome"] != "Pix" || cs[1]["forma_nome"] != "Cartão de crédito" || cs[0]["plano_conta_codigo"] != "1.2.2" ||
		cs[0]["entidade_id"] != forn || cs[0]["nfe"] != "21101" || cs[0]["origem"] != "compra" || cs[0]["competencia"] != "2026-11-05" {
		t.Fatalf("contas: %v", cs)
	}
	// pagar uma parcela bloqueia o estorno
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+cs[0]["id"].(string)+"/baixas", map[string]any{}), 200)
	r = c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": emAberto})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "já baixado no financeiro") {
		t.Fatalf("bloqueio: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{id}}), 409)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+cs[0]["id"].(string)+"/cancelar-confirmacao", map[string]any{}), 200)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": emAberto}), 200)
	if n := len(contasDaOrigem(t, c, "pagar", "compra", id)); n != 0 {
		t.Fatalf("voltar a Em aberto estorna: %d", n)
	}
	// excluir a compra confirmada remove as contas
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": confirmada}), 200)
	if n := len(contasDaOrigem(t, c, "pagar", "compra", id)); n != 2 {
		t.Fatalf("relançou: %d", n)
	}
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": emAberto}), 200)
	expect(t, c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{id}}), 200)
}

// Situação financeira e limite de crédito do cliente vêm das contas a receber.
func TestClienteSituacaoFinanceiraELimiteDeCredito(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Credito")
	x := montarVendas(t, c)
	forma := formasPorTipo(t, c)

	cliente := func() map[string]any {
		var m map[string]any
		c.do("GET", "/v1/clientes/"+x.cliente, nil).JSON(&m)
		return m
	}
	resumo := func() map[string]any {
		var m map[string]any
		c.do("GET", "/v1/clientes/resumo", nil).JSON(&m)
		return m
	}
	if cl := cliente(); cl["situacao"] != "novo" || cl["limite_em_uso"] != "0.00" {
		t.Fatalf("cliente novo: %v", cl)
	}
	vender := func(valorUnit, venc string, extra map[string]any) resp {
		v := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": valorUnit}},
			"parcelas": []map[string]any{{"vencimento": venc, "valor": valorUnit, "forma_id": forma["boleto"]}}}
		for k, e := range extra {
			v[k] = e
		}
		return c.do("POST", "/v1/vendas", v)
	}

	// a vencer
	r := vender("100,00", "2099-01-10", nil)
	expect(t, r, 201)
	venda1 := r.M()["id"].(string)
	if cl := cliente(); cl["situacao"] != "a_vencer" || cl["limite_em_uso"] != "100.00" || cl["em_aberto"] != "100.00" || cl["comprado_12_meses"] != "100.00" {
		t.Fatalf("cliente a vencer: %v", cl)
	}
	// atrasado
	r = vender("50,00", "2020-01-10", nil)
	expect(t, r, 201)
	venda2 := r.M()["id"].(string)
	if cl := cliente(); cl["situacao"] != "atrasado" || cl["limite_em_uso"] != "150.00" {
		t.Fatalf("cliente atrasado: %v", cl)
	}
	var l struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/clientes?situacao=atrasado", nil).JSON(&l)
	if len(l.Items) != 1 || l.Items[0]["situacao"] != "atrasado" {
		t.Fatalf("filtro por situação: %v", l.Items)
	}
	c.do("GET", "/v1/clientes?situacao=novo", nil).JSON(&l)
	if len(l.Items) != 0 {
		t.Fatalf("filtro novo: %v", l.Items)
	}
	if rs := resumo(); rs["atrasado"].(float64) != 1 || rs["novo"].(float64) != 0 || rs["total"].(float64) != 1 {
		t.Fatalf("cartões: %v", rs)
	}

	// limite de crédito: 200, já usa 150
	var ficha map[string]any
	c.do("GET", "/v1/clientes/"+x.cliente, nil).JSON(&ficha)
	for _, k := range []string{"id", "codigo", "papel", "criado_em", "criado_por", "atualizado_em", "documento_formatado", "situacao", "limite_em_uso", "em_aberto", "comprado_12_meses", "limite_comprometido"} {
		delete(ficha, k)
	}
	ficha["limite_credito"] = "200.00"
	ficha["permite_exceder_limite"] = false
	expect(t, c.do("PUT", "/v1/clientes/"+x.cliente, ficha), 200)
	r = vender("60,00", "2099-02-10", nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "passa do limite de crédito") || !strings.Contains(string(r.Body), "R$ 200,00") {
		t.Fatalf("bloqueio do limite: %s", r.Body)
	}
	expect(t, vender("50,00", "2099-02-10", nil), 201) // fecha exatamente o limite
	// à vista no balcão não consome crédito (recebe no ato)
	// cliente pode exceder: passa com aviso
	ficha["permite_exceder_limite"] = true
	expect(t, c.do("PUT", "/v1/clientes/"+x.cliente, ficha), 200)
	r = vender("10,00", "2099-02-10", nil)
	expect(t, r, 201)
	if !strings.Contains(r.M()["aviso_limite"].(string), "passa do limite de crédito") {
		t.Fatalf("aviso do limite: %s", r.Body)
	}
	// em dia: quando tudo foi recebido
	var todas struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/financeiro/contas-a-receber?pessoa_id="+x.cliente+"&per_page=100", nil).JSON(&todas)
	ids := []string{}
	for _, it := range todas.Items {
		ids = append(ids, it["id"].(string))
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/baixar-lote", map[string]any{"ids": ids}), 200)
	if cl := cliente(); cl["situacao"] != "em_dia" || cl["limite_em_uso"] != "0.00" {
		t.Fatalf("cliente em dia: %v", cl)
	}
	_, _ = venda1, venda2
}

// O MCP lê o mesmo service: contas por origem e a situação financeira do cliente.
func TestMCPIntegracoesFinanceiro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja MCP Integra")
	x := montarVendas(t, c)
	forma := formasPorTipo(t, c)
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": x.sitVen["Concretizada"],
		"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "40,00"}},
		"parcelas": []map[string]any{{"vencimento": "2020-01-10", "valor": "40,00", "forma_id": forma["boleto"]}}})
	expect(t, r, 201)
	venda := r.M()["id"].(string)

	s := h.sessaoMCP(t, c)
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_contas_a_receber", Arguments: map[string]any{"origem": "venda", "origem_id": venda}})
	if res.IsError || !strings.Contains(textoMCP(res), `"total":1`) || !strings.Contains(textoMCP(res), `"origem":"venda"`) {
		t.Fatalf("contas da venda: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "ver_cliente", Arguments: map[string]any{"id": x.cliente}})
	if res.IsError || !strings.Contains(textoMCP(res), `"situacao":"atrasado"`) || !strings.Contains(textoMCP(res), `"limite_em_uso":"40.00"`) {
		t.Fatalf("ver_cliente: %s", textoMCP(res))
	}
}

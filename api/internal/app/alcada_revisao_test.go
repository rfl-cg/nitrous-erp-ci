package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Revisão do OE-19: o que o primeiro teste não cobria (auto-aprovação por chave, baixa automática, lojas, divisão, desembolso, consumo).

// Quem pede por chave de API ou MCP não aprova o próprio pedido na tela: vale a pessoa por trás da chave.
func TestAlcadaPedidoPorChaveNaoSeAprovaNaTela(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Alcada Auto Aprovacao")
	x := montarAlcada(t, c)
	outro, _ := usuarioNoGrupo(t, h, c, "Aprovador", []string{"alcada.aprovar", "alcada.ver"})
	definirAlcada(t, c, "pagamento", "500,00", true, nil)
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(nil))
	expect(t, r, 201)
	lid := r.M()["id"].(string)

	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "solicitar_aprovacao", Arguments: map[string]any{"tipo": "pagamento", "alvo_id": lid}})
	if err != nil || res.IsError {
		t.Fatalf("o agente deveria poder pedir: %v %v", err, res)
	}
	var pend struct{ Items []map[string]any }
	c.do("GET", "/v1/aprovacoes?estado=pendente", nil).JSON(&pend)
	if len(pend.Items) != 1 {
		t.Fatalf("pendentes: %v", pend.Items)
	}
	ap := pend.Items[0]["id"].(string)
	if pend.Items[0]["pode_decidir"] != false {
		t.Fatalf("o dono da chave não decide o pedido da própria chave: %v", pend.Items[0])
	}
	expect(t, c.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 403)
	expect(t, c.do("POST", "/v1/aprovacoes/"+ap+"/rejeitar", map[string]any{"motivo": "x"}), 403)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/baixas", map[string]any{}), 409)
	// outra pessoa decide
	outro.do("GET", "/v1/aprovacoes?estado=pendente", nil).JSON(&pend)
	if pend.Items[0]["pode_decidir"] != true {
		t.Fatalf("outra pessoa deveria poder decidir: %v", pend.Items[0])
	}
	expect(t, outro.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 200)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/baixas", map[string]any{}), 200)
}

// compraAuto: compra de qtd × R$ 10,00 a vencer numa forma que confirma sozinha (nasce paga).
func (x cenarioAlcada) compraAuto(situacao, qtd string) map[string]any {
	m := x.compra(situacao, qtd)
	metade := map[string]string{"30": "150,00", "100": "500,00"}[qtd]
	m["forma_pagamento"] = "parcelado"
	m["parcelas"] = []map[string]any{{"vencimento": "2026-11-01", "valor": metade, "forma": "pix"}, {"vencimento": "2026-11-02", "valor": metade, "forma": "pix"}}
	return m
}

// A forma que confirma sempre baixa a conta no ato da compra: a baixa automática também passa pela alçada de pagamento.
func TestAlcadaBaixaAutomaticaDaCompra(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Alcada Baixa Automatica")
	x := montarAlcada(t, c)
	aprovador, _ := usuarioNoGrupo(t, h, c, "Aprovador", []string{"alcada.aprovar", "alcada.ver"})
	pix := formasPorTipo(t, c)["pix"]
	expect(t, c.do("PUT", "/v1/financeiro/formas-pagamento/"+pix, map[string]any{"nome": "Pix", "tipo": "pix", "confirmacao_automatica": "sempre"}), 200)
	definirAlcada(t, c, "pagamento", "500,00", true, nil)

	// abaixo do limite: nasce paga, como sempre
	r := c.do("POST", "/v1/compras-produtos", x.compraAuto(x.confirm, "30"))
	expect(t, r, 201)
	cs := contasDaOrigem(t, c, "pagar", "compra", r.M()["id"].(string))
	if len(cs) != 2 || cs[0]["status"] != "confirmado" || cs[1]["status"] != "confirmado" {
		t.Fatalf("compra pequena deveria nascer paga: %v", cs)
	}

	// acima do limite de pagamento, sem alçada de compra: nada o aprova, a compra inteira é recusada (nada fica pago nem lançado)
	r = c.do("POST", "/v1/compras-produtos", x.compraAuto(x.confirm, "100"))
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "alçada") {
		t.Fatalf("a mensagem deveria falar da alçada: %s", r.Body)
	}
	r = c.do("POST", "/v1/compras-produtos", x.compraAuto(x.emAberto, "100"))
	expect(t, r, 201)
	idSemCompra := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+idSemCompra+"/situacao", map[string]any{"situacao_id": x.confirm}), 409)
	if n := len(contasDaOrigem(t, c, "pagar", "compra", idSemCompra)); n != 0 {
		t.Fatalf("a recusa desfaz tudo: %d contas", n)
	}

	// com a alçada de compra também ligada, a aprovação da compra (R$ 1.000 ≥ R$ 500) cobre o pagamento automático do mesmo documento
	definirAlcada(t, c, "compra", "500,00", true, nil)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+idSemCompra+"/situacao", map[string]any{"situacao_id": x.confirm}), 409)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+solicitar(t, c, "compra", idSemCompra)+"/aprovar", map[string]any{}), 200)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+idSemCompra+"/situacao", map[string]any{"situacao_id": x.confirm}), 200)
	cs = contasDaOrigem(t, c, "pagar", "compra", idSemCompra)
	if len(cs) != 2 || cs[0]["status"] != "confirmado" || cs[1]["status"] != "confirmado" {
		t.Fatalf("a compra aprovada deveria lançar a conta já paga: %v", cs)
	}
}

// A regra de uma loja só muda quem alcança a loja; a da empresa toda, só quem alcança todas.
func TestAlcadaConfigRespeitaLojas(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Alcada Config Lojas")
	var me map[string]any
	a.do("GET", "/v1/auth/me", nil).JSON(&me)
	matriz := me["loja_atual"].(map[string]any)["id"].(string)
	r := a.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Alçada"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	gerente := usuarioComLojas(t, h, a, "Gerente Filial", []string{"config.alcada", "alcada.ver"}, []string{filial})

	definirAlcada(t, a, "compra", "1.000,00", true, nil)     // empresa
	definirAlcada(t, a, "pagamento", "700,00", true, matriz) // outra loja
	definirAlcada(t, a, "pagamento", "300,00", true, filial) // a loja do gerente
	var regras []map[string]any
	gerente.do("GET", "/v1/config/alcada", nil).JSON(&regras)
	if len(regras) != 2 {
		t.Fatalf("o gerente vê a regra da empresa e a da filial dele, não a da matriz: %v", regras)
	}
	for _, g := range regras {
		if g["loja_id"] == matriz {
			t.Fatalf("regra de loja que o gerente não vê: %v", g)
		}
	}
	a.do("GET", "/v1/config/alcada", nil).JSON(&regras)
	if len(regras) != 3 {
		t.Fatalf("o administrador vê todas: %v", regras)
	}

	body := func(tipo, limite string, loja any) map[string]any {
		m := map[string]any{"tipo": tipo, "limite": limite, "ativo": true}
		if loja != nil {
			m["loja_id"] = loja
		}
		return m
	}
	expect(t, gerente.do("PUT", "/v1/config/alcada", body("pagamento", "50,00", matriz)), 403) // loja alheia
	expect(t, gerente.do("PUT", "/v1/config/alcada", body("compra", "50,00", nil)), 403)       // empresa toda
	expect(t, gerente.do("PUT", "/v1/config/alcada", body("pagamento", "250,00", filial)), 200)
	for _, g := range regras {
		id := g["id"].(string)
		switch {
		case g["loja_id"] == filial:
			continue
		default:
			expect(t, gerente.do("DELETE", "/v1/config/alcada/"+id, nil), 403)
		}
	}
	for _, g := range regras {
		if g["loja_id"] == filial {
			expect(t, gerente.do("DELETE", "/v1/config/alcada/"+g["id"].(string), nil), 204)
		}
	}
	a.do("GET", "/v1/config/alcada", nil).JSON(&regras)
	if len(regras) != 2 {
		t.Fatalf("só a regra da filial deveria ter saído: %v", regras)
	}
}

// Dividir em parcelas não escapa: o limite vale pelo total do parcelamento. E a baixa vale pelo que sai de fato.
func TestAlcadaParcelamentoEDesembolso(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Alcada Divisao")
	x := montarAlcada(t, c)
	aprovador, _ := usuarioNoGrupo(t, h, c, "Aprovador", []string{"alcada.aprovar", "alcada.ver"})
	definirAlcada(t, c, "pagamento", "500,00", true, nil)

	// 3 × R$ 300 (total R$ 900): cada parcela, sozinha, estaria abaixo do limite
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(map[string]any{"valor": "900,00", "parcelamento": map[string]any{"quantidade": 3}}))
	expect(t, r, 201)
	p1 := r.M()["id"].(string)
	r = c.do("POST", "/v1/financeiro/contas-a-pagar/"+p1+"/baixas", map[string]any{})
	expect(t, r, 409)
	var st map[string]any
	c.do("GET", "/v1/aprovacoes/situacao?tipo=pagamento&alvo_id="+p1, nil).JSON(&st)
	if st["exigida"] != true {
		t.Fatalf("a parcela conta pelo total do parcelamento: %v", st)
	}
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+solicitar(t, c, "pagamento", p1)+"/aprovar", map[string]any{}), 200)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+p1+"/baixas", map[string]any{}), 200)

	// conta de R$ 450 abaixo do limite: a baixa com juros e tarifa que levam o desembolso a R$ 510 pede aprovação
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(map[string]any{"valor": "450,00", "descricao": "Frete"}))
	expect(t, r, 201)
	l2 := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+l2+"/baixas", map[string]any{"valor": "100,00"}), 200) // parcial de R$ 100, sem acréscimo
	r = c.do("POST", "/v1/financeiro/contas-a-pagar/"+l2+"/baixas", map[string]any{"valor": "350,00", "juros": "100,00", "tarifa": "60,00"})
	expect(t, r, 409) // sai R$ 510
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+l2+"/baixas", map[string]any{"valor": "350,00"}), 200)

	// a aprovação cobre o desembolso: o total da conta (R$ 450) não basta se o desembolso passa dele
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(map[string]any{"valor": "450,00", "descricao": "Frete 2"}))
	expect(t, r, 201)
	l3 := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/aprovacoes", map[string]any{"tipo": "pagamento", "alvo_id": l3}), 409) // R$ 450 < R$ 500: não precisa
	rr := c.do("POST", "/v1/aprovacoes", map[string]any{"tipo": "pagamento", "alvo_id": l3, "valor": "550,00"})
	expect(t, rr, 201)
	if rr.M()["valor"] != "550.00" {
		t.Fatalf("o pedido deveria ser do desembolso: %s", rr.Body)
	}
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+rr.M()["id"].(string)+"/aprovar", map[string]any{}), 200)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+l3+"/baixas", map[string]any{"valor": "450,00", "juros": "100,00"}), 200)
}

// A aprovação vale para uma execução: gasta no lançamento (compra) ou na baixa que quita (pagamento).
func TestAlcadaAprovacaoGasta(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Alcada Consumo")
	x := montarAlcada(t, c)
	aprovador, _ := usuarioNoGrupo(t, h, c, "Aprovador", []string{"alcada.aprovar", "alcada.ver"})
	definirAlcada(t, c, "compra", "100,00", true, nil)
	definirAlcada(t, c, "pagamento", "500,00", true, nil)

	// compra: aprovada, lança, e voltar para o rascunho e lançar de novo pede outra aprovação
	r := c.do("POST", "/v1/compras-produtos", x.compra(x.emAberto, "12"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+solicitar(t, c, "compra", id)+"/aprovar", map[string]any{}), 200)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": x.confirm}), 200)
	var ap struct{ Items []map[string]any }
	c.do("GET", "/v1/aprovacoes?estado=aprovada&alvo_id="+id, nil).JSON(&ap)
	if len(ap.Items) != 1 || ap.Items[0]["consumida_em"] == nil {
		t.Fatalf("a aprovação deveria constar como usada: %v", ap.Items)
	}
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": x.emAberto}), 200)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": x.confirm}), 409)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+solicitar(t, c, "compra", id)+"/aprovar", map[string]any{}), 200)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": x.confirm}), 200)

	// pagamento: baixa parcial não gasta; a que quita gasta, e estornar a baixa e pagar de novo pede outra
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(nil))
	expect(t, r, 201)
	lid := r.M()["id"].(string)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+solicitar(t, c, "pagamento", lid)+"/aprovar", map[string]any{}), 200)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/baixas", map[string]any{"valor": "100,00"}), 200)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/baixas", map[string]any{"valor": "900,00"}), 200)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/cancelar-confirmacao", map[string]any{}), 200)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/baixas", map[string]any{}), 409)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+solicitar(t, c, "pagamento", lid)+"/aprovar", map[string]any{}), 200)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/baixas", map[string]any{}), 200)
}

// Criar a compra já numa situação que lança, acima do limite, diz o caminho: salvar em aberto, pedir e depois mudar a situação.
func TestAlcadaCompraDiretaExplicaOCaminho(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Alcada Mensagem")
	x := montarAlcada(t, c)
	definirAlcada(t, c, "compra", "100,00", true, nil)
	r := c.do("POST", "/v1/compras-produtos", x.compra(x.confirm, "12"))
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "salve a compra em aberto") {
		t.Fatalf("a mensagem deveria explicar o caminho: %s", r.Body)
	}
}

// Alçada de pagamento sem alçada de compra, forma que confirma sempre: não há lançamento para aprovar antes do lançamento da compra,
// então o pagamento se aprova pela própria compra (tipo pagamento, alvo = compra).
func TestAlcadaBaixaAutomaticaAprovadaPelaCompra(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Alcada Baixa Pela Compra")
	x := montarAlcada(t, c)
	aprovador, _ := usuarioNoGrupo(t, h, c, "Aprovador", []string{"alcada.aprovar", "alcada.ver"})
	pix := formasPorTipo(t, c)["pix"]
	expect(t, c.do("PUT", "/v1/financeiro/formas-pagamento/"+pix, map[string]any{"nome": "Pix", "tipo": "pix", "confirmacao_automatica": "sempre"}), 200)
	definirAlcada(t, c, "pagamento", "500,00", true, nil)

	r := c.do("POST", "/v1/compras-produtos", x.compraAuto(x.emAberto, "100"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	avance := map[string]any{"situacao_id": x.confirm}
	r = c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", avance)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "aprovação do pagamento") {
		t.Fatalf("a mensagem deveria orientar a pedir a aprovação do pagamento: %s", r.Body)
	}
	// o pagamento se pede para a compra (não há lançamento ainda) e quem aprova é outra pessoa
	ap := solicitar(t, c, "pagamento", id)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 200)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", avance), 200)
	cs := contasDaOrigem(t, c, "pagar", "compra", id)
	if len(cs) != 2 || cs[0]["status"] != "confirmado" || cs[1]["status"] != "confirmado" {
		t.Fatalf("a compra com o pagamento aprovado deveria lançar as contas já pagas: %v", cs)
	}
}

// Editar vencimentos de uma compra já lançada e aprovada recria os lançamentos sem pedir nova aprovação (mesmo total).
func TestAlcadaEditarVencimentosDeCompraAprovada(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Alcada Editar Vencimentos")
	x := montarAlcada(t, c)
	aprovador, _ := usuarioNoGrupo(t, h, c, "Aprovador", []string{"alcada.aprovar", "alcada.ver"})
	pix := formasPorTipo(t, c)["pix"]
	expect(t, c.do("PUT", "/v1/financeiro/formas-pagamento/"+pix, map[string]any{"nome": "Pix", "tipo": "pix", "confirmacao_automatica": "sempre"}), 200)
	definirAlcada(t, c, "compra", "500,00", true, nil)
	definirAlcada(t, c, "pagamento", "500,00", true, nil)

	r := c.do("POST", "/v1/compras-produtos", x.compraAuto(x.emAberto, "100"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+solicitar(t, c, "compra", id)+"/aprovar", map[string]any{}), 200)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": x.confirm}), 200)

	m := x.compraAuto(x.confirm, "100")
	m["parcelas"] = []map[string]any{{"vencimento": "2026-11-03", "valor": "500,00", "forma": "pix"}, {"vencimento": "2026-11-04", "valor": "500,00", "forma": "pix"}}
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id, m), 200)
	cs := contasDaOrigem(t, c, "pagar", "compra", id)
	if len(cs) != 2 {
		t.Fatalf("contas depois de editar os vencimentos: %v", cs)
	}
}

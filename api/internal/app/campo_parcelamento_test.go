package app_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

const msgPrazoCampo = "somente no boleto e no cartão de crédito"

// CEL-05: no pedido do vendedor, prazo e parcelas só no boleto e no cartão de crédito, por HTTP, MCP e no envio da fila.
func TestCampoParcelamentoSoNoBoletoENoCartao(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Campo Parcelamento")
	tid := tenantDe(t, h, email)
	x := montarVendas(t, c)
	var formas []map[string]any
	c.do("GET", "/v1/formas-pagamento", nil).JSON(&formas)
	forma := map[string]string{}
	for _, f := range formas {
		forma[f["tipo"].(string)] = f["id"].(string)
	}
	for _, tipo := range []string{"pix", "dinheiro", "boleto", "cartao_credito", "cartao_debito"} {
		if forma[tipo] == "" {
			t.Fatalf("falta a forma %s: %v", tipo, formas)
		}
	}
	const hoje, depois, maisDepois = "2026-11-09", "2026-12-09", "2027-01-08"
	p := func(venc, valor, tipo string) map[string]any {
		m := map[string]any{"vencimento": venc, "valor": valor}
		if tipo != "" {
			m["forma_id"] = forma[tipo]
		}
		return m
	}
	// 2 × 15,60 = 31,20
	corpo := func(chave, condicao string, parcelas ...map[string]any) map[string]any {
		m := map[string]any{"cliente_id": x.cliente, "data": hoje, "condicao": condicao, "parcelas": parcelas,
			"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}}
		if chave != "" {
			m["offline_id"] = chave
		}
		return m
	}
	docs := func() int {
		return contar(t, h, `SELECT count(*) FROM pedidos WHERE tenant_id = $1`, tid)
	}
	enviar := func(rota, condicao string, parcelas ...map[string]any) resp {
		chave := uuid.NewString()
		return c.doChave("POST", rota, chave, corpo(chave, condicao, parcelas...))
	}
	recusa := func(nome string, r resp) {
		t.Helper()
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), msgPrazoCampo) {
			t.Fatalf("%s: recusa esperada pelo prazo: %s", nome, r.Body)
		}
	}

	for _, rota := range []string{"/v1/orcamentos", "/v1/vendas"} {
		recusa(rota+" pix a prazo", enviar(rota, "avista", p(depois, "31,20", "pix")))
		recusa(rota+" dinheiro parcelado", enviar(rota, "parcelado", p(hoje, "15,60", "dinheiro"), p(depois, "15,60", "dinheiro")))
		recusa(rota+" débito a prazo", enviar(rota, "avista", p(depois, "31,20", "cartao_debito")))
		recusa(rota+" prazo sem forma", enviar(rota, "avista", p(depois, "31,20", "")))
	}
	if n := docs(); n != 0 {
		t.Fatalf("recusa gravou pedido: %d", n)
	}
	// à vista em qualquer forma; prazo no boleto e no cartão de crédito; entrada em Pix com o resto no boleto
	expect(t, enviar("/v1/orcamentos", "avista", p(hoje, "31,20", "pix")), 201)
	expect(t, enviar("/v1/orcamentos", "parcelado", p(depois, "15,60", "boleto"), p(maisDepois, "15,60", "boleto")), 201)
	expect(t, enviar("/v1/orcamentos", "parcelado", p(depois, "15,60", "cartao_credito"), p(maisDepois, "15,60", "cartao_credito")), 201)
	expect(t, enviar("/v1/orcamentos", "parcelado", p(hoje, "10,00", "pix"), p(depois, "21,20", "boleto")), 201)
	expect(t, enviar("/v1/vendas", "avista", p(depois, "31,20", "boleto")), 201)
	// a soma continua tendo de fechar com o total
	r := enviar("/v1/orcamentos", "parcelado", p(depois, "15,60", "boleto"), p(maisDepois, "15,61", "boleto"))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "diferente do total") {
		t.Fatalf("soma: %s", r.Body)
	}

	// o formulário do escritório (sem offline_id) não muda
	expect(t, c.do("POST", "/v1/orcamentos", corpo("", "avista", p(depois, "31,20", "pix"))), 201)
	// a conferência do app de campo vale a mesma regra, mesmo sem offline_id
	recusa("conferir", c.do("POST", "/v1/campo/conferir", corpo("", "avista", p(depois, "31,20", "pix"))))
	expect(t, c.do("POST", "/v1/campo/conferir", corpo("", "avista", p(depois, "31,20", "boleto"))), 200)

	// rascunho antigo na fila que quebra a regra: volta como recusa (vira «Para conferir»), nada é gravado, e o mesmo
	// rascunho, corrigido, ainda sobe com a mesma chave
	antes := docs()
	chave := uuid.NewString()
	recusa("fila", c.doChave("POST", "/v1/orcamentos", chave, corpo(chave, "avista", p(depois, "31,20", "pix"))))
	if docs() != antes {
		t.Fatal("o rascunho recusado gravou pedido")
	}
	expect(t, c.doChave("POST", "/v1/orcamentos", chave, corpo(chave, "avista", p(depois, "31,20", "boleto"))), 201)
	if docs() != antes+1 {
		t.Fatalf("o rascunho corrigido não subiu: %d", docs()-antes)
	}

	// MCP: conferir_pedido_campo e criar_orcamento com offline_id
	ag, _ := novoAgente(t, h, c, "Agente parcelamento")
	if _, err := chamarMCP(ag.s, "conferir_pedido_campo", corpo("", "avista", p(depois, "31,20", "pix"))); err == nil || !strings.Contains(err.Error(), msgPrazoCampo) {
		t.Fatalf("conferir_pedido_campo: %v", err)
	}
	antes = docs()
	if _, err := chamarMCP(ag.s, "criar_orcamento", corpo(uuid.NewString(), "avista", p(depois, "31,20", "pix"))); err == nil || !strings.Contains(err.Error(), msgPrazoCampo) {
		t.Fatalf("criar_orcamento: %v", err)
	}
	if docs() != antes {
		t.Fatal("o MCP gravou o pedido recusado")
	}
}

// CEL-05: a venda no app de campo. A conferência responde o total antes das parcelas, mesmo com a venda sem pagamento desativada;
// o envio continua exigindo o pagamento, e o rascunho que já virou venda não vira outra.
func TestCampoParcelamentoConferenciaDaVenda(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Campo Venda")
	tid := tenantDe(t, h, email)
	x := montarVendas(t, c)
	var cfg map[string]any
	c.do("GET", "/v1/vendas-config", nil).JSON(&cfg)
	cfg["vender_sem_pagamento"] = false
	expect(t, c.do("PUT", "/v1/vendas-config", cfg), 200)

	chave := uuid.NewString()
	corpo := func(offline, condicao, qtd string, parcelas ...map[string]any) map[string]any {
		m := map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "condicao": condicao, "parcelas": parcelas,
			"itens": []map[string]any{{"item_id": x.arroz, "quantidade": qtd}}}
		if offline != "" {
			m["offline_id"] = offline
		}
		return m
	}
	// o formulário do computador (sem offline_id) continua recusando a venda sem pagamento
	expect(t, c.do("POST", "/v1/campo/conferir?etapa=venda", corpo("", "sem", "2")), 422)
	r := c.do("POST", "/v1/campo/conferir?etapa=venda", corpo(chave, "sem", "2"))
	expect(t, r, 200)
	if r.M()["total"] != "31.20" {
		t.Fatalf("total: %s", r.Body)
	}
	// o envio não ganha a folga da conferência
	expect(t, c.doChave("POST", "/v1/vendas", chave, corpo(chave, "sem", "2")), 422)
	parcela := map[string]any{"vencimento": "2026-11-09", "valor": "31,20"}
	r = c.doChave("POST", "/v1/vendas", chave, corpo(chave, "avista", "2", parcela))
	expect(t, r, 201)
	id := r.M()["id"]

	r = c.do("POST", "/v1/campo/conferir?etapa=venda", corpo(chave, "sem", "2"))
	expect(t, r, 200)
	if ja, _ := r.M()["enviado"].(map[string]any); ja == nil || ja["id"] != id || ja["etapa"] != "venda" {
		t.Fatalf("a conferência devia devolver a venda enviada: %s", r.Body)
	}
	// com a chave de idempotência vencida, o rascunho alterado é recusado com o número da venda
	if _, err := h.db.Sys.Exec(t.Context(), `UPDATE chaves_idempotencia SET expira_em = now() - interval '1 hour' WHERE tenant_id = $1`, tid); err != nil {
		t.Fatal(err)
	}
	r = c.doChave("POST", "/v1/vendas", chave, corpo(chave, "avista", "1", map[string]any{"vencimento": "2026-11-09", "valor": "15,60"}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "já foi convertido na venda nº") {
		t.Fatalf("recusa da venda repetida: %s", r.Body)
	}
}

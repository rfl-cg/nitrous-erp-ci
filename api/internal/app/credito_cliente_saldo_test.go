package app_test

import "testing"

// VENDAS-CRED-01: a baixa usa o crédito recebido em qualquer loja, e o saldo que a tela oferece é esse. Quem só vê a loja A sabe o total, mas
// não a lista nem o extrato do crédito recebido na loja B.
func TestCreditoClienteSaldoDeTodasAsLojas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Credito Entre Lojas")
	b := montarFin(t, x.admin)
	r := x.admin.do("POST", "/v1/clientes", clientePJ("42407426000104", "Cliente Duas Lojas"))
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	expect(t, x.adminB.do("POST", "/v1/financeiro/creditos-cliente", map[string]any{"cliente_id": cli, "valor": "100.00", "data": "2020-05-01",
		"conta_bancaria_id": b.conta, "forma_pagamento_id": b.din}), 201)

	saldo := func(c *client) string {
		t.Helper()
		r := c.do("GET", "/v1/financeiro/clientes/"+cli+"/credito/saldo", nil)
		expect(t, r, 200)
		if m := r.M(); m["creditos"] != nil || m["linhas"] != nil {
			t.Fatalf("o saldo não leva detalhe: %s", r.Body)
		}
		return r.M()["saldo"].(string)
	}
	if s := saldo(x.soA); s != "100.00" {
		t.Fatalf("saldo de quem só vê a loja A: %s", s)
	}
	// lista e extrato seguem só das lojas da pessoa
	if r := x.soA.do("GET", "/v1/financeiro/creditos-cliente?cliente_id="+cli, nil); r.M()["saldo_total"] != "0.00" {
		t.Fatalf("lista da loja A: %s", r.Body)
	}
	if r := x.soA.do("GET", "/v1/financeiro/clientes/"+cli+"/credito", nil); r.M()["saldo"] != "0.00" {
		t.Fatalf("extrato da loja A: %s", r.Body)
	}
	// e o que a tela oferece é o que a baixa aceita, numa conta da loja A
	lanc := novoLanc(t, x.admin, "receber", b.receber(map[string]any{"valor": "40.00", "competencia": "2020-05-01", "vencimento": "2020-05-20", "pessoa_id": cli}))
	expect(t, x.soA.do("POST", "/v1/financeiro/contas-a-receber/"+lanc+"/baixas", map[string]any{"data": "2020-05-10", "valor": "40.00", "usar_credito": true}), 200)
	if s := saldo(x.soA); s != "60.00" {
		t.Fatalf("saldo depois do uso: %s", s)
	}
	outra, _ := h.empresa("Credito Alheio")
	expect(t, outra.do("GET", "/v1/financeiro/clientes/"+cli+"/credito/saldo", nil), 404)
}

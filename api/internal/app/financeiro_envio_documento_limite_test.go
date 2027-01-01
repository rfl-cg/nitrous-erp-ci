package app_test

import (
	"testing"

	"nitrous/api/internal/platform/mail"
)

// FIN-07: sem «para», o e-mail vai para o cadastro do cliente; o teto por lançamento (dividido com o Pix) recusa com 429.
func TestEnvioDocumentoPadraoELimite(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Envio Doc Limite")
	b := montarFin(t, c)
	expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": "cnpj", "pix_chave": "42407426000104"}), 200)
	cli := clientePJ("11222333000181", "Cliente Padrao")
	cli["email"] = "padrao@nitrous.test"
	r := c.do("POST", "/v1/clientes", cli)
	expect(t, r, 201)
	id := novoLanc(t, c, "receber", b.receber(map[string]any{"pessoa_id": r.M()["id"], "vencimento": "2026-12-10"}))
	mem := h.app.Mail.(*mail.Memoria)
	fatura := "/v1/financeiro/contas-a-receber/" + id + "/fatura/email"
	pix := "/v1/financeiro/contas-a-receber/" + id + "/enviar-pix"

	r = c.do("POST", fatura, map[string]any{})
	expect(t, r, 200)
	if r.M()["para"] != "padrao@nitrous.test" {
		t.Fatalf("destinatário padrão: %v", r.M())
	}
	if todas := mem.Todas(); todas[len(todas)-1].Para != "padrao@nitrous.test" {
		t.Fatalf("e-mail foi para %q", todas[len(todas)-1].Para)
	}
	if l := enviosLanc(t, c, "contas-a-receber", id); len(l) != 1 || l[0]["destino"] != "padrao@nitrous.test" {
		t.Fatalf("aba: %v", l)
	}

	// 1 já saiu; o Pix divide o mesmo teto do lançamento (10 por hora): mais 4 de cada e mais 1 completam 10
	for i := 0; i < 4; i++ {
		expect(t, c.do("POST", pix, map[string]any{}), 200)
		expect(t, c.do("POST", fatura, map[string]any{}), 200)
	}
	expect(t, c.do("POST", fatura, map[string]any{}), 200)
	expect(t, c.do("POST", fatura, map[string]any{}), 429)
	expect(t, c.do("POST", pix, map[string]any{}), 429)
	if len(enviosLanc(t, c, "contas-a-receber", id)) != 10 {
		t.Fatal("a recusa não registra envio")
	}
}

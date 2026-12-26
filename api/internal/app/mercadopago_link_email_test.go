package app_test

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/mail"
)

// Link de pagamento por e-mail: modelo «link_pagamento» da empresa, histórico em Envios, mesma permissão de enviar uma cobrança.
func TestMPEnviarLinkPorEmail(t *testing.T) {
	e := montarMP(t, "MP Link Email")
	caixa := e.h.app.Mail.(*mail.Memoria)
	r := e.c.do("POST", "/v1/clientes", clientePF("52998224725", "Link Email", "Salvador"))
	expect(t, r, 201)
	cliente := r.M()["id"]
	nova := func(extra map[string]any) string {
		t.Helper()
		x := e.c.do("POST", "/v1/financeiro/contas-a-receber", e.b.receber(extra))
		expect(t, x, 201)
		return x.M()["id"].(string)
	}
	lanc := nova(map[string]any{"pessoa_id": cliente, "valor": "321,00", "vencimento": diaRelogio(10)})
	link := e.criarLink(t, lanc)
	enviar := "/v1/financeiro/mercado-pago/links/" + link["id"].(string) + "/enviar-email"

	antes := len(caixa.Todas())
	r = e.c.do("POST", enviar, map[string]any{})
	expect(t, r, 200)
	msgs := caixa.Todas()
	if r.M()["enviado"] != true || len(msgs) != antes+1 {
		t.Fatalf("envio: %s (%d e-mails)", r.Body, len(msgs)-antes)
	}
	m := msgs[len(msgs)-1]
	if m.Para != "linkemail@nitrous.test" || !strings.Contains(m.Corpo, link["link"].(string)) || !strings.Contains(m.Corpo, "R$ 321,00") || strings.Contains(m.Corpo, "[") {
		t.Fatalf("e-mail: %+v", m)
	}
	h := e.c.do("GET", "/v1/financeiro/contas-a-receber/"+lanc+"/envios", nil)
	expect(t, h, 200)
	if !strings.Contains(string(h.Body), `"documento":"link_pagamento"`) {
		t.Fatalf("histórico: %s", h.Body)
	}

	// o modelo editado vale; destinatário informado
	expect(t, e.c.do("PUT", "/v1/financeiro/modelos-email/link_pagamento", map[string]any{"assunto": "Pague [codigo]", "corpo": "Aqui: [link]"}), 200)
	expect(t, e.c.do("POST", enviar, map[string]any{"para": "outro@nitrous.test"}), 200)
	m = caixa.Todas()[len(caixa.Todas())-1]
	if m.Para != "outro@nitrous.test" || m.Corpo != "Aqui: "+link["link"].(string) {
		t.Fatalf("modelo editado: %+v", m)
	}
	expect(t, e.c.do("POST", enviar, map[string]any{"para": "invalido"}), 422)

	// quem só vê não envia; outra empresa não acha
	so := usuarioComLojas(t, e.h, e.c, "MP só ver", []string{"financeiro.receber.ver"}, []string{lojaAtual(e.c)})
	expect(t, so.do("POST", enviar, map[string]any{}), 403)
	outra, _ := e.h.empresa("MP Link Email outra")
	expect(t, outra.do("POST", enviar, map[string]any{}), 404)

	// saldo mudou ou link cancelado: não sai
	enviados := len(caixa.Todas())
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+lanc+"/baixas", map[string]any{"data": diaRelogio(0), "valor": "21,00"}), 200)
	expect(t, e.c.do("POST", enviar, map[string]any{}), 409)
	expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/links/"+link["id"].(string)+"/cancelar", nil), 200)
	expect(t, e.c.do("POST", enviar, map[string]any{}), 409)
	if len(caixa.Todas()) != enviados {
		t.Fatal("recusa não manda e-mail")
	}
}

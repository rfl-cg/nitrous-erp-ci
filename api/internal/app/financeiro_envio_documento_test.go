package app_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"nitrous/api/internal/platform/mail"
)

// FIN-07: recibo e fatura por e-mail (PDF anexo), registrados na aba «Envios»; falha entra como falha.
func TestEnvioReciboFatura(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Envio Recibo Fatura")
	b := montarFin(t, c)
	loja := c.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	mem := h.app.Mail.(*mail.Memoria)
	antes := len(mem.Todas())
	receber := novoLanc(t, c, "receber", b.receber(map[string]any{"competencia": "2026-11-05", "valor": "300,00"}))
	pagar := novoLanc(t, c, "pagar", b.pagar(map[string]any{"competencia": "2026-11-05"}))
	url := func(tipo, id, modelo string) string {
		return "/v1/financeiro/contas-a-" + tipo + "/" + id + "/" + modelo + "/email"
	}
	para := map[string]any{"para": "cliente.doc@nitrous.test"}

	// lançamento aberto não gera recibo; a fatura sai; a fatura só existe a receber
	expect(t, c.do("POST", url("receber", receber, "recibo"), para), 409)
	expect(t, c.do("POST", url("pagar", pagar, "fatura"), para), 404)
	expect(t, c.do("POST", url("receber", receber, "fatura"), map[string]any{"para": "sem-arroba"}), 422)
	if len(enviosLanc(t, c, "contas-a-receber", receber)) != 0 || len(mem.Todas()) != antes {
		t.Fatal("recusas não enviam nem registram")
	}
	r := c.do("POST", url("receber", receber, "fatura"), para)
	expect(t, r, 200)
	if r.M()["enviado"] != true || r.M()["para"] != "cliente.doc@nitrous.test" {
		t.Fatalf("fatura: %v", r.M())
	}
	todas := mem.Todas()
	if len(todas) != antes+1 {
		t.Fatalf("esperava 1 e-mail novo: %d", len(todas)-antes)
	}
	m := todas[len(todas)-1]
	var pdf []byte
	for _, a := range m.Anexos {
		if strings.HasSuffix(a.Nome, ".pdf") {
			pdf = a.Dados
		}
	}
	if !strings.Contains(m.Assunto, "Fatura") || !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatalf("assunto %q, anexo pdf %d bytes", m.Assunto, len(pdf))
	}

	// quitado: recibo sai (a receber e a pagar)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+receber+"/baixas", map[string]any{"data": "2026-12-02"}), 200)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+pagar+"/baixas", map[string]any{"data": "2026-12-03"}), 200)
	expect(t, c.do("POST", url("receber", receber, "recibo"), para), 200)
	expect(t, c.do("POST", url("pagar", pagar, "recibo"), para), 200)

	// falha de SMTP: erro para quem pediu e linha «falhou» na aba
	mem.Erro = errors.New("servidor de e-mail fora do ar")
	defer func() { mem.Erro = nil }()
	expect(t, c.do("POST", url("receber", receber, "recibo"), map[string]any{"para": "outro.doc@nitrous.test"}), 422)
	mem.Erro = nil

	lista := enviosLanc(t, c, "contas-a-receber", receber)
	if len(lista) != 3 {
		t.Fatalf("esperava 3 envios (fatura, recibo, falha): %v", lista)
	}
	falha := lista[0] // mais novo primeiro
	if falha["status"] != "falhou" || falha["documento"] != "recibo" || falha["destino"] != "outro.doc@nitrous.test" || !strings.Contains(falha["erro"].(string), "fora do ar") {
		t.Fatalf("falha: %v", falha)
	}
	if lista[1]["status"] != "enviado" || lista[1]["documento"] != "recibo" || lista[2]["documento"] != "fatura" {
		t.Fatalf("enviados: %v", lista)
	}
	if p := enviosLanc(t, c, "contas-a-pagar", pagar); len(p) != 1 || p[0]["documento"] != "recibo" {
		t.Fatalf("recibo a pagar: %v", p)
	}

	// permissão: só ver imprime, mas não envia; editar envia; o outro lado não
	soVer := usuarioComLojas(t, h, c, "Doc So Ver", []string{"financeiro.receber.ver"}, []string{loja})
	expect(t, soVer.do("POST", url("receber", receber, "recibo"), para), 403)
	editor := usuarioComLojas(t, h, c, "Doc Editor", []string{"financeiro.receber.ver", "financeiro.receber.editar"}, []string{loja})
	expect(t, editor.do("POST", url("receber", receber, "recibo"), para), 200)
	expect(t, editor.do("POST", url("pagar", pagar, "recibo"), para), 403)
	expect(t, h.anon().do("POST", url("receber", receber, "recibo"), para), 401)

	// isolamento: outra empresa não enxerga o lançamento
	outra, _ := h.empresa("Envio Recibo Fatura B")
	expect(t, outra.do("POST", url("receber", receber, "recibo"), para), 404)
	expect(t, outra.do("GET", "/v1/financeiro/contas-a-receber/"+receber+"/envios", nil), 404)
}

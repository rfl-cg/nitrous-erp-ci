package app_test

import (
	"context"
	"testing"
)

// Revisor X-05c (3): a dona muda dentro da hora; a nova lê o mesmo CNPJ do NSU zero.
func TestRevisorX05c3TrocaDeDonaNaHora(t *testing.T) {
	reg := &registroDFe{}
	h, c, x := cenarioEmissao(t, "RevX05c3 troca", reg.fabrica(), false)
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil), 200)
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil), 200)
	e := lerConsulta(t, h, x.b.loja, cnpjLoja)
	t.Logf("dona 1: NSU=%s próxima=%s SEFAZ=%v", e.NSU, e.Proxima, reg.de(cnpjLoja))
	outra := lojaDFe(t, h, x.b.loja, "RevX05c3 outra", cnpjLoja, true)
	if r := h.app.Fiscal.ConsultarComprasAgendado(context.Background()); r.Consultadas != 0 {
		t.Fatalf("com duas donas: %+v", r)
	}
	// a dona 1 sai (remove o A1) minutos depois de ter consultado
	expect(t, c.do("DELETE", "/v1/fiscal/certificado", nil), 204)
	r := h.app.Fiscal.ConsultarComprasAgendado(context.Background())
	t.Logf("rodada: %+v SEFAZ=%v", r, reg.de(cnpjLoja))
	if got := reg.de(cnpjLoja); len(got) > 2 {
		t.Errorf("REPRODUZIDO: a nova dona (%s) leu o CNPJ de novo dentro da hora, com NSU menor: %v", outra, got[2:])
	}
}

// Revisor X-05c (3): loja desativada com token ainda válido (até 15 min) não é dona, mas a outra é; o botão dela passa?
func TestRevisorX05c3LojaInativaComToken(t *testing.T) {
	reg := &registroDFe{}
	h, c, x := cenarioEmissao(t, "RevX05c3 inativa", reg.fabrica(), false)
	lojaDFe(t, h, x.b.loja, "RevX05c3 outra 2", cnpjLoja, true)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lojas SET ativo=false WHERE id=$1`, x.b.loja); err != nil {
		t.Fatal(err)
	}
	r := h.app.Fiscal.ConsultarComprasAgendado(context.Background())
	t.Logf("rodada: %+v SEFAZ=%v", r, reg.de(cnpjLoja))
	antes := len(reg.de(cnpjLoja))
	res := c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil)
	t.Logf("botão da loja inativa: %d %s SEFAZ=%v", res.Status, res.Body, reg.de(cnpjLoja))
	if len(reg.de(cnpjLoja)) > antes {
		t.Errorf("REPRODUZIDO: a loja inativa leu o CNPJ com o cursor dela depois da dona: %v", reg.de(cnpjLoja))
	}
}

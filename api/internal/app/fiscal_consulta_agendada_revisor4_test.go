package app_test

import (
	"context"
	"testing"
)

// Revisor X-05c (4): a dona 1 deixa de ser dona trocando o CNPJ da loja (ou o ambiente) dentro da hora.
func testRevisor4Troca(t *testing.T, nome, troca string) {
	reg := &registroDFe{}
	h, c, x := cenarioEmissao(t, nome, reg.fabrica(), false)
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil), 200)
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil), 200)
	e := lerConsulta(t, h, x.b.loja, cnpjLoja)
	t.Logf("dona 1: NSU=%s próxima=%s SEFAZ=%v", e.NSU, e.Proxima, reg.de(cnpjLoja))
	outra := lojaDFe(t, h, x.b.loja, nome+" outra", cnpjLoja, true)
	if _, err := h.db.Sys.Exec(context.Background(), troca, x.b.loja); err != nil {
		t.Fatal(err)
	}
	r := h.app.Fiscal.ConsultarComprasAgendado(context.Background())
	t.Logf("rodada: %+v SEFAZ=%v", r, reg.de(cnpjLoja))
	// A SEFAZ falsa não separa ambiente; quem não pode ler é a nova dona do MESMO (ambiente 2, CNPJ): o cursor dela não anda.
	// (Na troca de ambiente, a loja antiga passa a ler a base de produção, que é outra na SEFAZ: isso é legítimo.)
	if e := lerConsulta(t, h, outra, cnpjLoja); e.NSU != "" {
		t.Errorf("REPRODUZIDO: a nova dona (%s) leu o CNPJ de novo dentro da hora (NSU %s); SEFAZ=%v", outra, e.NSU, reg.de(cnpjLoja))
	}
}

func TestRevisorX05c4TrocaCNPJ(t *testing.T) {
	testRevisor4Troca(t, "RevX05c4 cnpj", `UPDATE lojas SET cnpj='11444777000161' WHERE id=$1`)
}

func TestRevisorX05c4TrocaAmbiente(t *testing.T) {
	testRevisor4Troca(t, "RevX05c4 amb", `UPDATE fiscal_lojas SET nfe_ambiente=1 WHERE loja_id=$1`)
}

package app_test

import (
	"encoding/json"
	"testing"
)

// Sonda da revisão (não vai ao produto): registra o comportamento, sem reprovar.
func TestRevisao57TrocaContaMP(t *testing.T) {
	e, lanc := prepararPoint(t, "Sonda Troca Conta")
	e.cobrarOk(t, lanc)
	conta := func() string {
		return textoSQL(t, e.h, `SELECT ext_conta_id FROM integracoes_conexoes WHERE id = $1`, e.conn)
	}
	r := e.c.do("POST", "/v1/integracoes/conexoes/"+e.conn+"/desconectar", nil)
	t.Logf("SONDA desconectar com cobranca viva: %d %s", r.Status, r.Body)
	antes := conta()
	r = e.c.do("PUT", "/v1/integracoes/conexoes/"+e.conn+"/credenciais", map[string]any{"campos": map[string]string{"access_token": "APP_USR-outra-conta-de-outro-vendedor"}})
	t.Logf("SONDA trocar para outra conta: %d conta antes=%s depois=%s vivas=%d", r.Status, antes, conta(),
		contar(t, e.h, `SELECT count(*) FROM mp_point_cobrancas WHERE conexao_id = $1 AND situacao IN ('criando','aberta')`, e.conn))
}

func TestRevisao57CompatEAnexo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Sonda Compat")
	tenant := ctTenant(t, h, "Sonda Compat")
	ym, _ := mesCT()
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador Sonda", emailContador("sonda"), todosEscopos), senhaContador, true)
	ce := abrirEmpresa(t, ct, tenant)
	r := ce.do("POST", "/v1/contador/pendencias", map[string]any{"competencia": ym, "tipo": "documento", "titulo": "Sonda"})
	expect(t, r, 200)
	base := "/v1/contador/pendencias/" + r.M()["id"].(string) + "/anexos"
	for _, arq := range []struct{ nome, corpo string }{{"pagina.html", "<!DOCTYPE html><script>alert(1)</script>"}, {"programa.exe", "MZ\x90\x00\x03\x00\x00\x00"}, {"nota.pdf", "<html><script>1</script>"}} {
		up := ce.upload(base, arq.nome, []byte(arq.corpo))
		t.Logf("SONDA contador envia %s: %d", arq.nome, up.Status)
		if up.Status == 201 {
			id := up.M()["id"].(string)
			a := ce.do("GET", base+"/"+id, nil)
			t.Logf("SONDA   portal serve: type=%q disp=%q csp=%q", a.Header.Get("Content-Type"), a.Header.Get("Content-Disposition"), a.Header.Get("Content-Security-Policy"))
			b := c.do("GET", "/v1/anexos/"+id, nil)
			t.Logf("SONDA   empresa serve: type=%q disp=%q csp=%q", b.Header.Get("Content-Type"), b.Header.Get("Content-Disposition"), b.Header.Get("Content-Security-Policy"))
		}
	}
	var lista []map[string]any
	_ = json.Unmarshal(c.do("GET", "/v1/contabilidade/pendencias", nil).Body, &lista)
	t.Logf("SONDA pendencias empresa: %d anexos=%d", len(lista), len(lista[0]["anexos"].([]any)))
}

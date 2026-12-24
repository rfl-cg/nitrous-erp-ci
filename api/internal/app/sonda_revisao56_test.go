package app_test

import "testing"

func TestSondaRevisaoLoteMisturado(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Sonda Lote Misturado")
	m := montarNFSe(t, x.admin)
	deB, deA := notaEmitida(t, x.admin, m), notaEmitida(t, x.admin, m)
	h.sysExec(t, `UPDATE notas_servico SET loja_id = '`+x.lojaB+`' WHERE id = '`+deB+`'`)
	soB := usuarioComLojas(t, h, x.admin, "Sonda so B", []string{"fiscal.*"}, []string{x.lojaB})
	for _, rota := range []string{"/v1/fiscal/nfse/danfse/pdf", "/v1/fiscal/nfse/xmls"} {
		expect(t, soB.do("POST", rota, map[string]any{"ids": []string{deB}}), 200)
		ehProblema403(t, soB.do("POST", rota, map[string]any{"ids": []string{deB, deA}}), rota)
	}
}

func TestSondaRevisaoWebhookDeOutraEmpresa(t *testing.T) {
	h := setup(t)
	a := novoCenarioWH(t, h, "Sonda WH A", 3)
	b := novoCenarioWH(t, h, "Sonda WH B", 3)
	w := a.criar(t, novoReceptor(t).URL, "*")
	expect(t, b.c.do("POST", "/v1/webhooks/"+w.ID+"/reenviar-canceladas", nil), 404)
}

func TestSondaRevisaoPoolDaVarredura(t *testing.T) {
	h := setup(t)
	_, alvo, pool := preparaIDOR(t, h, "Sonda Pool A", "Sonda Pool B")
	t.Logf("SONDA pool=%d webhooks_da_empresa_atacada=%d", len(pool), contar(t, h, `SELECT count(*) FROM webhooks WHERE tenant_id = $1`, alvo))
}

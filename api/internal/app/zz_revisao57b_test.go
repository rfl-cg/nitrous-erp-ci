package app_test

import "testing"

// Sonda da revisão (não vai ao produto): registra o comportamento, sem reprovar.
func TestRevisao57bTrocaMP(t *testing.T) {
	outra := map[string]any{"campos": map[string]string{"access_token": "APP_USR-outra-conta-de-outro-vendedor"}}
	for _, caso := range []struct {
		nome, sql string
	}{
		{"outra conta, conexao boa", ""},
		{"sem conta gravada, conexao boa", `UPDATE integracoes_conexoes SET ext_conta_id = '' WHERE id = $1`},
		{"sem conta gravada, reconectar", `UPDATE integracoes_conexoes SET ext_conta_id = '', estado = 'reconectar' WHERE id = $1`},
	} {
		e, lanc := prepararPoint(t, "Sonda "+caso.nome)
		e.cobrarOk(t, lanc)
		if caso.sql != "" {
			e.sql(t, caso.sql, e.conn)
		}
		r := e.c.do("PUT", "/v1/integracoes/conexoes/"+e.conn+"/credenciais", outra)
		t.Logf("SONDA %s: %d %s | cobranca=%s conta=%s", caso.nome, r.Status, r.Body,
			textoSQL(t, e.h, `SELECT situacao FROM mp_point_cobrancas WHERE conexao_id = $1`, e.conn),
			textoSQL(t, e.h, `SELECT ext_conta_id FROM integracoes_conexoes WHERE id = $1`, e.conn))
	}
}

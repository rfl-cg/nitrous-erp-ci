package app_test

import (
	"context"
	"testing"
)

// O e-mail da pendência que o contador abre vai a quem tem hoje «config.contabilidade» (camadas e negações valem, como no sino).
func TestContabilidadePendenciaEmailPeloAcessoDeHoje(t *testing.T) {
	h := setup(t)
	c, admin := h.empresa("Contab Destinos")
	tenant := ctTenant(t, h, "Contab Destinos")
	ym, _ := mesCT()
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador Destinos", emailContador("destinos"), todosEscopos), senhaContador, true)
	ce := abrirEmpresa(t, ct, tenant)
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)

	email, id := map[string]string{}, map[string]any{}
	for quem, perms := range map[string][]string{"direto": {"config.contabilidade"}, "curinga": {"config.*"}, "negado": {"config.contabilidade"}, "extra": {"cadastros.fornecedores.ver"}, "nada": {"cadastros.fornecedores.ver"}} {
		cl := usuarioComLojas(t, h, c, "Contab Dest "+quem, perms, []string{loja})
		email[quem] = emailDe(t, h, cl)
		id[quem], _ = idDoEmail(t, h, email[quem])
	}
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO usuario_grupos (tenant_id, usuario_id, grupo_id) SELECT tenant_id, $1, (SELECT grupo_id FROM users WHERE id = $2) FROM users WHERE id = $1`, id["extra"], id["direto"]); err != nil {
		t.Fatal(err)
	}
	email["admin"] = admin

	conferir := func(titulo string, quer map[string]bool) {
		t.Helper()
		expect(t, ce.do("POST", "/v1/contador/pendencias", map[string]any{"competencia": ym, "tipo": "documento", "titulo": titulo}), 200)
		for quem, recebe := range quer {
			if n := len(emailsPara(h, email[quem], titulo)); (n == 1) != recebe || n > 1 {
				t.Errorf("%s, %s: %d e-mail(s), esperado %v", titulo, quem, n, recebe)
			}
		}
	}
	conferir("Extrato em compat", map[string]bool{"admin": true, "direto": true, "curinga": true, "negado": true, "extra": false, "nada": false})
	negar(t, h, id["negado"], "config.contabilidade")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE users SET acesso_versao = acesso_versao + 1 WHERE id = $1`, id["extra"]); err != nil {
		t.Fatal(err)
	}
	conferir("Extrato com camadas", map[string]bool{"admin": true, "direto": true, "curinga": true, "negado": false, "extra": true, "nada": false})
}

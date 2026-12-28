package app_test

import (
	"context"
	"github.com/jackc/pgx/v5"
	"testing"
)

func TestAcessoPERM13(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Fluxo Aprova")
	x := montarVendas(t, c)
	a, _ := usuarioNoGrupo(t, h, c, "Primeiro", []string{"alcada.aprovar", "alcada.ver"})
	b, _ := usuarioNoGrupo(t, h, c, "Segundo", []string{"alcada.aprovar", "alcada.ver"})
	expect(t, c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite_desconto": "5,00", "ativo": true}), 200)
	tenant := tenantDe(t, h, email)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE alcada_regras SET fluxo='{"niveis":[{"permissao":true},{"permissao":true}]}' WHERE tenant_id=$1`, tenant); err != nil {
		t.Fatal(err)
	}
	modosPERM19(t, h, tenant, `{"vendas":"ativo"}`)
	novo := func() string { return orcamentoAlcadaVenda(t, c, x, "5", "12", "68,64") }
	id := novo()
	ap := solicitar(t, c, "venda", id)
	voto := func(u *client, status int) {
		expect(t, u.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), status)
	}
	voto(c, 403)
	voto(a, 200)
	voto(a, 403)
	voto(b, 200)
	voto(b, 409)
	expect(t, gerarVendaAlcada(c, x, id), 200)
	id = novo()
	ap = solicitar(t, c, "venda", id)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pedido_itens SET valor_unit=valor_unit+1 WHERE pedido_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	voto(a, 409)
	ap = solicitar(t, c, "venda", novo())
	if _, err := h.db.Sys.Exec(ctx, `UPDATE aprovacoes SET expira_em=now() WHERE id=$1`, ap); err != nil {
		t.Fatal(err)
	}
	voto(a, 409)
}
func TestIsolamentoAcessoPERM13(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Fluxo Iso A")
	_, emailB := h.empresa("Fluxo Iso B")
	ta, tb := tenantDe(t, h, email), tenantDe(t, h, emailB)
	x := montarVendas(t, c)
	usuarioNoGrupo(t, h, c, "Isolado", []string{"alcada.aprovar"})
	var outro string
	if err := h.db.Sys.QueryRow(ctx, `SELECT email FROM users WHERE tenant_id=$1 AND email<>$2 LIMIT 1`, ta, email).Scan(&outro); err != nil {
		t.Fatal(err)
	}
	definirAlcada(t, c, "venda", "70,00", true, nil)
	ap := solicitar(t, c, "venda", orcamentoAlcadaVenda(t, c, x, "5", "", "78,00"))
	for i, q := range []string{`INSERT INTO aprovacao_substitutos SELECT $1,u.id,v.id,'venda',now(),now()+interval '1 hour',false FROM users u,users v WHERE u.email=$2 AND v.email=$3`,
		`INSERT INTO aprovacao_votos(tenant_id,aprovacao_id,nivel,usuario_id,aprovado,canal) SELECT $1,$2,CASE WHEN (SELECT tenant_id FROM aprovacoes WHERE id=$2)=$1 THEN 2 ELSE 3 END,id,true,'app' FROM users WHERE email=$3`} {
		arg := email
		if i == 1 {
			arg = ap
		}
		if _, err := h.db.Sys.Exec(ctx, q, ta, arg, outro); err != nil {
			t.Fatal(err)
		}
		if _, err := h.db.Sys.Exec(ctx, q, tb, arg, emailB); err == nil {
			t.Fatal("FK cruzada aceita")
		}
	}
	txEmpresa(t, h, tb, false, func(ctx context.Context, tx pgx.Tx) error {
		for _, tab := range []string{"aprovacao_substitutos", "aprovacao_votos"} {
			var n int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+tab).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Fatal(tab)
			}
		}
		return nil
	})
}

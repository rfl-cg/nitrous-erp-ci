package app_test

import (
	"context"
	"github.com/jackc/pgx/v5"
	"testing"
)

func TestIsolamentoPerfilIAPERM36(t *testing.T) {
	x := novoP22(t, "Perfil A")
	_, email := x.h.empresa("Perfil B")
	txEmpresa(t, x.h, x.tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO politica_ia(sujeito_tipo,sujeito_id) VALUES ('empresa',app_tenant())`)
		return err
	})
	txEmpresa(t, x.h, tenantDe(t, x.h, email), false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM politica_ia WHERE tenant_id=$1`, x.tenant).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Fatal("perfil de outra empresa visível")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO politica_ia(tenant_id,sujeito_tipo,sujeito_id) VALUES ($1,'usuario',$1)`, x.tenant); err == nil {
			t.Fatal("gravou em outra empresa")
		}
		return nil
	})
}

func TestAcessoPERM41(t *testing.T) {
	x := novoP22(t, "Relatório IA")
	txEmpresa(t, x.h, x.tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO ia_gastos(id,dia,origem,modelo,estado,custo_microusd,grupos) VALUES(gen_random_uuid(),'2026-01-02','assistente','fake','liquidado',42,ARRAY[gen_random_uuid(),gen_random_uuid()])`)
		return err
	})
	r := x.admin.do("GET", "/v1/ia/uso/relatorio?de=2026-01-01&ate=2026-01-31&agrupar=grupo", nil)
	expect(t, r, 200)
	if r.M()["total_microusd"] != float64(42) || len(r.M()["itens"].([]any)) != 2 {
		t.Fatal(string(r.Body))
	}
}

func TestIsolamentoRascunhoIAPERM42(t *testing.T) {
	x := novoP22(t, "IA grupo")
	b, email := x.h.empresa("IA outra")
	id := x.grupo(t, "Perfil vendas", "papel", []string{"vendas.vendas.ver"}, nil)
	path := "/v1/acesso/ia?sujeito_tipo=grupo&sujeito_id=" + id
	body := map[string]any{"versao": 0, "herda": false, "modulos": []string{"vendas"}, "propostas": []string{}, "dias": 30}
	expect(t, x.admin.do("PUT", path, body), 200)
	expect(t, x.admin.do("PUT", path, body), 409)
	expect(t, x.admin.do("GET", path, nil), 200)
	if r := b.do("GET", path, nil); r.Status != 422 && r.Status != 404 {
		t.Fatal(string(r.Body))
	}
	txEmpresa(t, x.h, tenantDe(t, x.h, email), false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM politica_ia_rascunhos`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Fatal("outro tenant leu o rascunho")
		}
		return nil
	})
}

func TestAcessoPERM38Confirmacao(t *testing.T) {
	h := setup(t)
	l := &llmFalso{roteiro: func(n int, _ map[string]any) string {
		if n == 1 {
			return respFerramenta("propor_criar_cliente", clientePJ("42407426000104", "Cliente Perfil"))
		}
		return respTexto("Confira o cartão.")
	}}
	novoAppIA(t, h, l)
	c, email := h.empresa("Confirmação por perfil")
	tenant := tenantDe(t, h, email)
	a := primeiraAcao(t, conversar(t, c, "Cadastre Cliente Perfil"))
	antes := contarClientesIA(c)
	txEmpresa(t, h, tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO politica_ia(sujeito_tipo,sujeito_id,modulos) VALUES('empresa',app_tenant(),ARRAY['vendas'])`)
		return err
	})
	x := p22{h: h, tenant: tenant}
	x.modo(t, `{"ia":"ativo"}`)
	path := "/v1/ia/acoes/" + a["id"].(string)
	expect(t, c.do("POST", path+"/confirmar", nil), 409)
	if contarClientesIA(c) != antes || c.do("GET", path, nil).M()["estado"] != "falhou" {
		t.Fatal("confirmação ignorou o perfil")
	}
}

package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestAcessoPERM21Contexto(t *testing.T) {
	x := novoP22(t, "Contexto das sessões")
	vend, id := x.pessoa(t, "Campo21", []string{acao22, "config.chaves_api", "vendas.vendas.ver", "vendas.vendas.criar"})
	grupo := grupoDe24(t, x, id)
	rota := "/v1/acesso/grupos/" + grupo + "/contexto"
	salvar := func(regra map[string]any) { t.Helper(); expect(t, x.admin.do("PUT", rota, regra), 200) }
	me := vend.do("GET", "/v1/auth/me", nil).M()
	loja := me["loja_atual"].(map[string]any)["id"]
	ip := me["ip_atual"].(string)
	expect(t, vend.do("GET", rota, nil), 403)
	expect(t, x.admin.do("PUT", rota, map[string]any{"grade": "1"}), 422)
	expect(t, x.admin.do("PUT", rota, map[string]any{"acoes": []string{"inexistente"}}), 422)
	expect(t, x.admin.do("POST", "/v1/acesso/redes", map[string]any{"nome": "Inválida", "cidrs": []string{"erro"}}), 422)
	// A rede da loja não habilita a regra da empresa, nem o contrário.
	local := x.admin.do("POST", "/v1/acesso/redes", map[string]any{"nome": "Filial", "cidrs": []string{ip}, "loja_id": loja})
	expect(t, local, 201)
	expect(t, x.admin.do("PUT", rota, map[string]any{"so_redes_conhecidas": true}), 422)
	expect(t, x.admin.do("DELETE", "/v1/acesso/redes/"+local.M()["id"].(string), nil), 204)
	expect(t, x.admin.do("POST", "/v1/acesso/redes", map[string]any{"nome": "Escritório", "cidrs": []string{"192.0.2.0/24"}}), 201)
	expect(t, x.admin.do("PUT", rota, map[string]any{"so_rede_loja": true}), 422)
	salvar(map[string]any{"so_redes_conhecidas": true})
	expect(t, vend.do("GET", "/v1/equipes", nil), 200)
	x.modo(t, `{"config":"sombra"}`)
	expect(t, vend.do("GET", "/v1/equipes", nil), 200)
	x.modo(t, `{"config":"ativo"}`)
	expect(t, vend.do("GET", "/v1/equipes", nil), 403)
	salvar(map[string]any{"so_redes_conhecidas": true, "acoes": []string{acao22}})
	expect(t, vend.do("GET", "/v1/auth/me", nil), 200)
	expect(t, vend.do("GET", "/v1/equipes", nil), 403)
	for origem, ok := range map[string]bool{"192.0.2.3": true, "203.0.113.5": false} {
		r := simular29(x, map[string]any{"sujeito": map[string]any{"usuario_id": id}, "acao": acao22, "contexto": map[string]any{"ip": origem}})
		expect(t, r, 200)
		if r.M()["permitido"] != ok {
			t.Fatalf("rede %s: %s", origem, r.Body)
		}
	}
	r := x.admin.do("POST", "/v1/acesso/redes", map[string]any{"nome": "Loja", "cidrs": []string{ip}, "loja_id": loja})
	expect(t, r, 201)
	salvar(map[string]any{"so_rede_loja": true})
	expect(t, vend.do("GET", "/v1/equipes", nil), 200)
	expect(t, x.admin.do("DELETE", "/v1/acesso/redes/"+r.M()["id"].(string), nil), 204)
	expect(t, vend.do("GET", "/v1/equipes", nil), 403)
	salvar(map[string]any{"grade": strings.Repeat("0", 336)})
	expect(t, vend.do("GET", "/v1/equipes", nil), 403)
	salvar(map[string]any{})
	chave, _ := x.h.chaveMCP(t, vend, "Agente de campo")
	if _, err := x.h.app.IAM.VerificarChave(context.Background(), chave); err != nil {
		t.Fatal(err)
	}
	salvar(map[string]any{"nega_canais": []string{"mcp"}, "acoes": []string{acao22}})
	p, err := x.h.app.IAM.VerificarChave(context.Background(), chave)
	if err != nil || p.Can(acao22) {
		t.Fatalf("corte por ação: %v, permitiu %v", err, p.Can(acao22))
	}
	salvar(map[string]any{"nega_canais": []string{"mcp"}})
	expect(t, vend.do("GET", "/v1/equipes", nil), 200)
	if _, err := x.h.app.IAM.VerificarChave(context.Background(), chave); err == nil {
		t.Fatal("chave anterior passou pelo bloqueio MCP")
	}
	expect(t, vend.do("POST", "/v1/chaves-api", map[string]any{"nome": "Outra chave", "escopos": []string{"mcp:read"}}), 403)
	salvar(map[string]any{"apps": []string{"campo"}})
	expect(t, vend.do("GET", "/v1/equipes", nil), 403)
	campo := sessaoDoAparelho(t, x.h, me["email"].(string), senhaGrupoPERM20, cookieAparelho("campo"))
	expect(t, campo.do("GET", "/v1/campo/catalogo", nil), 200)
	if campo.do("GET", "/v1/auth/me", nil).M()["so_campo"] != true {
		t.Fatal("sessão sem marca de campo")
	}
	salvar(map[string]any{})
	renovarPERM20(t, &campo)
	// o grupo deixou de ser «só campo»: a rotação do token não herda o corte da família (revisão do lote 47)
	expect(t, campo.do("GET", "/v1/equipes", nil), 200)
	expect(t, vend.do("GET", "/v1/equipes", nil), 200)
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE funcionarios SET ips=ARRAY['192.0.2.1']::text[] WHERE user_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	expect(t, vend.do("GET", "/v1/equipes", nil), 403)
}

func TestIsolamentoAcessoPERM21(t *testing.T) {
	x := novoP22(t, "Contexto A")
	b, _ := x.h.empresa("Contexto B")
	vend, uid := x.pessoa(t, "Rede21", []string{acao22})
	me := vend.do("GET", "/v1/auth/me", nil).M()
	loja := b.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"]
	r := b.do("POST", "/v1/acesso/redes", map[string]any{"nome": "Rede da B", "cidrs": []string{me["ip_atual"].(string)}, "loja_id": loja})
	expect(t, r, 201)
	txEmpresa(t, x.h, x.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		for _, tab := range []string{"redes_conhecidas"} {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tab).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("rede da B visível na A")
			}
		}
		// a A não altera nem apaga a rede da B
		for _, sql := range []string{`UPDATE redes_conhecidas SET nome = 'x' WHERE tenant_id = $1`, `DELETE FROM redes_conhecidas WHERE tenant_id = $1`} {
			if tag, err := tx.Exec(ctx, sql, tenantDaRede21(t, x, r.M()["id"].(string))); err != nil || tag.RowsAffected() != 0 {
				t.Errorf("A alterou a B: %s %v %v", sql, tag, err)
			}
		}
		return nil
	})
	if _, err := x.h.db.Sys.Exec(context.Background(), `INSERT INTO redes_conhecidas(tenant_id,nome,cidrs,loja_id) VALUES($1,'Cruzada',ARRAY['192.0.2.1'],$2)`, x.tenant, loja); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK entre empresas: %v", err)
	}
	expect(t, x.admin.do("POST", "/v1/acesso/redes", map[string]any{"nome": "Rede da A", "cidrs": []string{"192.0.2.0/24"}}), 201)
	expect(t, x.admin.do("PUT", "/v1/acesso/grupos/"+grupoDe24(t, x, uid)+"/contexto", map[string]any{"so_redes_conhecidas": true}), 200)
	x.modo(t, `{"config":"ativo"}`)
	expect(t, vend.do("GET", "/v1/equipes", nil), 403)
}

func tenantDaRede21(t *testing.T, x p22, id string) string {
	t.Helper()
	var tenant string
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id::text FROM redes_conhecidas WHERE id = $1`, id).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	return tenant
}

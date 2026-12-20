package app_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/estoque"
	"nitrous/api/internal/platform/authctx"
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
	g1 := x.grupo(t, "Vendas IA", "papel", []string{"vendas.vendas.ver"}, nil)
	g2 := x.grupo(t, "Caixa IA", "papel", []string{"vendas.vendas.ver"}, nil)
	txEmpresa(t, x.h, x.tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO ia_gastos(id,dia,origem,modelo,estado,custo_microusd,grupos) VALUES(gen_random_uuid(),'2026-01-02','assistente','fake','liquidado',42,ARRAY[$1::uuid,$2::uuid])`, g1, g2)
		return err
	})
	r := x.admin.do("GET", "/v1/ia/uso/relatorio?de=2026-01-01&ate=2026-01-31&agrupar=grupo", nil)
	expect(t, r, 200)
	if r.M()["total_microusd"] != float64(42) || len(r.M()["itens"].([]any)) != 2 || r.M()["itens"].([]any)[0].(map[string]any)["rotulo"] == g1 {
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

func TestAcessoPERM36Publicacao(t *testing.T) {
	x := novoP22(t, "Publica IA")
	empresa := "/v1/acesso/ia?sujeito_tipo=empresa"
	rascunho := map[string]any{"versao": 0, "herda": false, "modulos": []string{"vendas"}, "propostas": []string{}, "dias": 30, "campos": map[string]string{}}
	expect(t, x.admin.do("PUT", empresa, rascunho), 200)
	e := x.admin.do("GET", empresa, nil)
	if e.M()["tem_rascunho"] != true || e.M()["publicado"] != false {
		t.Fatal(string(e.Body))
	}
	expect(t, x.admin.do("POST", "/v1/acesso/ia/publicar?sujeito_tipo=empresa", map[string]any{"versao": 7}), 409)
	expect(t, x.admin.do("POST", "/v1/acesso/ia/publicar?sujeito_tipo=empresa", map[string]any{"versao": 1}), 200)
	expect(t, x.admin.do("POST", "/v1/acesso/ia/publicar?sujeito_tipo=empresa", map[string]any{"versao": 1}), 409)
	e = x.admin.do("GET", empresa, nil)
	if e.M()["publicado"] != true || e.M()["tem_rascunho"] != false {
		t.Fatal(string(e.Body))
	}
	var n int
	txEmpresa(t, x.h, x.tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM politica_ia WHERE sujeito_tipo='empresa' AND modulos=ARRAY['vendas'] AND retencao_dias=30`).Scan(&n)
	})
	if n != 1 {
		t.Fatal("a publicação não gravou o perfil da empresa")
	}
	// quem publica não concede mais do que o próprio perfil de IA libera
	x.modo(t, `{"ia":"ativo"}`)
	g := x.grupo(t, "Financeiro IA", "papel", []string{"vendas.vendas.ver"}, nil)
	gp := "/v1/acesso/ia?sujeito_tipo=grupo&sujeito_id=" + g
	acima := map[string]any{"versao": 0, "herda": false, "modulos": []string{"financeiro"}, "propostas": []string{}, "dias": 0}
	expect(t, x.admin.do("PUT", gp, acima), 403)
	// teto só vale para grupo e o texto livre do catálogo é conferido
	expect(t, x.admin.do("PUT", empresa, map[string]any{"versao": 0, "herda": true, "modulos": []string{}, "propostas": []string{}, "dias": 0, "teto_dia": 5}), 422)
	expect(t, x.admin.do("PUT", gp, map[string]any{"versao": 0, "herda": true, "modulos": []string{"nao_existe"}, "propostas": []string{}, "dias": 0}), 422)
	ok := map[string]any{"versao": 0, "herda": false, "modulos": []string{"vendas"}, "propostas": []string{}, "dias": 0, "teto_dia": 3000000, "canais_negados": []string{"voz"}}
	expect(t, x.admin.do("PUT", gp, ok), 200)
	expect(t, x.admin.do("POST", "/v1/acesso/ia/publicar?sujeito_tipo=grupo&sujeito_id="+g, map[string]any{"versao": 1}), 200)
	// sem grupo, sem perfil: a linha sai junto
	txEmpresa(t, x.h, x.tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM grupos_acesso WHERE id=$1`, g); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT count(*) FROM politica_ia WHERE sujeito_id=$1`, g).Scan(&n)
	})
	if n != 0 {
		t.Fatal("perfil órfão depois de apagar o grupo")
	}
}

func TestAcessoPERM38PublicadoPelaTela(t *testing.T) {
	h := setup(t)
	l := &llmFalso{roteiro: func(n int, _ map[string]any) string {
		if n == 1 {
			return respFerramenta("propor_criar_cliente", clientePJ("42407426000104", "Cliente Publicado"))
		}
		return respTexto("Confira o cartão.")
	}}
	novoAppIA(t, h, l)
	c, email := h.empresa("Publicação e confirmação")
	a := primeiraAcao(t, conversar(t, c, "Cadastre Cliente Publicado"))
	antes := contarClientesIA(c)
	x := p22{h: h, tenant: tenantDe(t, h, email)}
	x.modo(t, `{"ia":"ativo"}`)
	empresa := "/v1/acesso/ia?sujeito_tipo=empresa"
	expect(t, c.do("PUT", empresa, map[string]any{"versao": 0, "herda": false, "modulos": []string{"vendas"}, "propostas": []string{}, "dias": 0}), 200)
	expect(t, c.do("POST", "/v1/acesso/ia/publicar?sujeito_tipo=empresa", map[string]any{"versao": 1}), 200)
	path := "/v1/ia/acoes/" + a["id"].(string)
	expect(t, c.do("POST", path+"/confirmar", nil), 409)
	if contarClientesIA(c) != antes {
		t.Fatal("o perfil publicado pela API não barrou a proposta de cadastro")
	}
}

func TestAcessoPERM38ValorAjusteComFrete(t *testing.T) {
	x := novoP22(t, "Proposta de ajuste")
	b := carregarBase(t, x.admin)
	r := x.admin.do("POST", "/v1/produtos", produto(b, "Arroz", nil))
	expect(t, r, 201)
	entrada := map[string]any{"tipo": "entrada", "frete": "3,00",
		"itens": []map[string]any{{"item_id": r.M()["id"], "quantidade": "5", "custo_unit": "  "}}}
	raw, err := json.Marshal(entrada)
	if err != nil {
		t.Fatal(err)
	}
	var proposta string
	txEmpresa(t, x.h, x.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		ctx = authctx.With(ctx, authctx.Principal{TenantID: x.tenant, LojaID: uuid.MustParse(b.loja)})
		v, err := estoque.ValorAjuste(ctx, tx, raw)
		proposta = v.StringFixed(2)
		return err
	})
	gravado := x.admin.do("POST", "/v1/ajustes-estoque", entrada)
	expect(t, gravado, 201)
	if total := gravado.M()["total"]; proposta != "63.00" || total != proposta {
		t.Fatalf("5 unidades a 12 mais 3 de frete: proposta %s, ajuste %v", proposta, total)
	}
}

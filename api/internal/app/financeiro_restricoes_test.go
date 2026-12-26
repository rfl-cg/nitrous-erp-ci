package app_test

import (
	"context"
	"testing"
	"time"
)

func TestFinanceiroRegressaoBloqueioPUT(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Reg Bloqueio")
	b := montarFin(t, c)
	me := c.do("GET", "/v1/auth/me", nil).M()
	loja := me["loja_atual"].(map[string]any)["id"]
	r := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Financeiro restrito", "permissoes": []string{"financeiro.pagar.ver", "financeiro.pagar.editar", "financeiro.baixar"}})
	expect(t, r, 201)
	grupo := r.M()["id"]
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Operadora", "email": "operadora@nitrous.test", "lojas": []any{loja}, "acesso": map[string]any{"permitir": true, "grupo_id": grupo, "senha": "operadora-123"}}), 201)
	r = h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "operadora@nitrous.test", "senha": "operadora-123"})
	expect(t, r, 200)
	u := &client{h: h, token: r.M()["access_token"].(string)}
	var pendente, quitada string
	for _, s := range lista(t, c, "/v1/financeiro/situacoes") {
		if s["quitado"] == true {
			quitada = s["id"].(string)
		} else {
			pendente = s["id"].(string)
		}
	}
	r = c.do("POST", "/v1/financeiro/situacoes", map[string]any{"nome": "Conferência", "cor": "azul", "grupos_bloqueados": []any{grupo}})
	expect(t, r, 201)
	bloqueada := r.M()["id"]
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"situacao_id": bloqueada}))
	expect(t, r, 201)
	path := "/v1/financeiro/contas-a-pagar/" + r.M()["id"].(string)
	// Mudar só a descrição é permitido; sair da situação bloqueada não é.
	expect(t, u.do("PUT", path, b.pagar(map[string]any{"descricao": "Conferir documento"})), 200)
	t.Run("troca explícita", func(t *testing.T) {
		expect(t, u.do("PUT", path, b.pagar(map[string]any{"situacao_id": pendente})), 403)
		if c.do("GET", path, nil).M()["situacao_id"] != bloqueada {
			t.Fatal("PUT contornou grupo bloqueado")
		}
	})
	t.Run("troca pelo recálculo", func(t *testing.T) {
		// O recálculo também troca a situação ao aumentar o total de um quitado.
		r = c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"pago": true}))
		expect(t, r, 201)
		path = "/v1/financeiro/contas-a-pagar/" + r.M()["id"].(string)
		expect(t, c.do("PUT", "/v1/financeiro/situacoes/"+quitada, map[string]any{"nome": "Confirmado", "cor": "verde", "quitado": true, "padrao": true, "permite_edicao": true, "grupos_bloqueados": []any{grupo}}), 200)
		expect(t, u.do("PUT", path, b.pagar(map[string]any{"valor": "1001"})), 403)
		l := c.do("GET", path, nil).M()
		if l["situacao_id"] != quitada || l["valor"] != "1000.00" {
			t.Fatalf("recálculo mudou lançamento bloqueado: %v", l)
		}
		// Administrador fora do grupo pode ampliar o total e reabrir.
		expect(t, c.do("PUT", path, b.pagar(map[string]any{"valor": "1001"})), 200)
	})
}

func TestFinanceiroRegressaoNumeracaoConcorrente(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Reg Numeracao")
	b := montarFin(t, c)
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(nil))
	expect(t, r, 201)
	id := r.M()["id"]
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	var pid int
	if err := tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	// Simula a criação que já reservou o próximo número, mas ainda não confirmou.
	if _, err := tx.Exec(ctx, `UPDATE contadores SET valor = 2 WHERE tenant_id = (SELECT tenant_id FROM lancamentos WHERE id = $1) AND entidade = (SELECT 'lancamento:' || loja_id FROM lancamentos WHERE id = $1)`, id); err != nil {
		t.Fatal(err)
	}
	res := make(chan resp, 1)
	go func() { res <- c.do("PUT", "/v1/financeiro/numeracao", map[string]any{"lancamentos": 1}) }()
	// Barreira real de lock no Postgres: dispensa depender de um atraso arbitrário.
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var esperando bool
		if err := h.db.Sys.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid)))`, pid).Scan(&esperando); err != nil {
			t.Fatal(err)
		}
		if esperando {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("PUT não esperou a criação concorrente")
		case <-ticker.C:
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO lancamentos (id, tenant_id, loja_id, numero, tipo, descricao, competencia, vencimento, valor, plano_conta_id, forma_pagamento_id, conta_bancaria_id, situacao_id)
		SELECT gen_random_uuid(), tenant_id, loja_id, 2, tipo, descricao, competencia, vencimento, valor, plano_conta_id, forma_pagamento_id, conta_bancaria_id, situacao_id FROM lancamentos WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case r = <-res:
	case <-ctx.Done():
		t.Fatal("PUT não concluiu após a criação")
	}
	erroFinanceiroCampo(t, r, "lancamentos")
	if n := c.do("GET", "/v1/financeiro/numeracao", nil).M()["lancamentos"]; n != float64(2) {
		t.Fatalf("contador voltou: %v", n)
	}
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(nil))
	expect(t, r, 201)
	if r.M()["numero"] != float64(3) {
		t.Fatalf("próximo número: %s", r.Body)
	}
}

func TestFinanceiroRegressaoEditarQuitado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Reg Quitado")
	b := montarFin(t, c)
	body := map[string]any{"nome": "Situação configurável", "cor": "azul", "quitado": false}
	r := c.do("POST", "/v1/financeiro/situacoes", body)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	for _, quitado := range []bool{true, false} {
		body["quitado"] = quitado
		r = c.do("PUT", "/v1/financeiro/situacoes/"+id, body)
		expect(t, r, 200)
		if r.M()["quitado"] != quitado {
			t.Fatalf("quitado não persistiu: %s", r.Body)
		}
	}
	// As restrições de situações de fábrica e em uso continuam valendo.
	for _, s := range lista(t, c, "/v1/financeiro/situacoes") {
		if s["sistema"] == true {
			erroFinanceiroCampo(t, c.do("PUT", "/v1/financeiro/situacoes/"+s["id"].(string), map[string]any{"nome": s["nome"], "cor": s["cor"], "padrao": s["padrao"], "quitado": s["quitado"] != true}), "quitado")
		}
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"situacao_id": id})), 201)
	body["quitado"] = true
	erroFinanceiroCampo(t, c.do("PUT", "/v1/financeiro/situacoes/"+id, body), "quitado")
}

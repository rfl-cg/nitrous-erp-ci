package app_test

import (
	"context"
	"strings"
	"testing"
)

// GER-01: o gerente que liberou desconto ou regra do vendedor fica gravado no pedido («quem liberou»).
func TestGerenteLiberouNoPedido(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Quem Liberou")
	c := k.dono
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	vend := ""
	for _, g := range grupos {
		if g["nome"] == "Vendedor" {
			vend = g["id"].(string)
		}
	}
	r := c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vera Vendedora", "email": "vera@liberou.nitrous.test", "lojas": []string{k.loja},
		"desconto_max_pct": "10", "codigo_gerente": "5151", "acesso": map[string]any{"permitir": true, "grupo_id": vend, "senha": "vendedor-123"}})
	expect(t, r, 201)
	vera := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Marta Gerente", "email": "marta@liberou.nitrous.test", "lojas": []string{k.loja}, "codigo_gerente": "7070", "acesso": map[string]any{"permitir": false}}), 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Gil Gerente", "email": "gil@liberou.nitrous.test", "lojas": []string{k.loja}, "codigo_gerente": "8181", "acesso": map[string]any{"permitir": false}}), 201)
	vc := login(t, h, "vera@liberou.nitrous.test", "vendedor-123")

	corpo := func(desc, codigo string) map[string]any {
		m := map[string]any{"cliente_id": k.x.cliente, "data": "2026-11-08", "condicao": "avista",
			"itens": []map[string]any{{"item_id": k.x.arroz, "quantidade": "2", "desconto": desc, "desconto_tipo": "percentual"}}}
		if codigo != "" {
			m["codigo_gerente"] = codigo
		}
		return m
	}
	liberacoes := func(r resp) []any {
		t.Helper()
		l, ok := r.M()["liberacoes"].([]any)
		if !ok {
			t.Fatalf("liberacoes ausente: %s", r.Body)
		}
		return l
	}

	// sem código (desconto dentro do teto): nada gravado
	r = vc.do("POST", "/v1/orcamentos", corpo("5", ""))
	expect(t, r, 201)
	if n := len(liberacoes(r)); n != 0 {
		t.Fatalf("sem liberação não grava: %s", r.Body)
	}
	// código errado e o código do próprio vendedor: recusados, nenhum pedido novo
	expect(t, vc.do("POST", "/v1/orcamentos", corpo("20", "0000")), 422)
	expect(t, vc.do("POST", "/v1/orcamentos", corpo("20", "5151")), 422)

	// dois gerentes, dois pedidos: cada um grava o gerente certo
	for codigo, nome := range map[string]string{"7070": "Marta Gerente", "8181": "Gil Gerente"} {
		r = vc.do("POST", "/v1/orcamentos", corpo("20", codigo))
		expect(t, r, 201)
		l := liberacoes(r)
		if len(l) != 1 {
			t.Fatalf("esperava 1 liberação: %s", r.Body)
		}
		x := l[0].(map[string]any)
		if x["regra"] != "desconto" || x["liberado_por"] != nome || x["valor_ref"] != "20.00%" {
			t.Fatalf("liberação de %s: %v", nome, x)
		}
		// a leitura do pedido e o histórico mostram o mesmo
		id := r.M()["id"].(string)
		g := vc.do("GET", "/v1/orcamentos/"+id, nil)
		expect(t, g, 200)
		if len(liberacoes(g)) != 1 {
			t.Fatalf("leitura: %s", g.Body)
		}
		ev := vc.do("GET", "/v1/orcamentos/"+id+"/eventos", nil)
		expect(t, ev, 200)
		if !strings.Contains(string(ev.Body), "liberacao_gerente") || !strings.Contains(string(ev.Body), nome) {
			t.Fatalf("histórico: %s", ev.Body)
		}
	}

	// regra do vendedor (REG-01): pedido mínimo liberado pelo gerente fica registrado com a regra certa
	expect(t, c.do("PUT", "/v1/funcionarios/"+vera+"/regras-venda", map[string]any{"pedido_minimo": "500", "formas": []string{}, "tabelas": []string{}}), 200)
	expect(t, vc.do("POST", "/v1/orcamentos", corpo("0", "")), 422)
	r = vc.do("POST", "/v1/orcamentos", corpo("0", "8181"))
	expect(t, r, 201)
	l := liberacoes(r)
	if len(l) != 1 || l[0].(map[string]any)["regra"] != "pedido_minimo" || l[0].(map[string]any)["liberado_por"] != "Gil Gerente" || l[0].(map[string]any)["valor_ref"] != "31.20" {
		t.Fatalf("regra liberada: %s", r.Body)
	}
	// código informado sem precisar: não grava
	expect(t, c.do("PUT", "/v1/funcionarios/"+vera+"/regras-venda", map[string]any{"formas": []string{}, "tabelas": []string{}}), 200)
	r = vc.do("POST", "/v1/orcamentos", corpo("0", "8181"))
	expect(t, r, 201)
	if n := len(liberacoes(r)); n != 0 {
		t.Fatalf("código sem uso não grava: %s", r.Body)
	}
	// a trilha só acrescenta: nem o papel da aplicação altera ou apaga
	ctx := context.Background()
	tx, err := h.db.App.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE pedido_liberacoes SET valor_ref = 'x'`); err == nil {
		t.Fatal("UPDATE em pedido_liberacoes deveria ser negado")
	}
}

// GER-01: RLS e FK composta de pedido_liberacoes, medidas no contexto da empresa B.
func TestIsolamentoPedidoLiberacoes(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Liberacoes Iso A")
	a := k.dono
	b, _ := h.empresa("Liberacoes Iso B")
	expect(t, a.do("POST", "/v1/funcionarios", map[string]any{"nome": "Gerente Iso", "email": "gi@liberacoes.nitrous.test", "lojas": []string{k.loja}, "codigo_gerente": "6060", "acesso": map[string]any{"permitir": false}}), 201)
	r := a.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": k.x.cliente, "data": "2026-11-08", "condicao": "avista",
		"itens": []map[string]any{{"item_id": k.x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	pedido := r.M()["id"].(string)
	ctx := context.Background()
	var tenantA, tenantB, gerente string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Liberacoes Iso A'`).Scan(&tenantA)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Liberacoes Iso B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM funcionarios WHERE tenant_id = $1 AND nome = 'Gerente Iso'`, tenantA).Scan(&gerente)
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO pedido_liberacoes (id, tenant_id, pedido_id, regra, liberado_por) VALUES (gen_random_uuid(), $1, $2, 'desconto', $3)`, tenantA, pedido, gerente); err != nil {
		t.Fatal(err)
	}
	contar := func(tenant string) int {
		tx, err := h.db.App.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenant); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM pedido_liberacoes`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := contar(tenantA); n != 1 {
		t.Fatalf("a empresa A deveria ver 1 linha, viu %d", n)
	}
	if n := contar(tenantB); n != 0 {
		t.Fatalf("RLS: a empresa B viu %d linha(s) da A", n)
	}
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO pedido_liberacoes (id, tenant_id, pedido_id, regra, liberado_por) VALUES (gen_random_uuid(), $1, $2, 'desconto', $3)`, tenantB, pedido, gerente)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	_ = b
}

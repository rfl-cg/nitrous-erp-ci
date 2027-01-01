package app_test

import (
	"context"
	"strings"
	"testing"
)

// REG-01: regras de venda por funcionário (pedido mínimo, preço travado, parcelas, formas e tabelas). Cada regra recusa e libera
// (com o código de gerente); regra vazia não muda nada; formas e tabelas de outra empresa são recusadas; o antes e o depois ficam no histórico.
func TestRegrasVendaFuncionario(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Regras Venda")
	c := k.dono
	formas := formasPorTipo(t, c)
	pix, dinheiro, boleto := formas["pix"], formas["dinheiro"], formas["boleto"]
	if pix == "" || dinheiro == "" || boleto == "" {
		t.Fatalf("formas padrão: %v", formas)
	}
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	vend := ""
	for _, g := range grupos {
		if g["nome"] == "Vendedor" {
			vend = g["id"].(string)
		}
	}
	r := c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Rita Regra", "email": "rita@regras.nitrous.test", "lojas": []string{k.loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": vend, "senha": "vendedor-123"}})
	expect(t, r, 201)
	func_ := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Gil Gerente", "email": "gil@regras.nitrous.test", "lojas": []string{k.loja}, "codigo_gerente": "4242", "acesso": map[string]any{"permitir": false}}), 201)
	vc := login(t, h, "rita@regras.nitrous.test", "vendedor-123")

	corpo := func(extra map[string]any) map[string]any {
		m := map[string]any{"cliente_id": k.x.cliente, "data": "2026-11-08", "condicao": "avista",
			"itens": []map[string]any{{"item_id": k.x.arroz, "quantidade": "2"}}}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	conferir := func(extra map[string]any) resp { return vc.do("POST", "/v1/campo/conferir", corpo(extra)) }

	// sem regra nenhuma: tudo como sempre foi
	r = c.do("GET", "/v1/funcionarios/"+func_+"/regras-venda", nil)
	expect(t, r, 200)
	if r.M()["preco_travado"] != false || r.M()["pedido_minimo"] != nil || r.M()["max_parcelas"] != nil {
		t.Fatalf("regras iniciais: %s", r.Body)
	}
	expect(t, conferir(nil), 200)
	// regra com campos vazios também não muda nada
	expect(t, c.do("PUT", "/v1/funcionarios/"+func_+"/regras-venda", map[string]any{"pedido_minimo": "", "preco_travado": false, "formas": []string{}, "tabelas": []string{}}), 200)
	expect(t, conferir(nil), 200)

	// pedido mínimo: 2 × 15,60 = 31,20
	expect(t, c.do("PUT", "/v1/funcionarios/"+func_+"/regras-venda", map[string]any{"pedido_minimo": "50", "preco_travado": false, "formas": []string{}, "tabelas": []string{}}), 200)
	r = conferir(nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "mínimo") || !strings.Contains(string(r.Body), "código de gerente") {
		t.Fatalf("pedido mínimo: %s", r.Body)
	}
	expect(t, conferir(map[string]any{"codigo_gerente": "0000"}), 422)
	expect(t, conferir(map[string]any{"codigo_gerente": "4242"}), 200)
	// o pedido que atinge o mínimo passa
	expect(t, vc.do("POST", "/v1/campo/conferir", corpo(map[string]any{"itens": []map[string]any{{"item_id": k.x.arroz, "quantidade": "4"}}})), 200)

	// preço travado: digitar o mesmo valor da tabela passa; outro valor pede o código
	expect(t, c.do("PUT", "/v1/funcionarios/"+func_+"/regras-venda", map[string]any{"preco_travado": true, "formas": []string{}, "tabelas": []string{}}), 200)
	item := func(v string) map[string]any {
		return map[string]any{"itens": []map[string]any{{"item_id": k.x.arroz, "quantidade": "2", "valor_unit": v}}}
	}
	expect(t, conferir(item("15.60")), 200)
	r = conferir(item("10.00"))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "bloqueado") {
		t.Fatalf("preço travado: %s", r.Body)
	}
	liberado := item("10.00")
	liberado["codigo_gerente"] = "4242"
	expect(t, conferir(liberado), 200)

	// máximo de parcelas (no boleto: o pedido do vendedor só aceita prazo no boleto e no cartão de crédito)
	expect(t, c.do("PUT", "/v1/funcionarios/"+func_+"/regras-venda", map[string]any{"max_parcelas": 2, "formas": []string{}, "tabelas": []string{}}), 200)
	parc := func(n int) map[string]any {
		ps := []map[string]any{}
		for i := 0; i < n; i++ {
			v := "10.40"
			ps = append(ps, map[string]any{"vencimento": "2026-12-0" + string(rune('1'+i)), "valor": v, "forma_id": boleto})
		}
		return map[string]any{"condicao": "parcelado", "parcelas": ps}
	}
	expect(t, conferir(parc(3)), 422)
	c3 := parc(3)
	c3["codigo_gerente"] = "4242"
	expect(t, conferir(c3), 200)

	// formas permitidas: só Pix. Outra forma, ou nenhuma, é recusada
	expect(t, c.do("PUT", "/v1/funcionarios/"+func_+"/regras-venda", map[string]any{"formas": []string{pix}, "tabelas": []string{}}), 200)
	umaParcela := func(forma any) map[string]any {
		p := map[string]any{"vencimento": "2026-11-08", "valor": "31.20"}
		if forma != nil {
			p["forma_id"] = forma
		}
		return map[string]any{"parcelas": []map[string]any{p}}
	}
	expect(t, conferir(umaParcela(pix)), 200)
	expect(t, conferir(umaParcela(dinheiro)), 422)
	expect(t, conferir(umaParcela(nil)), 422)
	nao := umaParcela(dinheiro)
	nao["codigo_gerente"] = "4242"
	expect(t, conferir(nao), 200)

	// tabelas permitidas
	r = c.do("POST", "/v1/tabelas-preco", map[string]any{"nome": "Atacado", "lucro_pct": "10", "lojas": []string{k.x.b.loja}})
	expect(t, r, 201)
	atacado := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/funcionarios/"+func_+"/regras-venda", map[string]any{"tabelas": []string{k.x.b.tabela}, "formas": []string{}}), 200)
	porTabela := func(tab string) map[string]any {
		return map[string]any{"itens": []map[string]any{{"item_id": k.x.arroz, "quantidade": "2", "tabela_id": tab}}}
	}
	expect(t, conferir(porTabela(k.x.b.tabela)), 200)
	r = conferir(porTabela(atacado))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Tabela de preço não permitida") {
		t.Fatalf("tabela: %s", r.Body)
	}

	// duplicar um pedido válido não esbarra nas regras (cópia não é reavaliada), mesmo com mínimo, 1 parcela e forma restrita
	expect(t, c.do("PUT", "/v1/funcionarios/"+func_+"/regras-venda", map[string]any{"pedido_minimo": "500", "max_parcelas": 1, "formas": []string{pix}, "tabelas": []string{}}), 200)
	r = c.do("POST", "/v1/orcamentos", corpo(nil))
	expect(t, r, 201)
	expect(t, vc.do("POST", "/v1/orcamentos/"+r.M()["id"].(string)+"/copia", nil), 201)
	expect(t, c.do("PUT", "/v1/funcionarios/"+func_+"/regras-venda", map[string]any{"tabelas": []string{k.x.b.tabela}, "formas": []string{}}), 200)

	// o dono não é afetado (as regras valem para quem as tem) e a leitura reflete o que foi gravado
	expect(t, c.do("POST", "/v1/campo/conferir", corpo(porTabela(atacado))), 200)
	r = vc.do("GET", "/v1/campo/regras", nil)
	expect(t, r, 200)
	if ts, _ := r.M()["tabelas"].([]any); len(ts) != 1 {
		t.Fatalf("regras do campo: %s", r.Body)
	}

	// recusa por campo: forma e tabela que não são da empresa, parcelas e mínimo inválidos
	b, _ := h.empresa("Regras Venda B")
	var formasB []map[string]any
	b.do("GET", "/v1/financeiro/formas-pagamento", nil).JSON(&formasB)
	var tabsB []map[string]any
	b.do("GET", "/v1/tabelas-preco", nil).JSON(&tabsB)
	r = c.do("PUT", "/v1/funcionarios/"+func_+"/regras-venda", map[string]any{"formas": []string{formasB[0]["id"].(string)}, "tabelas": []string{}})
	expect(t, r, 422)
	expect(t, c.do("PUT", "/v1/funcionarios/"+func_+"/regras-venda", map[string]any{"formas": []string{}, "tabelas": []string{tabsB[0]["id"].(string)}}), 422)
	expect(t, c.do("PUT", "/v1/funcionarios/"+func_+"/regras-venda", map[string]any{"max_parcelas": 0, "formas": []string{}, "tabelas": []string{}}), 422)
	expect(t, c.do("PUT", "/v1/funcionarios/"+func_+"/regras-venda", map[string]any{"pedido_minimo": "-5", "formas": []string{}, "tabelas": []string{}}), 422)
	// a outra empresa não vê nem altera o funcionário daqui
	expect(t, b.do("GET", "/v1/funcionarios/"+func_+"/regras-venda", nil), 404)
	expect(t, b.do("PUT", "/v1/funcionarios/"+func_+"/regras-venda", map[string]any{"formas": []string{}, "tabelas": []string{}}), 404)
	// quem só vende não edita regra de ninguém
	expect(t, vc.do("PUT", "/v1/funcionarios/"+func_+"/regras-venda", map[string]any{"formas": []string{}, "tabelas": []string{}}), 403)

	// auditoria: antes e depois nos campos sensíveis
	r = c.do("GET", "/v1/funcionarios/"+func_+"/eventos", nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "regras_venda") || !strings.Contains(string(r.Body), "pedido_minimo") || !strings.Contains(string(r.Body), "preco_travado") {
		t.Fatalf("histórico: %s", r.Body)
	}
}

// REG-01: RLS e FK composta das três tabelas de regras, medidas no contexto da empresa B (sem contexto o RLS não prova nada).
func TestIsolamentoRegrasVenda(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Regras Iso A")
	b, _ := h.empresa("Regras Iso B")
	r := a.do("POST", "/v1/funcionarios", map[string]any{"nome": "Ana Iso", "lojas": []string{lojaDe(t, a)}, "acesso": map[string]any{"permitir": false}})
	expect(t, r, 201)
	fid := r.M()["id"].(string)
	formasA := formasPorTipo(t, a)
	var tabsA []map[string]any
	a.do("GET", "/v1/tabelas-preco", nil).JSON(&tabsA)
	expect(t, a.do("PUT", "/v1/funcionarios/"+fid+"/regras-venda", map[string]any{"pedido_minimo": "10", "formas": []string{formasA["pix"]}, "tabelas": []string{tabsA[0]["id"].(string)}}), 200)
	formasB := formasPorTipo(t, b)
	var tabsB []map[string]any
	b.do("GET", "/v1/tabelas-preco", nil).JSON(&tabsB)
	ctx := context.Background()
	var tenantA, tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Regras Iso A'`).Scan(&tenantA)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Regras Iso B'`).Scan(&tenantB)
	tabelas := []string{"funcionario_regras_venda", "funcionario_regra_formas", "funcionario_regra_tabelas"}
	// a empresa A enxerga as linhas dela (a prova de que a contagem de B não é zero por falta de dados)...
	// ...e a empresa B não enxerga nenhuma
	contar := func(tenant, tab string) int {
		tx, err := h.db.App.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenant); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tab).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, tab := range tabelas {
		if n := contar(tenantA, tab); n != 1 {
			t.Fatalf("%s: a empresa A deveria ver 1 linha, viu %d", tab, n)
		}
		if n := contar(tenantB, tab); n != 0 {
			t.Fatalf("RLS em %s: a empresa B viu %d linha(s) da A", tab, n)
		}
	}
	// FK composta: linha de B apontando para o funcionário, a forma ou a tabela de A é barrada
	// cada INSERT recebe só os parâmetros que usa (o pgx recusa argumento a mais). As regras têm o funcionário como chave
	// primária: o caso «regras» usa um funcionário de A ainda sem regras, senão a chave repetida responde antes da FK
	r = a.do("POST", "/v1/funcionarios", map[string]any{"nome": "Bia Iso", "lojas": []string{lojaDe(t, a)}, "acesso": map[string]any{"permitir": false}})
	expect(t, r, 201)
	semRegras := r.M()["id"].(string)
	for _, c := range []struct {
		nome, sql string
		args      []any
	}{
		{"regras", `INSERT INTO funcionario_regras_venda (funcionario_id, tenant_id, pedido_minimo) VALUES ($1, $2, 1)`, []any{semRegras, tenantB}},
		{"formas", `INSERT INTO funcionario_regra_formas (funcionario_id, forma_id, tenant_id) VALUES ($1, $3, $2)`, []any{fid, tenantB, formasB["pix"]}},
		{"tabelas", `INSERT INTO funcionario_regra_tabelas (funcionario_id, tabela_id, tenant_id) VALUES ($1, $3, $2)`, []any{fid, tenantB, tabsB[0]["id"].(string)}},
	} {
		_, err := h.db.Sys.Exec(ctx, c.sql, c.args...)
		if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
			t.Fatalf("FK composta (%s) deveria barrar: %v", c.nome, err)
		}
	}
	// e a forma/tabela de B com o funcionário de B também precisa de um funcionário de B: o de A não serve
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO funcionario_regra_formas (funcionario_id, forma_id, tenant_id) VALUES ($1, $2, $3)`, semRegras, formasA["pix"], tenantB)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta (forma de A em B) deveria barrar: %v", err)
	}
}

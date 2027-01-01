package app_test

import (
	"context"
	"strings"
	"testing"
)

// ITM-21: «Ajustar produtos em massa» (unidade, NCM, CEST, origem e marcadores), tudo ou nada.
func TestAjustarProdutosEmMassa(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Ajuste Massa")
	b := carregarBase(t, c)
	massa := func(cli *client, corpo map[string]any) resp {
		return cli.do("POST", "/v1/produtos/acoes-em-massa", corpo)
	}
	criar := func(nome string, extra map[string]any) string {
		r := c.do("POST", "/v1/produtos", produto(b, nome, extra))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	semSaldo := map[string]any{"lojas": []map[string]any{{"loja_id": b.loja, "atual": "0"}}}
	a, bb := criar("Massa A", semSaldo), criar("Massa B", semSaldo)
	pai := criar("Massa Grade", map[string]any{"possui_variacoes": true,
		"variacoes": []map[string]any{{"variacao": "P"}, {"variacao": "M"}}, "lojas": []map[string]any{{"loja_id": b.loja, "atual": "0"}}})
	comSaldo := criar("Massa Com Saldo", nil)
	ids := []string{a, bb, pai}

	// ajusta unidade, NCM e origem de 3 produtos e das variações do pai
	r := massa(c, map[string]any{"ids": ids, "acao": "ajustar", "unidade_id": b.cx, "ncm": "2202.10.00", "origem": 1})
	expect(t, r, 200)
	if r.M()["afetados"] != float64(3) {
		t.Fatalf("afetados: %s", r.Body)
	}
	for _, id := range []string{a, bb, pai} {
		m := c.do("GET", "/v1/produtos/"+id, nil).M()
		if m["unidade_id"] != b.cx || m["ncm"] != "22021000" || m["origem"] != float64(1) {
			t.Fatalf("produto %s: %v", id, m)
		}
	}
	// as variações não têm GET próprio (/v1/produtos/{id} só devolve o produto pai): confere no banco
	rows, err := h.db.Sys.Query(context.Background(), `SELECT coalesce(unidade_id::text, ''), coalesce(ncm, '') FROM itens WHERE pai_id = $1 AND deleted_at IS NULL`, pai)
	if err != nil {
		t.Fatal(err)
	}
	variacoes := 0
	for rows.Next() {
		var unidade, ncm string
		if err := rows.Scan(&unidade, &ncm); err != nil {
			t.Fatal(err)
		}
		variacoes++
		if unidade != b.cx || ncm != "22021000" {
			t.Fatalf("variação não herdou: unidade %q, ncm %q", unidade, ncm)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if variacoes != 2 {
		t.Fatalf("variações do pai: %d, esperava 2", variacoes)
	}
	var ev []map[string]any
	c.do("GET", "/v1/produtos/"+a+"/eventos", nil).JSON(&ev)
	achou := false
	for _, e := range ev {
		achou = achou || e["acao"] == "em_massa:ajustar"
	}
	if !achou {
		t.Fatalf("auditoria: %v", ev)
	}

	// NCM inválido: recusa e não altera nenhum
	expect(t, massa(c, map[string]any{"ids": ids, "acao": "ajustar", "cest": "123", "emite_nota": false}), 422)
	expect(t, massa(c, map[string]any{"ids": ids, "acao": "ajustar", "ncm": "1234"}), 422)
	if c.do("GET", "/v1/produtos/"+a, nil).M()["emite_nota"] != true {
		t.Fatal("alterou apesar do erro")
	}
	// nenhum campo informado
	expect(t, massa(c, map[string]any{"ids": ids, "acao": "ajustar"}), 422)

	// marcador com saldo: 409 com o nome, nada aplicado (nem nos outros)
	r = massa(c, map[string]any{"ids": []string{a, comSaldo}, "acao": "ajustar", "movimenta_estoque": false, "emite_nota": false})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Massa Com Saldo") || strings.Contains(string(r.Body), "Massa A") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	if m := c.do("GET", "/v1/produtos/"+a, nil).M(); m["movimenta_estoque"] != true || m["emite_nota"] != true {
		t.Fatalf("aplicou parcialmente: %v", m)
	}
	// com variações também recusa
	expect(t, massa(c, map[string]any{"ids": []string{pai}, "acao": "ajustar", "movimenta_estoque": false}), 409)
	// sem saldo e sem variações, pode
	expect(t, massa(c, map[string]any{"ids": []string{a, bb}, "acao": "ajustar", "movimenta_estoque": false, "vendido_separado": false}), 200)
	if m := c.do("GET", "/v1/produtos/"+bb, nil).M(); m["movimenta_estoque"] != false || m["vendido_separado"] != false {
		t.Fatalf("marcadores: %v", m)
	}

	// só produtos
	expect(t, c.do("POST", "/v1/servicos/acoes-em-massa", map[string]any{"ids": []string{a}, "acao": "ajustar", "ncm": "22021000"}), 422)

	// sem permissão
	loja := c.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"]
	g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "So ver produtos", "permissoes": []string{"itens.produtos.ver"}})
	expect(t, g, 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Leitor", "email": "leitor.ajuste@nitrous.test", "lojas": []any{loja}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "ajuste-massa-123"}}), 201)
	l := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "leitor.ajuste@nitrous.test", "senha": "ajuste-massa-123"})
	expect(t, l, 200)
	leitor := &client{h: h, token: l.M()["access_token"].(string)}
	expect(t, massa(leitor, map[string]any{"ids": ids, "acao": "ajustar", "ncm": "22021000"}), 403)

	// isolamento: outra empresa não alcança os produtos
	o, _ := h.empresa("Outra Ajuste Massa")
	expect(t, massa(o, map[string]any{"ids": ids, "acao": "ajustar", "ncm": "22021000"}), 404)
	if c.do("GET", "/v1/produtos/"+a, nil).M()["ncm"] != "22021000" {
		t.Fatal("ncm mudou")
	}
}

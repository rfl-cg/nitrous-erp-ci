package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ALT-01: item alternativo (substituto sugerido). Só sugere: liga e desliga vínculos na ficha, e a venda lê os alternativos com saldo.

func prodComSaldo(t *testing.T, c *client, b base, nome, saldo string) string {
	t.Helper()
	r := c.do("POST", "/v1/produtos", produto(b, nome, map[string]any{"lojas": []map[string]any{{"loja_id": b.loja, "atual": saldo}}}))
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func alternativosDe(t *testing.T, c *client, item string) []map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/produtos/"+item+"/alternativos", nil)
	expect(t, r, 200)
	var out []map[string]any
	for _, a := range r.M()["alternativos"].([]any) {
		out = append(out, a.(map[string]any))
	}
	return out
}

func comSaldoDe(t *testing.T, c *client, item, qtd string) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/produtos/"+item+"/alternativas-com-saldo?quantidade="+qtd, nil)
	expect(t, r, 200)
	return r.M()
}

func TestAlternativosLigarEOferecerComSaldo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Alternativos")
	b := carregarBase(t, c)
	a := prodComSaldo(t, c, b, "Sabão Lavanda 500 ml", "2")
	b1 := prodComSaldo(t, c, b, "Sabão Rosas 500 ml", "10")
	b2 := prodComSaldo(t, c, b, "Sabão Neutro 500 ml", "1")
	b3 := prodComSaldo(t, c, b, "Sabão Sem Estoque", "0")
	b4 := prodComSaldo(t, c, b, "Sabão Inativo", "9")

	// auto-referência e duplicata recusadas
	expect(t, c.do("POST", "/v1/produtos/"+a+"/alternativos", map[string]any{"alternativo_id": a}), 422)
	for _, alt := range []string{b1, b2, b3, b4} {
		obs := ""
		if alt == b1 {
			obs = "mesma fragrância, 500 ml"
		}
		expect(t, c.do("POST", "/v1/produtos/"+a+"/alternativos", map[string]any{"alternativo_id": alt, "observacao": obs}), 201)
	}
	expect(t, c.do("POST", "/v1/produtos/"+a+"/alternativos", map[string]any{"alternativo_id": b1}), 422)
	l := alternativosDe(t, c, a)
	if len(l) != 4 {
		t.Fatalf("a ficha lista os 4: %v", l)
	}
	// o vínculo inverso é recusado (para valer nos dois sentidos, edite o vínculo existente)
	expect(t, c.do("POST", "/v1/produtos/"+b1+"/alternativos", map[string]any{"alternativo_id": a}), 422)
	// um sentido: o alternativo não sugere de volta
	if len(alternativosDe(t, c, b1)) != 0 {
		t.Fatal("o vínculo vale em um sentido só")
	}
	expect(t, c.do("POST", "/v1/produtos/acoes-em-massa", map[string]any{"ids": []string{b4}, "acao": "inativar"}), 200)

	// pediu 5, há 2: oferece quem tem saldo na loja (Rosas cobre, Neutro não); sem estoque e inativo ficam de fora
	r := comSaldoDe(t, c, a, "5")
	if r["falta"] != true || r["saldo"] != "2.000" { // quantidade com 3 casas, como o saldo de cada alternativo
		t.Fatalf("falta saldo: %v", r)
	}
	alts := r["alternativas"].([]any)
	if len(alts) != 2 {
		t.Fatalf("só os com saldo: %v", alts)
	}
	p, s := alts[0].(map[string]any), alts[1].(map[string]any)
	if p["alternativo_id"] != b1 || p["cobre_quantidade"] != true || p["observacao"] != "mesma fragrância, 500 ml" || s["alternativo_id"] != b2 || s["cobre_quantidade"] != false {
		t.Fatalf("ordem e cobertura: %v", alts)
	}
	if _, ok := p["custo"]; ok || strings.Contains(string(c.do("GET", "/v1/produtos/"+a+"/alternativas-com-saldo", nil).Body), "custo") {
		t.Fatal("custo nunca vai na resposta")
	}
	// pediu 1, há 2: não falta
	if r := comSaldoDe(t, c, a, "1"); r["falta"] != false {
		t.Fatalf("há saldo: %v", r)
	}
	expect(t, c.do("GET", "/v1/produtos/"+a+"/alternativas-com-saldo?quantidade=abc", nil), 422)

	// dois sentidos: editar o vínculo faz o alternativo sugerir o original
	var id string
	for _, x := range l {
		if x["alternativo_id"] == b1 {
			id = x["id"].(string)
		}
	}
	expect(t, c.do("PUT", "/v1/produtos/"+a+"/alternativos/"+id, map[string]any{"alternativo_id": b1, "bidirecional": true, "observacao": "vale nos dois"}), 200)
	de := alternativosDe(t, c, b1)
	if len(de) != 1 || de[0]["alternativo_id"] != a || de[0]["do_outro_lado"] != true {
		t.Fatalf("sentido contrário: %v", de)
	}
	if alts := comSaldoDe(t, c, b1, "50")["alternativas"].([]any); len(alts) != 1 || alts[0].(map[string]any)["alternativo_id"] != a {
		t.Fatalf("o original (saldo 2) é oferecido: %v", alts)
	}
	// desligar pelo outro lado
	expect(t, c.do("DELETE", "/v1/produtos/"+b1+"/alternativos/"+id, nil), 200)
	if len(alternativosDe(t, c, b1)) != 0 || len(alternativosDe(t, c, a)) != 3 {
		t.Fatal("o vínculo sumiu dos dois lados")
	}
	expect(t, c.do("DELETE", "/v1/produtos/"+a+"/alternativos/"+id, nil), 404)
}

func TestAlternativosPermissaoEMCP(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Alternativos")
	c := k.dono
	b := k.x.b
	a := prodComSaldo(t, c, b, "Cabo A", "1")
	alt := prodComSaldo(t, c, b, "Cabo B", "7")
	expect(t, c.do("POST", "/v1/produtos/"+a+"/alternativos", map[string]any{"alternativo_id": alt}), 201)
	// o vendedor lê (a venda oferece), mas não grava
	expect(t, k.vendedor.do("GET", "/v1/produtos/"+a+"/alternativas-com-saldo?quantidade=3", nil), 200)
	expect(t, k.vendedor.do("POST", "/v1/produtos/"+alt+"/alternativos", map[string]any{"alternativo_id": a}), 403)

	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	chama := func(nome string, args map[string]any) (bool, string) {
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		return res.IsError, textoMCP(res)
	}
	if erro, txt := chama("listar_alternativos_item", map[string]any{"produto_id": a, "quantidade": "3"}); erro || !strings.Contains(txt, `"cobre_quantidade":true`) || !strings.Contains(txt, "Cabo B") {
		t.Fatalf("listar_alternativos_item com saldo: %v %s", erro, txt)
	}
	if erro, _ := chama("salvar_alternativo_item", map[string]any{"produto_id": a, "alternativo_id": a}); !erro {
		t.Fatal("o MCP também recusa a auto-referência")
	}
	outro := prodComSaldo(t, c, b, "Cabo C", "4")
	if erro, txt := chama("salvar_alternativo_item", map[string]any{"produto_id": a, "alternativo_id": outro}); erro {
		t.Fatalf("salvar_alternativo_item: %s", txt)
	}
	if erro, txt := chama("listar_alternativos_item", map[string]any{"produto_id": a}); erro || !strings.Contains(txt, "Cabo C") {
		t.Fatalf("o vínculo novo aparece: %s", txt)
	}
}

func TestIsolamentoAlternativos(t *testing.T) {
	h := setup(t)
	ca, _ := h.empresa("Mercado Alternativos A")
	ba := carregarBase(t, ca)
	cb, _ := h.empresa("Mercado Alternativos B")
	bb := carregarBase(t, cb)
	pa1, pa2 := prodComSaldo(t, ca, ba, "Item A1", "5"), prodComSaldo(t, ca, ba, "Item A2", "5")
	pb := prodComSaldo(t, cb, bb, "Item B", "5")
	expect(t, ca.do("POST", "/v1/produtos/"+pa1+"/alternativos", map[string]any{"alternativo_id": pa2}), 201)
	// B não vê nem liga itens de A
	expect(t, cb.do("GET", "/v1/produtos/"+pa1+"/alternativos", nil), 404)
	expect(t, cb.do("POST", "/v1/produtos/"+pb+"/alternativos", map[string]any{"alternativo_id": pa1}), 404)
	expect(t, cb.do("POST", "/v1/produtos/"+pa1+"/alternativos", map[string]any{"alternativo_id": pb}), 404)
	id := alternativosDe(t, ca, pa1)[0]["id"].(string)
	expect(t, cb.do("DELETE", "/v1/produtos/"+pb+"/alternativos/"+id, nil), 404)
	// o papel da aplicação sem empresa não enxerga nada; a FK composta recusa item de outra empresa
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM item_alternativos`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("item_alternativos sem empresa: %d %v", n, err)
	}
	_, err := h.db.Sys.Exec(context.Background(), `INSERT INTO item_alternativos (id, tenant_id, item_id, alternativo_id)
		SELECT gen_random_uuid(), (SELECT id FROM tenants WHERE nome = 'Mercado Alternativos B'), $1, $2`, pa1, pa2)
	if err == nil {
		t.Fatal("a FK composta tem de recusar itens de outra empresa")
	}
	_, err = h.db.Sys.Exec(context.Background(), `INSERT INTO item_alternativos (id, tenant_id, item_id, alternativo_id)
		SELECT gen_random_uuid(), (SELECT id FROM tenants WHERE nome = 'Mercado Alternativos A'), $1, $1`, pa1)
	if err == nil {
		t.Fatal("o banco recusa o item alternativo de si mesmo")
	}
}

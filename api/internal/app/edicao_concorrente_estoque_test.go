package app_test

import (
	"strings"
	"testing"
)

func TestEdicaoConcorrenteAuxiliaresEstoque(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Edição Auxiliares Estoque")
	b := carregarBase(t, c)
	item := produtoLote(t, c, b, "Produto versionado", "0", nil)
	expect(t, entradaLote(c, item, "5", "L1", diaEm(10)), 201)
	lote := lotesDe(t, c, b.loja, item)["L1"]
	motivo := lista(t, c, "/v1/motivos-perda-estoque")[0]
	for _, caso := range []struct {
		rota     string
		registro map[string]any
		campos   map[string]any
	}{
		{"/v1/lotes-estoque/", lote, map[string]any{"validade": diaEm(15)}},
		{"/v1/motivos-perda-estoque/", motivo, map[string]any{"nome": "Motivo versionado"}},
	} {
		t.Run(caso.rota, func(t *testing.T) {
			rota := caso.rota + caso.registro["id"].(string)
			caso.campos["versao"] = caso.registro["atualizado_em"].(string)
			r := c.do("PUT", rota, caso.campos)
			expect(t, r, 200)
			if r.M()["atualizado_em"].(string) == caso.campos["versao"] {
				t.Fatal("a edição não avançou a versão")
			}
			verificarConflitoEdicaoHTTP(t, c, rota, caso.campos)
			delete(caso.campos, "versao")
			expect(t, c.do("PUT", rota, caso.campos), 200)
		})
	}
}

func TestEdicaoConcorrenteCotacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Edição Cotação")
	b := carregarBase(t, c)
	criarFornecedor := func(nome, email string) string {
		t.Helper()
		r := c.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": nome, "email": email})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	f := criarFornecedor("Fornecedor de cotação", "fornecedor@nitrous.test")
	f2 := criarFornecedor("Segundo fornecedor de cotação", "segundo@nitrous.test")
	p := c.do("POST", "/v1/produtos", produto(b, "Produto para cotação", nil))
	expect(t, p, 201)
	campos := map[string]any{
		"data": diaEm(0), "fornecedores": []map[string]any{{"fornecedor_id": f, "email": "fornecedor@nitrous.test"}, {"fornecedor_id": f2, "email": "segundo@nitrous.test"}},
		"itens": []map[string]any{{"item_id": p.M()["id"], "quantidade": "2"}},
	}
	criada := c.do("POST", "/v1/cotacoes", campos)
	expect(t, criada, 201)
	rota := "/v1/cotacoes/" + criada.M()["id"].(string)
	ficha := c.do("GET", rota, nil)
	expect(t, ficha, 200)
	rotaDoFornecedor := func(id string) string {
		t.Helper()
		for _, dados := range ficha.M()["fornecedores"].([]any) {
			fornecedor := dados.(map[string]any)
			if fornecedor["fornecedor_id"] == id {
				link := fornecedor["link"].(string)
				return "/v1/publico/cotacoes/" + link[strings.LastIndex(link, "/")+1:]
			}
		}
		t.Fatal("fornecedor ausente na cotação")
		return ""
	}
	rotaPublica, rotaB := rotaDoFornecedor(f), rotaDoFornecedor(f2)
	anon := h.anon()
	publica := anon.do("GET", rotaPublica, nil)
	expect(t, publica, 200)
	item := publica.M()["itens"].([]any)[0].(map[string]any)["id"]
	resposta := map[string]any{
		"itens":  []map[string]any{{"id": item, "valor_unit": "10"}},
		"versao": publica.M()["atualizado_em"].(string),
	}
	campos["versao"] = ficha.M()["atualizado_em"].(string)
	campos["obs_fornecedor"] = "Condições alteradas pelo comprador"
	expect(t, c.do("PUT", rota, campos), 200)
	verificarConflitoEdicaoHTTP(t, c, rota, campos)
	verificarConflitoEdicaoHTTP(t, anon, rotaPublica, resposta)
	delete(campos, "versao")
	expect(t, c.do("PUT", rota, campos), 200)

	publica = anon.do("GET", rotaPublica, nil)
	expect(t, publica, 200)
	if publica.M()["respondido_em"] != nil {
		t.Fatal("a resposta obsoleta foi gravada")
	}
	expect(t, c.do("POST", rota+"/enviar", map[string]any{}), 200)
	bPagina := anon.do("GET", rotaB, nil)
	expect(t, bPagina, 200)
	respostaB := map[string]any{"itens": resposta["itens"], "versao": bPagina.M()["atualizado_em"]}
	resposta["versao"] = publica.M()["atualizado_em"].(string)
	expect(t, anon.do("PUT", rotaPublica, resposta), 200)
	verificarConflitoEdicaoHTTP(t, anon, rotaPublica, resposta)
	fichaEnviada := c.do("GET", rota, nil)
	expect(t, fichaEnviada, 200)
	expect(t, c.do("POST", rota+"/enviar", map[string]any{}), 200)
	fichaReenviada := c.do("GET", rota, nil)
	expect(t, fichaReenviada, 200)
	if fichaReenviada.M()["atualizado_em"] != fichaEnviada.M()["atualizado_em"] {
		t.Fatal("o reenvio avançou a versão da ficha")
	}
	bSalva := anon.do("PUT", rotaB, respostaB)
	expect(t, bSalva, 200)
	respostaB["versao"] = bSalva.M()["atualizado_em"]
	campos["itens"] = []map[string]any{{"item_id": p.M()["id"], "quantidade": "3"}}
	expect(t, c.do("PUT", rota, campos), 200)
	verificarConflitoEdicaoHTTP(t, anon, rotaB, respostaB)
	delete(resposta, "versao")
	expect(t, anon.do("PUT", rotaPublica, resposta), 200)
}

func verificarConflitoEdicaoHTTP(t *testing.T, c *client, rota string, campos map[string]any) {
	t.Helper()
	r := c.do("PUT", rota, campos)
	expect(t, r, 409)
	if r.M()["type"] != "/problemas/versao_desatualizada" {
		t.Fatalf("conflito inesperado: %s", r.Body)
	}
}

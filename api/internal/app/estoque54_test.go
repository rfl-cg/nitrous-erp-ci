package app_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// estoque-54: localização no estoque, filtros do reajuste, filtros e exportação de compras e cotações, anexos da cotação e
// filtros das listas de itens.

func ligarLocalizacao(t *testing.T, c *client, ligada bool) {
	t.Helper()
	cfg := c.do("GET", "/v1/estoque/configuracoes", nil).M()
	cfg["localizacao"] = ligada
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
}

func usuarioCom(t *testing.T, h *harness, c *client, nome, email string, perms []string) *client {
	t.Helper()
	g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": nome, "permissoes": perms})
	expect(t, g, 201)
	loja := c.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"]
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []any{loja}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "estoque-54-123"}}), 201)
	l := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "estoque-54-123"})
	expect(t, l, 200)
	return &client{h: h, token: l.M()["access_token"].(string)}
}

func listaRest54(t *testing.T, c *client, caminho string) []map[string]any {
	t.Helper()
	r := c.do("GET", caminho, nil)
	expect(t, r, 200)
	var p struct{ Items []map[string]any }
	r.JSON(&p)
	return p.Items
}

func TestEstoque54Localizacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Localizacao Estoque")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Parafuso", map[string]any{"localizacao": " A-03 ", "codigo_barras": "7896000000019"}))
	expect(t, r, 201)
	id := r.M()["id"].(string)

	// chave desligada: o valor fica guardado, mas listas e etiquetas não mostram
	if v := c.do("GET", "/v1/produtos/"+id, nil).M()["localizacao"]; v != "A-03" {
		t.Fatalf("ficha: %v", v)
	}
	if v := listaRest54(t, c, "/v1/produtos")[0]["localizacao"]; v != nil {
		t.Fatalf("lista com a chave desligada: %v", v)
	}
	if r := c.do("GET", "/v1/etiquetas/itens?q=parafuso", nil); strings.Contains(string(r.Body), "A-03") {
		t.Fatalf("etiqueta com a chave desligada: %s", r.Body)
	}
	if v := c.do("GET", "/v1/configuracoes/gerais", nil).M()["localizacao_estoque"]; v == true {
		t.Fatal("config-gerais diz ligada")
	}

	ligarLocalizacao(t, c, true)
	if v := c.do("GET", "/v1/configuracoes/gerais", nil).M()["localizacao_estoque"]; v != true {
		t.Fatalf("config-gerais: %v", v)
	}
	if v := listaRest54(t, c, "/v1/produtos?localizacao=a-0&sort=localizacao")[0]["localizacao"]; v != "A-03" {
		t.Fatalf("lista filtrada: %v", v)
	}
	if n := len(listaRest54(t, c, "/v1/produtos?localizacao=z9")); n != 0 {
		t.Fatalf("filtro deveria vir vazio: %d", n)
	}
	for _, caminho := range []string{"/v1/etiquetas/itens?q=parafuso", "/v1/contagens/ciclica?loja_id=" + b.loja, "/v1/relatorios/estoque?loja_id=" + b.loja} {
		r := c.do("GET", caminho, nil)
		expect(t, r, 200)
		if !strings.Contains(string(r.Body), "A-03") {
			t.Fatalf("%s sem a localização: %s", caminho, r.Body)
		}
	}

	// quem salva sem o campo não apaga; "" apaga
	p := produto(b, "Parafuso", map[string]any{"codigo_barras": "7896000000019"})
	p["lojas"] = []map[string]any{{"loja_id": b.loja, "minimo": "5", "maximo": "100"}}
	expect(t, c.do("PUT", "/v1/produtos/"+id, p), 200)
	if v := c.do("GET", "/v1/produtos/"+id, nil).M()["localizacao"]; v != "A-03" {
		t.Fatalf("salvar sem o campo apagou: %v", v)
	}
	p["localizacao"] = ""
	expect(t, c.do("PUT", "/v1/produtos/"+id, p), 200)
	if v := c.do("GET", "/v1/produtos/"+id, nil).M()["localizacao"]; v != nil && v != "" {
		t.Fatalf("não apagou: %v", v)
	}
	p["localizacao"] = strings.Repeat("x", 61)
	expect(t, c.do("PUT", "/v1/produtos/"+id, p), 422)
}

func TestEstoque54ReajusteFiltros(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Reajuste Filtros")
	c, b := x.c, x.b
	compra := x.comprar(t, x.emAberto)
	numero := int(c.do("GET", "/v1/compras-produtos/"+compra, nil).M()["numero"].(float64))
	modelo := c.do("POST", "/v1/campos-extras", map[string]any{"entidade": "produto", "nome": "Modelo", "tipo": "texto"})
	expect(t, modelo, 201)
	mid := modelo.M()["id"].(string)
	fora := produto(b, "Fora da compra", map[string]any{"precos": []map[string]any{{"tabela_id": b.tabela, "valor": "20"}}, "campos_extras": map[string]any{mid: "XR-200"}})
	fora["lojas"] = []map[string]any{{"loja_id": b.loja, "minimo": "5", "maximo": "100", "atual": "0"}}
	expect(t, c.do("POST", "/v1/produtos", fora), 201)

	regra := regraReaj("percentual", "10", []string{"preco"}, "nenhum")
	nomes := func(filtro map[string]any) string {
		p := previa(t, c, filtro, regra)
		var out []string
		for _, l := range p.Linhas {
			out = append(out, l.Nome)
		}
		return strings.Join(out, ",")
	}
	if v := nomes(map[string]any{"compra_numero": numero}); v != "Esponja" {
		t.Fatalf("por compra: %q", v)
	}
	if v := nomes(map[string]any{"situacao_estoque": "sem_estoque"}); v != "Fora da compra" {
		t.Fatalf("sem estoque: %q", v)
	}
	if v := nomes(map[string]any{"situacao_estoque": "com_estoque", "loja_id": b.loja}); v != "Esponja" {
		t.Fatalf("com estoque na loja: %q", v)
	}
	if v := nomes(map[string]any{"campo_modelo_id": mid, "modelo": "xr-2"}); v != "Fora da compra" {
		t.Fatalf("modelo: %q", v)
	}
	if v := nomes(map[string]any{"compra_numero": numero, "situacao_estoque": "sem_estoque"}); v != "" {
		t.Fatalf("filtros somados: %q", v)
	}
	r := c.do("POST", "/v1/reajustes-preco/previa", map[string]any{"filtro": map[string]any{"compra_numero": 999}, "regra": regra})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "999") {
		t.Fatalf("compra inexistente: %s", r.Body)
	}
	// sem a permissão de ver compras, o número da compra não serve de filtro
	semCompras := usuarioCom(t, h, c, "Só itens", "so.itens.54@nitrous.test", []string{"itens.produtos.ver", "itens.produtos.editar"})
	expect(t, semCompras.do("POST", "/v1/reajustes-preco/previa", map[string]any{"filtro": map[string]any{"compra_numero": numero}, "regra": regra}), 403)
}

func TestEstoque54ExportarComprasECotacoes(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Exportar Compras")
	c := x.c
	x.comprar(t, x.emAberto)
	expect(t, c.do("POST", "/v1/cotacoes", map[string]any{"data": "2026-11-05", "prazo": "2026-11-12",
		"fornecedores": []map[string]any{{"fornecedor_id": x.forn, "email": "vendas@nitrous.test"}},
		"itens":        []map[string]any{{"item_id": x.esponja, "quantidade": "4"}}}), 201)

	exporta := func(caminho, contem string) {
		t.Helper()
		r := c.do("GET", caminho, nil)
		expect(t, r, 200)
		if !strings.Contains(string(r.Body), contem) {
			t.Fatalf("%s sem %q: %s", caminho, contem, r.Body)
		}
	}
	exporta("/v1/compras-produtos/exportar?formato=csv&de=2026-11-01&ate=2026-11-30", "Espumil")
	exporta("/v1/compras-produtos/exportar?formato=csv&item_id="+x.esponja, "Espumil")
	exporta("/v1/cotacoes/exportar?formato=csv&numero=1", "Espumil")
	// o filtro da lista vale no arquivo
	r := c.do("GET", "/v1/compras-produtos/exportar?formato=csv&de=2027-01-01&ate=2027-01-31", nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "Espumil") {
		t.Fatalf("período ignorado: %s", r.Body)
	}
	exporta("/v1/compras-servicos/exportar?formato=csv", "Fornecedor")
	expect(t, c.do("GET", "/v1/compras-produtos/exportar?formato=xlsx", nil), 200)

	ver := usuarioCom(t, h, c, "Só vê compras", "ve.compras.54@nitrous.test", []string{"estoque.compras.ver", "estoque.cotacoes.ver"})
	expect(t, ver.do("GET", "/v1/compras-produtos/exportar?formato=csv", nil), 403)
	expect(t, ver.do("GET", "/v1/cotacoes/exportar?formato=csv", nil), 403)
}

func TestEstoque54AnexosDaCotacao(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Anexo Cotacao")
	c := x.c
	r := c.do("POST", "/v1/cotacoes", map[string]any{"data": "2026-11-05",
		"fornecedores": []map[string]any{{"fornecedor_id": x.forn, "email": "vendas@nitrous.test"}},
		"itens":        []map[string]any{{"item_id": x.esponja, "quantidade": "4"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	q := "/v1/anexos?entidade=cotacao&entidade_id=" + id

	var ids []string
	for i := range 10 {
		a := c.upload(q, fmt.Sprintf("proposta%d.txt", i), []byte(fmt.Sprintf("proposta %d", i)))
		expect(t, a, 201)
		ids = append(ids, a.M()["id"].(string))
	}
	expect(t, c.upload(q, "onze.txt", []byte("onze")), 422)
	for _, a := range ids[2:] {
		expect(t, c.do("DELETE", "/v1/anexos/"+a, nil), 204)
	}

	outra, _ := h.empresa("Outra Anexo Cotacao")
	expect(t, outra.do("GET", q, nil), 404)
	expect(t, outra.do("GET", "/v1/anexos/"+ids[0], nil), 404)
	cego := usuarioCom(t, h, c, "Sem cotações", "sem.cotacao.54@nitrous.test", []string{"estoque.compras.ver"})
	expect(t, cego.do("GET", q, nil), 403)
	ver := usuarioCom(t, h, c, "Só vê cotações", "ve.cotacao.54@nitrous.test", []string{"estoque.cotacoes.ver"})
	expect(t, ver.do("GET", q, nil), 200)
	expect(t, ver.upload(q, "x.txt", []byte("x")), 403)

	// o fornecedor responde; a compra gerada leva uma cópia de cada anexo
	var cot struct {
		Fornecedores []struct{ Link string }
		Itens        []struct{ ID string }
	}
	c.do("GET", "/v1/cotacoes/"+id, nil).JSON(&cot)
	tok := cot.Fornecedores[0].Link[strings.LastIndex(cot.Fornecedores[0].Link, "/")+1:]
	pub := h.anon().do("GET", "/v1/publico/cotacoes/"+tok, nil)
	expect(t, pub, 200)
	if strings.Contains(string(pub.Body), "proposta") {
		t.Fatalf("anexo interno na página pública: %s", pub.Body)
	}
	expect(t, h.anon().do("PUT", "/v1/publico/cotacoes/"+tok, map[string]any{"itens": []map[string]any{{"id": cot.Itens[0].ID, "valor_unit": "5,00"}}}), 200)
	g := c.do("POST", "/v1/cotacoes/"+id+"/gerar-compras", map[string]any{"modo": "fornecedor", "fornecedor_id": x.forn})
	expect(t, g, 201)
	compra := g.M()["compras"].([]any)[0].(map[string]any)["id"].(string)
	var daCompra []map[string]any
	c.do("GET", "/v1/anexos?entidade=compra&entidade_id="+compra, nil).JSON(&daCompra)
	if len(daCompra) != 2 {
		t.Fatalf("anexos da compra: %v", daCompra)
	}
	copia := daCompra[0]["id"].(string)
	antes := c.do("GET", "/v1/anexos/"+copia, nil)
	expect(t, antes, 200)
	if !strings.HasPrefix(string(antes.Body), "proposta ") {
		t.Fatalf("conteúdo: %s", antes.Body)
	}
	// cópias independentes: apagar na compra não mexe na cotação
	expect(t, c.do("DELETE", "/v1/anexos/"+copia, nil), 204)
	for _, a := range ids[:2] {
		expect(t, c.do("GET", "/v1/anexos/"+a, nil), 200)
	}
}

func TestEstoque54FiltrosDasListas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Filtros Itens")
	b := carregarBase(t, c)
	for nome, valor := range map[string]string{"Barato": "30", "Caro": "300"} {
		expect(t, c.do("POST", "/v1/servicos", map[string]any{"nome": nome, "valor_venda": valor, "lojas": []map[string]any{{"loja_id": b.loja}}}), 201)
	}
	if l := listaRest54(t, c, "/v1/servicos?valor_de=100"); len(l) != 1 || l[0]["nome"] != "Caro" {
		t.Fatalf("de: %v", l)
	}
	if l := listaRest54(t, c, "/v1/servicos?valor_ate=100,00"); len(l) != 1 || l[0]["nome"] != "Barato" {
		t.Fatalf("até: %v", l)
	}
	expect(t, c.do("GET", "/v1/servicos?valor_de=abc", nil), 422)

	cor := c.do("POST", "/v1/campos-extras", map[string]any{"entidade": "produto", "nome": "Cor", "tipo": "texto"})
	expect(t, cor, 201)
	cid := cor.M()["id"].(string)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Azulejo", map[string]any{"campos_extras": map[string]any{cid: "Azul claro"}})), 201)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Tijolo", map[string]any{"campos_extras": map[string]any{cid: "Vermelho"}})), 201)
	if l := listaRest54(t, c, "/v1/produtos?campos_extras="+url.QueryEscape(`{"`+cid+`":"azul"}`)); len(l) != 1 || l[0]["nome"] != "Azulejo" {
		t.Fatalf("campo extra: %v", l)
	}
	expect(t, c.do("GET", "/v1/produtos?campos_extras=xx", nil), 422)
}

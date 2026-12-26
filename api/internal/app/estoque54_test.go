package app_test

import (
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"nitrous/api/internal/exportacao"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/config"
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
	expect(t, c.do("PUT", "/v1/contagens/ciclica/config", cfgCiclica(nil)), 200)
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

// Revisão B1: a coluna nova não pode mudar a impressão de um produto de exemplo sem localização, senão a remoção acharia que a
// pessoa editou tudo que foi carregado antes da migration 1920.
func TestEstoque54ImpressaoDoExemploAntesDaLocalizacao(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Exemplo Localizacao")
	tenant := tenantDe(t, h, email).String()
	carregarExemplo(t, c)
	ctx := context.Background()
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// grava a impressão como o código anterior à 1920 gravava: a linha sem a coluna nova (no fuso das sessões da aplicação)
	if _, err := tx.Exec(ctx, `SET LOCAL timezone = 'America/Sao_Paulo'`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE dados_exemplo d SET impressao = md5((to_jsonb(x) - 'updated_at' - 'catalogo_atualizado_em' - 'localizacao')::text
		|| coalesce((SELECT jsonb_agg(jsonb_build_array(p.tabela_id, p.valor, p.lucro_pct) ORDER BY p.tabela_id)::text FROM item_precos p WHERE p.item_id = x.id), '')
		|| coalesce((SELECT jsonb_agg(jsonb_build_array(l.loja_id, l.minimo, l.maximo) ORDER BY l.loja_id)::text FROM item_lojas l WHERE l.item_id = x.id), ''))
		FROM itens x WHERE d.item_id = x.id AND d.tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	// quem escreve a localização editou o produto: ele fica
	if _, err := h.db.Sys.Exec(ctx, `UPDATE itens SET localizacao = 'A-01' WHERE id = $1`, idDaMarca(t, h, tenant, "produto-07")); err != nil {
		t.Fatal(err)
	}
	rem := removerExemplo(t, c)
	if rem.Removidos.Produtos != 19 || rem.Mantidos.Produtos != 1 || rem.Mantidos.total() != 1 {
		t.Fatalf("remoção: %+v", rem)
	}
}

// Revisão M1: o filtro por campo extra das listas de itens e de vendas entende sim/não e número como o financeiro.
func TestEstoque54CampoExtraTipado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Campo Tipado")
	b := carregarBase(t, c)
	campo := func(entidade, nome, tipo string) string {
		r := c.do("POST", "/v1/campos-extras", map[string]any{"entidade": entidade, "nome": nome, "tipo": tipo})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	importado, volt, urgente := campo("produto", "Importado", "sim_nao"), campo("produto", "Voltagem", "numero"), campo("venda", "Urgente", "sim_nao")
	r := c.do("POST", "/v1/produtos", produto(b, "Furadeira", map[string]any{"campos_extras": map[string]any{importado: true, volt: "1,5"}}))
	expect(t, r, 201)
	furadeira := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Martelo", map[string]any{"campos_extras": map[string]any{importado: false, volt: "220"}})), 201)

	nomes := func(q string) string {
		var out []string
		for _, i := range listaRest54(t, c, "/v1/produtos?"+q) {
			out = append(out, i["nome"].(string))
		}
		return strings.Join(out, ",")
	}
	varios := func(id, v string) string { return "campos_extras=" + url.QueryEscape(`{"`+id+`":"`+v+`"}`) }
	um := func(id, v string) string { return "campo_extra_id=" + id + "&campo_extra_valor=" + url.QueryEscape(v) }
	for q, quer := range map[string]string{
		varios(importado, "nao"): "Martelo", varios(importado, "sim"): "Furadeira", varios(volt, "1,5"): "Furadeira",
		um(importado, "Não"): "Martelo", um(volt, "1,5"): "Furadeira",
	} {
		if v := nomes(q); v != quer {
			t.Errorf("%s: %q, queria %q", q, v, quer)
		}
	}
	// o mesmo filtro no reajuste (marca e modelo)
	regra := regraReaj("percentual", "10", []string{"preco"}, "nenhum")
	p := previa(t, c, map[string]any{"campo_modelo_id": importado, "modelo": "nao"}, regra)
	if len(p.Linhas) != 1 || p.Linhas[0].Nome != "Martelo" {
		t.Errorf("reajuste por sim/não: %+v", p.Linhas)
	}

	cli := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Campo", "email": "campo54@nitrous.test"})
	expect(t, cli, 201)
	expect(t, c.do("POST", "/v1/vendas", map[string]any{"cliente_id": cli.M()["id"], "data": br.Hoje(), "campos_extras": map[string]any{urgente: false},
		"itens": []map[string]any{{"item_id": furadeira, "quantidade": "1"}}}), 201)
	vendas := func(v string) int { return len(listaRest54(t, c, "/v1/vendas?campo_extra="+urgente+"&valor_extra="+v)) }
	if vendas("nao") != 1 || vendas("sim") != 0 {
		t.Errorf("vendas por sim/não: nao=%d sim=%d", vendas("nao"), vendas("sim"))
	}
}

// Revisão M2: no reajuste, um filtro que seria ignorado escolheria o catálogo inteiro; é recusado em HTTP e no MCP.
func TestEstoque54ReajusteFiltroRecusado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Reajuste Recusado")
	b := carregarBase(t, c)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Cola", nil)), 201)
	m := c.do("POST", "/v1/campos-extras", map[string]any{"entidade": "produto", "nome": "Modelo", "tipo": "texto"})
	expect(t, m, 201)
	mid := m.M()["id"].(string)
	regra := regraReaj("percentual", "10", []string{"preco"}, "nenhum")
	sessao := h.sessaoMCP(t, c)
	for nome, filtro := range map[string]map[string]any{
		"modelo sem campo":   {"modelo": "xr"},
		"marca sem campo":    {"marca": "acme"},
		"campo sem modelo":   {"campo_modelo_id": mid},
		"campo sem marca":    {"campo_marca_id": mid},
		"situação inventada": {"situacao_estoque": "sem estoque"},
		"busca sem letras":   {"q": "   "},
		"lista vazia":        {"ids": []any{}},
	} {
		corpo := map[string]any{"filtro": filtro, "regra": regra}
		if r := c.do("POST", "/v1/reajustes-preco/previa", corpo); r.Status != 422 {
			t.Errorf("%s: a prévia devolveu %d: %s", nome, r.Status, r.Body)
		}
		if r := c.do("POST", "/v1/reajustes-preco", corpo); r.Status != 422 {
			t.Errorf("%s: aplicar devolveu %d: %s", nome, r.Status, r.Body)
		}
		if out, err := chamarMCP(sessao, "prever_reajuste_precos", map[string]any{"filtro": filtro, "regra": regra}); err == nil {
			t.Errorf("%s: o MCP aceitou: %v", nome, out)
		}
	}
}

// Revisão (menores): a localização sai nas exportações e a busca de itens do MCP tem os filtros das listas.
func TestEstoque54ExportacaoEBuscaMCP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Exporta Localizacao")
	b := carregarBase(t, c)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Porca", map[string]any{"localizacao": "B-07"})), 201)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Arruela", nil)), 201)
	expect(t, c.do("POST", "/v1/servicos", map[string]any{"nome": "Corte", "valor_venda": "30", "lojas": []map[string]any{{"loja_id": b.loja}}}), 201)
	csv := func() string {
		r := c.do("GET", "/v1/produtos/exportar?formato=csv", nil)
		expect(t, r, 200)
		return string(r.Body)
	}
	if v := csv(); strings.Contains(v, "Localização") || strings.Contains(v, "B-07") {
		t.Fatalf("com a chave desligada: %s", v)
	}
	ligarLocalizacao(t, c, true)
	if v := csv(); !strings.Contains(v, "Localização") || !strings.Contains(v, "B-07") {
		t.Errorf("exportação da lista sem a localização: %s", v)
	}
	if !slices.Contains(exportacao.ColunasExportadas()["itens"], "localizacao") {
		t.Error("itens/dados-completos.csv sem a localização")
	}
	sessao := h.sessaoMCP(t, c)
	total := func(ferramenta string, args map[string]any) any {
		out, err := chamarMCP(sessao, ferramenta, args)
		if err != nil {
			t.Errorf("%s %v: %v", ferramenta, args, err)
			return nil
		}
		return out.(map[string]any)["total"]
	}
	if v := total("buscar_produtos", map[string]any{"localizacao": "b-0"}); v != float64(1) {
		t.Errorf("MCP por localização: %v", v)
	}
	if v := total("buscar_servicos", map[string]any{"valor_de": "100"}); v != float64(0) {
		t.Errorf("MCP por preço: %v", v)
	}
}

// Revisão (menores): gerar compra não deixa arquivo órfão quando desfaz, e um anexo que sumiu não impede a compra.
func TestEstoque54CopiaDeAnexosSemOrfaos(t *testing.T) {
	var dir string
	h := setupCfg(t, func(cfg *config.Config) { dir = cfg.UploadDir })
	x := montarDevCompra(t, h, "Anexo Orfao")
	c := x.c
	arquivos := func() (n int) {
		_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				n++
			}
			return nil
		})
		return n
	}
	f2 := fornecedor(t, c, "11222333000181", "Segundo Fornecedor")
	p2 := c.do("POST", "/v1/produtos", produto(x.b, "Segundo item", nil))
	expect(t, p2, 201)
	r := c.do("POST", "/v1/cotacoes", map[string]any{"data": "2026-11-05",
		"fornecedores": []map[string]any{{"fornecedor_id": x.forn, "email": "v1@nitrous.test"}, {"fornecedor_id": f2, "email": "v2@nitrous.test"}},
		"itens":        []map[string]any{{"item_id": x.esponja, "quantidade": "1"}, {"item_id": p2.M()["id"], "quantidade": "1"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	q := "/v1/anexos?entidade=cotacao&entidade_id=" + id
	expect(t, c.upload(q, "um.txt", []byte("um")), 201)
	expect(t, c.upload(q, "dois.txt", []byte("dois")), 201)
	var cot struct {
		Fornecedores []struct {
			FornecedorID string `json:"fornecedor_id"`
			Link         string
		}
		Itens []struct{ ID string }
	}
	c.do("GET", "/v1/cotacoes/"+id, nil).JSON(&cot)
	for _, f := range cot.Fornecedores {
		tok := f.Link[strings.LastIndex(f.Link, "/")+1:]
		precos := []string{"1,00", "9,00"} // cada um ganha um item
		if f.FornecedorID == f2 {
			precos = []string{"9,00", "1,00"}
		}
		expect(t, h.anon().do("PUT", "/v1/publico/cotacoes/"+tok, map[string]any{"itens": []map[string]any{
			{"id": cot.Itens[0].ID, "valor_unit": precos[0]}, {"id": cot.Itens[1].ID, "valor_unit": precos[1]}}}), 200)
	}
	gerar := func() resp {
		return c.do("POST", "/v1/cotacoes/"+id+"/gerar-compras", map[string]any{"modo": "melhor_preco"})
	}

	// o segundo fornecedor está bloqueado: a compra do primeiro (já com anexos copiados) é desfeita
	situar := func(extra map[string]any) {
		corpo := clientePJ("11222333000181", "Segundo Fornecedor")
		for k, v := range extra {
			corpo[k] = v
		}
		expect(t, c.do("PUT", "/v1/fornecedores/"+f2, corpo), 200)
	}
	situar(map[string]any{"compra_situacao": "bloqueado", "compra_motivo": "teste"})
	antes := arquivos()
	expect(t, gerar(), 422)
	if n := arquivos(); n != antes {
		t.Errorf("sobraram %d arquivos órfãos", n-antes)
	}
	situar(map[string]any{"compra_situacao": "liberado"})

	// um anexo sumiu do armazenamento: as compras saem, com o aviso
	var chave string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT storage_key FROM anexos WHERE entidade = 'cotacao' AND entidade_id = $1 AND nome = 'um.txt'`, id).Scan(&chave); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, filepath.FromSlash(chave))); err != nil {
		t.Fatal(err)
	}
	g := gerar()
	expect(t, g, 201)
	if !strings.Contains(string(g.Body), "um.txt") || len(g.M()["compras"].([]any)) != 2 {
		t.Fatalf("sem o aviso do anexo que faltou: %s", g.Body)
	}
	for _, co := range g.M()["compras"].([]any) {
		var anexos []map[string]any
		c.do("GET", "/v1/anexos?entidade=compra&entidade_id="+co.(map[string]any)["id"].(string), nil).JSON(&anexos)
		if len(anexos) != 1 || anexos[0]["nome"] != "dois.txt" {
			t.Errorf("anexos da compra: %v", anexos)
		}
	}
}

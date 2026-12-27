package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xuri/excelize/v2"

	"nitrous/api/internal/platform/planilha"
)

// ids auxiliares que todo teste de itens precisa
type base struct {
	loja, tabela, un, cx string
}

func carregarBase(t *testing.T, c *client) base {
	t.Helper()
	var b base
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	b.loja = lojas[0]["id"].(string)
	var tabs []map[string]any
	c.do("GET", "/v1/tabelas-preco", nil).JSON(&tabs)
	if len(tabs) != 1 || tabs[0]["nome"] != "Varejo" || tabs[0]["padrao"] != true || tabs[0]["lucro_pct"] != "30.00" {
		t.Fatalf("tabela padrão do cadastro: %v", tabs)
	}
	b.tabela = tabs[0]["id"].(string)
	var uns []map[string]any
	c.do("GET", "/v1/unidades", nil).JSON(&uns)
	if len(uns) != 8 {
		t.Fatalf("unidades iniciais: %d", len(uns))
	}
	for _, u := range uns {
		switch u["sigla"] {
		case "UN":
			b.un = u["id"].(string)
			if u["padrao"] != true {
				t.Fatal("UN deveria ser a padrão")
			}
		case "CX":
			b.cx = u["id"].(string)
		}
	}
	return b
}

func produto(b base, nome string, extra map[string]any) map[string]any {
	p := map[string]any{"nome": nome, "unidade_id": b.un, "custo": "10,00", "despesas_acessorias": "2.00",
		"lojas": []map[string]any{{"loja_id": b.loja, "minimo": "5", "maximo": "100", "atual": "8"}}}
	for k, v := range extra {
		p[k] = v
	}
	return p
}

func TestProdutosCRUDEPrecos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Itens")
	b := carregarBase(t, c)

	// validações
	r := c.do("POST", "/v1/produtos", map[string]any{"nome": "", "lojas": []any{}})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "body.nome") || !strings.Contains(string(r.Body), "body.lojas") {
		t.Fatalf("erros de campo: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/produtos", produto(b, "EAN errado", map[string]any{"codigo_barras": "7896000000010"})), 422)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "NCM curto", map[string]any{"ncm": "2202"})), 422)

	// margem sugerida da tabela: custo final 12,00 × 1,30 = 15,60; código gerado EAN-13 interno
	r = c.do("POST", "/v1/produtos", produto(b, "Água com gás 500 ml", map[string]any{"codigo_barras": "7896000000019", "ncm": "2201.10.00", "origem": 0}))
	expect(t, r, 201)
	var p struct{ ID, Codigo, CustoFinal string }
	m := r.M()
	p.ID, p.Codigo, p.CustoFinal = m["id"].(string), m["codigo"].(string), m["custo_final"].(string)
	if len(p.Codigo) != 13 || !strings.HasPrefix(p.Codigo, "20") || p.CustoFinal != "12.00" {
		t.Fatalf("código/custo: %s %s", p.Codigo, p.CustoFinal)
	}
	precos := m["precos"].([]any)
	if len(precos) != 1 || precos[0].(map[string]any)["valor"] != "15.60" || precos[0].(map[string]any)["lucro_pct"] != "30.00" {
		t.Fatalf("preço pela margem: %v", precos)
	}
	if m["ncm"] != "22011000" || m["estoque_total"] != "8.000" {
		t.Fatalf("ncm/estoque: %v %v", m["ncm"], m["estoque_total"])
	}

	// informar o preço recalcula a margem (18,00 / 12,00 = 50%)
	upd := produto(b, "Água com gás 500 ml", map[string]any{"codigo": p.Codigo, "codigo_barras": "7896000000019", "precos": []map[string]any{{"tabela_id": b.tabela, "valor": "18,00"}}})
	r = c.do("PUT", "/v1/produtos/"+p.ID, upd)
	expect(t, r, 200)
	pr := r.M()["precos"].([]any)[0].(map[string]any)
	if pr["valor"] != "18.00" || pr["lucro_pct"] != "50.00" {
		t.Fatalf("margem pelo preço: %v", pr)
	}
	// código de barras duplicado
	r = c.do("POST", "/v1/produtos", produto(b, "Outro", map[string]any{"codigo_barras": "7896000000019"}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Já usado") {
		t.Fatalf("duplicado: %s", r.Body)
	}

	// lista com preço da tabela padrão e filtros rápidos de estoque
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Biscoito sem estoque", map[string]any{"lojas": []map[string]any{{"loja_id": b.loja, "minimo": "2", "atual": "0"}}})), 201)
	var page struct {
		Total int
		Items []map[string]any
	}
	c.do("GET", "/v1/produtos?q=agua", nil).JSON(&page)
	if page.Total != 1 || page.Items[0]["valor_venda"] != "18.00" || page.Items[0]["estoque"] != "8" {
		t.Fatalf("lista: %+v", page)
	}
	c.do("GET", "/v1/produtos?situacao_estoque=zerado", nil).JSON(&page)
	if page.Total != 1 || page.Items[0]["nome"] != "Biscoito sem estoque" {
		t.Fatalf("filtro zerado: %+v", page)
	}
	var resumo map[string]float64
	c.do("GET", "/v1/produtos/resumo", nil).JSON(&resumo)
	if resumo["total"] != 2 || resumo["zerado"] != 1 || resumo["abaixo_minimo"] != 1 {
		t.Fatalf("resumo: %v", resumo)
	}

	// histórico
	var ev []map[string]any
	c.do("GET", "/v1/produtos/"+p.ID+"/eventos", nil).JSON(&ev)
	if len(ev) != 2 || ev[0]["acao"] != "atualizado" {
		t.Fatalf("eventos: %v", ev)
	}

	// fotos: até 10, a primeira é a principal, reordenar troca a principal
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")
	f1 := c.upload("/v1/produtos/"+p.ID+"/fotos", "a.png", png)
	expect(t, f1, 201)
	f2 := c.upload("/v1/produtos/"+p.ID+"/fotos", "b.png", png)
	expect(t, f2, 201)
	expect(t, c.upload("/v1/produtos/"+p.ID+"/fotos", "x.txt", []byte("texto")), 422)
	id1, id2 := f1.M()["id"].(string), f2.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/produtos/"+p.ID+"/fotos/ordem", map[string]any{"ids": []string{id2, id1}}), 200)
	c.do("GET", "/v1/produtos?q=agua", nil).JSON(&page)
	if page.Items[0]["foto_id"] != id2 {
		t.Fatalf("foto principal: %v", page.Items[0]["foto_id"])
	}
	expect(t, c.do("GET", "/v1/anexos/"+id1, nil), 200)
	expect(t, c.do("DELETE", "/v1/anexos/"+id1, nil), 204)
	r = c.do("GET", "/v1/produtos/"+p.ID, nil)
	if len(r.M()["fotos"].([]any)) != 1 {
		t.Fatalf("fotos após excluir: %s", r.Body)
	}

	// ações em massa e exportação
	r = c.do("POST", "/v1/produtos/acoes-em-massa", map[string]any{"ids": []string{p.ID}, "acao": "inativar"})
	expect(t, r, 200)
	c.do("GET", "/v1/produtos?ativo=false", nil).JSON(&page)
	if page.Total != 1 {
		t.Fatal("inativar em massa")
	}
	r = c.do("GET", "/v1/produtos/exportar?formato=csv", nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "Vr. Varejo") || !strings.Contains(string(r.Body), "18,00") {
		t.Fatalf("exportação: %s", r.Body)
	}
	expect(t, c.do("DELETE", "/v1/produtos/"+p.ID, nil), 204)
	expect(t, c.do("GET", "/v1/produtos/"+p.ID, nil), 404)
	// o código fica livre após excluir
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Água nova", map[string]any{"codigo_barras": "7896000000019"})), 201)
}

// ITM-22: excluir o produto pai leva as variações junto; se uma delas compõe um kit ativo, a exclusão (unitária e em massa) é recusada.
func TestExcluirPaiComVariacaoEmKit(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Kit Variação")
	b := carregarBase(t, c)

	r := c.do("POST", "/v1/produtos", produto(b, "Camiseta", map[string]any{"possui_variacoes": true,
		"variacoes": []map[string]any{{"variacao": "P"}, {"variacao": "M"}}}))
	expect(t, r, 201)
	pai := r.M()
	paiID := pai["id"].(string)
	varP := pai["variacoes"].([]any)[0].(map[string]any)["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(b, "Kit uniforme", map[string]any{"possui_composicao": true, "componentes": []map[string]any{{"item_id": varP, "quantidade": "2"}}}))
	expect(t, r, 201)
	kitID := r.M()["id"].(string)

	expect(t, c.do("DELETE", "/v1/produtos/"+paiID, nil), 409)
	expect(t, c.do("POST", "/v1/produtos/acoes-em-massa", map[string]any{"ids": []string{paiID}, "acao": "excluir"}), 409)
	expect(t, c.do("GET", "/v1/produtos/"+paiID, nil), 200)
	// o pai e o kit juntos na mesma exclusão em massa: o kit sai junto, então pode
	expect(t, c.do("POST", "/v1/produtos/acoes-em-massa", map[string]any{"ids": []string{paiID, kitID}, "acao": "excluir"}), 200)
	expect(t, c.do("GET", "/v1/produtos/"+paiID, nil), 404)

	// pai sem kit: exclusão unitária e em massa seguem normais
	for nome, massa := range map[string]bool{"Bermuda": false, "Boné": true} {
		r = c.do("POST", "/v1/produtos", produto(b, nome, map[string]any{"possui_variacoes": true, "variacoes": []map[string]any{{"variacao": "P"}}}))
		expect(t, r, 201)
		id := r.M()["id"].(string)
		if massa {
			expect(t, c.do("POST", "/v1/produtos/acoes-em-massa", map[string]any{"ids": []string{id}, "acao": "excluir"}), 200)
		} else {
			expect(t, c.do("DELETE", "/v1/produtos/"+id, nil), 204)
		}
		expect(t, c.do("GET", "/v1/produtos/"+id, nil), 404)
	}
}

// ITM-23: editar o produto tirando a variação (ou desligando a grade) é recusado quando ela compõe um kit ativo.
func TestEditarPaiTirandoVariacaoEmKit(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Kit Edição")
	b := carregarBase(t, c)

	r := c.do("POST", "/v1/produtos", produto(b, "Camiseta", map[string]any{"possui_variacoes": true,
		"variacoes": []map[string]any{{"variacao": "P"}, {"variacao": "M"}, {"variacao": "G"}}}))
	expect(t, r, 201)
	pai := r.M()
	paiID, codigo := pai["id"].(string), pai["codigo"]
	vs := pai["variacoes"].([]any)
	varP, varM, varG := vs[0].(map[string]any)["id"], vs[1].(map[string]any)["id"], vs[2].(map[string]any)["id"]
	r = c.do("POST", "/v1/produtos", produto(b, "Kit uniforme", map[string]any{"possui_composicao": true, "componentes": []map[string]any{{"item_id": varP, "quantidade": "2"}}}))
	expect(t, r, 201)
	kitID := r.M()["id"].(string)

	editar := func(possui bool, vars ...map[string]any) resp {
		if vars == nil {
			vars = []map[string]any{}
		}
		return c.do("PUT", "/v1/produtos/"+paiID, produto(b, "Camiseta", map[string]any{"codigo": codigo, "possui_variacoes": possui, "variacoes": vars}))
	}
	contar := func(want int) {
		t.Helper()
		r := c.do("GET", "/v1/produtos/"+paiID, nil)
		expect(t, r, 200)
		if n := len(r.M()["variacoes"].([]any)); n != want {
			t.Fatalf("variações: %d, quer %d: %s", n, want, r.Body)
		}
	}

	// tirar P (componente do kit): 409 com a variação e o kit no texto, e nada muda
	r = editar(true, map[string]any{"id": varM, "variacao": "M"}, map[string]any{"id": varG, "variacao": "G"})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "A variação P é componente do kit Kit uniforme") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	contar(3)
	// desligar a grade com P em kit: 409
	expect(t, editar(false), 409)
	contar(3)
	// tirar outra variação (G): pode
	expect(t, editar(true, map[string]any{"id": varP, "variacao": "P"}, map[string]any{"id": varM, "variacao": "M"}), 200)
	contar(2)
	// kit excluído: tirar P passa a valer
	expect(t, c.do("DELETE", "/v1/produtos/"+kitID, nil), 204)
	expect(t, editar(true, map[string]any{"id": varM, "variacao": "M"}), 200)
	contar(1)
}

func TestVariacoesComposicaoEServicos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Grade")
	b := carregarBase(t, c)

	r := c.do("POST", "/v1/grades", map[string]any{"nome": "Sabores", "valores": []string{"Coco", "Limão", "coco", " "}})
	expect(t, r, 201)
	if len(r.M()["valores"].([]any)) != 2 {
		t.Fatalf("grade sem repetidos: %s", r.Body)
	}
	r = c.do("POST", "/v1/produtos", produto(b, "Sabonete", map[string]any{"codigo": "01168000", "possui_variacoes": true,
		"variacoes": []map[string]any{
			{"variacao": "Coco", "estoque": []map[string]any{{"loja_id": b.loja, "atual": "3"}}},
			{"variacao": "Limão", "valor": "20,00", "estoque": []map[string]any{{"loja_id": b.loja, "atual": "4"}}},
		}}))
	expect(t, r, 201)
	m := r.M()
	vs := m["variacoes"].([]any)
	if len(vs) != 2 || m["estoque_total"] != "7.000" {
		t.Fatalf("variações: %s", r.Body)
	}
	v0, v1 := vs[0].(map[string]any), vs[1].(map[string]any)
	if v0["codigo"] != "01168000-01" || *strp(v0["valor"]) != "15.60" || *strp(v1["valor"]) != "20.00" {
		t.Fatalf("códigos/preços das variações: %v %v", v0, v1)
	}
	paiID := m["id"].(string)
	// a lista mostra só o pai, com o estoque somado; a busca acha pela variação
	var page struct {
		Total int
		Items []map[string]any
	}
	c.do("GET", "/v1/produtos?q=limao", nil).JSON(&page)
	if page.Total != 1 || page.Items[0]["estoque"] != "7" {
		t.Fatalf("lista com variações: %+v", page)
	}
	// etiquetas listam cada variação como "Nome - Variação"
	var et struct {
		Total int
		Items []map[string]any
	}
	c.do("GET", "/v1/etiquetas/itens?q=sabonete", nil).JSON(&et)
	if et.Total != 2 || et.Items[0]["nome"] != "Sabonete - Coco" {
		t.Fatalf("etiquetas: %+v", et)
	}
	if _, ok := et.Items[0]["valor_padrao"]; !ok { // ETQ-01: o valor da tabela padrão acompanha o da tabela escolhida
		t.Fatalf("etiquetas sem valor_padrao: %+v", et.Items[0])
	}
	// tirar uma variação remove o item filho
	upd := produto(b, "Sabonete", map[string]any{"codigo": "01168000", "possui_variacoes": true, "variacoes": []map[string]any{{"id": v0["id"], "variacao": "Coco"}}})
	r = c.do("PUT", "/v1/produtos/"+paiID, upd)
	expect(t, r, 200)
	if len(r.M()["variacoes"].([]any)) != 1 {
		t.Fatalf("remover variação: %s", r.Body)
	}

	// kit (composição): não pode compor ele mesmo; componente em kit não pode ser excluído
	r = c.do("POST", "/v1/produtos", produto(b, "Copo", nil))
	copo := r.M()["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(b, "Kit festa", map[string]any{"possui_composicao": true, "componentes": []map[string]any{{"item_id": copo, "quantidade": "12"}}}))
	expect(t, r, 201)
	kit := r.M()
	if len(kit["componentes"].([]any)) != 1 {
		t.Fatalf("composição: %s", r.Body)
	}
	expect(t, c.do("DELETE", "/v1/produtos/"+copo, nil), 409)
	expect(t, c.do("PUT", "/v1/produtos/"+kit["id"].(string), produto(b, "Kit festa", map[string]any{"codigo": kit["codigo"], "possui_composicao": true, "componentes": []map[string]any{{"item_id": kit["id"], "quantidade": "1"}}})), 422)

	// serviços: sem estoque, valor de venda direto e fiscal de NFS-e
	r = c.do("POST", "/v1/servicos", map[string]any{"nome": "Instalação", "custo": "80", "valor_venda": "250,00", "lojas": []map[string]any{{"loja_id": b.loja}},
		"fiscal_servico": map[string]any{"codigo_servico": "14.01", "iss": "5"}})
	expect(t, r, 201)
	s := r.M()
	if s["tipo"] != "servico" || s["valor_venda"] != "250.00" || s["movimenta_estoque"] != false || s["fiscal_servico"].(map[string]any)["iss"] != "5" {
		t.Fatalf("serviço: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/produtos/"+s["id"].(string), nil), 404) // serviço não aparece como produto
	c.do("GET", "/v1/servicos", nil).JSON(&page)
	if page.Total != 1 || page.Items[0]["valor_venda"] != "250.00" {
		t.Fatalf("lista de serviços: %+v", page)
	}
	// busca unificada (seletores) acha produtos, variações e serviços. Desde a BUSCA-01 (aprovada em 01/12/2026), com poucos
	// achados exatos o seletor soma parecidos por erro de digitação («coco» também traz «Copo»); o achado exato vem primeiro.
	var sug []map[string]any
	c.do("GET", "/v1/itens/sugestoes?q=coco", nil).JSON(&sug)
	if len(sug) == 0 || sug[0]["nome"] != "Sabonete - Coco" {
		t.Fatalf("sugestões: %v", sug)
	}
	r = c.do("POST", "/v1/itens/gerar-codigo?tipo=barras", nil)
	expect(t, r, 200)
	if cod := r.M()["codigo"].(string); len(cod) != 13 || !strings.HasPrefix(cod, "21") {
		t.Fatalf("código de barras gerado: %s", cod)
	}
}

func strp(v any) *string {
	s, _ := v.(string)
	return &s
}

func TestAuxiliaresDeItens(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Aux")
	b := carregarBase(t, c)

	// unidades: uma única padrão; sigla única; em uso não exclui
	r := c.do("POST", "/v1/unidades", map[string]any{"nome": "Caixa com 12", "sigla": "cx12", "padrao": true})
	expect(t, r, 201)
	if r.M()["sigla"] != "CX12" {
		t.Fatal("sigla em maiúsculas")
	}
	var uns []map[string]any
	c.do("GET", "/v1/unidades", nil).JSON(&uns)
	padroes := 0
	for _, u := range uns {
		if u["padrao"] == true {
			padroes++
		}
	}
	if padroes != 1 {
		t.Fatalf("só uma unidade padrão: %d", padroes)
	}
	expect(t, c.do("POST", "/v1/unidades", map[string]any{"nome": "Outra", "sigla": "CX12"}), 422)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Usa UN", nil)), 201)
	expect(t, c.do("DELETE", "/v1/unidades/"+b.un, nil), 409)

	// grupos com pai, slug e regras fiscais; filtro por grupo inclui subgrupos
	r = c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Bebidas"})
	expect(t, r, 201)
	bebidas := r.M()["id"].(string)
	r = c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Águas Minerais", "pai_id": bebidas, "regras_fiscais": []map[string]any{{"grupo_tributacao": "Substituição", "cfop_interno": "5405"}}})
	expect(t, r, 201)
	g := r.M()
	if g["slug"] != "aguas-minerais" || g["pai_nome"] != "Bebidas" || len(g["regras_fiscais"].([]any)) != 1 {
		t.Fatalf("grupo: %s", r.Body)
	}
	expect(t, c.do("PUT", "/v1/grupos-produtos/"+bebidas, map[string]any{"nome": "Bebidas", "pai_id": g["id"]}), 422) // ciclo
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Água sem gás", map[string]any{"grupo_id": g["id"]})), 201)
	var page struct{ Total int }
	c.do("GET", "/v1/produtos?grupo_id="+bebidas, nil).JSON(&page)
	if page.Total != 1 {
		t.Fatalf("filtro por grupo pai: %d", page.Total)
	}

	// nova tabela de preço: produtos das lojas ganham o preço sugerido; ajuste em massa
	r = c.do("POST", "/v1/tabelas-preco", map[string]any{"nome": "Atacado", "lucro_pct": "10", "lojas": []string{b.loja}})
	expect(t, r, 201)
	atacado := r.M()["id"].(string)
	var lista struct{ Items []map[string]any }
	c.do("GET", "/v1/produtos?q=agua", nil).JSON(&lista)
	if lista.Items[0]["precos"].(map[string]any)[atacado] != "13.20" {
		t.Fatalf("preço da nova tabela: %v", lista.Items[0]["precos"])
	}
	r = c.do("POST", "/v1/tabelas-preco/ajustar", map[string]any{"tabela_id": atacado, "base": "valor_atual", "percentual": "10", "grupo_id": g["id"]})
	expect(t, r, 200)
	if r.M()["afetados"].(float64) != 1 {
		t.Fatalf("ajuste: %s", r.Body)
	}
	c.do("GET", "/v1/produtos?q=agua", nil).JSON(&lista)
	if lista.Items[0]["precos"].(map[string]any)[atacado] != "14.52" {
		t.Fatalf("preço ajustado: %v", lista.Items[0]["precos"])
	}
	expect(t, c.do("DELETE", "/v1/tabelas-preco/"+b.tabela, nil), 409) // padrão não exclui
	expect(t, c.do("DELETE", "/v1/tabelas-preco/"+atacado, nil), 204)

	// modelo de etiqueta: valida se cabe na página e se os campos estão dentro da etiqueta
	modelo := map[string]any{"nome": "Gôndola 3 colunas", "config": map[string]any{"padrao": "personalizado", "altura_mm": 25, "largura_mm": 63.5, "pagina": "a4",
		"colunas": 3, "linhas": 11, "margem_superior_mm": 13, "margem_lateral_mm": 7, "passo_vertical_mm": 25.4, "passo_horizontal_mm": 66, "fonte": "helvetica", "fonte_pt": 8,
		"campos": []map[string]any{{"campo": "nome", "x": 2, "y": 2, "largura": 59, "altura": 6}, {"campo": "codigo_barras", "x": 2, "y": 10, "largura": 40, "altura": 12}}}}
	expect(t, c.do("POST", "/v1/modelos-etiqueta", modelo), 201)
	modelo["nome"] = "Não cabe"
	modelo["config"].(map[string]any)["colunas"] = 4
	expect(t, c.do("POST", "/v1/modelos-etiqueta", modelo), 422)
	// ETQ-01: lote, validade e preços promocional/«de» são campos válidos e seguem a mesma regra de borda
	modelo["nome"] = "Lote e preço"
	cfg := modelo["config"].(map[string]any)
	cfg["colunas"] = 3
	cfg["campos"] = []map[string]any{{"campo": "lote", "x": 2, "y": 2, "largura": 30, "altura": 5}, {"campo": "validade", "x": 2, "y": 8, "largura": 30, "altura": 5},
		{"campo": "preco_de", "x": 2, "y": 14, "largura": 30, "altura": 5}, {"campo": "preco_promocional", "x": 2, "y": 19, "largura": 30, "altura": 5}}
	expect(t, c.do("POST", "/v1/modelos-etiqueta", modelo), 201)
	cfg["campos"] = []map[string]any{{"campo": "lote", "x": 50, "y": 2, "largura": 30, "altura": 5}}
	modelo["nome"] = "Lote fora da borda"
	expect(t, c.do("POST", "/v1/modelos-etiqueta", modelo), 422)
	cfg["campos"] = []map[string]any{{"campo": "preco_antigo", "x": 2, "y": 2, "largura": 30, "altura": 5}}
	expect(t, c.do("POST", "/v1/modelos-etiqueta", modelo), 422)
	var modelos []map[string]any
	c.do("GET", "/v1/modelos-etiqueta", nil).JSON(&modelos)
	if len(modelos) != 2 || len(modelos[0]["config"].(map[string]any)["campos"].([]any)) != 2 || len(modelos[1]["config"].(map[string]any)["campos"].([]any)) != 4 {
		t.Fatalf("modelos: %v", modelos)
	}

	// campos extras de produto (permissão do módulo Itens) entram na validação e no filtro
	r = c.do("POST", "/v1/campos-extras", map[string]any{"entidade": "produto", "nome": "Marca", "tipo": "texto"})
	expect(t, r, 201)
	marca := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Sabão em pó", map[string]any{"campos_extras": map[string]any{marca: "Brilhante"}})), 201)
	c.do("GET", "/v1/produtos?campo_extra_id="+marca+"&campo_extra_valor=brilh", nil).JSON(&page)
	if page.Total != 1 {
		t.Fatalf("filtro por campo extra: %d", page.Total)
	}

	// NCM
	var ncm []map[string]any
	c.do("GET", "/v1/consultas/ncm?q=xampu", nil).JSON(&ncm)
	if len(ncm) != 1 || ncm[0]["codigo"] != "33051000" {
		t.Fatalf("ncm: %v", ncm)
	}
}

func TestImportacaoDeProdutos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Import")
	carregarBase(t, c)

	r := c.do("GET", "/v1/produtos/importacoes/modelo", nil)
	expect(t, r, 200)
	x := excelize.NewFile()
	rows := [][]any{
		{"Produto", "EAN", "Categoria", "Unidade", "Custo", "Preço", "Estoque"},
		{"Refrigerante 2 L", "", "Bebidas", "UN", "5,00", "8,99", "24"},
		{"Suco 1 L", "", "Bebidas", "LT", "4,00", "7,50", "10"},
		{"Sem unidade", "", "", "XYZ", "1", "2", "1"},
		{"", "", "", "", "", "", ""},
	}
	for i, row := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		x.SetSheetRow("Sheet1", cell, &row)
	}
	buf, _ := x.WriteToBuffer()
	r = c.upload("/v1/produtos/importacoes", "produtos.xlsx", buf.Bytes())
	expect(t, r, 201)
	imp := r.M()
	mapa := imp["mapeamento"].(map[string]any)
	if mapa["Produto"] != "nome" || mapa["EAN"] != "codigo_barras" || mapa["Categoria"] != "grupo" || mapa["Preço"] != "valor_venda" {
		t.Fatalf("mapeamento sugerido: %v", mapa)
	}
	id := imp["id"].(string)
	r = c.do("PUT", "/v1/importacoes-itens/"+id+"/mapeamento", map[string]any{"mapeamento": mapa})
	expect(t, r, 200)
	prev := r.M()
	if prev["validas"].(float64) != 2 || prev["invalidas"].(float64) != 1 {
		t.Fatalf("prévia: %s", r.Body)
	}
	// a importação de itens não aparece nas rotas de Cadastros
	expect(t, c.do("GET", "/v1/importacoes/"+id, nil), 404)
	r = c.do("POST", "/v1/importacoes-itens/"+id+"/confirmar", nil)
	expect(t, r, 200)
	if r.M()["importados"].(float64) != 2 {
		t.Fatalf("importados: %s", r.Body)
	}
	var page struct {
		Total int
		Items []map[string]any
	}
	c.do("GET", "/v1/produtos?q=refrigerante", nil).JSON(&page)
	if page.Total != 1 || page.Items[0]["valor_venda"] != "8.99" || page.Items[0]["grupo_nome"] != "Bebidas" || page.Items[0]["estoque"] != "24" {
		t.Fatalf("produto importado: %+v", page.Items)
	}
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-produtos", nil).JSON(&grupos)
	if len(grupos) != 1 {
		t.Fatalf("grupo criado uma vez só: %v", grupos)
	}
	expect(t, c.do("POST", "/v1/importacoes-itens/"+id+"/confirmar", nil), 409)
}

// DUP-77: a planilha de produtos exportada em CSV (com «'» nas fórmulas e o telefone sem ele) volta igual na importação.
func TestImportacaoDeProdutosPlanilhaExportadaVoltaIgual(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Planilha Ida")
	ba := carregarBase(t, a)
	nomes := []string{"=1+1", "+55 (75) 99104-9960", "@SOMA(1)", "-Desconto", "Arroz 5 kg"}
	for _, n := range nomes {
		expect(t, a.do("POST", "/v1/produtos", produto(ba, n, nil)), 201)
	}
	r := a.do("GET", "/v1/produtos/exportar?formato=csv", nil)
	expect(t, r, 200)
	csv := string(r.Body)
	for _, want := range []string{"'=1+1;", "'@SOMA(1);", "'-Desconto;", ";+55 (75) 99104-9960;", ";Arroz 5 kg;"} {
		if !strings.Contains(csv, want) {
			t.Fatalf("exportação sem %q:\n%s", want, csv)
		}
	}
	importar := func(c *client, arquivo []byte) []string {
		t.Helper()
		r := c.upload("/v1/produtos/importacoes", "produtos.csv", arquivo)
		expect(t, r, 201)
		id := r.M()["id"].(string)
		expect(t, c.do("PUT", "/v1/importacoes-itens/"+id+"/mapeamento", map[string]any{"mapeamento": map[string]string{"Nome": "nome", "Unidade": "unidade"}}), 200)
		r = c.do("POST", "/v1/importacoes-itens/"+id+"/confirmar", nil)
		expect(t, r, 200)
		var page struct{ Items []map[string]any }
		c.do("GET", "/v1/produtos", nil).JSON(&page)
		var got []string
		for _, it := range page.Items {
			got = append(got, it["nome"].(string))
		}
		slices.Sort(got)
		return got
	}
	b, _ := h.empresa("Planilha Volta")
	want := slices.Sorted(slices.Values(nomes))
	if got := importar(b, r.Body); !slices.Equal(got, want) {
		t.Fatalf("produtos importados: %q, quer %q", got, want)
	}
	// « =1+1», com espaço na frente: sai com «'» e volta sem ele (o nome do produto não guarda o espaço da frente).
	arq, err := planilha.ToCSV([]string{"Nome", "Unidade"}, [][]string{{" =1+1", "UN"}, {"+55 (75) 99104-9960", "UN"}})
	if err != nil || !strings.Contains(string(arq), "' =1+1;") {
		t.Fatalf("planilha: %q %v", arq, err)
	}
	c, _ := h.empresa("Planilha Espaço")
	if got := importar(c, arq); !slices.Equal(got, []string{"+55 (75) 99104-9960", "=1+1"}) {
		t.Fatalf("produtos importados: %q", got)
	}
}

func TestIsolamentoItens(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Itens A")
	b, _ := h.empresa("Itens B")
	ba := carregarBase(t, a)
	carregarBase(t, b)

	r := a.do("POST", "/v1/produtos", produto(ba, "Produto da A", map[string]any{"codigo": "123"}))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	var page struct{ Total int }
	b.do("GET", "/v1/produtos", nil).JSON(&page)
	if page.Total != 0 {
		t.Fatal("B viu produtos da A")
	}
	expect(t, b.do("GET", "/v1/produtos/"+id, nil), 404)
	expect(t, b.do("DELETE", "/v1/produtos/"+id, nil), 404)
	// B não consegue usar a loja/tabela/unidade da A
	r = b.do("POST", "/v1/produtos", produto(ba, "Invasão", nil))
	if r.Status == 201 {
		t.Fatal("B criou item com dados da A")
	}
	// mesmo código em empresas diferentes
	bb := carregarBase(t, b)
	expect(t, b.do("POST", "/v1/produtos", produto(bb, "Produto da B", map[string]any{"codigo": "123"})), 201)

	// no banco: mesmo sem RLS (dono), uma linha da B não pode apontar para a loja da A
	var tenantB string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM tenants WHERE nome = 'Itens B'`).Scan(&tenantB); err != nil {
		t.Fatal(err)
	}
	var itemB string
	h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM itens WHERE tenant_id = $1 LIMIT 1`, tenantB).Scan(&itemB)
	_, err := h.db.Sys.Exec(context.Background(), `INSERT INTO item_lojas (tenant_id, item_id, loja_id) VALUES ($1, $2, $3)`, tenantB, itemB, ba.loja)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar referência entre empresas: %v", err)
	}

	// RLS: sem tenant, nenhuma tabela nova mostra linhas
	for _, tabela := range []string{"unidades", "grupos_produtos", "tabelas_preco", "tabela_preco_lojas", "grades", "itens", "item_precos", "item_lojas", "item_fornecedores", "item_fornecedor_precos", "item_componentes", "modelos_etiqueta", "tabela_preco_regras"} {
		var n int
		if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}

func TestMCPItens(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja MCP Itens")
	b := carregarBase(t, c)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Café torrado 500 g", nil)), 201)
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()

	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "buscar_produtos", Arguments: map[string]any{"busca": "cafe"}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), "Café torrado") {
		t.Fatalf("buscar_produtos: %v %+v", err, res)
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "opcoes_de_itens", Arguments: map[string]any{}})
	if res.IsError || !strings.Contains(textoMCP(res), b.loja) || !strings.Contains(textoMCP(res), "Varejo") {
		t.Fatalf("opcoes_de_itens: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_produto", Arguments: map[string]any{"nome": "Via agente", "custo": "10", "lojas": []map[string]any{{"loja_id": b.loja}}}})
	if res.IsError || !strings.Contains(textoMCP(res), `"valor":"13.00"`) {
		t.Fatalf("criar_produto: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_servico", Arguments: map[string]any{"nome": ""}})
	if !res.IsError {
		t.Fatal("validação deveria chegar ao agente")
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_ncm", Arguments: map[string]any{"busca": "2202"}})
	if res.IsError || !strings.Contains(textoMCP(res), "22021000") {
		t.Fatalf("consultar_ncm: %s", textoMCP(res))
	}
}

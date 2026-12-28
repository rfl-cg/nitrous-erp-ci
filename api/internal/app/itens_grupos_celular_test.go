package app_test

import (
	"strings"
	"testing"
)

// CEL-09A: parâmetros da listagem de produtos por grupo no celular (grupo_id=sem, com_variacoes=true, sort=subgrupo),
// foto do primeiro produto no grupo, contagem de «Sem grupo» no resumo e pai_id no resolver código de variação.
// HTTP e MCP passam pelo mesmo service.
func TestProdutosPorGrupoCelularHTTPEMCP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Grupos CEL09A")
	b := carregarBase(t, c)
	filial := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Sul"}).M()["id"].(string)

	// Grupos: pai «Limpeza» com subgrupos «Cozinha» e «Roupas», e um produto sem grupo.
	gLimpeza := c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Limpeza"}).M()["id"].(string)
	gCozinha := c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Cozinha", "pai_id": gLimpeza}).M()["id"].(string)
	gRoupas := c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Roupas", "pai_id": gLimpeza}).M()["id"].(string)

	// Produto com variações no subgrupo Cozinha
	rPai := c.do("POST", "/v1/produtos", produto(b, "Lava-louças Ypê 500 ml", map[string]any{
		"grupo_id":         gCozinha,
		"possui_variacoes": true,
		"lojas": []map[string]any{
			{"loja_id": b.loja, "minimo": "0", "maximo": "100", "atual": "0"},
			{"loja_id": filial, "minimo": "0", "maximo": "100", "atual": "0"},
		},
		"variacoes": []map[string]any{
			{
				"variacao":      "Limão",
				"codigo":        "YPE-LIMAO",
				"codigo_barras": "7896098900017",
				"valor":         "2,89",
				"estoque": []map[string]any{
					{"loja_id": b.loja, "minimo": "10", "maximo": "100", "atual": "96"},
					{"loja_id": filial, "minimo": "10", "maximo": "100", "atual": "48"},
				},
			},
			{
				"variacao": "Coco",
				"codigo":   "YPE-COCO",
				"valor":    "2,99",
				"estoque": []map[string]any{
					{"loja_id": b.loja, "minimo": "10", "maximo": "100", "atual": "4"},
					{"loja_id": filial, "minimo": "10", "maximo": "100", "atual": "20"},
				},
			},
		},
	}))
	expect(t, rPai, 201)
	pai := rPai.M()
	paiID := pai["id"].(string)
	fotoPai := enviarFoto64(t, c, paiID)

	// Produto no subgrupo Roupas, direto no pai Limpeza e outro sem grupo
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Sabão em pó 400 g", map[string]any{"grupo_id": gRoupas})), 201)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Álcool 70%", map[string]any{"grupo_id": gLimpeza})), 201)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Produto Avulso", map[string]any{})), 201)

	// 1. GrupoProduto.foto_id devolve a foto do primeiro produto com foto no grupo
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-produtos", nil).JSON(&grupos)
	var fotoCozinha any
	for _, g := range grupos {
		if g["id"] == gCozinha {
			fotoCozinha = g["foto_id"]
		}
	}
	if fotoCozinha != fotoPai {
		t.Fatalf("foto_id do grupo Cozinha: got %v, want %s", fotoCozinha, fotoPai)
	}

	// 2. Resumo devolve sem_grupo = 1
	resumo := c.do("GET", "/v1/produtos/resumo", nil).M()
	if int(resumo["sem_grupo"].(float64)) != 1 {
		t.Fatalf("sem_grupo no resumo: got %v, want 1", resumo["sem_grupo"])
	}

	// 3. grupo_id=sem devolve só os produtos sem grupo; grupo_id inválido continua 422
	expect(t, c.do("GET", "/v1/produtos?grupo_id=invalido", nil), 422)
	var pagSem struct {
		Total int              `json:"total"`
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/produtos?grupo_id=sem", nil).JSON(&pagSem)
	if pagSem.Total != 1 || len(pagSem.Items) != 1 || pagSem.Items[0]["nome"] != "Produto Avulso" {
		t.Fatalf("grupo_id=sem: got %+v", pagSem)
	}

	// 4. sort=subgrupo&com_variacoes=true&loja_id=matriz: traz diretos primeiro, depois subgrupos A–Z, e variações com estoque/mínimo só da loja pedida
	var pagGrupo struct {
		Total int              `json:"total"`
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/produtos?grupo_id="+gLimpeza+"&sort=subgrupo&order=asc&com_variacoes=true&loja_id="+b.loja, nil).JSON(&pagGrupo)
	if pagGrupo.Total != 3 || len(pagGrupo.Items) != 3 {
		t.Fatalf("grupo Limpeza com subgrupos: total=%d len=%d", pagGrupo.Total, len(pagGrupo.Items))
	}
	if pagGrupo.Items[0]["nome"] != "Álcool 70%" || pagGrupo.Items[1]["nome"] != "Lava-louças Ypê 500 ml" || pagGrupo.Items[2]["nome"] != "Sabão em pó 400 g" {
		t.Fatalf("ordem por subgrupo inesperada: %v, %v, %v", pagGrupo.Items[0]["nome"], pagGrupo.Items[1]["nome"], pagGrupo.Items[2]["nome"])
	}
	if pagGrupo.Items[1]["grupo_id"] != gCozinha {
		t.Fatalf("grupo_id no ItemResumo: got %v, want %s", pagGrupo.Items[1]["grupo_id"], gCozinha)
	}
	vars, ok := pagGrupo.Items[1]["variacoes"].([]any)
	if !ok || len(vars) != 2 {
		t.Fatalf("variacoes com com_variacoes=true: %v", pagGrupo.Items[1]["variacoes"])
	}
	// Ordem alfabética das variações: Coco (estoque 4, min 10) antes de Limão (estoque 96, min 10)
	v0 := vars[0].(map[string]any)
	v1 := vars[1].(map[string]any)
	if v0["variacao"] != "Coco" || v0["estoque"] != "4" || v0["minimo"] != "10" || v0["valor_venda"] != "2.99" {
		t.Fatalf("variação 0: %+v", v0)
	}
	if v1["variacao"] != "Limão" || v1["estoque"] != "96" || v1["valor_venda"] != "2.89" {
		t.Fatalf("variação 1: %+v", v1)
	}

	// Sem com_variacoes=true, variacoes não é enviado
	var pagSemVars struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/produtos?grupo_id="+gCozinha, nil).JSON(&pagSemVars)
	if _, tem := pagSemVars.Items[0]["variacoes"]; tem {
		t.Fatalf("variacoes não deveria vir sem com_variacoes=true")
	}

	// 5. Resolver código de uma variação devolve pai_id do produto pai
	var resolvidos []map[string]any
	c.do("GET", "/v1/itens/por-codigo?codigo=7896098900017", nil).JSON(&resolvidos)
	if len(resolvidos) != 1 || resolvidos[0]["pai_id"] != paiID {
		t.Fatalf("por-codigo variação deve devolver pai_id=%s: %+v", paiID, resolvidos)
	}

	// 6. MCP buscar_produtos usa o mesmo service (grupo_id=sem e com_variacoes=true)
	regrasMCP(t, c, true, map[string]string{"cadastros": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente grupos CEL09A")
	resSem := ag.chama("buscar_produtos", map[string]any{"grupo_id": "sem"})
	if resSem.IsError || !strings.Contains(textoMCP(resSem), "Produto Avulso") || strings.Contains(textoMCP(resSem), "Álcool 70%") {
		t.Fatalf("MCP buscar_produtos grupo_id=sem: %s", textoMCP(resSem))
	}
	resVars := ag.chama("buscar_produtos", map[string]any{"grupo_id": gCozinha, "com_variacoes": true, "loja_id": b.loja})
	if resVars.IsError || !strings.Contains(textoMCP(resVars), `"variacao":"Coco"`) || !strings.Contains(textoMCP(resVars), `"variacao":"Limão"`) {
		t.Fatalf("MCP buscar_produtos com_variacoes=true: %s", textoMCP(resVars))
	}

	// 7. Sem loja pedida, quem tem acesso a uma loja só vê o saldo e o mínimo das variações dela; o administrador vê a soma.
	soMatriz, _ := funcionarioComAcesso(t, h, c, "Vendedor Matriz", []string{"itens.produtos.ver"}, []string{b.loja})
	saldos := func(cli *client) (coco, limao string) {
		t.Helper()
		var pag struct {
			Items []struct {
				Variacoes []map[string]any `json:"variacoes"`
			} `json:"items"`
		}
		cli.do("GET", "/v1/produtos?grupo_id="+gCozinha+"&com_variacoes=true", nil).JSON(&pag)
		if len(pag.Items) != 1 || len(pag.Items[0].Variacoes) != 2 {
			t.Fatalf("variações do grupo Cozinha: %+v", pag)
		}
		v := pag.Items[0].Variacoes
		return v[0]["estoque"].(string) + "/" + v[0]["minimo"].(string), v[1]["estoque"].(string) + "/" + v[1]["minimo"].(string)
	}
	if coco, limao := saldos(c); coco != "24/20" || limao != "144/20" {
		t.Fatalf("administrador, todas as lojas: coco=%s limão=%s", coco, limao)
	}
	if coco, limao := saldos(soMatriz); coco != "4/10" || limao != "96/10" {
		t.Fatalf("usuário de uma loja: coco=%s limão=%s", coco, limao)
	}

	// 8. Terceiro nível: só entra com incluir_subgrupos=true; sem o parâmetro vale o grupo e os subgrupos diretos.
	gDetergentes := c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Detergentes", "pai_id": gCozinha}).M()["id"].(string)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Detergente neutro 5 L", map[string]any{"grupo_id": gDetergentes})), 201)
	total := func(query string) int {
		t.Helper()
		r := c.do("GET", "/v1/produtos?"+query, nil)
		expect(t, r, 200)
		return int(r.M()["total"].(float64))
	}
	if n := total("grupo_id=" + gLimpeza); n != 3 {
		t.Fatalf("grupo Limpeza sem incluir_subgrupos: %d", n)
	}
	if n := total("grupo_id=" + gLimpeza + "&incluir_subgrupos=true"); n != 4 {
		t.Fatalf("grupo Limpeza com três níveis: %d", n)
	}
	if n := total("grupo_id=" + gDetergentes + "&incluir_subgrupos=true"); n != 1 {
		t.Fatalf("grupo sem subgrupos: %d", n)
	}
	if res := ag.chama("buscar_produtos", map[string]any{"grupo_id": gLimpeza}); res.IsError || strings.Contains(textoMCP(res), "Detergente neutro") {
		t.Fatalf("MCP sem incluir_subgrupos: %s", textoMCP(res))
	}
	if res := ag.chama("buscar_produtos", map[string]any{"grupo_id": gLimpeza, "incluir_subgrupos": true}); res.IsError || !strings.Contains(textoMCP(res), "Detergente neutro") {
		t.Fatalf("MCP com incluir_subgrupos: %s", textoMCP(res))
	}

	// 9. Subgrupos de mesmo nome em níveis diferentes não se intercalam: entre páginas, cada um sairia partido.
	grupo := func(nome, pai string) string {
		t.Helper()
		corpo := map[string]any{"nome": nome}
		if pai != "" {
			corpo["pai_id"] = pai
		}
		r := c.do("POST", "/v1/grupos-produtos", corpo)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	gHigiene := grupo("Higiene", "")
	diversos := grupo("Diversos", gHigiene)
	outrosDiversos := grupo("Diversos", grupo("Cabelo", gHigiene))
	for _, p := range []struct{ nome, grupo string }{{"Item A", diversos}, {"Item B", outrosDiversos}, {"Item C", diversos}, {"Item D", outrosDiversos}} {
		expect(t, c.do("POST", "/v1/produtos", produto(b, p.nome, map[string]any{"grupo_id": p.grupo})), 201)
	}
	var higiene struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/produtos?grupo_id="+gHigiene+"&incluir_subgrupos=true&sort=subgrupo&order=asc", nil).JSON(&higiene)
	trocas := 0
	for i := 1; i < len(higiene.Items); i++ {
		if higiene.Items[i]["grupo_id"] != higiene.Items[i-1]["grupo_id"] {
			trocas++
		}
	}
	if len(higiene.Items) != 4 || trocas != 1 {
		t.Fatalf("subgrupos de mesmo nome intercalados: %d itens, %d trocas", len(higiene.Items), trocas)
	}
}

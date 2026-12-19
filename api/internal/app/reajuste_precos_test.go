package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"
)

// PRC-01: reajuste de preços em massa.

type previaReajusteT struct {
	Linhas []struct {
		ItemID        string   `json:"item_id"`
		Nome          string   `json:"nome"`
		PrecoAtual    string   `json:"preco_atual"`
		PrecoNovo     string   `json:"preco_novo"`
		PrecoVariacao string   `json:"preco_variacao_pct"`
		CustoAtual    string   `json:"custo_atual"`
		CustoNovo     string   `json:"custo_novo"`
		MargemAtual   string   `json:"margem_atual_pct"`
		MargemNova    string   `json:"margem_nova_pct"`
		Avisos        []string `json:"avisos"`
		Pulado        bool     `json:"pulado"`
		Motivo        string   `json:"motivo"`
	} `json:"linhas"`
	Total            int    `json:"total"`
	Afetados         int    `json:"afetados"`
	Pulados          int    `json:"pulados"`
	MargemNegativa   int    `json:"margem_negativa"`
	PodeVerCusto     bool   `json:"pode_ver_custo"`
	ExigeConfirmacao bool   `json:"exige_confirmacao"`
	TabelaNome       string `json:"tabela_nome"`
}

type resultadoReajusteT struct {
	ID        string `json:"id"`
	Aplicados int    `json:"aplicados"`
	Pulados   []struct {
		ItemID string `json:"item_id"`
		Nome   string `json:"nome"`
		Motivo string `json:"motivo"`
	} `json:"pulados"`
}

func regraReaj(modo, valor string, campos []string, arredondar string) map[string]any {
	return map[string]any{"modo": modo, "valor": valor, "campos": campos, "arredondar": arredondar}
}

func criarProdutoReaj(t *testing.T, c *client, b base, nome, custo, preco string) string {
	t.Helper()
	extra := map[string]any{"custo": custo, "despesas_acessorias": "0", "outras_despesas": "0"}
	if preco != "" {
		extra["precos"] = []map[string]any{{"tabela_id": b.tabela, "valor": preco}}
	}
	r := c.do("POST", "/v1/produtos", produto(b, nome, extra))
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func decIgual(a, b string) bool {
	return decimal.RequireFromString(a).Equal(decimal.RequireFromString(b))
}

func precoDoProduto(t *testing.T, c *client, id string) string {
	t.Helper()
	p := c.do("GET", "/v1/produtos/"+id, nil).M()
	return p["precos"].([]any)[0].(map[string]any)["valor"].(string)
}

func custoDoProduto(t *testing.T, c *client, id string) string {
	t.Helper()
	return c.do("GET", "/v1/produtos/"+id, nil).M()["custo"].(string)
}

func previa(t *testing.T, c *client, filtro, regra map[string]any) previaReajusteT {
	t.Helper()
	r := c.do("POST", "/v1/reajustes-preco/previa", map[string]any{"filtro": filtro, "regra": regra})
	expect(t, r, 200)
	var p previaReajusteT
	r.JSON(&p)
	return p
}

func TestReajustePrecosPercentualValorEArredondamento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Reajuste Regras")
	b := carregarBase(t, c)
	a := criarProdutoReaj(t, c, b, "Alfa", "8,00", "10,00")
	bb := criarProdutoReaj(t, c, b, "Beta", "12,00", "15,00")
	sem := criarProdutoReaj(t, c, b, "Sem preço", "0", "")
	todos := map[string]any{"ids": []string{a, bb, sem}}

	// percentual puro: +10%
	p := previa(t, c, todos, regraReaj("percentual", "10", []string{"preco"}, "nenhum"))
	if p.Total != 3 || p.Afetados != 2 || p.Pulados != 1 || p.TabelaNome != "Varejo" || !p.PodeVerCusto {
		t.Fatalf("resumo: %+v", p)
	}
	for _, l := range p.Linhas {
		switch l.Nome {
		case "Alfa":
			if l.PrecoAtual != "10.00" || l.PrecoNovo != "11.00" || l.PrecoVariacao != "10.00" || l.MargemAtual != "25.00" || l.MargemNova != "37.50" {
				t.Fatalf("Alfa: %+v", l)
			}
		case "Beta":
			if l.PrecoNovo != "16.50" {
				t.Fatalf("Beta: %+v", l)
			}
		case "Sem preço":
			// item sem preço é pulado, com o motivo
			if !l.Pulado || !strings.Contains(l.Motivo, "Sem preço") {
				t.Fatalf("sem preço deveria ser pulado: %+v", l)
			}
		}
	}
	// a prévia não grava
	if precoDoProduto(t, c, a) != "10.00" {
		t.Fatal("a prévia gravou")
	}

	// arredondamento ,90: 16,50 → 16,90 (o mais próximo)
	p = previa(t, c, todos, regraReaj("percentual", "10", []string{"preco"}, "90"))
	for _, l := range p.Linhas {
		if l.Nome == "Beta" && l.PrecoNovo != "16.90" {
			t.Fatalf("arredondar ,90: %+v", l)
		}
		if l.Nome == "Alfa" && l.PrecoNovo != "10.90" {
			t.Fatalf("arredondar ,90 (Alfa 11,00): %+v", l)
		}
	}
	// valor: +2,50 e redução
	p = previa(t, c, todos, regraReaj("valor", "2,50", []string{"preco"}, "nenhum"))
	for _, l := range p.Linhas {
		if l.Nome == "Alfa" && l.PrecoNovo != "12.50" {
			t.Fatalf("valor +2,50: %+v", l)
		}
	}
	p = previa(t, c, todos, regraReaj("valor", "-1", []string{"preco"}, "nenhum"))
	for _, l := range p.Linhas {
		if l.Nome == "Beta" && l.PrecoNovo != "14.00" {
			t.Fatalf("valor -1: %+v", l)
		}
	}

	// margem negativa avisada (preço cai abaixo do custo), mas a aplicação é permitida
	p = previa(t, c, todos, regraReaj("percentual", "-40", []string{"preco"}, "nenhum"))
	if p.MargemNegativa != 2 {
		t.Fatalf("esperava 2 com margem negativa: %+v", p)
	}
	for _, l := range p.Linhas {
		if l.Nome == "Alfa" && (len(l.Avisos) != 1 || !strings.Contains(l.Avisos[0], "Margem negativa")) {
			t.Fatalf("aviso de margem: %+v", l)
		}
	}

	// reajuste do custo: o preço fica e a margem cai
	p = previa(t, c, todos, regraReaj("percentual", "25", []string{"custo"}, "nenhum"))
	for _, l := range p.Linhas {
		if l.Nome == "Alfa" && (l.CustoNovo != "10.00" || l.MargemNova != "0.00") {
			t.Fatalf("custo +25%%: %+v", l)
		}
	}

	// regra inválida
	expect(t, c.do("POST", "/v1/reajustes-preco/previa", map[string]any{"filtro": todos, "regra": regraReaj("percentual", "-100", []string{"preco"}, "nenhum")}), 422)
	expect(t, c.do("POST", "/v1/reajustes-preco/previa", map[string]any{"filtro": todos, "regra": regraReaj("percentual", "0", []string{"preco"}, "nenhum")}), 422)

	// aplicar: +10% e ,90 → Alfa 10,90; Beta 16,90; o sem-preço continua; o custo não muda
	r := c.do("POST", "/v1/reajustes-preco", map[string]any{"descricao": "Teste +10%", "filtro": todos, "regra": regraReaj("percentual", "10", []string{"preco"}, "90"), "esperado_afetados": 2})
	expect(t, r, 201)
	var res resultadoReajusteT
	r.JSON(&res)
	if res.Aplicados != 2 || len(res.Pulados) != 1 || res.Pulados[0].Nome != "Sem preço" {
		t.Fatalf("resultado: %s", r.Body)
	}
	if precoDoProduto(t, c, a) != "10.90" || precoDoProduto(t, c, bb) != "16.90" || !decIgual(custoDoProduto(t, c, a), "8") {
		t.Fatalf("depois de aplicar: %s %s %s", precoDoProduto(t, c, a), precoDoProduto(t, c, bb), custoDoProduto(t, c, a))
	}
	// a ficha enxerga a mudança (auditoria do item, pelo mesmo caminho da edição)
	var ev []map[string]any
	c.do("GET", "/v1/produtos/"+a+"/eventos", nil).JSON(&ev)
	if len(ev) < 2 || ev[0]["acao"] != "atualizado" {
		t.Fatalf("a auditoria do item não viu o reajuste: %v", ev)
	}
	// lista de lista de preços mudou (a lista de produtos lê o mesmo dado)
	var page struct{ Items []map[string]any }
	c.do("GET", "/v1/produtos?q=alfa", nil).JSON(&page)
	if len(page.Items) != 1 || page.Items[0]["valor_venda"] != "10.90" {
		t.Fatalf("lista: %v", page.Items)
	}

	// quantos a prévia mostrou: se a lista mudou, 409 sem gravar nada
	r = c.do("POST", "/v1/reajustes-preco", map[string]any{"filtro": todos, "regra": regraReaj("percentual", "5", []string{"preco"}, "nenhum"), "esperado_afetados": 7})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "reajuste_mudou") || precoDoProduto(t, c, a) != "10.90" {
		t.Fatalf("esperado_afetados: %s", r.Body)
	}

	// histórico e detalhe
	var hist struct {
		Total int
		Items []map[string]any
	}
	c.do("GET", "/v1/reajustes-preco", nil).JSON(&hist)
	if hist.Total != 1 || hist.Items[0]["descricao"] != "Teste +10%" || hist.Items[0]["aplicados"].(float64) != 2 || hist.Items[0]["desfeito_em"] != nil {
		t.Fatalf("histórico: %+v", hist)
	}
	var det struct {
		Itens        []map[string]any
		PodeDesfazer bool `json:"pode_desfazer"`
	}
	c.do("GET", "/v1/reajustes-preco/"+res.ID, nil).JSON(&det)
	if len(det.Itens) != 2 || !det.PodeDesfazer || det.Itens[0]["valor_antes"] == det.Itens[0]["valor_depois"] {
		t.Fatalf("detalhe: %+v", det)
	}
	// exportação da prévia
	ex := c.do("POST", "/v1/reajustes-preco/previa/exportar?formato=csv", map[string]any{"filtro": todos, "regra": regraReaj("percentual", "10", []string{"preco"}, "nenhum")})
	expect(t, ex, 200)
	if !strings.Contains(string(ex.Body), "Alfa") || !strings.Contains(string(ex.Body), "Preço novo") {
		t.Fatalf("csv: %s", ex.Body)
	}
}

func TestReajustePrecosDesfazer(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Reajuste Desfazer")
	b := carregarBase(t, c)
	a := criarProdutoReaj(t, c, b, "Alfa", "8,00", "10,00")
	bb := criarProdutoReaj(t, c, b, "Beta", "12,00", "15,00")
	cc := criarProdutoReaj(t, c, b, "Gama", "5,00", "9,00")
	todos := map[string]any{"ids": []string{a, bb, cc}}

	r := c.do("POST", "/v1/reajustes-preco", map[string]any{"filtro": todos, "regra": regraReaj("percentual", "10", []string{"preco", "custo"}, "nenhum")})
	expect(t, r, 201)
	var res resultadoReajusteT
	r.JSON(&res)
	if res.Aplicados != 3 || precoDoProduto(t, c, a) != "11.00" || !decIgual(custoDoProduto(t, c, a), "8.8") {
		t.Fatalf("aplicar: %s", r.Body)
	}

	// Beta é editada depois (nome muda, preço fica o do reajuste): o desfazer não a toca
	var beta map[string]any
	c.do("GET", "/v1/produtos/"+bb, nil).JSON(&beta)
	ed := produto(b, "Beta editada", map[string]any{"codigo": beta["codigo"], "custo": "13,20", "despesas_acessorias": "0",
		"precos": []map[string]any{{"tabela_id": b.tabela, "valor": "16,50"}}, "versao": beta["atualizado_em"]})
	expect(t, c.do("PUT", "/v1/produtos/"+bb, ed), 200)

	r = c.do("POST", "/v1/reajustes-preco/"+res.ID+"/desfazer", nil)
	expect(t, r, 200)
	var d struct {
		Restaurados int
		Pulados     []struct{ Nome, Motivo string }
	}
	r.JSON(&d)
	if d.Restaurados != 2 || len(d.Pulados) != 1 || d.Pulados[0].Nome != "Beta editada" || !strings.Contains(d.Pulados[0].Motivo, "editado depois") {
		t.Fatalf("desfazer: %s", r.Body)
	}
	if precoDoProduto(t, c, a) != "10.00" || !decIgual(custoDoProduto(t, c, a), "8") || precoDoProduto(t, c, cc) != "9.00" {
		t.Fatalf("restaurar: %s %s %s", precoDoProduto(t, c, a), custoDoProduto(t, c, a), precoDoProduto(t, c, cc))
	}
	if precoDoProduto(t, c, bb) != "16.50" || !decIgual(custoDoProduto(t, c, bb), "13.2") {
		t.Fatalf("o item editado depois não pode ser revertido: %s %s", precoDoProduto(t, c, bb), custoDoProduto(t, c, bb))
	}
	// o desfazer grava valor novo pela ficha: o histórico do item tem as duas mudanças e nada foi apagado
	var ev []map[string]any
	c.do("GET", "/v1/produtos/"+a+"/eventos", nil).JSON(&ev)
	if len(ev) < 3 {
		t.Fatalf("auditoria do item: %v", ev)
	}

	// desfazer duas vezes é recusado
	expect(t, c.do("POST", "/v1/reajustes-preco/"+res.ID+"/desfazer", nil), 409)
	if precoDoProduto(t, c, a) != "10.00" {
		t.Fatal("o segundo desfazer mexeu nos preços")
	}
	var hist struct{ Items []map[string]any }
	c.do("GET", "/v1/reajustes-preco", nil).JSON(&hist)
	if hist.Items[0]["desfeito_em"] == nil {
		t.Fatalf("o histórico deveria marcar o desfazer: %v", hist.Items[0])
	}
	// o reajuste continua no histórico (nada apagado)
	expect(t, c.do("GET", "/v1/reajustes-preco/"+res.ID, nil), 200)
}

func TestReajustePrecosGrandeExigeConfirmacaoECusto(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Reajuste Grande")
	b := carregarBase(t, c)
	a := criarProdutoReaj(t, c, b, "Alfa", "8,00", "10,00")
	todos := map[string]any{"ids": []string{a}}

	// percentual acima de 30%: a prévia avisa e aplicar pede a confirmação de uma pessoa
	p := previa(t, c, todos, regraReaj("percentual", "40", []string{"preco"}, "nenhum"))
	if !p.ExigeConfirmacao {
		t.Fatalf("40%% deveria exigir confirmação: %+v", p)
	}
	corpo := map[string]any{"filtro": todos, "regra": regraReaj("percentual", "40", []string{"preco"}, "nenhum")}
	r := c.do("POST", "/v1/reajustes-preco", corpo)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "reajuste_grande") || precoDoProduto(t, c, a) != "10.00" {
		t.Fatalf("sem confirmar: %s", r.Body)
	}
	corpo["confirmar_grande"] = true
	expect(t, c.do("POST", "/v1/reajustes-preco", corpo), 201)
	if precoDoProduto(t, c, a) != "14.00" {
		t.Fatalf("confirmado: %s", precoDoProduto(t, c, a))
	}

	// quem edita produto mas não vê custos: não reajusta custo e não vê custo nem margem na prévia
	sem, _ := usuarioComPerms(t, h, c, "Editor", "editor@nitrous.test", []string{"itens.produtos.ver", "itens.produtos.editar"})
	expect(t, sem.do("POST", "/v1/reajustes-preco/previa", map[string]any{"filtro": todos, "regra": regraReaj("percentual", "5", []string{"custo"}, "nenhum")}), 422)
	p = previa(t, sem, todos, regraReaj("percentual", "5", []string{"preco"}, "nenhum"))
	if p.PodeVerCusto || len(p.Linhas) != 1 || p.Linhas[0].PrecoNovo != "14.70" || p.Linhas[0].CustoAtual != "" || p.Linhas[0].MargemNova != "" {
		t.Fatalf("sem custos.ver: %+v", p)
	}
	// e quem nem edita produto não usa o reajuste
	leitor, _ := usuarioComPerms(t, h, c, "Leitor", "leitor@nitrous.test", []string{"itens.produtos.ver"})
	expect(t, leitor.do("POST", "/v1/reajustes-preco/previa", map[string]any{"filtro": todos, "regra": regraReaj("percentual", "5", []string{"preco"}, "nenhum")}), 403)
	expect(t, leitor.do("GET", "/v1/reajustes-preco", nil), 403)
}

func TestIsolamentoReajustePrecos(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	ca, _ := h.empresa("Reajuste Isolamento A")
	cb, _ := h.empresa("Reajuste Isolamento B")
	ba, bb := carregarBase(t, ca), carregarBase(t, cb)
	pa := criarProdutoReaj(t, ca, ba, "Produto A", "8,00", "10,00")
	pb := criarProdutoReaj(t, cb, bb, "Produto B", "8,00", "10,00")

	r := ca.do("POST", "/v1/reajustes-preco", map[string]any{"filtro": map[string]any{"ids": []string{pa}}, "regra": regraReaj("percentual", "10", []string{"preco"}, "nenhum")})
	expect(t, r, 201)
	idA := r.M()["id"].(string)

	// tabela de outra empresa é recusada, na prévia e na aplicação
	regra := regraReaj("percentual", "10", []string{"preco"}, "nenhum")
	regra["tabela_id"] = ba.tabela
	expect(t, cb.do("POST", "/v1/reajustes-preco/previa", map[string]any{"filtro": map[string]any{}, "regra": regra}), 422)
	expect(t, cb.do("POST", "/v1/reajustes-preco", map[string]any{"filtro": map[string]any{}, "regra": regra}), 422)
	// grupo e fornecedor de outra empresa também
	var g map[string]any
	r = ca.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Grupo A"})
	if r.Status == 201 {
		r.JSON(&g)
		expect(t, cb.do("POST", "/v1/reajustes-preco/previa", map[string]any{"filtro": map[string]any{"grupo_id": g["id"]}, "regra": regraReaj("percentual", "10", []string{"preco"}, "nenhum")}), 422)
	}
	// o produto da A, mesmo pedido pelo id, não entra no reajuste da B
	p := previa(t, cb, map[string]any{"ids": []string{pa}}, regraReaj("percentual", "10", []string{"preco"}, "nenhum"))
	if p.Total != 0 {
		t.Fatalf("a B viu o produto da A: %+v", p)
	}
	if precoDoProduto(t, cb, pb) != "10.00" || precoDoProduto(t, ca, pa) != "11.00" {
		t.Fatal("preços trocados entre empresas")
	}
	// o reajuste da A não existe para a B
	expect(t, cb.do("GET", "/v1/reajustes-preco/"+idA, nil), 404)
	expect(t, cb.do("POST", "/v1/reajustes-preco/"+idA+"/desfazer", nil), 404)
	var hist struct{ Total int }
	cb.do("GET", "/v1/reajustes-preco", nil).JSON(&hist)
	if hist.Total != 0 {
		t.Fatalf("a B viu o histórico da A: %d", hist.Total)
	}

	// RLS: o papel da aplicação, sem empresa, não enxerga linha alguma
	for _, tabela := range []string{"reajustes_preco", "reajustes_preco_itens"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem empresa", tabela, n)
		}
	}
	// FK composta: o item de uma empresa não entra no reajuste de outra
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Reajuste Isolamento B'`).Scan(&tenantB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO reajustes_preco_itens (id, tenant_id, reajuste_id, item_id, campo, valor_antes, valor_depois, versao_depois)
		VALUES (gen_random_uuid(), $1, $2, $3, 'custo', 1, 2, now())`, tenantB, idA, pa) // 'custo': o reajuste da A já tem (item, 'preco'), e a chave única viria antes da FK
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar o reajuste de outra empresa: %v", err)
	}
	// imutável: nada se apaga e os valores não mudam; no cabeçalho só o resumo (uma vez) e o desfazer (uma vez)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE reajustes_preco SET descricao = 'outra' WHERE id = $1`, idA); err == nil {
		t.Fatal("o cabeçalho do reajuste não pode mudar")
	}
	if _, err := h.db.Sys.Exec(ctx, `DELETE FROM reajustes_preco WHERE id = $1`, idA); err == nil {
		t.Fatal("um reajuste não se apaga")
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE reajustes_preco_itens SET valor_depois = 99 WHERE reajuste_id = $1`, idA); err == nil {
		t.Fatal("os valores de um reajuste não mudam")
	}
	if _, err := h.db.Sys.Exec(ctx, `DELETE FROM reajustes_preco_itens WHERE reajuste_id = $1`, idA); err == nil {
		t.Fatal("os itens de um reajuste não se apagam")
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE reajustes_preco SET resumo = '{}' WHERE id = $1`, idA); err == nil {
		t.Fatal("o resumo só se grava uma vez")
	}
}

// MCP: prever é leitura; aplicar sempre espera uma pessoa aprovar (e nada muda até lá).
func TestMCPReajustePrecos(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Reajuste MCP")
	b := carregarBase(t, c)
	a := criarProdutoReaj(t, c, b, "Alfa", "8,00", "10,00")
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	args := map[string]any{"filtro": map[string]any{"ids": []string{a}}, "regra": regraReaj("percentual", "10", []string{"preco"}, "nenhum")}
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "prever_reajuste_precos", Arguments: args})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), "11.00") {
		t.Fatalf("prever: %v %v %s", err, res, textoMCP(res))
	}
	res, err = s.CallTool(ctx, &mcp.CallToolParams{Name: "aplicar_reajuste_precos", Arguments: args})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), "aguardando_aprovacao") {
		t.Fatalf("aplicar deveria esperar aprovação: %v %v %s", err, res, textoMCP(res))
	}
	if precoDoProduto(t, c, a) != "10.00" {
		t.Fatal("o agente alterou o preço sem aprovação")
	}
}

// Desfazer um reajuste que mexeu no custo exige a permissão de custos (a mesma de aplicar).
func TestReajustePrecosDesfazerExigeCustos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Reajuste Desfazer Custo")
	b := carregarBase(t, c)
	a := criarProdutoReaj(t, c, b, "Alfa", "8,00", "10,00")
	r := c.do("POST", "/v1/reajustes-preco", map[string]any{"filtro": map[string]any{"ids": []string{a}}, "regra": regraReaj("percentual", "10", []string{"preco", "custo"}, "nenhum")})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	sem, _ := usuarioComPerms(t, h, c, "Editor", "editor-desfazer@nitrous.test", []string{"itens.produtos.ver", "itens.produtos.editar"})
	expect(t, sem.do("POST", "/v1/reajustes-preco/"+id+"/desfazer", nil), 403)
	if precoDoProduto(t, c, a) != "11.00" {
		t.Fatal("o desfazer recusado mexeu no preço")
	}
	// recusado não conta como desfeito: quem tem a permissão desfaz
	expect(t, c.do("POST", "/v1/reajustes-preco/"+id+"/desfazer", nil), 200)
	if precoDoProduto(t, c, a) != "10.00" {
		t.Fatal("o desfazer não restaurou")
	}
}

// Se nenhum produto foi gravado, o reajuste não deixa um cabeçalho vazio no histórico.
func TestReajustePrecosNadaGravadoNaoFicaNoHistorico(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Reajuste Vazio")
	b := carregarBase(t, c)
	a := criarProdutoReaj(t, c, b, "Alfa", "8,00", "10,00")
	// NCM inválido de legado: a ficha recusa regravar o produto, então o reajuste o pula
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE itens SET ncm = '12' WHERE id = $1`, a); err != nil {
		t.Fatal(err)
	}
	r := c.do("POST", "/v1/reajustes-preco", map[string]any{"filtro": map[string]any{"ids": []string{a}}, "regra": regraReaj("percentual", "10", []string{"preco"}, "nenhum")})
	expect(t, r, 409)
	var hist struct{ Total int }
	c.do("GET", "/v1/reajustes-preco", nil).JSON(&hist)
	if hist.Total != 0 || precoDoProduto(t, c, a) != "10.00" {
		t.Fatalf("reajuste vazio no histórico: %d", hist.Total)
	}
}

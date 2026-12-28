package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// FOR-01: preço do fornecedor com vigência, desconto e histórico; melhor preço vigente na sugestão de reposição.
// Cenário (montarRepos): o Detergente tem a Limpa Tudo como fornecedora (preço 3,50, prazo 4, pedido mínimo 24); a Espumil, que vem
// antes na ordem alfabética, é a «padrão» quando as duas têm preço.

func precosForn(t *testing.T, c *client, item string) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/produtos/"+item+"/precos-fornecedor", nil)
	expect(t, r, 200)
	return r.M()
}

func linhaForn(t *testing.T, m map[string]any, forn string) map[string]any {
	t.Helper()
	for _, f := range m["fornecedores"].([]any) {
		if x := f.(map[string]any); x["fornecedor_id"] == forn {
			return x
		}
	}
	t.Fatalf("fornecedor %s não está na lista: %v", forn, m["fornecedores"])
	return nil
}

func definirPreco(t *testing.T, c *client, item, forn string, corpo map[string]any, status int) resp {
	t.Helper()
	r := c.do("PUT", "/v1/produtos/"+item+"/precos-fornecedor/"+forn, corpo)
	expect(t, r, status)
	return r
}

func TestFor01VigenciaDescontoEHistorico(t *testing.T) {
	h := setup(t)
	s := montarRepos(t, h, "For01 Historico")
	c := s.c

	// o preço salvo pela ficha do produto (OE-12) já abriu o histórico: origem manual, sem valor antigo
	m := precosForn(t, c, s.det)
	hist := m["historico"].([]any)
	if m["ver_precos"] != true || len(hist) != 1 || hist[0].(map[string]any)["origem"] != "manual" || hist[0].(map[string]any)["preco_novo"] != "3.5000" || hist[0].(map[string]any)["preco_antigo"] != nil {
		t.Fatalf("histórico inicial: %v", m)
	}
	l := linhaForn(t, m, s.fornB)
	if l["situacao"] != "vigente" || l["preco_liquido"] != "3.5000" || l["melhor"] != false || l["qtd_minima"] != "24" {
		t.Fatalf("linha inicial (sem quantidade vale 1, abaixo do mínimo de 24: não é o melhor): %v", l)
	}
	// na quantidade sugerida (28 ≥ 24) ela é o melhor preço
	var q map[string]any
	r := c.do("GET", "/v1/produtos/"+s.det+"/precos-fornecedor?quantidade=28", nil)
	expect(t, r, 200)
	q = r.M()
	if linhaForn(t, q, s.fornB)["melhor"] != true {
		t.Fatalf("linha inicial na quantidade sugerida: %v", q)
	}

	// desconto de 10%: o líquido cai e o histórico ganha uma linha
	m = definirPreco(t, c, s.det, s.fornB, map[string]any{"preco": "3,50", "desconto_pct": "10"}, 200).M()
	if l = linhaForn(t, m, s.fornB); l["preco"] != "3.5000" || l["desconto_pct"] != "10.00" || l["preco_liquido"] != "3.1500" || l["qtd_minima"] != "24" {
		t.Fatalf("desconto: %v", l)
	}
	if len(m["historico"].([]any)) != 2 {
		t.Fatalf("o desconto entra no histórico: %v", m["historico"])
	}
	// o mesmo valor de novo não duplica o histórico
	m = definirPreco(t, c, s.det, s.fornB, map[string]any{"preco": "3,50", "desconto_pct": "10"}, 200).M()
	if len(m["historico"].([]any)) != 2 {
		t.Fatalf("valor igual duplicou o histórico: %v", m["historico"])
	}
	// preço novo: antigo e novo guardados, com o usuário
	m = definirPreco(t, c, s.det, s.fornB, map[string]any{"preco": "4,00", "desconto_pct": "10"}, 200).M()
	ult := m["historico"].([]any)[0].(map[string]any)
	if len(m["historico"].([]any)) != 3 || ult["preco_antigo"] != "3.5000" || ult["preco_novo"] != "4.0000" || ult["origem"] != "manual" || ult["usuario"] == "" {
		t.Fatalf("mudança de preço: %v", m["historico"])
	}
	// salvar a ficha do produto com outro preço também grava o histórico; salvar sem mudar não
	ficha := func(preco string) {
		t.Helper()
		expect(t, c.do("PUT", "/v1/produtos/"+s.det, produto(s.b, "Detergente", map[string]any{"fornecedores": []map[string]any{{"fornecedor_id": s.fornB, "preco": preco}},
			"lojas": []map[string]any{{"loja_id": s.b.loja, "minimo": "6", "maximo": "30", "atual": "2"}}})), 200)
	}
	ficha("4,50")
	if n := len(precosForn(t, c, s.det)["historico"].([]any)); n != 4 {
		t.Fatalf("a ficha mudou o preço: %d linhas no histórico", n)
	}
	ficha("4,50")
	if n := len(precosForn(t, c, s.det)["historico"].([]any)); n != 4 {
		t.Fatalf("a ficha sem mudança duplicou o histórico: %d", n)
	}

	// validações
	definirPreco(t, c, s.det, s.fornB, map[string]any{"preco": "-1"}, 422)
	definirPreco(t, c, s.det, s.fornB, map[string]any{"preco": "3", "desconto_pct": "101"}, 422)
	definirPreco(t, c, s.det, s.fornB, map[string]any{"preco": "3", "valido_de": "2026-12-10", "valido_ate": "2026-12-01"}, 422)
	definirPreco(t, c, s.det, s.fornB, map[string]any{"preco": "3", "valido_de": "10/12/2026"}, 422)
	definirPreco(t, c, s.det, s.forn, map[string]any{"preco": "3"}, 200) // fornecedor novo no produto: a ligação nasce
	definirPreco(t, c, s.det, s.det, map[string]any{"preco": "3"}, 404)  // o id de um produto não é fornecedor
}

func TestFor01MelhorPrecoNaReposicao(t *testing.T) {
	h := setup(t)
	s := montarRepos(t, h, "For01 Reposicao")
	c := s.c
	det := func() (map[string]any, map[string]any) { // o grupo e a linha do detergente
		sug := s.sugestao(t, "")
		for _, g := range sug["grupos"].([]any) {
			for _, i := range g.(map[string]any)["itens"].([]any) {
				if i.(map[string]any)["nome"] == "Detergente" {
					return g.(map[string]any), i.(map[string]any)
				}
			}
		}
		t.Fatalf("detergente fora da sugestão: %v", sug)
		return nil, nil
	}
	// o «Melhor» da ficha tem de ser o mesmo da sugestão (mesmo padrão, mesma quantidade)
	melhorDaFicha := func() string {
		r := c.do("GET", "/v1/produtos/"+s.det+"/precos-fornecedor?quantidade=28", nil)
		expect(t, r, 200)
		for _, f := range r.M()["fornecedores"].([]any) {
			if x := f.(map[string]any); x["melhor"] == true {
				return x["fornecedor_id"].(string)
			}
		}
		return ""
	}
	// sem vigência nem desconto: como antes (Limpa Tudo, 3,50, a quantidade mínima 24 respeitada)
	g, d := det()
	if g["fornecedor_nome"] != "Limpa Tudo LTDA" || d["custo_unit"] != "3.50" || d["sugerida"] != "28" {
		t.Fatalf("comportamento de hoje: %v %v", g, d)
	}
	if !strings.Contains(d["fornecedor_motivo"].(string), "Melhor preço vigente") {
		t.Fatalf("motivo da escolha: %v", d)
	}

	// regra 11: a Espumil (primeira por nome, logo o padrão) tem 4,00 e a Limpa Tudo é mais barata (3,50), mas sem vigência nem desconto
	// preenchidos o padrão fica como hoje
	definirPreco(t, c, s.det, s.forn, map[string]any{"preco": "4,00"}, 200)
	if g, d = det(); g["fornecedor_nome"] != "Espumil LTDA" || d["custo_unit"] != "4.00" {
		t.Fatalf("sem dados o padrão fica: %v %v", g, d)
	}
	if melhorDaFicha() != s.forn {
		t.Fatal("a ficha tem de apontar o mesmo padrão")
	}
	// desconto de 10% na Limpa Tudo (líquido 3,15): linha com dados e menor líquido passa a ser a escolhida
	limpa := func(extra map[string]any) {
		corpo := map[string]any{"preco": "3,50", "desconto_pct": "10", "qtd_minima": "24"}
		for k, v := range extra {
			corpo[k] = v
		}
		definirPreco(t, c, s.det, s.fornB, corpo, 200)
	}
	limpa(nil)
	g, d = det()
	if g["fornecedor_nome"] != "Limpa Tudo LTDA" || d["custo_unit"] != "3.15" || !strings.Contains(d["fornecedor_motivo"].(string), "R$ 3,15") || !strings.Contains(d["fornecedor_motivo"].(string), "padrão: Espumil") {
		t.Fatalf("melhor preço: %v %v", g, d)
	}
	if melhorDaFicha() != s.fornB {
		t.Fatal("a ficha tem de apontar o mesmo melhor preço da sugestão")
	}
	// a quantidade mínima de pedido da Limpa Tudo (40) não cabe nos 28 sugeridos: ela não concorre
	limpa(map[string]any{"qtd_minima": "40"})
	if g, d = det(); g["fornecedor_nome"] != "Espumil LTDA" || d["custo_unit"] != "4.00" {
		t.Fatalf("quantidade mínima: %v %v", g, d)
	}
	// vigência vencida ou que ainda não começou: o preço não é escolhido
	for _, v := range []map[string]any{{"valido_ate": "2020-01-01"}, {"valido_de": "2099-01-01"}} {
		m := definirPreco(t, c, s.det, s.fornB, mergeMap(map[string]any{"preco": "3,50", "desconto_pct": "10", "qtd_minima": "24"}, v), 200).M()
		if sit := linhaForn(t, m, s.fornB)["situacao"]; sit != "vencido" && sit != "futuro" {
			t.Fatalf("situação da vigência: %v", sit)
		}
		if g, d = det(); g["fornecedor_nome"] != "Espumil LTDA" || d["custo_unit"] != "4.00" {
			t.Fatalf("preço fora da vigência foi escolhido (%v): %v %v", v, g, d)
		}
	}
	// vigente hoje (período que cobre o dia): volta a ganhar
	limpa(map[string]any{"valido_de": "2020-01-01", "valido_ate": "2099-12-31"})
	if g, _ = det(); g["fornecedor_nome"] != "Limpa Tudo LTDA" {
		t.Fatalf("vigente: %v", g)
	}
	// empate no líquido (4,00 dos dois): cai no fornecedor padrão
	limpa(map[string]any{"preco": "4,00", "desconto_pct": "", "valido_de": "2020-01-01"})
	if g, d = det(); g["fornecedor_nome"] != "Espumil LTDA" || d["custo_unit"] != "4.00" {
		t.Fatalf("empate cai no padrão: %v %v", g, d)
	}
	// o filtro por fornecedor vale para o fornecedor escolhido
	f := s.sugestao(t, "?fornecedor_id="+s.fornB)
	for _, gr := range f["grupos"].([]any) {
		for _, i := range gr.(map[string]any)["itens"].([]any) {
			if i.(map[string]any)["nome"] == "Detergente" {
				t.Fatalf("o detergente é da Espumil no empate: %v", f)
			}
		}
	}
}

func mergeMap(a, b map[string]any) map[string]any {
	for k, v := range b {
		a[k] = v
	}
	return a
}

func TestFor01SemPermissaoDeCustoOPrecoVemVazio(t *testing.T) {
	h := setup(t)
	s := montarRepos(t, h, "For01 SemCusto")
	c := s.c
	semCusto := usuarioComLojas(t, h, c, "Leitor sem custo", []string{"itens.produtos.ver", "estoque.compras.ver"}, []string{s.b.loja})
	m := precosForn(t, semCusto, s.det)
	l := linhaForn(t, m, s.fornB)
	if m["ver_precos"] != false || l["preco"] != nil || l["preco_liquido"] != nil || len(m["historico"].([]any)) != 0 || l["melhor"] != false {
		t.Fatalf("preço vazou: %v", m)
	}
	// escrever também exige a permissão de editar o produto
	expect(t, semCusto.do("PUT", "/v1/produtos/"+s.det+"/precos-fornecedor/"+s.fornB, map[string]any{"preco": "1"}), 403)
	if linhaForn(t, precosForn(t, c, s.det), s.fornB)["preco"] != "3.5000" {
		t.Fatal("o preço não pode ter mudado")
	}
	// quem edita o produto vê e grava o preço pela guarda do cadastro do item (custos.ver|itens.produtos.editar), como na ficha
	editor := usuarioComLojas(t, h, c, "Editor do produto", []string{"itens.produtos.ver", "itens.produtos.editar"}, []string{s.b.loja})
	expect(t, editor.do("PUT", "/v1/produtos/"+s.det+"/precos-fornecedor/"+s.fornB, map[string]any{"preco": "1"}), 200)
	// a reposição sem custo não mostra o motivo (traz preço)
	r := semCusto.do("GET", "/v1/estoque/reposicao", nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "Melhor preço vigente") {
		t.Fatalf("motivo com preço vazou: %s", r.Body)
	}
}

func TestFor01XMLAtualizaPrecoEIsolamento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("For01 XML")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Espumil")
	r := c.do("POST", "/v1/produtos", produto(b, "Esponja multiuso fardo c/60", nil))
	expect(t, r, 201)
	esp := r.M()["id"].(string)

	r = c.upload("/v1/compras/xml", "nota.xml", []byte(nfeTeste))
	expect(t, r, 200)
	x := r.M()
	compra := map[string]any{
		"fornecedor_id": forn, "data_emissao": x["data_emissao"], "nfe_numero": x["nfe_numero"], "nfe_chave": x["nfe_chave"],
		"comprovante_xml": x["comprovante_xml"], "itens": []map[string]any{{"item_id": esp, "quantidade": "2", "custo_unit": "25"}},
	}
	// compra digitada à mão (sem XML) não mexe no preço do fornecedor: o gancho da compra manual fica para depois
	manual := map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05", "itens": []map[string]any{{"item_id": esp, "quantidade": "1", "custo_unit": "9"}}}
	expect(t, c.do("POST", "/v1/compras-produtos", manual), 201)
	if l := linhaForn(t, precosForn(t, c, esp), forn); l["preco"] != nil || l["situacao"] != "sem_preco" {
		t.Fatalf("compra manual não grava preço: %v", l)
	}
	// o preço combinado tinha vigência até 2020: o XML grava o preço novo e tira o fim vencido, para ele valer
	definirPreco(t, c, esp, forn, map[string]any{"preco": "30", "valido_ate": "2020-01-01"}, 200)
	expect(t, c.do("POST", "/v1/compras-produtos", compra), 201)
	m := precosForn(t, c, esp)
	hist := m["historico"].([]any)
	l := linhaForn(t, m, forn)
	if l["preco"] != "25.0000" || l["situacao"] != "vigente" || l["valido_ate"] != nil || len(hist) != 2 || hist[0].(map[string]any)["origem"] != "xml" || hist[0].(map[string]any)["preco_novo"] != "25.0000" || hist[0].(map[string]any)["preco_antigo"] != "30.0000" {
		t.Fatalf("XML de entrada atualiza o preço: %v", m)
	}

	// isolamento: outra empresa não vê o produto nem escreve nele
	cb, _ := h.empresa("For01 Outra")
	expect(t, cb.do("GET", "/v1/produtos/"+esp+"/precos-fornecedor", nil), 404)
	expect(t, cb.do("PUT", "/v1/produtos/"+esp+"/precos-fornecedor/"+forn, map[string]any{"preco": "1"}), 404)
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM item_fornecedor_precos`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS: %d linhas sem tenant (%v)", n, err)
	}
}

func TestFor01MCP(t *testing.T) {
	h := setup(t)
	s := montarRepos(t, h, "For01 MCP")
	c := s.c
	ses := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()

	res, err := ses.CallTool(ctx, &mcp.CallToolParams{Name: "definir_preco_fornecedor_item", Arguments: map[string]any{
		"produto_id": s.det, "fornecedor_id": s.forn, "preco": "3,00", "desconto_pct": "5", "valido_de": "2020-01-01"}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"preco_liquido":"2.8500"`) {
		t.Fatalf("definir_preco_fornecedor_item: %v %+v", err, res)
	}
	res, _ = ses.CallTool(ctx, &mcp.CallToolParams{Name: "listar_precos_fornecedor_item", Arguments: map[string]any{"produto_id": s.det}})
	if res.IsError || !strings.Contains(textoMCP(res), `"origem":"manual"`) || !strings.Contains(textoMCP(res), `"situacao":"vigente"`) {
		t.Fatalf("listar_precos_fornecedor_item: %s", textoMCP(res))
	}
	res, _ = ses.CallTool(ctx, &mcp.CallToolParams{Name: "melhor_preco_fornecedor_item", Arguments: map[string]any{"produto_id": s.det, "quantidade": "30"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"fornecedor_id":"`+s.forn+`"`) || !strings.Contains(textoMCP(res), `"melhor":true`) {
		t.Fatalf("melhor_preco_fornecedor_item: %s", textoMCP(res))
	}
	res, _ = ses.CallTool(ctx, &mcp.CallToolParams{Name: "definir_preco_fornecedor_item", Arguments: map[string]any{"produto_id": s.det, "fornecedor_id": s.forn, "preco": "3", "desconto_pct": "200"}})
	if !res.IsError {
		t.Fatal("a validação do desconto deveria chegar ao agente")
	}
}

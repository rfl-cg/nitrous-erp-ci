package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/br"
)

// OE-12: sugestão de compra. Cenário da empresa:
//
//	Esponja (A)        mínimo 10, máximo 50, saldo 4           → abaixo do mínimo, 46 (fornecedor cadastrado: Espumil, sem preço)
//	Detergente (B)     mínimo 6,  máximo 30, saldo 2           → 28, preço 3,50, prazo 4, mínimo de pedido 24 (Limpa Tudo)
//	Sem dono           mínimo 3,  máximo 10, saldo 0           → 10, sem fornecedor
//	Palha de aço (B)   mínimo 5, sem máximo, saldo 10 + 5 comprados da Limpa Tudo a 6,00 (a última compra manda: A e B cadastrados);
//	                   60 saídas e 6 devoluções de venda nos últimos 30 dias → média 1,8/dia; prazo 7 + 3 de folga = consumo 18;
//	                   ponto de pedido 18; saldo 15 → alvo 36, sugere 21.
type cenarioRepos struct {
	cenarioDevCompra
	fornB, esp, det, semDono, palha string
}

func montarRepos(t *testing.T, h *harness, nome string) cenarioRepos {
	t.Helper()
	x := montarDevCompra(t, h, nome)
	c := x.c
	fornB := fornecedor(t, c, "11222333000181", "Limpa Tudo")
	loja := func(min, max, atual string) []map[string]any {
		return []map[string]any{{"loja_id": x.b.loja, "minimo": min, "maximo": max, "atual": atual}}
	}
	novo := func(nome string, extra map[string]any) string {
		r := c.do("POST", "/v1/produtos", produto(x.b, nome, extra))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	s := cenarioRepos{cenarioDevCompra: x, fornB: fornB}
	s.esp = novo("Esponja dupla", map[string]any{"lojas": loja("10", "50", "4"), "fornecedores": []map[string]any{{"fornecedor_id": x.forn}}})
	s.det = novo("Detergente", map[string]any{"lojas": loja("6", "30", "2"),
		"fornecedores": []map[string]any{{"fornecedor_id": fornB, "prazo_dias": 4, "preco": "3,50", "qtd_minima": "24"}}})
	s.semDono = novo("Sem dono", map[string]any{"lojas": loja("3", "10", "0")})
	s.palha = novo("Palha de aço", map[string]any{"lojas": loja("5", "0", "10"), "fornecedores": []map[string]any{{"fornecedor_id": x.forn}, {"fornecedor_id": fornB}}})
	// a última compra da palha é da Limpa Tudo (e confirmada: entra 5 e o saldo vai a 15)
	r := c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": fornB, "data_emissao": "2026-11-10", "situacao_id": x.confirm,
		"itens": []map[string]any{{"item_id": s.palha, "quantidade": "5", "custo_unit": "6,00"}}})
	expect(t, r, 201)
	s.vendas(t, h, s.palha, "saida", "venda", "60", 5)
	s.vendas(t, h, s.palha, "entrada", "devolucao", "6", 3)
	s.vendas(t, h, s.palha, "saida", "venda", "100", 60) // fora da janela de 30 dias
	return s
}

// vendas grava um movimento de venda (ou devolução) de n dias atrás: o histórico que a média lê.
func (s cenarioRepos) vendas(t *testing.T, h *harness, item, tipo, origem, qtd string, dias int) {
	t.Helper()
	_, err := h.db.Sys.Exec(context.Background(), `INSERT INTO estoque_movimentos (id, tenant_id, loja_id, item_id, tipo, quantidade, saldo_apos, custo_unit, origem, created_at)
		SELECT gen_random_uuid(), tenant_id, id, $1, $2, $3::numeric, 0, 0, $4, now() - make_interval(days => $5) FROM lojas WHERE id = $6`, item, tipo, qtd, origem, dias, s.b.loja)
	if err != nil {
		t.Fatal(err)
	}
}

func (s cenarioRepos) sugestao(t *testing.T, q string) map[string]any {
	t.Helper()
	r := s.c.do("GET", "/v1/estoque/reposicao"+q, nil)
	expect(t, r, 200)
	return r.M()
}

func grupoDe(t *testing.T, sug map[string]any, nome string) map[string]any {
	t.Helper()
	for _, g := range sug["grupos"].([]any) {
		m := g.(map[string]any)
		if m["fornecedor_nome"] == nome {
			return m
		}
	}
	t.Fatalf("grupo %q não encontrado: %v", nome, sug["grupos"])
	return nil
}

func itemDe(t *testing.T, g map[string]any, nome string) map[string]any {
	t.Helper()
	for _, i := range g["itens"].([]any) {
		m := i.(map[string]any)
		if m["nome"] == nome {
			return m
		}
	}
	t.Fatalf("item %q não está no grupo: %v", nome, g)
	return nil
}

func TestSugestaoReposicao(t *testing.T) {
	h := setup(t)
	s := montarRepos(t, h, "Repos Sugestao")
	sug := s.sugestao(t, "")
	if sug["total_itens"].(float64) != 4 || sug["total"] != "784.00" || sug["dias_media"].(float64) != 30 || sug["dias_seguranca"].(float64) != 3 || sug["prazo_padrao"].(float64) != 7 {
		t.Fatalf("resumo: %v", sug)
	}
	grupos := sug["grupos"].([]any)
	if len(grupos) != 3 || grupos[0].(map[string]any)["fornecedor_nome"] != "Espumil LTDA" || grupos[1].(map[string]any)["fornecedor_nome"] != "Limpa Tudo LTDA" || grupos[2].(map[string]any)["fornecedor_id"] != nil {
		t.Fatalf("grupos por fornecedor (sem fornecedor por último): %v", grupos)
	}
	// a esponja: abaixo do mínimo, até o máximo, custo do produto (sem preço do fornecedor nem compra)
	e := itemDe(t, grupoDe(t, sug, "Espumil LTDA"), "Esponja dupla")
	if e["sugerida"] != "46" || e["motivo"] != "abaixo_do_minimo" || e["custo_unit"] != "10.00" || e["valor"] != "460.00" || e["disponivel"] != "4" || e["a_chegar"] != "0" {
		t.Fatalf("esponja: %v", e)
	}
	// o detergente: preço e prazo do fornecedor, quantidade mínima de pedido (28 ≥ 24)
	gB := grupoDe(t, sug, "Limpa Tudo LTDA")
	d := itemDe(t, gB, "Detergente")
	if d["sugerida"] != "28" || d["custo_unit"] != "3.50" || d["valor"] != "98.00" || d["motivo"] != "abaixo_do_minimo" {
		t.Fatalf("detergente: %v", d)
	}
	// a palha: fornecedor da última compra, custo da última compra, média líquida de devoluções
	p := itemDe(t, gB, "Palha de aço")
	if p["sugerida"] != "21" || p["media_diaria"] != "1.8" || p["ponto_pedido"] != "18" || p["alvo"] != "36" || p["custo_unit"] != "6.00" || p["valor"] != "126.00" || p["motivo"] != "previsao" {
		t.Fatalf("palha: %v", p)
	}
	if p["dias_cobertura"] == nil || gB["total"] != "224.00" {
		t.Fatalf("cobertura/total do grupo: %v", gB)
	}
	// sem fornecedor
	sf := grupoDe(t, sug, "")
	if sf["fornecedor_id"] != nil || itemDe(t, sf, "Sem dono")["sugerida"] != "10" || sf["total"] != "100.00" {
		t.Fatalf("sem fornecedor: %v", sf)
	}

	// filtro por fornecedor e parâmetros
	f := s.sugestao(t, "?fornecedor_id="+s.fornB)
	if f["total_itens"].(float64) != 2 || len(f["grupos"].([]any)) != 1 {
		t.Fatalf("filtro por fornecedor: %v", f)
	}
	// folga zero e prazo padrão 5: o consumo da palha cai para 1,8 × 5 = 9, abaixo do saldo 15; ela deixa de ser sugerida
	z := s.sugestao(t, "?dias_seguranca=0&prazo_padrao=5")
	if z["total_itens"].(float64) != 3 || z["dias_seguranca"].(float64) != 0 || z["prazo_padrao"].(float64) != 5 {
		t.Fatalf("parâmetros da sugestão: %v", z)
	}
}

// Compra aberta entra no disponível; cancelada deixa de contar; o recebimento parcial segue contando o que falta.
func TestSugestaoIgnoraCompraAberta(t *testing.T) {
	h := setup(t)
	s := montarRepos(t, h, "Repos Aberta")
	c := s.c
	compra := c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": s.forn, "data_emissao": "2026-11-11", "situacao_id": s.emAberto,
		"itens": []map[string]any{{"item_id": s.esp, "quantidade": "46", "custo_unit": "9,00"}}})
	expect(t, compra, 201)
	id := compra.M()["id"].(string)
	sug := s.sugestao(t, "")
	if sug["total_itens"].(float64) != 3 {
		t.Fatalf("a esponja já está pedida: %v", sug)
	}
	// o recebimento parcial não muda o disponível (o que chegou sai do «a chegar» e entra no saldo)
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"itens": []map[string]any{{"ordem": 1, "quantidade": "6"}}}), 201)
	if s.sugestao(t, "")["total_itens"].(float64) != 3 {
		t.Fatal("recebimento parcial: o disponível segue o mesmo")
	}
	// compra cancelada deixa de contar como a caminho; com mercadoria recebida, o cancelamento pede o estorno antes (o estoque ficaria)
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	cancelar := map[string]any{"situacao_id": sits[3]["id"]}
	r := c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", cancelar)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "estorne os recebimentos") || saldo(t, c, s.b.loja, s.esp) != "10" {
		t.Fatalf("cancelar com recebimento: %s (saldo %s)", r.Body, saldo(t, c, s.b.loja, s.esp))
	}
	var recs []map[string]any
	c.do("GET", "/v1/compras-produtos/"+id+"/recebimentos", nil).JSON(&recs)
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos/"+recs[0]["id"].(string)+"/estornar", nil), 200)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", cancelar), 200) // cancelada
	// a esponja volta à sugestão (saldo 4, nada a caminho) e a compra cancelada não dá o custo: vale o do produto (10,00), não o 9,00 dela
	sug = s.sugestao(t, "")
	e := itemDe(t, grupoDe(t, sug, "Espumil LTDA"), "Esponja dupla")
	if sug["total_itens"].(float64) != 4 || e["sugerida"] != "46" || e["a_chegar"] != "0" || e["custo_unit"] != "10.00" {
		t.Fatalf("esponja de novo: %v", e)
	}
}

// O custo estimado pela última compra vem líquido do desconto do cabeçalho (como na devolução ao fornecedor).
func TestSugestaoCustoDaUltimaCompraLiquidoDoDesconto(t *testing.T) {
	h := setup(t)
	s := montarRepos(t, h, "Repos Custo Desc")
	// 2 esponjas a 9,00 = 18,00, com 10% de desconto no cabeçalho: custo líquido 8,10 por unidade
	r := s.c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": s.forn, "data_emissao": "2026-11-11", "situacao_id": s.emAberto,
		"desconto": "10", "desconto_tipo": "percentual",
		"itens": []map[string]any{{"item_id": s.esp, "quantidade": "2", "custo_unit": "9,00"}}})
	expect(t, r, 201)
	e := itemDe(t, grupoDe(t, s.sugestao(t, ""), "Espumil LTDA"), "Esponja dupla")
	if e["custo_unit"] != "8.10" || e["sugerida"] != "44" { // 4 no saldo + 2 a caminho; até 50
		t.Fatalf("custo líquido do desconto: %v", e)
	}
}

// Duas gerações ao mesmo tempo para a loja não criam rascunhos repetidos.
func TestGerarComprasReposicaoSimultaneo(t *testing.T) {
	h := setup(t)
	s := montarRepos(t, h, "Repos Simultaneo")
	codigos := make(chan int, 6)
	for i := 0; i < 6; i++ {
		go func() { codigos <- s.c.do("POST", "/v1/estoque/reposicao/compras", map[string]any{}).Status }()
	}
	criadas := 0
	for i := 0; i < 6; i++ {
		switch st := <-codigos; st {
		case 201:
			criadas++
		case 409:
		default:
			t.Fatalf("status inesperado: %d", st)
		}
	}
	if criadas != 1 {
		t.Fatalf("só uma geração cria os rascunhos: %d", criadas)
	}
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM compras c JOIN tenants t ON t.id = c.tenant_id WHERE t.nome = 'Repos Simultaneo' AND c.observacoes_internas LIKE '%reposição%'`).Scan(&n)
	if n != 2 {
		t.Fatalf("compras de reposição: %d (esperava 2, uma por fornecedor)", n)
	}
}

func TestGerarComprasReposicao(t *testing.T) {
	h := setup(t)
	s := montarRepos(t, h, "Repos Gerar")
	c := s.c
	saldoEsp := saldo(t, c, s.b.loja, s.esp)

	// situação que lança estoque: recusada
	expect(t, c.do("POST", "/v1/estoque/reposicao/compras", map[string]any{"situacao_id": s.confirm}), 422)
	// item que não está na sugestão
	expect(t, c.do("POST", "/v1/estoque/reposicao/compras", map[string]any{"itens": []map[string]any{{"item_id": "00000000-0000-0000-0000-000000000000"}}}), 422)
	// produto sem fornecedor: informar o fornecedor
	expect(t, c.do("POST", "/v1/estoque/reposicao/compras", map[string]any{"itens": []map[string]any{{"item_id": s.semDono}}}), 422)

	r := c.do("POST", "/v1/estoque/reposicao/compras", map[string]any{})
	expect(t, r, 201)
	g := r.M()
	compras := g["compras"].([]any)
	if len(compras) != 2 || g["situacao"] != "Em aberto" || len(g["ignorados"].([]any)) != 1 || g["ignorados"].([]any)[0] != "Sem dono" {
		t.Fatalf("compras geradas: %s", r.Body)
	}
	porForn := map[string]map[string]any{}
	for _, x := range compras {
		m := x.(map[string]any)
		porForn[m["fornecedor_nome"].(string)] = m
	}
	if porForn["Espumil LTDA"]["total"] != "460.00" || porForn["Espumil LTDA"]["itens"].(float64) != 1 || porForn["Limpa Tudo LTDA"]["total"] != "224.00" || porForn["Limpa Tudo LTDA"]["itens"].(float64) != 2 {
		t.Fatalf("totais das compras: %v", porForn)
	}
	// é uma compra de verdade: rascunho, sem estoque nem financeiro, com as linhas e a marca
	cp := verCompra(t, c, porForn["Limpa Tudo LTDA"]["id"].(string))
	sit := cp["situacao"].(map[string]any)
	if sit["nome"] != "Em aberto" || cp["estoque_lancado"] != false || cp["fornecedor_nome"] != "Limpa Tudo LTDA" || len(cp["itens"].([]any)) != 2 ||
		!strings.Contains(cp["observacoes_internas"].(string), "reposição") || cp["recebimento"] != "pendente" {
		t.Fatalf("compra gerada: %v", cp)
	}
	var qtds []string
	for _, i := range cp["itens"].([]any) {
		qtds = append(qtds, i.(map[string]any)["nome"].(string)+"="+i.(map[string]any)["quantidade"].(string))
	}
	if strings.Join(qtds, ",") != "Detergente=28,Palha de aço=21" {
		t.Fatalf("quantidades: %v", qtds)
	}
	if saldo(t, c, s.b.loja, s.esp) != saldoEsp || len(contasDaOrigem(t, c, "pagar", "compra", porForn["Espumil LTDA"]["id"].(string))) != 0 {
		t.Fatal("rascunho não mexe no estoque nem no financeiro")
	}
	// já está tudo a caminho: a sugestão só tem o que não tem fornecedor, e gerar de novo não faz nada
	sug := s.sugestao(t, "")
	if sug["total_itens"].(float64) != 1 {
		t.Fatalf("depois de gerar: %v", sug)
	}
	expect(t, c.do("POST", "/v1/estoque/reposicao/compras", map[string]any{}), 409)

	// o que falta de fornecedor se resolve na própria chamada, com quantidade própria
	r = c.do("POST", "/v1/estoque/reposicao/compras", map[string]any{"itens": []map[string]any{{"item_id": s.semDono, "fornecedor_id": s.forn, "quantidade": "12"}}})
	expect(t, r, 201)
	m := r.M()["compras"].([]any)[0].(map[string]any)
	if m["fornecedor_nome"] != "Espumil LTDA" || m["total"] != "120.00" { // 12 × custo do produto 10,00
		t.Fatalf("compra do item sem fornecedor: %v", m)
	}
	// compras de hoje fechadas: recusa e nada é gerado
	h2 := montarRepos(t, h, "Repos Gerar Fechada")
	fecharArea(t, h2.c, "compras", br.Hoje())
	r = h2.c.do("POST", "/v1/estoque/reposicao/compras", map[string]any{})
	expect(t, r, 409)
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM compras c JOIN tenants t ON t.id = c.tenant_id WHERE t.nome = 'Repos Gerar Fechada' AND c.observacoes_internas LIKE '%reposição%'`).Scan(&n)
	if n != 0 {
		t.Fatalf("compras geradas mesmo recusadas: %d", n)
	}
}

func TestIsolamentoReposicao(t *testing.T) {
	h := setup(t)
	s := montarRepos(t, h, "Repos Iso A")
	bc, _ := h.empresa("Repos Iso B")
	if s.sugestao(t, "")["total_itens"].(float64) != 4 {
		t.Fatal("a empresa A tem sugestão")
	}
	r := bc.do("GET", "/v1/estoque/reposicao", nil)
	expect(t, r, 200)
	if r.M()["total_itens"].(float64) != 0 || len(r.M()["grupos"].([]any)) != 0 {
		t.Fatalf("a empresa B não vê produtos da A: %s", r.Body)
	}
	expect(t, bc.do("POST", "/v1/estoque/reposicao/compras", map[string]any{}), 409)
	expect(t, bc.do("POST", "/v1/estoque/reposicao/compras", map[string]any{"itens": []map[string]any{{"item_id": s.esp}}}), 422)
	// loja de outra empresa: não existe
	if r := bc.do("GET", "/v1/estoque/reposicao?loja_id="+s.b.loja, nil); r.Status == 200 {
		t.Fatalf("loja de outra empresa não pode ser lida: %s", r.Body)
	}
}

// Preço, prazo e quantidade mínima do fornecedor do produto sobrevivem a salvar o produto sem informá-los.
func TestFornecedorDoProdutoGuardaPrecoPrazoEMinimo(t *testing.T) {
	h := setup(t)
	s := montarRepos(t, h, "Repos Forn Item")
	c := s.c
	forn := func() map[string]any {
		var p map[string]any
		c.do("GET", "/v1/produtos/"+s.det, nil).JSON(&p)
		return p["fornecedores"].([]any)[0].(map[string]any)
	}
	f := forn()
	if f["prazo_dias"].(float64) != 4 || f["preco"] != "3.5000" || f["qtd_minima"] != "24.000" {
		t.Fatalf("fornecedor do produto: %v", f)
	}
	// salvar sem os campos: nada se perde
	r := c.do("PUT", "/v1/produtos/"+s.det, produto(s.b, "Detergente", map[string]any{"fornecedores": []map[string]any{{"fornecedor_id": s.fornB, "codigo_no_fornecedor": "DET-1"}}}))
	expect(t, r, 200)
	f = forn()
	if f["prazo_dias"].(float64) != 4 || f["preco"] != "3.5000" || f["qtd_minima"] != "24.000" || f["codigo_no_fornecedor"] != "DET-1" {
		t.Fatalf("o salvar sem os campos preserva: %v", f)
	}
	// informar de novo troca
	expect(t, c.do("PUT", "/v1/produtos/"+s.det, produto(s.b, "Detergente", map[string]any{"fornecedores": []map[string]any{{"fornecedor_id": s.fornB, "prazo_dias": 10, "preco": "4,00"}}})), 200)
	if f = forn(); f["prazo_dias"].(float64) != 10 || f["preco"] != "4.0000" || f["qtd_minima"] != "24.000" {
		t.Fatalf("trocou prazo e preço: %v", f)
	}
	// null limpa (só os campos que vieram null); ausente continua mantendo
	expect(t, c.do("PUT", "/v1/produtos/"+s.det, produto(s.b, "Detergente", map[string]any{"fornecedores": []map[string]any{{"fornecedor_id": s.fornB, "preco": nil, "qtd_minima": nil}}})), 200)
	f = forn()
	if f["prazo_dias"].(float64) != 10 || f["preco"] != nil || f["qtd_minima"] != nil {
		t.Fatalf("null limpa preço e mínimo, e o prazo ausente fica: %v", f)
	}
	expect(t, c.do("PUT", "/v1/produtos/"+s.det, produto(s.b, "Detergente", map[string]any{"fornecedores": []map[string]any{{"fornecedor_id": s.fornB, "prazo_dias": nil}}})), 200)
	if f = forn(); f["prazo_dias"] != nil || f["preco"] != nil {
		t.Fatalf("null limpa o prazo: %v", f)
	}
	// e dá para informar de novo depois de limpar
	expect(t, c.do("PUT", "/v1/produtos/"+s.det, produto(s.b, "Detergente", map[string]any{"fornecedores": []map[string]any{{"fornecedor_id": s.fornB, "prazo_dias": 4, "preco": "3,50", "qtd_minima": "24"}}})), 200)
	if f = forn(); f["prazo_dias"].(float64) != 4 || f["preco"] != "3.5000" || f["qtd_minima"] != "24.000" {
		t.Fatalf("informar de novo: %v", f)
	}
	// valor negativo recusado; fornecedor tirado da lista some
	expect(t, c.do("PUT", "/v1/produtos/"+s.det, produto(s.b, "Detergente", map[string]any{"fornecedores": []map[string]any{{"fornecedor_id": s.fornB, "preco": "-1"}}})), 422)
	expect(t, c.do("PUT", "/v1/produtos/"+s.det, produto(s.b, "Detergente", map[string]any{"fornecedores": []map[string]any{}})), 200)
	var p map[string]any
	c.do("GET", "/v1/produtos/"+s.det, nil).JSON(&p)
	if fs, _ := p["fornecedores"].([]any); len(fs) != 0 {
		t.Fatalf("fornecedor removido: %v", fs)
	}
}

func TestMCPReposicao(t *testing.T) {
	h := setup(t)
	s := montarRepos(t, h, "Repos MCP")
	c := s.c
	ctx := context.Background()

	sl := h.sessaoMCP(t, c)
	res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "sugestao_reposicao", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"total":""`) || !strings.Contains(textoMCP(res), `"sugerida":"46"`) {
		t.Fatalf("sugestao_reposicao: %v %v", err, res)
	}
	// o MCP devolve o mesmo que o HTTP, menos o custo: a chave de API não tem relatorios.custos.ver (S-08)
	var viaHTTP map[string]any
	c.do("GET", "/v1/estoque/reposicao", nil).JSON(&viaHTTP)
	if !strings.Contains(textoMCP(res), `"total_itens":4`) || viaHTTP["total"] != "784.00" || strings.Contains(textoMCP(res), `"custo_unit":"10`) {
		t.Fatalf("MCP = HTTP: %s", textoMCP(res))
	}
	if res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "gerar_compras_reposicao", Arguments: map[string]any{}}); err == nil && !res.IsError {
		t.Fatalf("a chave só de leitura não gera compras: %s", textoMCP(res))
	}

	w := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, _ = w.CallTool(ctx, &mcp.CallToolParams{Name: "gerar_compras_reposicao", Arguments: map[string]any{"itens": []map[string]any{{"item_id": s.esp}}}})
	if res.IsError || !strings.Contains(textoMCP(res), `"total":""`) || !strings.Contains(textoMCP(res), `"situacao":"Em aberto"`) {
		t.Fatalf("gerar_compras_reposicao: %s", textoMCP(res))
	}
	if s.sugestao(t, "")["total_itens"].(float64) != 3 {
		t.Fatal("o HTTP enxerga a compra gerada pelo agente")
	}
	res, _ = w.CallTool(ctx, &mcp.CallToolParams{Name: "gerar_compras_reposicao", Arguments: map[string]any{"itens": []map[string]any{{"item_id": s.esp}}}})
	if !res.IsError { // a esponja já está pedida: não está mais na sugestão
		t.Fatalf("gerar de novo deveria falhar: %s", textoMCP(res))
	}
}

// ROB-124: segurança negativa (ou acima de 365) é recusada nas três portas, sem gerar compra: o GET pelo esquema, o corpo do POST
// e as ferramentas do MCP pelo service. Antes o POST e o MCP aceitavam e a sugestão comprava a menos, sem erro.
func TestReposicaoRecusaSegurancaForaDoIntervalo(t *testing.T) {
	h := setup(t)
	s := montarRepos(t, h, "Repos Seguranca")
	c := s.c
	expect(t, c.do("GET", "/v1/estoque/reposicao?dias_seguranca=-1", nil), 422)
	for _, n := range []int{-4, 366} {
		expect(t, c.do("POST", "/v1/estoque/reposicao/compras", map[string]any{"dias_seguranca": n}), 422)
	}
	if s.sugestao(t, "")["total_itens"].(float64) != 4 {
		t.Fatal("a recusa não pode ter gerado compra: a sugestão mudou")
	}
	ctx := context.Background()
	w := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	for _, nome := range []string{"sugestao_reposicao", "gerar_compras_reposicao"} {
		res, err := w.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: map[string]any{"dias_seguranca": -4}})
		if err == nil && !res.IsError {
			t.Fatalf("%s com segurança negativa deveria falhar: %s", nome, textoMCP(res))
		}
	}
	res, err := w.CallTool(ctx, &mcp.CallToolParams{Name: "sugestao_reposicao", Arguments: map[string]any{"dias_seguranca": 0}})
	if err != nil || res.IsError {
		t.Fatalf("segurança 0 continua valendo: %v %v", err, res)
	}
}

// O MCP também limpa preço, prazo e quantidade mínima do fornecedor com null (o schema aceita null).
func TestMCPFornecedorDoProdutoLimpaComNull(t *testing.T) {
	h := setup(t)
	s := montarRepos(t, h, "Repos MCP Null")
	c := s.c
	sess := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	campos := produto(s.b, "Detergente", map[string]any{"fornecedores": []map[string]any{{"fornecedor_id": s.fornB, "preco": nil, "qtd_minima": nil, "prazo_dias": 4}}})
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "atualizar_produto", Arguments: map[string]any{"id": s.det, "campos": campos}})
	if err != nil || res.IsError {
		t.Fatalf("atualizar_produto com null: %v %v", textoMCP(res), err)
	}
	var p map[string]any
	c.do("GET", "/v1/produtos/"+s.det, nil).JSON(&p)
	f := p["fornecedores"].([]any)[0].(map[string]any)
	if f["preco"] != nil || f["qtd_minima"] != nil || f["prazo_dias"].(float64) != 4 {
		t.Fatalf("null pelo MCP limpa preço e mínimo e mantém o prazo: %v", f)
	}
}

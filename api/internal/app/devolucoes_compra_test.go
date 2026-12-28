package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// OE-20: devolução ao fornecedor. A compra de 10 esponjas a 5,00 (50,00) entra no estoque e lança duas contas a pagar (20 e 30).

type cenarioDevCompra struct {
	c        *client
	b        base
	forn     string
	esponja  string
	emAberto string
	confirm  string
}

func montarDevCompra(t *testing.T, h *harness, nome string) cenarioDevCompra {
	t.Helper()
	c, _ := h.empresa(nome)
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Espumil")
	r := c.do("POST", "/v1/produtos", produto(b, "Esponja", nil)) // saldo inicial 8, custo 10 + 2
	expect(t, r, 201)
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	return cenarioDevCompra{c: c, b: b, forn: forn, esponja: r.M()["id"].(string), emAberto: sits[0]["id"].(string), confirm: sits[2]["id"].(string)}
}

// comprar lança a compra de 10 esponjas a 5,00 em duas parcelas (20 e 30) na situação indicada.
func (x cenarioDevCompra) comprar(t *testing.T, situacao string) string {
	t.Helper()
	r := x.c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": x.forn, "data_emissao": "2026-11-05", "situacao_id": situacao,
		"itens":           []map[string]any{{"item_id": x.esponja, "quantidade": "10", "custo_unit": "5,00"}},
		"forma_pagamento": "parcelado", "parcelas": []map[string]any{{"vencimento": "2026-12-05", "valor": "20", "forma": "pix"}, {"vencimento": "2027-01-05", "valor": "30", "forma": "pix"}}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func (x cenarioDevCompra) devolver(compra, qtd string) resp {
	return x.c.do("POST", "/v1/compras-produtos/"+compra+"/devolucoes", map[string]any{"itens": []map[string]any{{"ordem": 1, "quantidade": qtd}}})
}

func movsDevolucaoCompra(t *testing.T, h *harness, devolucao string) [][3]string {
	t.Helper()
	rows, err := h.db.Sys.Query(context.Background(), `SELECT tipo, app_casas(quantidade,3)::text, app_casas(custo_unit,4)::text FROM estoque_movimentos WHERE origem = 'devolucao_compra' AND origem_id = $1 ORDER BY created_at, id`, devolucao)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out [][3]string
	for rows.Next() {
		var m [3]string
		if err := rows.Scan(&m[0], &m[1], &m[2]); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

// Devolução parcial e total: o estoque sai pelo custo da compra, o valor abate as parcelas em aberto (da última para a primeira),
// nunca passa do comprado e trava a edição da compra.
func TestDevolucaoCompraParcialETotal(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Dev Compra Parcial")
	c := x.c
	id := x.comprar(t, x.confirm)
	if saldo(t, c, x.b.loja, x.esponja) != "18" {
		t.Fatalf("a compra dá entrada: %s", saldo(t, c, x.b.loja, x.esponja))
	}

	r := c.do("GET", "/v1/compras-produtos/"+id+"/devolucao", nil)
	expect(t, r, 200)
	info := r.M()
	linha := info["itens"].([]any)[0].(map[string]any)
	if info["pode_devolver"] != true || linha["comprado"] != "10" || linha["disponivel"] != "10" || linha["valor_unit"] != "5.00" || !strings.Contains(info["nota_devolucao"].(string), "X-08") {
		t.Fatalf("o que dá para devolver: %s", r.Body)
	}

	// devolve mais que o comprado: recusa, sem efeito
	r = x.devolver(id, "11")
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "é possível devolver no máximo 10") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	if saldo(t, c, x.b.loja, x.esponja) != "18" {
		t.Fatal("a recusa não mexe no estoque")
	}

	// parcial: 4 un = 20,00 saem da 2ª parcela (30 → 10)
	r = x.devolver(id, "4")
	expect(t, r, 201)
	d := r.M()
	if d["valor"] != "20.00" || d["abatido"] != "20.00" || d["a_receber"] != "0.00" || d["estoque_devolvido"] != true || d["lancou_financeiro"] != false || d["codigo"].(float64) != 1 {
		t.Fatalf("devolução parcial: %s", r.Body)
	}
	if saldo(t, c, x.b.loja, x.esponja) != "14" {
		t.Fatalf("estoque depois da devolução parcial: %s", saldo(t, c, x.b.loja, x.esponja))
	}
	if ms := movsDevolucaoCompra(t, h, d["id"].(string)); len(ms) != 1 || ms[0] != [3]string{"saida", "4.000", "5.0000"} {
		t.Fatalf("movimento de estoque: %v", ms)
	}
	cs := contasDaOrigem(t, c, "pagar", "compra", id)
	if len(cs) != 2 || cs[0]["valor"] != "20.00" || cs[1]["valor"] != "10.00" {
		t.Fatalf("contas depois da devolução parcial: %v", cs)
	}

	// a compra devolvida não edita, não exclui e não volta para uma situação que estorna
	var compra map[string]any
	c.do("GET", "/v1/compras-produtos/"+id, nil).JSON(&compra)
	if compra["tem_devolucao"] != true {
		t.Fatalf("tem_devolucao: %v", compra["tem_devolucao"])
	}
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id, map[string]any{"fornecedor_id": x.forn, "data_emissao": "2026-11-05",
		"itens": []map[string]any{{"item_id": x.esponja, "quantidade": "10", "custo_unit": "5,00"}}}), 409)
	expect(t, c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{id}}), 409)
	r = c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": x.emAberto})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "já tem devolução ao fornecedor") {
		t.Fatalf("mensagem do bloqueio: %s", r.Body)
	}

	// o restante: 6 un = 30,00 abatem os 10 da 2ª parcela e os 20 da 1ª; nada sobra a pagar
	r = x.devolver(id, "6")
	expect(t, r, 201)
	if r.M()["valor"] != "30.00" || r.M()["abatido"] != "30.00" || r.M()["a_receber"] != "0.00" || r.M()["codigo"].(float64) != 2 {
		t.Fatalf("devolução do resto: %s", r.Body)
	}
	if n := len(contasDaOrigem(t, c, "pagar", "compra", id)); n != 0 {
		t.Fatalf("compra toda devolvida não deixa conta a pagar: %d", n)
	}
	if saldo(t, c, x.b.loja, x.esponja) != "8" {
		t.Fatalf("estoque depois da devolução total: %s", saldo(t, c, x.b.loja, x.esponja))
	}
	r = c.do("GET", "/v1/compras-produtos/"+id+"/devolucao", nil)
	if r.M()["pode_devolver"] != false || !strings.Contains(r.M()["motivo"].(string), "já foram devolvidos") || r.M()["ja_devolvido"] != "50.00" {
		t.Fatalf("depois de devolver tudo: %s", r.Body)
	}
	expect(t, x.devolver(id, "1"), 409)

	// histórico da compra: as duas devoluções e o evento na auditoria
	var lista []map[string]any
	c.do("GET", "/v1/compras-produtos/"+id+"/devolucoes", nil).JSON(&lista)
	if len(lista) != 2 || lista[0]["codigo"].(float64) != 2 || len(lista[1]["itens"].([]any)) != 1 {
		t.Fatalf("devoluções da compra: %v", lista)
	}
	if !strings.Contains(string(c.do("GET", "/v1/compras-produtos/"+id+"/eventos", nil).Body), "devolucao_registrada") {
		t.Fatal("a devolução deveria estar no histórico da compra")
	}
}

// Compra já paga: o que foi pago não se abate, vira conta a receber do fornecedor (plano 2.3.3); o resto abate o que falta pagar.
func TestDevolucaoCompraPagaViraCreditoAReceber(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Dev Compra Paga")
	c := x.c

	// as duas parcelas pagas: 3 un = 15,00 viram crédito inteiro
	id := x.comprar(t, x.confirm)
	for _, p := range contasDaOrigem(t, c, "pagar", "compra", id) {
		expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+p["id"].(string)+"/baixas", map[string]any{}), 200)
	}
	r := x.devolver(id, "3")
	expect(t, r, 201)
	d := r.M()
	if d["valor"] != "15.00" || d["abatido"] != "0.00" || d["a_receber"] != "15.00" || d["lancou_financeiro"] != true {
		t.Fatalf("devolução de compra paga: %s", r.Body)
	}
	cs := contasDaOrigem(t, c, "receber", "devolucao_compra", d["id"].(string))
	if len(cs) != 1 || cs[0]["valor"] != "15.00" || cs[0]["status"] != "em_aberto" || cs[0]["plano_conta_codigo"] != "2.3.3" || cs[0]["entidade_id"] != x.forn || cs[0]["origem"] != "devolucao_compra" {
		t.Fatalf("crédito a receber do fornecedor: %v", cs)
	}
	// a origem é própria: o filtro da devolução de venda não enxerga o crédito do fornecedor
	if n := len(contasDaOrigem(t, c, "receber", "devolucao", d["id"].(string))); n != 0 {
		t.Fatalf("o crédito não é origem devolucao: %d", n)
	}
	// o crédito pertence à devolução ao fornecedor: mensagens citam isso e não deixam excluir por fora
	r2 := c.do("POST", "/v1/financeiro/contas-a-receber/excluir", map[string]any{"ids": []string{cs[0]["id"].(string)}})
	expect(t, r2, 409)
	if !strings.Contains(string(r2.Body), "vem de uma devolução ao fornecedor") {
		t.Fatalf("mensagem do crédito: %s", r2.Body)
	}
	// as contas pagas não mudam
	for _, p := range contasDaOrigem(t, c, "pagar", "compra", id) {
		if p["status"] != "confirmado" {
			t.Fatalf("conta paga não muda: %v", p)
		}
	}
	// o que passa do pago (50) não vira crédito: 7 un = 35,00 cabem; o crédito total nunca passa de 50
	r = x.devolver(id, "7")
	expect(t, r, 201)
	if r.M()["a_receber"] != "35.00" {
		t.Fatalf("segunda devolução: %s", r.Body)
	}

	// só a 1ª parcela (20) paga: 8 un = 40,00 abatem os 30 em aberto e os 10 restantes viram crédito
	id2 := x.comprar(t, x.confirm)
	cs = contasDaOrigem(t, c, "pagar", "compra", id2)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+cs[0]["id"].(string)+"/baixas", map[string]any{}), 200)
	r = x.devolver(id2, "8")
	expect(t, r, 201)
	if r.M()["valor"] != "40.00" || r.M()["abatido"] != "30.00" || r.M()["a_receber"] != "10.00" {
		t.Fatalf("devolução mista: %s", r.Body)
	}
	if n := len(contasDaOrigem(t, c, "pagar", "compra", id2)); n != 1 {
		t.Fatalf("só a parcela paga fica: %d", n)
	}
}

// Compra sem financeiro (situação só de estoque): o estoque sai e o financeiro não muda. Sem entrada no estoque, não há o que devolver.
func TestDevolucaoCompraSemFinanceiroENaoRecebida(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Dev Compra Sem Fin")
	c := x.c

	nao := x.comprar(t, x.emAberto)
	r := c.do("GET", "/v1/compras-produtos/"+nao+"/devolucao", nil)
	if r.M()["pode_devolver"] != false || !strings.Contains(r.M()["motivo"].(string), "nada foi recebido") {
		t.Fatalf("compra sem entrada: %s", r.Body)
	}
	expect(t, x.devolver(nao, "1"), 409)

	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	soEstoque := ""
	for _, s := range sits {
		if s["lancamento"] == "estoque" {
			soEstoque = s["id"].(string)
		}
	}
	if soEstoque == "" {
		r = c.do("POST", "/v1/situacoes-compra", map[string]any{"nome": "Recebida", "cor": "azul", "lancamento": "estoque", "exibir_listagem": true, "permite_edicao": true})
		expect(t, r, 201)
		soEstoque = r.M()["id"].(string)
	}
	id := x.comprar(t, soEstoque)
	r = x.devolver(id, "2")
	expect(t, r, 201)
	if r.M()["valor"] != "10.00" || r.M()["abatido"] != "0.00" || r.M()["a_receber"] != "0.00" || r.M()["lancou_financeiro"] != false {
		t.Fatalf("sem financeiro: %s", r.Body)
	}
	if saldo(t, c, x.b.loja, x.esponja) != "16" { // 8 do saldo inicial + 10 da compra recebida - 2 devolvidos
		t.Fatalf("estoque: %s", saldo(t, c, x.b.loja, x.esponja))
	}
}

// O estorno da compra e a devolução usam o mesmo desfazer do custo médio (OE-02): devolver tudo volta ao custo de antes.
func TestDevolucaoCompraDesfazCustoMedio(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Dev Compra Custo")
	c := x.c
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	cfg["custo_compra"] = "medio"
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)

	custo := func() decimal.Decimal {
		var v decimal.Decimal
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(custo_medio, custo + despesas_acessorias + outras_despesas) FROM itens WHERE id = $1`, x.esponja).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	antes := custo() // 12
	id := x.comprar(t, x.confirm)
	if custo().Equal(antes) {
		t.Fatalf("a compra muda o custo médio: %s", custo())
	}
	expect(t, x.devolver(id, "10"), 201)
	if dif := custo().Sub(antes).Abs(); dif.GreaterThan(decimal.RequireFromString("0.001")) {
		t.Fatalf("custo médio depois de devolver tudo: %s (antes %s)", custo(), antes)
	}
	if saldo(t, c, x.b.loja, x.esponja) != "8" {
		t.Fatal("estoque voltou ao de antes")
	}
}

// Estoque fechado: a devolução (saída de hoje) é recusada e nada muda; a exceção libera.
func TestDevolucaoCompraRespeitaFechamentoDoEstoque(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Dev Compra Fechada")
	c := x.c
	id := x.comprar(t, x.confirm)
	fecharArea(t, c, "estoque", br.Hoje())
	r := x.devolver(id, "2")
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Período fechado") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	if saldo(t, c, x.b.loja, x.esponja) != "18" || len(contasDaOrigem(t, c, "pagar", "compra", id)) != 2 {
		t.Fatal("a recusa não deixa efeito")
	}
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM devolucoes_compra WHERE compra_id = $1`, id).Scan(&n)
	if n != 0 {
		t.Fatalf("devolução gravada mesmo recusada: %d", n)
	}
	expect(t, c.do("POST", "/v1/config/fechamento/excecoes", map[string]any{"area": "estoque", "minutos": 30, "motivo": "Devolução ao fornecedor"}), 201)
	expect(t, x.devolver(id, "2"), 201)
}

// Financeiro fechado (OE-01): a devolução abate contas a pagar do período fechado, então é recusada e nada muda; a exceção libera.
func TestDevolucaoCompraRespeitaFechamentoDoFinanceiro(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Dev Compra Fin Fechado")
	c := x.c
	id := x.comprar(t, x.confirm)
	fecharArea(t, c, "financeiro", br.Hoje())
	r := x.devolver(id, "2")
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Período fechado") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	if saldo(t, c, x.b.loja, x.esponja) != "18" || len(contasDaOrigem(t, c, "pagar", "compra", id)) != 2 {
		t.Fatal("a recusa não deixa efeito")
	}
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM devolucoes_compra WHERE compra_id = $1`, id).Scan(&n)
	if n != 0 {
		t.Fatalf("devolução gravada mesmo recusada: %d", n)
	}
	expect(t, c.do("POST", "/v1/config/fechamento/excecoes", map[string]any{"area": "financeiro", "minutos": 30, "motivo": "Devolução ao fornecedor"}), 201)
	expect(t, x.devolver(id, "2"), 201)
}

// Linhas inválidas: linha que não existe, repetida, quantidade zero.
func TestDevolucaoCompraValidaLinhas(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Dev Compra Valida")
	id := x.comprar(t, x.confirm)
	c := x.c
	post := func(itens ...map[string]any) resp {
		return c.do("POST", "/v1/compras-produtos/"+id+"/devolucoes", map[string]any{"itens": itens})
	}
	expect(t, post(map[string]any{"ordem": 2, "quantidade": "1"}), 422)
	expect(t, post(map[string]any{"ordem": 1, "quantidade": "0"}), 422)
	expect(t, post(map[string]any{"ordem": 1, "quantidade": "1"}, map[string]any{"ordem": 1, "quantidade": "1"}), 422)
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/devolucoes", map[string]any{"itens": []map[string]any{}}), 422)
	if saldo(t, c, x.b.loja, x.esponja) != "18" {
		t.Fatal("nenhuma devolução inválida mexe no estoque")
	}
}

func TestIsolamentoDevolucoesCompra(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Dev Compra Iso A")
	bc, _ := h.empresa("Dev Compra Iso B")
	id := x.comprar(t, x.confirm)
	r := x.devolver(id, "2")
	expect(t, r, 201)

	expect(t, bc.do("GET", "/v1/compras-produtos/"+id+"/devolucao", nil), 404)
	expect(t, bc.do("GET", "/v1/compras-produtos/"+id+"/devolucoes", nil), 404)
	expect(t, bc.do("POST", "/v1/compras-produtos/"+id+"/devolucoes", map[string]any{"itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 404)

	ctx := context.Background()
	var tenantB, lojaB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Dev Compra Iso B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenantB).Scan(&lojaB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO devolucoes_compra (id, tenant_id, loja_id, codigo, compra_id, fornecedor_id, valor)
		VALUES (gen_random_uuid(), $1, $2, 99, $3, $4, 1)`, tenantB, lojaB, id, x.forn)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	for _, tabela := range []string{"devolucoes_compra", "devolucao_compra_itens"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}

// O agente faz o mesmo que o HTTP: o MCP chama o mesmo service e respeita o escopo de escrita.
func TestMCPDevolucaoCompra(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Dev Compra MCP")
	c := x.c
	id := x.comprar(t, x.confirm)
	ctx := context.Background()

	sl := h.sessaoMCP(t, c)
	res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_devolucao_compra", Arguments: map[string]any{"id": id}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"disponivel":"10"`) {
		t.Fatalf("consultar_devolucao_compra: %v %v", err, res)
	}
	if res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "registrar_devolucao_compra", Arguments: map[string]any{"compra_id": id, "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}}); err == nil && !res.IsError {
		t.Fatalf("a chave só de leitura não devolve: %s", textoMCP(res))
	}

	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "registrar_devolucao_compra", Arguments: map[string]any{"compra_id": id, "observacao": "Veio com defeito",
		"itens": []map[string]any{{"ordem": 1, "quantidade": "4"}}}})
	if res.IsError || !strings.Contains(textoMCP(res), `"valor":"20.00"`) || !strings.Contains(textoMCP(res), `"abatido":"20.00"`) {
		t.Fatalf("registrar_devolucao_compra: %s", textoMCP(res))
	}
	if saldo(t, c, x.b.loja, x.esponja) != "14" {
		t.Fatal("estoque devolvido pelo agente")
	}
	// o mesmo limite do HTTP
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "registrar_devolucao_compra", Arguments: map[string]any{"compra_id": id, "itens": []map[string]any{{"ordem": 1, "quantidade": "7"}}}})
	if !res.IsError {
		t.Fatalf("devolver mais que o comprado deveria falhar: %s", textoMCP(res))
	}
	var lista []map[string]any
	c.do("GET", "/v1/compras-produtos/"+id+"/devolucoes", nil).JSON(&lista)
	if len(lista) != 1 || lista[0]["observacao"] != "Veio com defeito" || lista[0]["valor"] != "20.00" {
		t.Fatalf("o HTTP enxerga a devolução do agente: %v", lista)
	}
}

// A devolução respeita a trava da situação da compra, como a troca de situação: grupo bloqueado não devolve e situação sem edição também não.
func TestDevolucaoCompraRespeitaTravaDaSituacao(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Dev Compra Trava")
	c := x.c
	me := c.do("GET", "/v1/auth/me", nil).M()
	loja := me["loja_atual"].(map[string]any)["id"]
	r := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Compras restrito", "permissoes": []string{"estoque.compras.ver", "estoque.compras.devolver"}})
	expect(t, r, 201)
	grupo := r.M()["id"]
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Comprador", "email": "comprador.dev@nitrous.test", "lojas": []any{loja}, "acesso": map[string]any{"permitir": true, "grupo_id": grupo, "senha": "comprador-123"}}), 201)
	r = h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "comprador.dev@nitrous.test", "senha": "comprador-123"})
	expect(t, r, 200)
	u := &client{h: h, token: r.M()["access_token"].(string)}

	r = c.do("POST", "/v1/situacoes-compra", map[string]any{"nome": "Conferida", "cor": "azul", "lancamento": "estoque", "permite_edicao": true, "grupos_bloqueados": []any{grupo}})
	expect(t, r, 201)
	conferida := r.M()["id"].(string)
	id := x.comprar(t, conferida)
	corpo := map[string]any{"itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}
	r = u.do("POST", "/v1/compras-produtos/"+id+"/devolucoes", corpo)
	expect(t, r, 403)
	if !strings.Contains(string(r.Body), "Conferida") || saldo(t, c, x.b.loja, x.esponja) != "18" {
		t.Fatalf("grupo bloqueado não devolve: %s (saldo %s)", r.Body, saldo(t, c, x.b.loja, x.esponja))
	}
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/devolucoes", corpo), 201) // o dono (fora do grupo) devolve

	r = c.do("POST", "/v1/situacoes-compra", map[string]any{"nome": "Travada", "cor": "cinza", "lancamento": "estoque", "permite_edicao": false})
	expect(t, r, 201)
	id = x.comprar(t, r.M()["id"].(string))
	r = c.do("POST", "/v1/compras-produtos/"+id+"/devolucoes", corpo)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "não permite edição") {
		t.Fatalf("situação sem edição: %s", r.Body)
	}
}

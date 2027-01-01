package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/br"
)

// FOR-02: ficha de desempenho do fornecedor (prazo, entrega, preço, devolução e nota), calculada de compras e recebimentos existentes.

func diasAtras(n int) string {
	hoje, _ := time.Parse("2006-01-02", br.Hoje())
	return hoje.AddDate(0, 0, -n).Format("2006-01-02")
}

// comprarDesempenho lança a compra de 10 esponjas do fornecedor, emitida há `dias` dias, ao custo informado.
func (x cenarioDevCompra) comprarDesempenho(t *testing.T, forn, situacao string, dias int, custo string) string {
	t.Helper()
	r := x.c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": diasAtras(dias), "situacao_id": situacao,
		"itens": []map[string]any{{"item_id": x.esponja, "quantidade": "10", "custo_unit": custo}}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func prazoDoProduto(t *testing.T, h *harness, item, forn string, dias int) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO item_fornecedores (tenant_id, item_id, fornecedor_id, prazo_dias)
		SELECT tenant_id, $1, $2, $3 FROM itens WHERE id = $1 ON CONFLICT (item_id, fornecedor_id) DO UPDATE SET prazo_dias = $3`, item, forn, dias); err != nil {
		t.Fatal(err)
	}
}

func fichaDesempenho(t *testing.T, c *client, forn string) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/desempenho-fornecedores/"+forn, nil)
	expect(t, r, 200)
	return r.M()
}

func sub(m map[string]any, k string) map[string]any { return m[k].(map[string]any) }

func TestDesempenhoFornecedorPrazoEntregaPrecoEDevolucao(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Desempenho Forn")
	c := x.c

	// fornecedor sem compras: «sem dados», nunca nota zero
	vazio := fornecedor(t, c, "11222333000181", "Sem Compras")
	f := fichaDesempenho(t, c, vazio)
	if f["sem_dados"] != true || f["nota"] != nil || f["compras"].(float64) != 0 {
		t.Fatalf("sem compras: %v", f)
	}
	pesos := 0.0
	for _, p := range f["pesos"].([]any) {
		pesos += p.(map[string]any)["peso"].(float64)
	}
	if pesos != 100 {
		t.Fatalf("os pesos somam %v", pesos)
	}

	// recebida no dia do prazo = no prazo (a entrada pela situação acontece hoje; emissão há 10 dias, prazo de 10)
	compra := x.comprarDesempenho(t, x.forn, x.confirm, 10, "5,00")
	prazoDoProduto(t, h, x.esponja, x.forn, 10)
	f = fichaDesempenho(t, c, x.forn)
	if sub(f, "prazo")["no_prazo"].(float64) != 1 || sub(f, "prazo")["pct_no_prazo"].(float64) != 100 || f["nota"].(float64) != 10 || f["sem_dados"] != false {
		t.Fatalf("no dia do prazo: %v", f)
	}
	if sub(f, "prazo")["prometido_medio_dias"].(float64) != 10 || sub(f, "prazo")["recebido_medio_dias"].(float64) != 10 {
		t.Fatalf("dias médios: %v", f["prazo"])
	}
	// um dia depois do prazo = atrasada: prazo 0, entrega 10, devolução 10 → (0·40 + 10·30 + 10·10) / 80 = 5,0
	prazoDoProduto(t, h, x.esponja, x.forn, 9)
	f = fichaDesempenho(t, c, x.forn)
	if sub(f, "prazo")["atrasadas"].(float64) != 1 || sub(f, "prazo")["pct_no_prazo"].(float64) != 0 || f["nota"].(float64) != 5 {
		t.Fatalf("um dia depois do prazo: %v", f)
	}

	// preço: segunda compra do mesmo produto 20 % mais cara → nota de preço zero e o item na lista de piora
	x.comprarDesempenho(t, x.forn, x.confirm, 3, "6,00")
	f = fichaDesempenho(t, c, x.forn)
	pr := sub(f, "preco")
	piores := pr["piores"].([]any)
	if f["preco_oculto"] != false || pr["variacao_pct"].(float64) != 20 || len(piores) != 1 || piores[0].(map[string]any)["nome"] != "Esponja" || piores[0].(map[string]any)["variacao_pct"].(float64) != 20 {
		t.Fatalf("variação de preço: %v", pr)
	}

	// devolução: 2 de 10 esponjas da primeira compra (R$ 10 de R$ 110 comprados)
	expect(t, x.devolver(compra, "2"), 201)
	f = fichaDesempenho(t, c, x.forn)
	dv := sub(f, "devolucao")
	if dv["devolvido"] != "10.00" || dv["comprado"] != "110.00" || dv["pct"].(float64) != 9.1 {
		t.Fatalf("devolução: %v", dv)
	}

	// compra recebida em parte e com o prazo vencido: entrega 40 %, uma linha a menos
	forn2 := fornecedor(t, c, "11444777000161", "Parcial") // outro CNPJ: o 04221987000125 já é da Espumil
	prazoDoProduto(t, h, x.esponja, forn2, 1)
	pend := x.comprarDesempenho(t, forn2, x.emAberto, 10, "5,00")
	expect(t, receber(x, pend, qtdRec(1, "4")), 201)
	f = fichaDesempenho(t, c, forn2)
	en := sub(f, "entrega")
	if en["pct_recebido"].(float64) != 40 || en["linhas_a_menos"].(float64) != 1 || en["completas"].(float64) != 0 || sub(f, "prazo")["atrasadas"].(float64) != 1 {
		t.Fatalf("recebimento parcial: %v", f)
	}
	// ainda dentro do prazo e sem receber: fora da conta (não pune o que ainda pode chegar)
	forn3 := fornecedor(t, c, "45723174000110", "No Prazo")
	prazoDoProduto(t, h, x.esponja, forn3, 30)
	x.comprarDesempenho(t, forn3, x.emAberto, 2, "5,00")
	f = fichaDesempenho(t, c, forn3)
	if f["sem_dados"] != true || f["compras"].(float64) != 1 {
		t.Fatalf("pendente dentro do prazo: %v", f)
	}

	// a lista (coluna «Nota»)
	var lista struct {
		Items []map[string]any `json:"items"`
	}
	r := c.do("GET", "/v1/desempenho-fornecedores?meses=6", nil)
	expect(t, r, 200)
	r.JSON(&lista)
	notas := map[string]any{}
	for _, it := range lista.Items {
		notas[it["fornecedor_id"].(string)] = it["nota"]
	}
	if len(lista.Items) != 3 || notas[x.forn] == nil || notas[forn2] == nil || notas[forn3] != nil {
		t.Fatalf("lista: %v", lista.Items)
	}
	expect(t, c.do("GET", "/v1/desempenho-fornecedores?meses=7", nil), 422)
	// só os fornecedores pedidos (os da página) são calculados; administrador não tem escopo restrito
	var filtrada struct {
		VisaoParcial bool             `json:"visao_parcial"`
		Items        []map[string]any `json:"items"`
	}
	r = c.do("GET", "/v1/desempenho-fornecedores?fornecedor_id="+x.forn, nil)
	expect(t, r, 200)
	r.JSON(&filtrada)
	if len(filtrada.Items) != 1 || filtrada.Items[0]["fornecedor_id"] != x.forn || filtrada.VisaoParcial {
		t.Fatalf("lista filtrada: %v", filtrada)
	}
	if f = fichaDesempenho(t, c, x.forn); f["visao_parcial"] != false {
		t.Fatalf("visão completa: %v", f)
	}

	// MCP: mesma ficha; a chave de API não vê custos (S-08), então o preço some
	s := h.sessaoMCP(t, c)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "consultar_desempenho_fornecedor", Arguments: map[string]any{"fornecedor_id": x.forn}})
	if err != nil || res.IsError {
		t.Fatalf("consultar_desempenho_fornecedor: %v %v", err, textoMCP(res))
	}
	if txt := textoMCP(res); !strings.Contains(txt, `"preco_oculto":true`) || strings.Contains(txt, `"variacao_pct":20`) || strings.Contains(txt, `"piores"`) {
		t.Fatalf("o MCP esconde o preço: %s", txt)
	}

	// compra de situação fora da lista (cancelada) não conta
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE situacoes_compra SET exibir_listagem = false WHERE id = $1`, x.emAberto); err != nil {
		t.Fatal(err)
	}
	if f = fichaDesempenho(t, c, forn2); f["compras"].(float64) != 0 || f["sem_dados"] != true {
		t.Fatalf("compra cancelada fora: %v", f)
	}
}

func TestDesempenhoFornecedorDivergenciasDaConferenciaCega(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Desempenho Cega")
	c := x.c
	id, _ := compraDeDuasLinhas(t, x)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE compras SET data_emissao = $2 WHERE id = $1`, id, diasAtras(5)); err != nil {
		t.Fatal(err)
	}
	expect(t, ligarConferenciaCega(t, c, x.b.loja), 200)
	expect(t, receber(x, id, contado(1, "4", "2 caixas amassadas"), contado(2, "6", "")), 201)

	f := fichaDesempenho(t, c, x.forn)
	en := sub(f, "entrega")
	div := en["divergentes"].([]any)
	if en["conferencias"].(float64) != 2 || en["diverg_a_menos"].(float64) != 1 || en["diverg_a_mais"].(float64) != 0 || en["avarias"].(float64) != 1 || len(div) != 1 {
		t.Fatalf("divergências: %v", en)
	}
	d := div[0].(map[string]any)
	if d["nome"] != "Esponja" || d["esperado"] != "10.000" || d["recebido"] != "4.000" || d["avaria"] != "2 caixas amassadas" {
		t.Fatalf("item divergente: %v", d)
	}
}

func TestIsolamentoDesempenhoFornecedor(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Desempenho Iso A")
	x.comprarDesempenho(t, x.forn, x.confirm, 4, "5,00")
	o, _ := h.empresa("Desempenho Iso B")
	expect(t, o.do("GET", "/v1/desempenho-fornecedores/"+x.forn, nil), 404)
	var lista struct {
		Items []map[string]any `json:"items"`
	}
	r := o.do("GET", "/v1/desempenho-fornecedores", nil)
	expect(t, r, 200)
	r.JSON(&lista)
	if len(lista.Items) != 0 {
		t.Fatalf("outra empresa não vê: %v", lista.Items)
	}
	// um cliente (papel errado) não é fornecedor
	cli := x.c.do("POST", "/v1/clientes", clientePJ("45723174000110", "Cliente X"))
	expect(t, cli, 201)
	expect(t, x.c.do("GET", "/v1/desempenho-fornecedores/"+cli.M()["id"].(string), nil), 404)
}

// A data do recebimento de uma compra lançada pela situação é a da última entrada (não a primeira).
func TestDesempenhoFornecedorUsaOUltimoRecebimento(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Desempenho Ultimo")
	c := x.c
	r := c.do("POST", "/v1/produtos", produto(x.b, "Pano", nil))
	expect(t, r, 201)
	pano := r.M()["id"].(string)
	r = c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": x.forn, "data_emissao": diasAtras(10), "situacao_id": x.confirm,
		"itens":           []map[string]any{{"item_id": x.esponja, "quantidade": "10", "custo_unit": "5,00"}, {"item_id": pano, "quantidade": "6", "custo_unit": "2,00"}},
		"forma_pagamento": "avista", "parcelas": []map[string]any{{"vencimento": diasAtras(-30), "valor": "62", "forma": "pix"}}})
	expect(t, r, 201)
	compra := r.M()["id"].(string)
	prazoDoProduto(t, h, x.esponja, x.forn, 5)
	prazoDoProduto(t, h, pano, x.forn, 5)
	// uma entrada há 10 dias e outra hoje: o recebimento é o último, então passou do prazo de 5 dias
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE estoque_movimentos SET created_at = $2::date WHERE origem = 'compra' AND origem_id = $1 AND item_id = $3`, compra, diasAtras(10), x.esponja); err != nil {
		t.Fatal(err)
	}
	f := fichaDesempenho(t, c, x.forn)
	if sub(f, "prazo")["atrasadas"].(float64) != 1 || sub(f, "prazo")["no_prazo"].(float64) != 0 {
		t.Fatalf("a última entrada manda: %v", f["prazo"])
	}
}

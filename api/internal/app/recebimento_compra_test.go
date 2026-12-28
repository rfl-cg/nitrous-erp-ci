package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// OE-13: recebimento parcial. A compra de 10 esponjas a 5,00 (50,00) fica «Em aberto» (não lança estoque nem financeiro) e a
// mercadoria chega em partes. O estoque inicial da esponja é 8.

func receber(x cenarioDevCompra, compra string, itens ...map[string]any) resp {
	return x.c.do("POST", "/v1/compras-produtos/"+compra+"/recebimentos", map[string]any{"itens": itens})
}

func qtdRec(ordem int, q string) map[string]any {
	return map[string]any{"ordem": ordem, "quantidade": q}
}

func movsCompra(t *testing.T, h *harness, compra string) [][3]string {
	t.Helper()
	rows, err := h.db.Sys.Query(context.Background(), `SELECT tipo, app_casas(quantidade,3)::text, app_casas(custo_unit,4)::text FROM estoque_movimentos WHERE origem IN ('compra','estorno_compra') AND origem_id = $1 ORDER BY created_at, id`, compra)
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

func verCompra(t *testing.T, c *client, id string) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/compras-produtos/"+id, nil)
	expect(t, r, 200)
	return r.M()
}

func linhaCompra(m map[string]any, i int) map[string]any {
	return m["itens"].([]any)[i].(map[string]any)
}

func custoItem(t *testing.T, h *harness, item string) decimal.Decimal {
	t.Helper()
	var v decimal.Decimal
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(custo_medio, custo + despesas_acessorias + outras_despesas) FROM itens WHERE id = $1`, item).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// Duas chegadas: só entra o que chegou, o resto fica pendente, nunca passa do pedido, a compra trava e o financeiro não muda.
func TestRecebimentoParcial(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Receb Parcial")
	c := x.c
	id := x.comprar(t, x.emAberto)
	if saldo(t, c, x.b.loja, x.esponja) != "8" {
		t.Fatal("situação sem lançamento não dá entrada")
	}
	r := c.do("GET", "/v1/compras-produtos/"+id+"/recebimento", nil)
	expect(t, r, 200)
	info := r.M()
	if info["pode_receber"] != true || info["recebimento"] != "pendente" || linhaCompra(info, 0)["pedido"] != "10" || linhaCompra(info, 0)["pendente"] != "10" || linhaCompra(info, 0)["pendente_estoque"] != "10" {
		t.Fatalf("o que dá para receber: %s", r.Body)
	}

	r = receber(x, id, qtdRec(1, "4"))
	expect(t, r, 201)
	rec1 := r.M()
	it := rec1["itens"].([]any)[0].(map[string]any)
	if rec1["codigo"].(float64) != 1 || rec1["estornado"] != false || it["quantidade"] != "4" || it["qtd_estoque"] != "4" || it["custo_unit"] != "5" {
		t.Fatalf("recebimento 1: %s", r.Body)
	}
	if saldo(t, c, x.b.loja, x.esponja) != "12" {
		t.Fatalf("entrou só o que chegou: %s", saldo(t, c, x.b.loja, x.esponja))
	}
	compra := verCompra(t, c, id)
	if linhaCompra(compra, 0)["recebida"] != "4" || linhaCompra(compra, 0)["pendente"] != "6" || compra["recebimento"] != "em_parte" || compra["tem_recebimento"] != true || compra["estoque_lancado"] != false {
		t.Fatalf("a compra depois do 1º recebimento: %v", compra)
	}
	if ms := movsCompra(t, h, id); len(ms) != 1 || ms[0] != [3]string{"entrada", "4.000", "5.0000"} {
		t.Fatalf("movimento de estoque: %v", ms)
	}
	if len(contasDaOrigem(t, c, "pagar", "compra", id)) != 0 {
		t.Fatal("o recebimento não mexe no financeiro")
	}

	// além do pedido: recusa e nada muda
	r = receber(x, id, qtdRec(1, "7"))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "é possível receber no máximo 6") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	expect(t, receber(x, id, qtdRec(1, "0")), 422)
	expect(t, receber(x, id, qtdRec(2, "1")), 422)
	expect(t, receber(x, id, qtdRec(1, "1"), qtdRec(1, "1")), 422)
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"itens": []map[string]any{}}), 422)
	if saldo(t, c, x.b.loja, x.esponja) != "12" {
		t.Fatal("as recusas não mexem no estoque")
	}

	// compra com recebimento não se edita nem se exclui
	r = c.do("PUT", "/v1/compras-produtos/"+id, map[string]any{"fornecedor_id": x.forn, "data_emissao": "2026-11-05", "situacao_id": x.emAberto,
		"itens": []map[string]any{{"item_id": x.esponja, "quantidade": "20", "custo_unit": "5,00"}}})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "estorne os recebimentos") {
		t.Fatalf("mensagem da edição: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{id}}), 409)

	// o restante
	r = c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true, "nfe_numero": "123", "observacao": "Segunda entrega"})
	expect(t, r, 201)
	rec2 := r.M()
	if rec2["codigo"].(float64) != 2 || rec2["itens"].([]any)[0].(map[string]any)["quantidade"] != "6" || rec2["nfe_numero"] != "123" || rec2["observacao"] != "Segunda entrega" {
		t.Fatalf("recebimento 2: %s", r.Body)
	}
	if saldo(t, c, x.b.loja, x.esponja) != "18" {
		t.Fatalf("estoque no fim: %s", saldo(t, c, x.b.loja, x.esponja))
	}
	compra = verCompra(t, c, id)
	if compra["recebimento"] != "recebida" || linhaCompra(compra, 0)["pendente"] != "0" {
		t.Fatalf("compra recebida: %v", compra)
	}
	r = c.do("GET", "/v1/compras-produtos/"+id+"/recebimento", nil)
	if r.M()["pode_receber"] != false || !strings.Contains(r.M()["motivo"].(string), "já foram recebidos") {
		t.Fatalf("nada mais a receber: %s", r.Body)
	}
	expect(t, receber(x, id, qtdRec(1, "1")), 409)
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true}), 409)

	var hist []map[string]any
	c.do("GET", "/v1/compras-produtos/"+id+"/recebimentos", nil).JSON(&hist)
	if len(hist) != 2 || hist[0]["codigo"].(float64) != 2 || hist[1]["codigo"].(float64) != 1 {
		t.Fatalf("histórico (mais novo primeiro): %v", hist)
	}
}

// Compra que já deu a entrada de uma vez pela situação continua igual: nada de recebimento parcial por cima.
func TestRecebimentoCompraAntigaFicaIgual(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Receb Antiga")
	c := x.c
	id := x.comprar(t, x.confirm)
	compra := verCompra(t, c, id)
	if compra["recebimento"] != "recebida" || linhaCompra(compra, 0)["recebida"] != "10" || linhaCompra(compra, 0)["pendente"] != "0" || compra["tem_recebimento"] != false {
		t.Fatalf("compra lançada é recebida inteira: %v", compra)
	}
	r := c.do("GET", "/v1/compras-produtos/"+id+"/recebimento", nil)
	if r.M()["pode_receber"] != false || !strings.Contains(r.M()["motivo"].(string), "já deu entrada") {
		t.Fatalf("motivo: %s", r.Body)
	}
	expect(t, receber(x, id, qtdRec(1, "1")), 409)
	if saldo(t, c, x.b.loja, x.esponja) != "18" {
		t.Fatal("o estoque da compra antiga segue como estava")
	}
	// a devolução (OE-20) vê tudo recebido
	expect(t, x.devolver(id, "10"), 201)
}

// Custo médio por chegada: duas entradas parciais levam ao mesmo custo médio da compra inteira, e o estorno de cada uma o desfaz.
func TestRecebimentoCustoMedioEEstorno(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Receb Custo")
	c := x.c
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	cfg["custo_compra"] = "medio"
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	perto := func(a, b string) bool {
		return decimal.RequireFromString(a).Sub(decimal.RequireFromString(b)).Abs().LessThan(decimal.RequireFromString("0.001"))
	}

	id := x.comprar(t, x.emAberto)
	inicial := custoItem(t, h, x.esponja) // 12
	r1 := receber(x, id, qtdRec(1, "4"))
	expect(t, r1, 201)
	apos1 := custoItem(t, h, x.esponja) // (8×12 + 4×5) ÷ 12
	if !perto(apos1.String(), "9.6667") {
		t.Fatalf("custo médio depois do 1º recebimento: %s", apos1)
	}
	r2 := c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true})
	expect(t, r2, 201)
	if !perto(custoItem(t, h, x.esponja).String(), "8.1111") { // (8×12 + 10×5) ÷ 18, o mesmo da compra de uma vez
		t.Fatalf("custo médio depois do 2º: %s", custoItem(t, h, x.esponja))
	}

	// estorna o 2º: volta ao custo de depois do 1º; estorna o 1º: volta ao inicial
	rec2 := r2.M()["id"].(string)
	r := c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos/"+rec2+"/estornar", nil)
	expect(t, r, 200)
	if r.M()["estornado"] != true || saldo(t, c, x.b.loja, x.esponja) != "12" || !perto(custoItem(t, h, x.esponja).String(), apos1.String()) {
		t.Fatalf("estorno do 2º: saldo %s custo %s", saldo(t, c, x.b.loja, x.esponja), custoItem(t, h, x.esponja))
	}
	compra := verCompra(t, c, id)
	if linhaCompra(compra, 0)["recebida"] != "4" || compra["recebimento"] != "em_parte" {
		t.Fatalf("a linha volta a ter pendência: %v", compra)
	}
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos/"+rec2+"/estornar", nil), 409) // já estornado
	rec1 := r1.M()["id"].(string)
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos/"+rec1+"/estornar", nil), 200)
	if saldo(t, c, x.b.loja, x.esponja) != "8" || !perto(custoItem(t, h, x.esponja).String(), inicial.String()) {
		t.Fatalf("tudo estornado: saldo %s custo %s (inicial %s)", saldo(t, c, x.b.loja, x.esponja), custoItem(t, h, x.esponja), inicial)
	}
	compra = verCompra(t, c, id)
	if compra["recebimento"] != "pendente" || compra["tem_recebimento"] != false {
		t.Fatalf("compra de volta ao início: %v", compra)
	}
	// sem recebimento ativo a compra volta a poder ser editada
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id, map[string]any{"fornecedor_id": x.forn, "data_emissao": "2026-11-05", "situacao_id": x.emAberto,
		"itens": []map[string]any{{"item_id": x.esponja, "quantidade": "20", "custo_unit": "5,00"}}}), 200)
	ms := movsCompra(t, h, id)
	if len(ms) != 4 || ms[2] != [3]string{"saida", "6.000", "5.0000"} || ms[3] != [3]string{"saida", "4.000", "5.0000"} {
		t.Fatalf("movimentos (2 entradas e 2 estornos): %v", ms)
	}
}

// O custo é o da linha: com frete e desconto rateados e embalagem, cada chegada entra pelo mesmo custo unitário da compra inteira.
func TestRecebimentoCustoComEmbalagem(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Receb Embalagem")
	c := x.c
	r := c.do("POST", "/v1/produtos", produto(x.b, "Detergente caixa", map[string]any{"fator_compra": "12", "unidade_compra_id": x.b.cx}))
	expect(t, r, 201)
	det := r.M()["id"].(string)
	// 2 caixas de 12 por 120,00 (60,00 cada): 5,00 por unidade
	r = c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": x.forn, "data_emissao": "2026-11-05", "situacao_id": x.emAberto,
		"itens": []map[string]any{{"item_id": det, "quantidade": "2", "custo_unit": "60,00", "em_embalagem": true}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, receber(x, id, qtdRec(1, "1")), 201)
	if saldo(t, c, x.b.loja, det) != "20" { // 8 + 12
		t.Fatalf("uma caixa = 12 unidades: %s", saldo(t, c, x.b.loja, det))
	}
	if ms := movsCompra(t, h, id); len(ms) != 1 || ms[0] != [3]string{"entrada", "12.000", "5.0000"} {
		t.Fatalf("a entrada vai em unidades de estoque, ao custo unitário: %v", ms)
	}
	r = receber(x, id, qtdRec(1, "2")) // só falta 1 caixa
	expect(t, r, 422)
}

// OE-20 com recebimento parcial: só o que chegou pode voltar ao fornecedor, e o recebimento cujo estoque já foi devolvido não se estorna.
func TestRecebimentoComDevolucaoAoFornecedor(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Receb Devolucao")
	c := x.c
	id := x.comprar(t, x.emAberto)
	r := c.do("GET", "/v1/compras-produtos/"+id+"/devolucao", nil)
	if r.M()["pode_devolver"] != false {
		t.Fatalf("nada chegou: nada a devolver: %s", r.Body)
	}
	expect(t, x.devolver(id, "1"), 409)

	rec := receber(x, id, qtdRec(1, "4"))
	expect(t, rec, 201)
	r = c.do("GET", "/v1/compras-produtos/"+id+"/devolucao", nil)
	if l := r.M()["itens"].([]any)[0].(map[string]any); r.M()["pode_devolver"] != true || l["comprado"] != "10" || l["disponivel"] != "4" {
		t.Fatalf("pode devolver só o recebido: %s", r.Body)
	}
	r = x.devolver(id, "5")
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "é possível devolver no máximo 4") || !strings.Contains(string(r.Body), "recebido 4") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	r = x.devolver(id, "4") // tudo o que chegou: 4 de 10 = 20,00
	expect(t, r, 201)
	if r.M()["valor"] != "20.00" || saldo(t, c, x.b.loja, x.esponja) != "8" {
		t.Fatalf("devolução do que chegou: %s", r.Body)
	}
	expect(t, x.devolver(id, "1"), 409) // nada mais a devolver
	expect(t, receber(x, id, qtdRec(1, "6")), 201)
	expect(t, x.devolver(id, "2"), 201) // devolvido 6
	// recebido 10, devolvido 8: estornar o 1º recebimento (4) deixaria 6 recebidos, menos que o devolvido
	rec1 := rec.M()["id"].(string)
	expect(t, x.devolver(id, "2"), 201) // devolvido 8
	r = c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos/"+rec1+"/estornar", nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "já foi devolvida ao fornecedor") {
		t.Fatalf("mensagem: %s", r.Body)
	}
}

// Estoque fechado: a entrada (e o estorno) de hoje são recusados e nada muda; a exceção libera.
func TestRecebimentoRespeitaFechamentoDoEstoque(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Receb Fechada")
	c := x.c
	id := x.comprar(t, x.emAberto)
	expect(t, receber(x, id, qtdRec(1, "3")), 201)
	fecharArea(t, c, "estoque", br.Hoje())
	r := receber(x, id, qtdRec(1, "2"))
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Período fechado") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM compra_recebimentos WHERE compra_id = $1`, id).Scan(&n)
	if n != 1 || saldo(t, c, x.b.loja, x.esponja) != "11" {
		t.Fatalf("a recusa não deixa efeito: %d recebimentos, saldo %s", n, saldo(t, c, x.b.loja, x.esponja))
	}
	var hist []map[string]any
	c.do("GET", "/v1/compras-produtos/"+id+"/recebimentos", nil).JSON(&hist)
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos/"+hist[0]["id"].(string)+"/estornar", nil), 409)
	expect(t, c.do("POST", "/v1/config/fechamento/excecoes", map[string]any{"area": "estoque", "minutos": 30, "motivo": "Recebimento"}), 201)
	expect(t, receber(x, id, qtdRec(1, "2")), 201)
}

// A situação convive com os recebimentos: faltando itens, não lança de novo o que chegou; com tudo recebido, só passa a valer
// (financeiro lançado, estoque intacto); voltar a uma situação sem lançamento estorna tudo, recebimentos incluídos.
func TestRecebimentoESituacao(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Receb Situacao")
	c := x.c
	id := x.comprar(t, x.emAberto)
	expect(t, receber(x, id, qtdRec(1, "4")), 201)
	trocar := func(sit string) resp {
		return c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": sit})
	}
	r := trocar(x.confirm)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "receba o restante") || saldo(t, c, x.b.loja, x.esponja) != "12" {
		t.Fatalf("faltando itens, não troca para quem lança estoque: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true}), 201)
	expect(t, trocar(x.confirm), 200)
	if saldo(t, c, x.b.loja, x.esponja) != "18" {
		t.Fatalf("a situação não lança de novo: %s", saldo(t, c, x.b.loja, x.esponja))
	}
	if len(contasDaOrigem(t, c, "pagar", "compra", id)) != 2 {
		t.Fatal("a situação lançou o financeiro (2 parcelas)")
	}
	compra := verCompra(t, c, id)
	if compra["estoque_lancado"] != true || compra["recebimento"] != "recebida" {
		t.Fatalf("compra confirmada: %v", compra)
	}
	var hist []map[string]any
	c.do("GET", "/v1/compras-produtos/"+id+"/recebimentos", nil).JSON(&hist)
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos/"+hist[0]["id"].(string)+"/estornar", nil), 409) // a situação já deu a entrada
	if ms := movsCompra(t, h, id); len(ms) != 2 {
		t.Fatalf("só os dois recebimentos movimentaram: %v", ms)
	}

	// volta a «Em aberto»: o estoque sai (estorno da compra inteira), o financeiro some e os recebimentos são desfeitos
	expect(t, trocar(x.emAberto), 200)
	if saldo(t, c, x.b.loja, x.esponja) != "8" || len(contasDaOrigem(t, c, "pagar", "compra", id)) != 0 {
		t.Fatalf("estorno: saldo %s", saldo(t, c, x.b.loja, x.esponja))
	}
	compra = verCompra(t, c, id)
	if compra["estoque_lancado"] != false || compra["recebimento"] != "pendente" || compra["tem_recebimento"] != false {
		t.Fatalf("compra desfeita: %v", compra)
	}
	c.do("GET", "/v1/compras-produtos/"+id+"/recebimentos", nil).JSON(&hist)
	if len(hist) != 2 || hist[0]["estornado"] != true || hist[1]["estornado"] != true {
		t.Fatalf("histórico mantém os recebimentos, estornados: %v", hist)
	}
	expect(t, receber(x, id, qtdRec(1, "4")), 201) // e dá para receber de novo
	if saldo(t, c, x.b.loja, x.esponja) != "12" {
		t.Fatal("novo recebimento")
	}
}

// «A chegar»: só o que falta de compras abertas e visíveis; o recebimento abate; cancelada e lançada não contam.
func TestAChegar(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "A Chegar")
	c := x.c
	id := x.comprar(t, x.emAberto)
	x.comprar(t, x.confirm) // lançada: não está a caminho
	lista := func(q string) map[string]any {
		r := c.do("GET", "/v1/compras-produtos/a-chegar"+q, nil)
		expect(t, r, 200)
		return r.M()
	}
	l := lista("")
	it := l["items"].([]any)
	if l["total"].(float64) != 1 || len(it) != 1 {
		t.Fatalf("a chegar: %v", l)
	}
	linha := it[0].(map[string]any)
	if linha["compra_id"] != id || linha["pedido"] != "10" || linha["recebido"] != "0" || linha["falta"] != "10" || linha["falta_estoque"] != "10" || linha["item_id"] != x.esponja {
		t.Fatalf("linha: %v", linha)
	}
	rr := receber(x, id, qtdRec(1, "4"))
	expect(t, rr, 201)
	linha = lista("?fornecedor_id=" + x.forn + "&item_id=" + x.esponja)["items"].([]any)[0].(map[string]any)
	if linha["recebido"] != "4" || linha["falta"] != "6" {
		t.Fatalf("depois do recebimento: %v", linha)
	}
	if lista("?item_id=00000000-0000-0000-0000-000000000000")["total"].(float64) != 0 {
		t.Fatal("filtro por produto")
	}
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	// com recebimento ativo não cancela (a mercadoria ficaria no estoque sem compra visível): estorna antes
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": sits[3]["id"]}), 409)
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos/"+rr.M()["id"].(string)+"/estornar", nil), 200)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": sits[3]["id"]}), 200) // Cancelada (oculta)
	if lista("")["total"].(float64) != 0 {
		t.Fatal("compra cancelada não está a caminho")
	}
	r := c.do("GET", "/v1/compras-produtos/"+id+"/recebimento", nil)
	if r.M()["pode_receber"] != false {
		t.Fatalf("cancelada não recebe: %s", r.Body)
	}
	expect(t, receber(x, id, qtdRec(1, "1")), 409)
	// compra toda recebida sai da lista
	id2 := x.comprar(t, x.emAberto)
	expect(t, c.do("POST", "/v1/compras-produtos/"+id2+"/recebimentos", map[string]any{"restante": true}), 201)
	if lista("")["total"].(float64) != 0 {
		t.Fatal("compra recebida inteira não está mais a caminho")
	}
}

func TestIsolamentoRecebimentosCompra(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Receb Iso A")
	bc, _ := h.empresa("Receb Iso B")
	id := x.comprar(t, x.emAberto)
	r := receber(x, id, qtdRec(1, "2"))
	expect(t, r, 201)
	rec := r.M()["id"].(string)

	expect(t, bc.do("GET", "/v1/compras-produtos/"+id+"/recebimento", nil), 404)
	expect(t, bc.do("GET", "/v1/compras-produtos/"+id+"/recebimentos", nil), 404)
	expect(t, bc.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true}), 404)
	expect(t, bc.do("POST", "/v1/compras-produtos/"+id+"/recebimentos/"+rec+"/estornar", nil), 404)
	var l map[string]any
	bc.do("GET", "/v1/compras-produtos/a-chegar", nil).JSON(&l)
	if l["total"].(float64) != 0 {
		t.Fatalf("a chegar de outra empresa: %v", l)
	}

	ctx := context.Background()
	var tenantB, lojaB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Receb Iso B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenantB).Scan(&lojaB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO compra_recebimentos (id, tenant_id, loja_id, codigo, compra_id) VALUES (gen_random_uuid(), $1, $2, 99, $3)`, tenantB, lojaB, id)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	for _, tabela := range []string{"compra_recebimentos", "compra_recebimento_itens"} {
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
func TestMCPRecebimentoCompra(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Receb MCP")
	c := x.c
	id := x.comprar(t, x.emAberto)
	ctx := context.Background()

	sl := h.sessaoMCP(t, c)
	res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_recebimento_compra", Arguments: map[string]any{"id": id}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"pendente":"10"`) {
		t.Fatalf("consultar_recebimento_compra: %v %v", err, res)
	}
	res, err = sl.CallTool(ctx, &mcp.CallToolParams{Name: "listar_a_chegar", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"falta":"10"`) {
		t.Fatalf("listar_a_chegar: %v %v", err, res)
	}
	if res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "registrar_recebimento_compra", Arguments: map[string]any{"compra_id": id, "itens": []map[string]any{qtdRec(1, "1")}}}); err == nil && !res.IsError {
		t.Fatalf("a chave só de leitura não recebe: %s", textoMCP(res))
	}

	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "registrar_recebimento_compra", Arguments: map[string]any{"compra_id": id, "observacao": "Primeira entrega", "itens": []map[string]any{qtdRec(1, "4")}}})
	if res.IsError || !strings.Contains(textoMCP(res), `"quantidade":"4"`) {
		t.Fatalf("registrar_recebimento_compra: %s", textoMCP(res))
	}
	if saldo(t, c, x.b.loja, x.esponja) != "12" {
		t.Fatal("estoque recebido pelo agente")
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "registrar_recebimento_compra", Arguments: map[string]any{"compra_id": id, "itens": []map[string]any{qtdRec(1, "7")}}})
	if !res.IsError { // o mesmo limite do HTTP
		t.Fatalf("receber mais que o pedido deveria falhar: %s", textoMCP(res))
	}
	var hist []map[string]any
	c.do("GET", "/v1/compras-produtos/"+id+"/recebimentos", nil).JSON(&hist)
	if len(hist) != 1 || hist[0]["observacao"] != "Primeira entrega" {
		t.Fatalf("o HTTP enxerga o recebimento do agente: %v", hist)
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "estornar_recebimento_compra", Arguments: map[string]any{"compra_id": id, "recebimento_id": hist[0]["id"]}})
	if res.IsError || !strings.Contains(textoMCP(res), `"estornado":true`) || saldo(t, c, x.b.loja, x.esponja) != "8" {
		t.Fatalf("estornar_recebimento_compra: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_recebimentos_compra", Arguments: map[string]any{"id": id}})
	if res.IsError || !strings.Contains(textoMCP(res), `"estornado":true`) {
		t.Fatalf("listar_recebimentos_compra: %s", textoMCP(res))
	}
}

// Receber e estornar recebimento respeitam a trava da situação da compra, como a troca de situação: grupo bloqueado não age e
// situação sem edição também não.
func TestRecebimentoRespeitaTravaDaSituacao(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Receb Trava")
	c := x.c
	loja := c.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"]
	r := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Compras restrito", "permissoes": []string{"estoque.compras.ver", "estoque.compras.editar"}})
	expect(t, r, 201)
	grupo := r.M()["id"]
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Conferente", "email": "conferente.rec@nitrous.test", "lojas": []any{loja}, "acesso": map[string]any{"permitir": true, "grupo_id": grupo, "senha": "conferente-123"}}), 201)
	r = h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "conferente.rec@nitrous.test", "senha": "conferente-123"})
	expect(t, r, 200)
	u := &client{h: h, token: r.M()["access_token"].(string)}

	r = c.do("POST", "/v1/situacoes-compra", map[string]any{"nome": "Conferida", "cor": "azul", "lancamento": "nao", "permite_edicao": true, "grupos_bloqueados": []any{grupo}})
	expect(t, r, 201)
	conferida := r.M()["id"].(string)
	id := x.comprar(t, conferida)
	corpo := map[string]any{"itens": []map[string]any{qtdRec(1, "4")}}
	r = u.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", corpo)
	expect(t, r, 403)
	if !strings.Contains(string(r.Body), "Conferida") || saldo(t, c, x.b.loja, x.esponja) != "8" {
		t.Fatalf("grupo bloqueado não recebe: %s (saldo %s)", r.Body, saldo(t, c, x.b.loja, x.esponja))
	}
	r = c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", corpo) // o dono (fora do grupo) recebe
	expect(t, r, 201)
	rec := r.M()["id"].(string)
	expect(t, u.do("POST", "/v1/compras-produtos/"+id+"/recebimentos/"+rec+"/estornar", nil), 403)
	if saldo(t, c, x.b.loja, x.esponja) != "12" {
		t.Fatalf("o estorno do grupo bloqueado não pode mexer no estoque: %s", saldo(t, c, x.b.loja, x.esponja))
	}

	// situação sem edição: nem receber nem estornar
	r = c.do("POST", "/v1/situacoes-compra", map[string]any{"nome": "Travada", "cor": "cinza", "lancamento": "nao", "permite_edicao": false})
	expect(t, r, 201)
	travada := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": travada}), 200)
	for _, caminho := range []string{"/recebimentos", "/recebimentos/" + rec + "/estornar"} {
		r = c.do("POST", "/v1/compras-produtos/"+id+caminho, func() any {
			if strings.HasSuffix(caminho, "/recebimentos") {
				return corpo
			}
			return nil
		}())
		expect(t, r, 409)
		if !strings.Contains(string(r.Body), "não permite edição") {
			t.Fatalf("situação sem edição em %s: %s", caminho, r.Body)
		}
	}
}

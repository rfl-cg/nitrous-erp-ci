package app_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func vendaArroz(t *testing.T, c *client, x cenarioVenda, qtd string, extra map[string]any) map[string]any {
	t.Helper()
	body := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": qtd}}}
	for k, v := range extra {
		body[k] = v
	}
	r := c.do("POST", "/v1/vendas", body)
	expect(t, r, 201)
	v := r.M()
	if extra == nil {
		for _, conta := range contasDaOrigem(t, c, "receber", "venda", v["id"].(string)) {
			expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+conta["id"].(string)+"/baixas", map[string]any{}), 200)
		}
	}
	return v
}

func TestDevolucaoEstornoETroca(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Devolucao")
	x := montarVendas(t, c)
	b := x.b
	forma := formasPorTipo(t, c)
	if forma["vale"] == "" {
		t.Fatal("a empresa deveria ter a forma de pagamento Vale-compra")
	}

	v := vendaArroz(t, c, x, "3", nil) // 3 × 15,60 = 46,80; saldo 8 → 5
	venda := v["id"].(string)
	if saldo(t, c, b.loja, x.arroz) != "5" {
		t.Fatal("a venda baixa o estoque")
	}

	// busca a venda: só o número da venda funciona por ora
	r := c.do("GET", "/v1/devolucoes/venda?numero=1", nil)
	expect(t, r, 200)
	info := r.M()
	itens := info["itens"].([]any)
	if info["pode_devolver"] != true || info["total"] != "46.80" || len(itens) != 1 || itens[0].(map[string]any)["disponivel"] != "3" || itens[0].(map[string]any)["valor_unit"] != "15.60" {
		t.Fatalf("busca da venda: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/devolucoes/venda?por=nfe&numero=1", nil), 422)
	expect(t, c.do("GET", "/v1/devolucoes/venda?numero=999", nil), 422)

	devolver := func(ordem int, qtd, tipo, destino string) resp {
		return c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": venda, "tipo": tipo, "destino": destino,
			"itens": []map[string]any{{"ordem": ordem, "quantidade": qtd}}})
	}

	// mais que o vendido, ou zero, ou linha que não existe
	expect(t, devolver(1, "4", "devolucao", "estorno"), 422)
	expect(t, devolver(1, "0", "devolucao", "estorno"), 422)
	expect(t, devolver(2, "1", "devolucao", "estorno"), 422)
	expect(t, devolver(1, "1", "devolucao", ""), 422)
	expect(t, devolver(1, "1", "troca", "estorno"), 422) // troca sempre vira vale

	// estorno: devolve o estoque e o dinheiro devolvido vira saída no Financeiro
	r = devolver(1, "1", "devolucao", "estorno")
	expect(t, r, 201)
	d1 := r.M()
	if d1["codigo"].(float64) != 1 || d1["valor"] != "15.60" || d1["vale_id"] != nil || d1["estoque_devolvido"] != true || d1["pedido_numero"].(float64) != 1 {
		t.Fatalf("devolução 1: %s", r.Body)
	}
	if saldo(t, c, b.loja, x.arroz) != "6" {
		t.Fatalf("a devolução devolve o estoque: %s", saldo(t, c, b.loja, x.arroz))
	}
	// o que já voltou não volta de novo
	expect(t, devolver(1, "3", "devolucao", "estorno"), 422)

	// segundo estorno: outro código e outra saída no Financeiro
	r = devolver(1, "1", "devolucao", "estorno")
	expect(t, r, 201)
	if r.M()["codigo"].(float64) != 2 || r.M()["lancou_financeiro"] != true {
		t.Fatalf("devolução 2: %s", r.Body)
	}

	// troca da última unidade: o valor vira vale-compra do cliente
	r = devolver(1, "1", "troca", "")
	expect(t, r, 201)
	d3 := r.M()
	vale := d3["vale_codigo"].(string)
	if d3["tipo"] != "troca" || d3["destino"] != "vale" || d3["valor"] != "15.60" || !strings.HasPrefix(vale, "VC-") || d3["vale_saldo"] != "15.60" {
		t.Fatalf("troca: %s", r.Body)
	}
	if saldo(t, c, b.loja, x.arroz) != "8" {
		t.Fatal("estoque volta inteiro")
	}

	// a venda inteira voltou
	r = c.do("GET", "/v1/devolucoes/venda?numero=1", nil)
	expect(t, r, 200)
	if r.M()["pode_devolver"] != false || r.M()["ja_devolvido"] != "46.80" || !strings.Contains(r.M()["motivo"].(string), "já foram devolvidos") {
		t.Fatalf("venda toda devolvida: %s", r.Body)
	}
	expect(t, devolver(1, "1", "devolucao", "estorno"), 409)

	// excluir a venda devolveria o estoque duas vezes
	expect(t, c.do("POST", "/v1/vendas/excluir", map[string]any{"ids": []string{venda}}), 409)
	if saldo(t, c, b.loja, x.arroz) != "8" {
		t.Fatal("a exclusão recusada não pode mexer no estoque")
	}

	// lista, filtros e aba da venda
	var l struct {
		Total int
		Soma  string
		Items []map[string]any
	}
	c.do("GET", "/v1/devolucoes", nil).JSON(&l)
	if l.Total != 3 || l.Soma != "46.80" || l.Items[0]["codigo"].(float64) != 3 {
		t.Fatalf("lista: %+v", l)
	}
	c.do("GET", "/v1/devolucoes?tipo=troca", nil).JSON(&l)
	if l.Total != 1 {
		t.Fatalf("filtro por tipo: %+v", l)
	}
	c.do("GET", "/v1/devolucoes?q=1&pedido_numero=1&valor_de=15,60", nil).JSON(&l)
	if l.Total != 3 {
		t.Fatalf("filtros: %+v", l)
	}
	c.do("GET", "/v1/devolucoes?pedido_numero=2", nil).JSON(&l)
	if l.Total != 0 {
		t.Fatalf("filtro por venda: %+v", l)
	}
	var da []map[string]any
	c.do("GET", "/v1/vendas/"+venda+"/devolucoes", nil).JSON(&da)
	if len(da) != 3 {
		t.Fatalf("aba da venda: %v", da)
	}
	expect(t, c.do("GET", "/v1/devolucoes/"+d3["id"].(string), nil), 200)

	// a troca paga a venda nova com o vale (e o restante em dinheiro)
	var vl map[string]any
	r = c.do("GET", "/v1/vales-compra/codigo/"+strings.ToLower(vale), nil)
	expect(t, r, 200)
	r.JSON(&vl)
	if vl["saldo"] != "15.60" || vl["origem"] != "devolucao" || vl["situacao"] != "ativo" || vl["cliente_id"] != x.cliente || vl["devolucao_codigo"].(float64) != 3 {
		t.Fatalf("vale: %s", r.Body)
	}
	parcs := func(valeCodigo, valor string) map[string]any {
		return map[string]any{"condicao": "parcelado", "parcelas": []map[string]any{
			{"vencimento": "2026-11-08", "valor": valor, "forma_id": forma["vale"], "vale_codigo": valeCodigo},
			{"vencimento": "2026-11-08", "valor": "15,60", "forma_id": forma["dinheiro"]}}}
	}
	// mais que o saldo
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}},
		"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "31,20", "forma_id": forma["vale"], "vale_codigo": vale}}})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "saldo de R$ 15,60") {
		t.Fatalf("saldo: %s", r.Body)
	}
	// vale de outro cliente / sem cliente
	r = c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Outra Pessoa", "documento": "52998224725"})
	expect(t, r, 201)
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": r.M()["id"], "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}, "condicao": "parcelado", "parcelas": parcs(vale, "15,60")["parcelas"]})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "é de outro cliente") {
		t.Fatalf("outro cliente: %s", r.Body)
	}
	// código inexistente e forma sem vale
	expect(t, c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}},
		"condicao": "parcelado", "parcelas": parcs("VC-NAOEXISTE", "15,60")["parcelas"]}), 422)
	expect(t, c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}},
		"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "15,60", "forma_id": forma["dinheiro"], "vale_codigo": vale}}}), 422)

	v2 := vendaArroz(t, c, x, "2", parcs(vale, "15,60"))
	if ps := v2["parcelas"].([]any); ps[0].(map[string]any)["vale_codigo"] != vale {
		t.Fatalf("parcela do vale: %v", ps)
	}
	c.do("GET", "/v1/vales-compra/codigo/"+vale, nil).JSON(&vl)
	mov := vl["movimentos"].([]any)
	if vl["saldo"] != "0.00" || vl["situacao"] != "usado" || len(mov) != 2 || mov[1].(map[string]any)["tipo"] != "uso" || mov[1].(map[string]any)["pedido_numero"].(float64) != 2 {
		t.Fatalf("vale usado: %v", vl)
	}
	expect(t, c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}, "condicao": "parcelado", "parcelas": parcs(vale, "15,60")["parcelas"]}), 422)

	// excluir a venda devolve o saldo ao vale
	expect(t, c.do("POST", "/v1/vendas/excluir", map[string]any{"ids": []string{v2["id"].(string)}}), 200)
	c.do("GET", "/v1/vales-compra/codigo/"+vale, nil).JSON(&vl)
	if vl["saldo"] != "15.60" || vl["situacao"] != "ativo" {
		t.Fatalf("vale depois de excluir a venda: %v", vl)
	}
	// cancelar o vale zera o saldo e impede o uso
	r = c.do("POST", "/v1/vales-compra/"+vl["id"].(string)+"/cancelar", nil)
	expect(t, r, 200)
	if r.M()["situacao"] != "cancelado" || r.M()["saldo"] != "0.00" {
		t.Fatalf("cancelar: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/vales-compra/"+vl["id"].(string)+"/cancelar", nil), 409)
	expect(t, c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}, "condicao": "parcelado", "parcelas": parcs(vale, "15,60")["parcelas"]}), 422)
}

func TestValeAvulsoEConcorrencia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Vale")
	x := montarVendas(t, c)
	forma := formasPorTipo(t, c)

	expect(t, c.do("POST", "/v1/vales-compra", map[string]any{"valor": "0"}), 422)
	r := c.do("POST", "/v1/vales-compra", map[string]any{"valor": "50,00", "observacao": "Cortesia"})
	expect(t, r, 201)
	vale, id := r.M()["codigo"].(string), r.M()["id"].(string)
	if r.M()["origem"] != "avulso" || r.M()["cliente_id"] != nil || r.M()["saldo"] != "50.00" {
		t.Fatalf("vale avulso: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/vales-compra", map[string]any{"valor": "10", "cliente_id": "00000000-0000-0000-0000-000000000001"}), 422)

	// qualquer pessoa usa na venda: vale + dinheiro
	venda := func(parcelas ...map[string]any) resp {
		return c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}},
			"condicao": "parcelado", "parcelas": parcelas})
	}
	r = venda(map[string]any{"vencimento": "2026-11-08", "valor": "20", "forma_id": forma["vale"], "vale_codigo": vale},
		map[string]any{"vencimento": "2026-11-08", "valor": "11,20", "forma_id": forma["dinheiro"]})
	expect(t, r, 201)
	if r.M()["total"] != "31.20" {
		t.Fatalf("venda com vale: %s", r.Body)
	}
	var vl map[string]any
	c.do("GET", "/v1/vales-compra/"+id, nil).JSON(&vl)
	if vl["saldo"] != "30.00" {
		t.Fatalf("saldo depois da venda: %v", vl["saldo"])
	}
	// o vale não gera troco: pagar mais que o total com vale é recusado
	expect(t, venda(map[string]any{"vencimento": "2026-11-08", "valor": "40", "forma_id": forma["vale"], "vale_codigo": vale}), 422)
	// sem o código
	expect(t, venda(map[string]any{"vencimento": "2026-11-08", "valor": "31,20", "forma_id": forma["vale"]}), 422)

	// concorrência: saldo 30 e 6 vendas de 10 ao mesmo tempo: só 3 passam, o saldo nunca fica negativo
	var wg sync.WaitGroup
	var mu sync.Mutex
	codigos := map[int]int{}
	amostra := ""
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}},
				"condicao": "parcelado", "parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "10", "forma_id": forma["vale"], "vale_codigo": vale},
					{"vencimento": "2026-11-08", "valor": "5,60", "forma_id": forma["dinheiro"]}}})
			mu.Lock()
			codigos[r.Status]++
			if r.Status != 201 && r.Status != 409 {
				amostra = string(r.Body)
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	c.do("GET", "/v1/vales-compra/"+id, nil).JSON(&vl)
	if codigos[201] != 3 || vl["saldo"] != "0.00" || vl["situacao"] != "usado" {
		t.Fatalf("concorrência: respostas %v (%s), vale %v", codigos, amostra, vl)
	}
	usos := 0
	for _, m := range vl["movimentos"].([]any) {
		if m.(map[string]any)["tipo"] == "uso" {
			usos++
		}
	}
	if usos != 4 { // a venda de vale + dinheiro e as 3 da concorrência
		t.Fatalf("movimentos de uso: %d", usos)
	}

	// lista do vale
	var l struct {
		Total      int
		SaldoTotal string `json:"saldo_total"`
	}
	c.do("GET", "/v1/vales-compra?situacao=usado", nil).JSON(&l)
	if l.Total != 1 || l.SaldoTotal != "0.00" {
		t.Fatalf("lista de vales: %+v", l)
	}
	c.do("GET", "/v1/vales-compra?q="+strings.ToLower(vale), nil).JSON(&l)
	if l.Total != 1 {
		t.Fatalf("busca por código: %+v", l)
	}
}

func TestIsolamentoDevolucoes(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Devolucoes A")
	bc, _ := h.empresa("Devolucoes B")
	xa := montarVendas(t, a)
	v := vendaArroz(t, a, xa, "2", nil)
	r := a.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": v["id"], "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}})
	expect(t, r, 201)
	dev, vale, valeCod := r.M()["id"].(string), r.M()["vale_id"].(string), r.M()["vale_codigo"].(string)

	var l struct{ Total int }
	bc.do("GET", "/v1/devolucoes", nil).JSON(&l)
	if l.Total != 0 {
		t.Fatal("B viu devoluções da A")
	}
	bc.do("GET", "/v1/vales-compra", nil).JSON(&l)
	if l.Total != 0 {
		t.Fatal("B viu vales da A")
	}
	expect(t, bc.do("GET", "/v1/devolucoes/"+dev, nil), 404)
	expect(t, bc.do("GET", "/v1/vales-compra/"+vale, nil), 404)
	expect(t, bc.do("GET", "/v1/vales-compra/codigo/"+valeCod, nil), 404)
	expect(t, bc.do("POST", "/v1/vales-compra/"+vale+"/cancelar", nil), 404)
	expect(t, bc.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": v["id"], "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 404)

	// o vale da A não paga venda da B
	xb := montarVendas(t, bc)
	fb := formasPorTipo(t, bc)
	expect(t, bc.do("POST", "/v1/vendas", map[string]any{"data": "2026-11-08", "itens": []map[string]any{{"item_id": xb.arroz, "quantidade": "1"}},
		"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "15,60", "forma_id": fb["vale"], "vale_codigo": valeCod}}}), 422)

	ctx := context.Background()
	var tenantB, lojaB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Devolucoes B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenantB).Scan(&lojaB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO devolucoes (id, tenant_id, loja_id, codigo, pedido_id, tipo, destino, valor) VALUES (gen_random_uuid(), $1, $2, 99, $3, 'devolucao', 'estorno', 1)`, tenantB, lojaB, v["id"])
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	for _, tabela := range []string{"vales_compra", "devolucoes", "devolucao_itens", "vale_movimentos"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}

func TestMCPDevolucao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja MCP Devolucao")
	x := montarVendas(t, c)
	v := vendaArroz(t, c, x, "2", nil)
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "registrar_devolucao", Arguments: map[string]any{"pedido_id": v["id"], "tipo": "devolucao", "destino": "vale",
		"itens": []map[string]any{{"ordem": 1, "quantidade": "2"}}}})
	if res.IsError || !strings.Contains(textoMCP(res), `"valor":"31.20"`) {
		t.Fatalf("registrar_devolucao: %s", textoMCP(res))
	}
	vale := strings.Split(strings.Split(textoMCP(res), `"vale_codigo":"`)[1], `"`)[0]
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_vale_compra", Arguments: map[string]any{"codigo": vale}})
	if res.IsError || !strings.Contains(textoMCP(res), `"saldo":"31.20"`) {
		t.Fatalf("consultar_vale_compra: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "registrar_devolucao", Arguments: map[string]any{"pedido_id": v["id"], "tipo": "devolucao", "destino": "vale",
		"itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}})
	if !res.IsError {
		t.Fatalf("devolver de novo deveria falhar: %s", textoMCP(res))
	}
	if saldo(t, c, x.b.loja, x.arroz) != "8" {
		t.Fatal("estoque devolvido pelo agente")
	}
}

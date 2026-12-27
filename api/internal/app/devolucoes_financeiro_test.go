package app_test

import (
	"context"
	"maps"
	"nitrous/api/migrations"
	"strings"
	"sync"
	"testing"
)

// vendaAPrazo cria uma venda concretizada de arroz (15,60 a unidade) com uma conta a receber por valor informado, todas em aberto.
func vendaAPrazo(t *testing.T, c *client, x cenarioVenda, qtd string, valores ...string) string {
	t.Helper()
	return vendaAPrazoCom(t, c, x, nil, nil, qtd, valores...)
}

// vendaAPrazoCom é o vendaAPrazo com campos a mais no pedido (vendedor, data) e em cada parcela (desconto por antecipação).
func vendaAPrazoCom(t *testing.T, c *client, x cenarioVenda, pedido, parcela map[string]any, qtd string, valores ...string) string {
	t.Helper()
	forma := formasPorTipo(t, c)
	ps := []map[string]any{}
	for i, v := range valores {
		// a cada 30 dias a partir de hoje: com data fixa a parcela venceria e passaria de «em_aberto» para «atrasado»
		p := map[string]any{"vencimento": diaRelogio(30 * (i + 1)), "valor": v, "forma_id": forma["boleto"]}
		maps.Copy(p, parcela)
		ps = append(ps, p)
	}
	body := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": x.sitVen["Concretizada"],
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": qtd}}, "parcelas": ps}
	if len(ps) > 1 {
		body["condicao"] = "parcelado"
	}
	maps.Copy(body, pedido)
	r := c.do("POST", "/v1/vendas", body)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func devolverItem(c *client, venda, qtd, destino string) resp {
	return c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": venda, "tipo": "devolucao", "destino": destino, "itens": []map[string]any{{"ordem": 1, "quantidade": qtd}}})
}

// Devolução parcial abate a parcela em aberto da última para a primeira; a parcela zerada some e o valor abatido não volta ao cliente.
func TestDevolucaoParcialAbateParcelaEmAberto(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Dev Abate")
	x := montarVendas(t, c)
	venda := vendaAPrazo(t, c, x, "2", "20,00", "11,20") // 31,20

	r := devolverItem(c, venda, "1", "vale") // 15,60: zera a 2ª (11,20) e tira 4,40 da 1ª
	expect(t, r, 201)
	d := r.M()
	if d["valor"] != "15.60" || d["abatido"] != "15.60" || d["a_devolver"] != "0.00" || d["vale_id"] != nil || d["lancou_financeiro"] != false {
		t.Fatalf("devolução abatida: %s", r.Body)
	}
	cs := contasDaOrigem(t, c, "receber", "venda", venda)
	if len(cs) != 1 || cs[0]["valor"] != "15.60" || cs[0]["status"] != "em_aberto" || cs[0]["parcela"].(float64) != 1 {
		t.Fatalf("contas depois da devolução parcial: %v", cs)
	}

	// a 2ª devolução abate o resto; sem contas em aberto, nada sobra
	r = devolverItem(c, venda, "1", "estorno")
	expect(t, r, 201)
	if r.M()["abatido"] != "15.60" || r.M()["a_devolver"] != "0.00" {
		t.Fatalf("segunda devolução: %s", r.Body)
	}
	if n := len(contasDaOrigem(t, c, "receber", "venda", venda)); n != 0 {
		t.Fatalf("a venda toda devolvida não deixa conta em aberto: %d", n)
	}
}

// Devolução total estorna todas as contas em aberto; o cliente nunca pagou, então não há estorno em dinheiro.
func TestDevolucaoTotalEstornaContasEmAberto(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Dev Total")
	x := montarVendas(t, c)
	venda := vendaAPrazo(t, c, x, "2", "15,60", "15,60")

	r := devolverItem(c, venda, "2", "estorno")
	expect(t, r, 201)
	d := r.M()
	if d["valor"] != "31.20" || d["abatido"] != "31.20" || d["a_devolver"] != "0.00" || d["lancou_financeiro"] != false {
		t.Fatalf("devolução total: %s", r.Body)
	}
	if n := len(contasDaOrigem(t, c, "receber", "venda", venda)); n != 0 {
		t.Fatalf("contas em aberto deviam ser estornadas: %d", n)
	}
	if n := len(contasDaOrigem(t, c, "pagar", "devolucao", d["id"].(string))); n != 0 {
		t.Fatalf("sem estorno em dinheiro não há lançamento de saída: %d", n)
	}
}

// Parcela já baixada não muda: o valor devolvido dela sai como vale (ou dinheiro). A baixa parcial abate só o que falta.
func TestDevolucaoParcelaBaixadaFicaIntacta(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Dev Baixada")
	x := montarVendas(t, c)
	venda := vendaAPrazo(t, c, x, "2", "15,60", "15,60")
	cs := contasDaOrigem(t, c, "receber", "venda", venda)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+cs[0]["id"].(string)+"/baixas", map[string]any{}), 200)

	r := devolverItem(c, venda, "2", "vale") // 31,20: 15,60 abatem a 2ª e 15,60 já foram recebidos
	expect(t, r, 201)
	d := r.M()
	if d["valor"] != "31.20" || d["abatido"] != "15.60" || d["a_devolver"] != "15.60" || d["vale_saldo"] != "15.60" {
		t.Fatalf("devolução com parcela baixada: %s", r.Body)
	}
	cs = contasDaOrigem(t, c, "receber", "venda", venda)
	if len(cs) != 1 || cs[0]["valor"] != "15.60" || cs[0]["status"] != "confirmado" || cs[0]["valor_pago"] != "15.60" {
		t.Fatalf("a parcela baixada não muda: %v", cs)
	}

	// baixa parcial de 5,00 na parcela: a devolução abate só os 10,60 que faltam e o resto volta em vale
	venda2 := vendaAPrazo(t, c, x, "2", "15,60", "15,60")
	cs = contasDaOrigem(t, c, "receber", "venda", venda2)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+cs[0]["id"].(string)+"/baixas", map[string]any{"valor": "5,00"}), 200)
	r = devolverItem(c, venda2, "2", "vale")
	expect(t, r, 201)
	if r.M()["abatido"] != "26.20" || r.M()["a_devolver"] != "5.00" || r.M()["vale_saldo"] != "5.00" {
		t.Fatalf("devolução com baixa parcial: %s", r.Body)
	}
	cs = contasDaOrigem(t, c, "receber", "venda", venda2)
	if len(cs) != 1 || cs[0]["valor"] != "5.00" || cs[0]["valor_pago"] != "5.00" || cs[0]["status"] != "confirmado" {
		t.Fatalf("parcela parcialmente baixada fecha no valor recebido: %v", cs)
	}
}

// vendaRecebida cria uma venda concretizada de arroz (15,60 a unidade) com uma única conta a receber, já baixada.
func vendaRecebida(t *testing.T, c *client, x cenarioVenda, qtd, valor string) string {
	t.Helper()
	venda := vendaAPrazo(t, c, x, qtd, valor)
	cs := contasDaOrigem(t, c, "receber", "venda", venda)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+cs[0]["id"].(string)+"/baixas", map[string]any{}), 200)
	return venda
}

// O estorno em dinheiro de uma venda já recebida vira lançamento de saída no Financeiro (sem caixa, sem PDV).
func TestDevolucaoEstornoGeraLancamentoDeSaida(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Dev Saida")
	x := montarVendas(t, c)
	venda := vendaRecebida(t, c, x, "3", "46,80")

	r := devolverItem(c, venda, "1", "estorno")
	expect(t, r, 201)
	d := r.M()
	if d["abatido"] != "0.00" || d["a_devolver"] != "15.60" || d["lancou_financeiro"] != true {
		t.Fatalf("estorno: %s", r.Body)
	}
	ps := contasDaOrigem(t, c, "pagar", "devolucao", d["id"].(string))
	if len(ps) != 1 || ps[0]["valor"] != "15.60" || ps[0]["status"] != "confirmado" || ps[0]["plano_conta_codigo"] != "1.2.4" || ps[0]["forma_nome"] != "Dinheiro" ||
		ps[0]["origem"] != "devolucao" || !strings.Contains(ps[0]["descricao"].(string), "Devolução nº 1 da venda nº") {
		t.Fatalf("lançamento do estorno: %v", ps)
	}
	// a conta a receber da venda (já recebida) continua como estava
	rs := contasDaOrigem(t, c, "receber", "venda", venda)
	if len(rs) != 1 || rs[0]["valor"] != "46.80" || rs[0]["status"] != "confirmado" {
		t.Fatalf("recebimento da venda: %v", rs)
	}
	// o lançamento da devolução não se exclui nem se edita pelo financeiro
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/excluir", map[string]any{"ids": []string{ps[0]["id"].(string)}}), 409)
	expect(t, c.do("GET", "/v1/financeiro/contas-a-pagar?origem=devolucao", nil), 200)
	var det map[string]any
	c.do("GET", "/v1/devolucoes/"+d["id"].(string), nil).JSON(&det)
	if det["lancou_financeiro"] != true || det["abatido"] != "0.00" {
		t.Fatalf("devolução lida de novo: %v", det)
	}

	// uma segunda devolução gera outra saída, ligada a ela
	r = devolverItem(c, venda, "1", "estorno")
	expect(t, r, 201)
	if r.M()["lancou_financeiro"] != true || len(contasDaOrigem(t, c, "pagar", "devolucao", r.M()["id"].(string))) != 1 {
		t.Fatalf("segundo estorno: %s", r.Body)
	}
}

// A venda paga com vale entra confirmada: devolver não deixa conta a receber órfã nem muda a parcela do vale.
func TestDevolucaoDeVendaPagaComVale(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Dev Vale Fin")
	x := montarVendas(t, c)
	forma := formasPorTipo(t, c)
	r := c.do("POST", "/v1/vales-compra", map[string]any{"valor": "20,00", "cliente_id": x.cliente})
	expect(t, r, 201)
	vale := r.M()["codigo"].(string)
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": x.sitVen["Concretizada"],
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}, "condicao": "parcelado", "parcelas": []map[string]any{
			{"vencimento": diaRelogio(30), "valor": "20,00", "forma_id": forma["vale"], "vale_codigo": vale},
			{"vencimento": diaRelogio(60), "valor": "11,20", "forma_id": forma["boleto"]}}})
	expect(t, r, 201)
	venda := r.M()["id"].(string)
	cs := contasDaOrigem(t, c, "receber", "venda", venda)
	if len(cs) != 2 || cs[0]["status"] != "confirmado" || cs[1]["status"] != "em_aberto" {
		t.Fatalf("a parcela do vale entra confirmada: %v", cs)
	}

	r = devolverItem(c, venda, "2", "vale") // 31,20: abate o boleto (11,20); o resto (20,00) já tinha sido pago com o vale
	expect(t, r, 201)
	if r.M()["abatido"] != "11.20" || r.M()["a_devolver"] != "20.00" || r.M()["vale_saldo"] != "20.00" {
		t.Fatalf("devolução da venda paga com vale: %s", r.Body)
	}
	cs = contasDaOrigem(t, c, "receber", "venda", venda)
	if len(cs) != 1 || cs[0]["valor"] != "20.00" || cs[0]["status"] != "confirmado" {
		t.Fatalf("só a parcela do vale (confirmada) resta: %v", cs)
	}
	// gerar o vale não mexe no caixa nem no financeiro de saída
	if n := len(contasDaOrigem(t, c, "pagar", "devolucao", r.M()["id"].(string))); n != 0 {
		t.Fatalf("vale não gera saída: %d", n)
	}
}

// A venda com devolução abatida não ressuscita o que foi abatido: nem ao editar, nem ao cancelar e reabrir.
func TestVendaDevolvidaNaoRefazContasAbatidas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Dev Edita")
	x := montarVendas(t, c)
	forma := formasPorTipo(t, c)
	// situação que só lança financeiro: cancelar e reabrir não mexe no estoque (que a devolução já travou)
	r := c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "A receber", "cor": "azul", "lanca_financeiro": true})
	expect(t, r, 201)
	aReceber := r.M()["id"].(string)
	venc1, venc2 := diaRelogio(30), diaRelogio(60) // a partir de hoje: o mesmo corpo vai no POST e no PUT
	corpo := func(obs string) map[string]any {
		return map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "observacoes": obs, "situacao_id": aReceber,
			"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}, "condicao": "parcelado", "parcelas": []map[string]any{
				{"vencimento": venc1, "valor": "15,60", "forma_id": forma["boleto"]}, {"vencimento": venc2, "valor": "15,60", "forma_id": forma["boleto"]}}}
	}
	r = c.do("POST", "/v1/vendas", corpo(""))
	expect(t, r, 201)
	venda := r.M()["id"].(string)
	expect(t, devolverItem(c, venda, "1", "vale"), 201)

	expect(t, c.do("PUT", "/v1/vendas/"+venda, corpo("Só a observação")), 200)
	if cs := contasDaOrigem(t, c, "receber", "venda", venda); len(cs) != 1 || cs[0]["valor"] != "15.60" {
		t.Fatalf("a edição não refaz as contas: %v", cs)
	}
	expect(t, c.do("PUT", "/v1/vendas/"+venda+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 200)
	if n := len(contasDaOrigem(t, c, "receber", "venda", venda)); n != 0 {
		t.Fatalf("cancelar estorna as contas: %d", n)
	}
	expect(t, c.do("PUT", "/v1/vendas/"+venda+"/situacao", map[string]any{"situacao_id": aReceber}), 200)
	cs := contasDaOrigem(t, c, "receber", "venda", venda)
	if len(cs) != 1 || cs[0]["valor"] != "15.60" || cs[0]["parcela"].(float64) != 1 {
		t.Fatalf("reabrir a venda volta sem o valor devolvido: %v", cs)
	}
}

// Duas devoluções simultâneas da mesma venda não abatem duas vezes; a baixa ao mesmo tempo da devolução nunca passa do que se deve.
func TestDevolucaoConcorrenteNaoAbateDuasVezes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Dev Concorrente")
	x := montarVendas(t, c)

	// 3 devoluções de 1 unidade ao mesmo tempo numa venda de 2: só 2 passam e o abatimento fecha em 31,20
	venda := vendaAPrazo(t, c, x, "2", "15,60", "15,60")
	var wg sync.WaitGroup
	var mu sync.Mutex
	codigos := map[int]int{}
	amostra := ""
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := devolverItem(c, venda, "1", "vale")
			mu.Lock()
			codigos[r.Status]++
			if r.Status != 201 && r.Status != 422 && r.Status != 409 {
				amostra = string(r.Body)
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	if codigos[201] != 2 || amostra != "" {
		t.Fatalf("devoluções simultâneas: %v (%s)", codigos, amostra)
	}
	if n := len(contasDaOrigem(t, c, "receber", "venda", venda)); n != 0 {
		t.Fatalf("as duas devoluções abatem o total uma vez só: sobraram %d contas", n)
	}
	var l struct {
		Total int
		Soma  string
	}
	c.do("GET", "/v1/devolucoes", nil).JSON(&l)
	if l.Total != 2 || l.Soma != "31.20" {
		t.Fatalf("devoluções gravadas: %+v", l)
	}

	// devolução e baixa da mesma conta ao mesmo tempo: o que foi recebido nunca passa do valor da conta
	venda2 := vendaAPrazo(t, c, x, "2", "31,20")
	conta := contasDaOrigem(t, c, "receber", "venda", venda2)[0]["id"].(string)
	var rd, rb resp
	wg.Add(2)
	go func() { defer wg.Done(); rd = devolverItem(c, venda2, "1", "vale") }()
	go func() {
		defer wg.Done()
		rb = c.do("POST", "/v1/financeiro/contas-a-receber/"+conta+"/baixas", map[string]any{})
	}()
	wg.Wait()
	expect(t, rd, 201)
	expect(t, rb, 200)
	var det map[string]any
	c.do("GET", "/v1/financeiro/contas-a-receber/"+conta, nil).JSON(&det)
	abatido, _ := rd.M()["abatido"].(string)
	// baixa antes: valor 31,20, pago 31,20, abatido 0 (15,60 voltam em vale); devolução antes: valor 15,60, pago 15,60, abatido 15,60
	ok := (det["valor"] == "31.20" && abatido == "0.00") || (det["valor"] == "15.60" && abatido == "15.60")
	if !ok || det["valor_pago"] != det["valor"] || det["saldo"] != "0.00" || det["status"] != "confirmado" {
		t.Fatalf("baixa x devolução: conta %v, abatido %s", det, abatido)
	}
}

func TestDevolucaoRevisaoBloqueiaEdicaoFinanceira(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao edicao")
	x := montarVendas(t, c)
	forma := formasPorTipo(t, c)
	sit := c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Somente financeiro", "cor": "azul", "lanca_financeiro": true})
	expect(t, sit, 201)
	situacao := sit.M()["id"].(string)
	venc1, venc2 := diaRelogio(30), diaRelogio(150) // a partir de hoje: a data nova do PUT difere da original
	corpo := func(venc, f string) map[string]any {
		return map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": situacao, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}, "parcelas": []map[string]any{{"vencimento": venc, "valor": "31,20", "forma_id": f}}}
	}
	r := c.do("POST", "/v1/vendas", corpo(venc1, forma["boleto"]))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, devolverItem(c, id, "1", "vale"), 201)
	for _, body := range []map[string]any{corpo(venc2, forma["boleto"]), corpo(venc1, forma["dinheiro"])} {
		r = c.do("PUT", "/v1/vendas/"+id, body)
		expect(t, r, 409)
		if !strings.Contains(string(r.Body), "abatimento") {
			t.Fatalf("mensagem: %s", r.Body)
		}
	}
	cs := contasDaOrigem(t, c, "receber", "venda", id)
	if len(cs) != 1 || cs[0]["valor"] != "15.60" || cs[0]["vencimento"] != venc1 {
		t.Fatalf("contas: %v", cs)
	}
}

func TestDevolucaoRevisaoDownPreservaSaida(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao rollback")
	x := montarVendas(t, c)
	venda := vendaRecebida(t, c, x, "1", "15,60")
	d := devolverItem(c, venda, "1", "estorno")
	expect(t, d, 201)
	id := d.M()["id"].(string)
	ctx := context.Background()
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	sql, err := migrations.FS.ReadFile("0029_devolucao_financeiro.sql")
	if err != nil {
		t.Fatal(err)
	}
	down := strings.Split(string(sql), "-- +goose Down")[1]
	if _, err = tx.Exec(ctx, down); err != nil {
		t.Fatalf("rollback com saida existente: %v", err)
	}
	var origem, obs, valor string
	var baixas int
	err = tx.QueryRow(ctx, `SELECT origem,coalesce(observacao,''),valor::text,(SELECT count(*) FROM lancamento_baixas b WHERE b.lancamento_id=l.id AND b.estornada_em IS NULL) FROM lancamentos l WHERE origem_id=$1`, id).Scan(&origem, &obs, &valor, &baixas)
	if err != nil {
		t.Fatal(err)
	}
	if origem != "manual" || !strings.Contains(obs, id) || valor != "15.60" || baixas != 1 {
		t.Fatalf("saida apos rollback: %s %s %s %d", origem, obs, valor, baixas)
	}
}

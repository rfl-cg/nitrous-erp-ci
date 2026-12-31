package app_test

import (
	"sync"
	"testing"
)

// credFix monta empresa, cliente e atalhos para os testes do crédito do cliente.
type credFix struct {
	c   *client
	b   finBase
	cli string
}

func montarCred(t *testing.T, h *harness, nome string) credFix {
	t.Helper()
	c, _ := h.empresa(nome)
	b := montarFin(t, c)
	r := c.do("POST", "/v1/clientes", clientePJ("42407426000104", "Cliente "+nome))
	expect(t, r, 201)
	return credFix{c: c, b: b, cli: r.M()["id"].(string)}
}

func (x credFix) adiantar(t *testing.T, valor, data string) map[string]any {
	t.Helper()
	r := x.c.do("POST", "/v1/financeiro/creditos-cliente", map[string]any{"cliente_id": x.cli, "valor": valor, "data": data, "conta_bancaria_id": x.b.conta, "forma_pagamento_id": x.b.din})
	expect(t, r, 201)
	return r.M()
}

func (x credFix) receber(t *testing.T, valor, venc string) string {
	t.Helper()
	return novoLanc(t, x.c, "receber", x.b.receber(map[string]any{"valor": valor, "competencia": "2020-05-01", "vencimento": venc, "pessoa_id": x.cli}))
}

func (x credFix) saldo(t *testing.T) string {
	t.Helper()
	return x.c.do("GET", "/v1/financeiro/clientes/"+x.cli+"/credito", nil).M()["saldo"].(string)
}

// H1: dois usos ao mesmo tempo, ou um uso e um cancelamento, nunca passam do saldo do crédito.
func TestCreditoClienteConcorrencia(t *testing.T) {
	h := setup(t)
	x := montarCred(t, h, "Credito Concorrencia")
	c := x.c

	x.adiantar(t, "100,00", "2020-05-10")
	var ids []string
	for i := 0; i < 4; i++ {
		ids = append(ids, x.receber(t, "100,00", "2020-05-20"))
	}
	status := make([]int, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status[i] = c.do("POST", "/v1/financeiro/contas-a-receber/"+id+"/baixas", map[string]any{"usar_credito": true, "valor": "100,00", "data": "2020-05-12"}).Status
		}()
	}
	wg.Wait()
	ok := 0
	for _, s := range status {
		if s == 200 {
			ok++
		}
	}
	if ok != 1 || x.saldo(t) != "0.00" {
		t.Fatalf("quatro usos de R$ 100 em um crédito de R$ 100: status %v, saldo %s", status, x.saldo(t))
	}

	// um uso contra o cancelamento do mesmo crédito: só um dos dois vence
	for rodada := 0; rodada < 3; rodada++ {
		cred := x.adiantar(t, "60,00", "2020-05-10")
		lid := x.receber(t, "60,00", "2020-05-25")
		var usar, cancelar int
		wg.Add(2)
		go func() {
			defer wg.Done()
			usar = c.do("POST", "/v1/financeiro/contas-a-receber/"+lid+"/baixas", map[string]any{"usar_credito": true, "valor": "60,00", "data": "2020-05-12"}).Status
		}()
		go func() {
			defer wg.Done()
			cancelar = c.do("POST", "/v1/financeiro/creditos-cliente/"+cred["id"].(string)+"/cancelar", nil).Status
		}()
		wg.Wait()
		if (usar == 200) == (cancelar == 200) {
			t.Fatalf("rodada %d: o uso (%d) e o cancelamento (%d) não podem os dois vencer nem os dois falhar", rodada, usar, cancelar)
		}
		if usar == 200 {
			// o crédito foi gasto: a conta quitou e o saldo do cliente voltou a zero
			if s := x.saldo(t); s != "0.00" {
				t.Fatalf("rodada %d: saldo %s depois do uso", rodada, s)
			}
		} else if s := x.saldo(t); s != "0.00" || statusLanc(t, c, "receber", lid) == "confirmado" {
			t.Fatalf("rodada %d: cancelado, saldo %s", rodada, s)
		}
	}
}

// M1: o cartão «recebidos» das listas e o relatório não contam o valor pago com crédito de novo (ele já entrou como adiantamento).
func TestCreditoClienteListasSemDuploRecebido(t *testing.T) {
	h := setup(t)
	x := montarCred(t, h, "Credito Listas")
	c := x.c
	x.adiantar(t, "300,00", "2020-05-10")
	lid := x.receber(t, "300,00", "2020-05-20")
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+lid+"/baixas", map[string]any{"usar_credito": true, "data": "2020-05-12"}), 200)

	var pg struct {
		Resumo struct {
			Pagos struct {
				Valor string `json:"valor"`
			} `json:"pagos"`
		} `json:"resumo"`
	}
	c.do("GET", "/v1/financeiro/contas-a-receber?de=2020-05-01&ate=2020-05-31", nil).JSON(&pg)
	if pg.Resumo.Pagos.Valor != "300.00" {
		t.Fatalf("cartão de recebidos: %s (esperava só o adiantamento, 300.00)", pg.Resumo.Pagos.Valor)
	}
	var rel map[string]any
	c.do("GET", "/v1/financeiro/contas-a-receber/"+lid, nil).JSON(&rel)
	if rel["valor_pago"] != "300.00" || rel["status"] != "confirmado" {
		t.Fatalf("a conta continua quitada: %v", rel)
	}
	if s := contaSaldo(t, c, x.b.conta); s != "300.00" {
		t.Fatalf("caixa: %s", s)
	}
}

// M2: excedente numa baixa com tarifa. O banco credita o líquido (100 - tarifa 2 + excedente 25) em duas linhas; cada baixa se concilia com a sua
// linha. Estornar a baixa original NÃO desfaz o excedente: o dinheiro a mais continua recebido e o crédito do cliente fica (desfaz-se pelo cancelamento).
func TestCreditoClienteExcedenteComTarifaConciliacao(t *testing.T) {
	h := setup(t)
	x := montarCred(t, h, "Credito Excedente Conc")
	c, b := x.c, x.b
	lid := novoLanc(t, c, "receber", b.receber(map[string]any{"valor": "100,00", "vencimento": "2026-11-10", "pessoa_id": x.cli}))
	r := c.do("POST", "/v1/financeiro/contas-a-receber/"+lid+"/baixas", map[string]any{"data": "2026-11-10", "valor": "100,00", "tarifa": "2,00", "excedente": "25,00", "conta_bancaria_id": b.conta})
	expect(t, r, 200)
	baixa := r.M()["baixas"].([]any)[0].(map[string]any)["id"].(string)
	if s := contaSaldo(t, c, b.conta); s != "123.00" || x.saldo(t) != "25.00" {
		t.Fatalf("conta %s, crédito %s (esperava 98 + 25 e 25)", s, x.saldo(t))
	}
	var lista struct {
		Items []map[string]any
	}
	c.do("GET", "/v1/financeiro/creditos-cliente", nil).JSON(&lista)
	if len(lista.Items) != 1 || lista.Items[0]["origem"] != "excedente" {
		t.Fatalf("lista: %v", lista.Items)
	}
	lidExc := lista.Items[0]["lancamento_id"].(string)
	var exc struct {
		Baixas []struct {
			ID string `json:"id"`
		} `json:"baixas"`
	}
	c.do("GET", "/v1/financeiro/contas-a-receber/"+lidExc, nil).JSON(&exc)

	extrato, _ := importarOFX(t, c, b.conta, lancOFX{"20261110", "98.00", "L1", "CARTAO LIQUIDACAO"}, lancOFX{"20261110", "25.00", "L2", "CARTAO EXCEDENTE"})
	ls, _ := linhasLote(t, c, extrato)
	base := "/v1/financeiro/extratos/" + extrato + "/linhas/"
	expect(t, c.do("POST", base+ls["L1"].ID+"/conciliar", map[string]any{"lancamento_id": lid, "baixa_id": baixa}), 200)
	expect(t, c.do("POST", base+ls["L2"].ID+"/conciliar", map[string]any{"lancamento_id": lidExc, "baixa_id": exc.Baixas[0].ID}), 200)

	// desfazer a conciliação e estornar a baixa original: o excedente fica
	expect(t, c.do("POST", base+ls["L1"].ID+"/desfazer", nil), 200)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+lid+"/cancelar-confirmacao", map[string]any{"baixa_id": baixa}), 200)
	if s := contaSaldo(t, c, b.conta); s != "25.00" || x.saldo(t) != "25.00" {
		t.Fatalf("depois do estorno da baixa original: conta %s, crédito %s", s, x.saldo(t))
	}
}

// M4: devolver o adiantamento em dinheiro: sai da conta, reduz o saldo do crédito, respeita o fechamento e o que já foi usado.
func TestCreditoClienteDevolverAdiantamento(t *testing.T) {
	h := setup(t)
	x := montarCred(t, h, "Credito Devolver")
	c, b := x.c, x.b
	a := x.adiantar(t, "300,00", "2020-05-10")
	id := a["id"].(string)
	lid := x.receber(t, "100,00", "2020-05-20")
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+lid+"/baixas", map[string]any{"usar_credito": true, "data": "2020-05-12"}), 200) // saldo 200

	dev := func(corpo map[string]any, esperado int) map[string]any {
		t.Helper()
		corpo["conta_bancaria_id"] = b.conta
		r := c.do("POST", "/v1/financeiro/creditos-cliente/"+id+"/devolver", corpo)
		expect(t, r, esperado)
		return r.M()
	}
	dev(map[string]any{"valor": "250,00", "data": "2020-05-15"}, 422) // passa do saldo
	dev(map[string]any{"valor": "50,00", "data": "2020-05-01"}, 422)  // antes do recebimento
	dev(map[string]any{"valor": "0", "data": "2020-05-15"}, 422)
	r := dev(map[string]any{"valor": "80,00", "data": "2020-05-15"}, 200)
	if r["saldo"] != "120.00" || r["devolvido"] != "80.00" || r["utilizado"] != "100.00" {
		t.Fatalf("crédito depois da devolução: %v", r)
	}
	if s := contaSaldo(t, c, b.conta); s != "220.00" || x.saldo(t) != "120.00" {
		t.Fatalf("conta %s (300 - 80), crédito %s", s, x.saldo(t))
	}
	// a saída não é receita nem despesa na DRE, mas é saída no caixa
	if dre := c.do("GET", "/v1/financeiro/dre?de=2020-05&ate=2020-05", nil).M(); dre["resultado"] != "100.00" {
		t.Fatalf("DRE: %v", dre["resultado"])
	}
	// o recebimento do adiantamento não se desfaz pela baixa comum, nem a saída
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+a["lancamento_id"].(string)+"/cancelar-confirmacao", map[string]any{}), 409)
	// crédito já devolvido em parte não se cancela
	expect(t, c.do("POST", "/v1/financeiro/creditos-cliente/"+id+"/cancelar", nil), 409)
	// o extrato mostra a devolução e fecha o saldo
	ex := c.do("GET", "/v1/financeiro/clientes/"+x.cli+"/credito", nil).M()
	linhas := ex["linhas"].([]any)
	if ex["saldo"] != "120.00" || linhas[len(linhas)-1].(map[string]any)["tipo"] != "devolucao" {
		t.Fatalf("extrato: %v", ex)
	}
	// vazio devolve todo o saldo; depois não há mais o que devolver
	r = dev(map[string]any{"data": "2020-05-16"}, 200)
	if r["saldo"] != "0.00" || r["devolvido"] != "200.00" {
		t.Fatalf("devolução total: %v", r)
	}
	dev(map[string]any{"valor": "1,00", "data": "2020-05-16"}, 409)

	// período fechado
	b2 := x.adiantar(t, "40,00", "2020-06-10")
	fecharArea(t, c, "financeiro", "2020-06-15")
	expect(t, c.do("POST", "/v1/financeiro/creditos-cliente/"+b2["id"].(string)+"/devolver", map[string]any{"valor": "10,00", "data": "2020-06-14", "conta_bancaria_id": b.conta}), 409)
	expect(t, c.do("POST", "/v1/financeiro/creditos-cliente/"+b2["id"].(string)+"/devolver", map[string]any{"valor": "10,00", "data": "2020-06-20", "conta_bancaria_id": b.conta}), 200)

	// sem permissão de pagar e baixar não devolve; outra empresa não enxerga o crédito
	bc, _ := h.empresa("Credito Devolver B")
	expect(t, bc.do("POST", "/v1/financeiro/creditos-cliente/"+id+"/devolver", map[string]any{"valor": "1,00"}), 404)
}

// Decisões do Rafael (02/12): a devolução do adiantamento passa pela alçada de pagamento (OE-19) e pode ser desfeita enquanto não conciliada e
// com o período aberto, devolvendo o valor ao saldo do crédito.
func TestCreditoClienteDevolucaoAlcadaEDesfazer(t *testing.T) {
	h := setup(t)
	x := montarCred(t, h, "Credito Devolucao Alcada")
	c, b := x.c, x.b
	aprovador, _ := usuarioNoGrupo(t, h, c, "Aprovador", []string{"alcada.aprovar"})
	definirAlcada(t, c, "pagamento", "100,00", true, nil)
	a := x.adiantar(t, "300,00", "2020-05-10")
	id := a["id"].(string)
	dev := func(valor, data string, esperado int) map[string]any {
		t.Helper()
		r := c.do("POST", "/v1/financeiro/creditos-cliente/"+id+"/devolver", map[string]any{"valor": valor, "data": data, "conta_bancaria_id": b.conta})
		expect(t, r, esperado)
		return r.M()
	}
	dev("150,00", "2020-05-15", 409) // acima da alçada de R$ 100 e sem aprovação
	if s := x.saldo(t); s != "300.00" || contaSaldo(t, c, b.conta) != "300.00" {
		t.Fatalf("a devolução recusada não grava nada: crédito %s", s)
	}
	pequena := dev("50,00", "2020-05-15", 200) // abaixo do limite
	if pequena["saldo"] != "250.00" {
		t.Fatalf("devolução abaixo do limite: %v", pequena)
	}
	ap := solicitar(t, c, "pagamento", id)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 200)
	dev("150,00", "2020-05-16", 200)
	dev("100,00", "2020-05-17", 409) // a aprovação foi gasta na devolução anterior
	if s := x.saldo(t); s != "100.00" || contaSaldo(t, c, b.conta) != "100.00" {
		t.Fatalf("depois das devoluções: crédito %s", s)
	}

	// desfazer: estorna a saída e o valor volta ao saldo; a saída não se estorna pela baixa comum
	ex := c.do("GET", "/v1/financeiro/clientes/"+x.cli+"/credito", nil).M()
	var d1, d2 string
	for _, l := range ex["linhas"].([]any) {
		m := l.(map[string]any)
		if m["tipo"] == "devolucao" {
			if d1 == "" {
				d1 = m["devolucao_id"].(string)
			} else {
				d2 = m["devolucao_id"].(string)
			}
			expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+m["lancamento_id"].(string)+"/cancelar-confirmacao", map[string]any{}), 409)
		}
	}
	expect(t, c.do("POST", "/v1/financeiro/creditos-cliente/"+id+"/devolucoes/"+d1+"/desfazer", nil), 200)
	if s, cs := x.saldo(t), contaSaldo(t, c, b.conta); s != "150.00" || cs != "150.00" {
		t.Fatalf("depois de desfazer a de R$ 50: crédito %s, conta %s", s, cs)
	}
	expect(t, c.do("POST", "/v1/financeiro/creditos-cliente/"+id+"/devolucoes/"+d1+"/desfazer", nil), 409) // já desfeita
	expect(t, c.do("POST", "/v1/financeiro/creditos-cliente/"+id+"/devolucoes/00000000-0000-0000-0000-000000000000/desfazer", nil), 404)
	ex = c.do("GET", "/v1/financeiro/clientes/"+x.cli+"/credito", nil).M()
	if ex["saldo"] != "150.00" {
		t.Fatalf("extrato: %v", ex["saldo"])
	}

	// conciliada com o extrato: não desfaz
	extrato, _ := importarOFX(t, c, b.conta, lancOFX{"20200516", "-150.00", "D1", "DEVOLUCAO ADIANTAMENTO"})
	ls, _ := linhasLote(t, c, extrato)
	var lid2 string
	for _, l := range ex["linhas"].([]any) {
		if m := l.(map[string]any); m["devolucao_id"] == d2 {
			lid2 = m["lancamento_id"].(string)
		}
	}
	var det struct {
		Baixas []struct {
			ID string `json:"id"`
		} `json:"baixas"`
	}
	c.do("GET", "/v1/financeiro/contas-a-pagar/"+lid2, nil).JSON(&det)
	expect(t, c.do("POST", "/v1/financeiro/extratos/"+extrato+"/linhas/"+ls["D1"].ID+"/conciliar", map[string]any{"lancamento_id": lid2, "baixa_id": det.Baixas[0].ID}), 200)
	expect(t, c.do("POST", "/v1/financeiro/creditos-cliente/"+id+"/devolucoes/"+d2+"/desfazer", nil), 409)

	// período fechado: não desfaz
	expect(t, c.do("POST", "/v1/financeiro/extratos/"+extrato+"/linhas/"+ls["D1"].ID+"/desfazer", nil), 200)
	fecharArea(t, c, "financeiro", "2020-05-31")
	expect(t, c.do("POST", "/v1/financeiro/creditos-cliente/"+id+"/devolucoes/"+d2+"/desfazer", nil), 409)
}

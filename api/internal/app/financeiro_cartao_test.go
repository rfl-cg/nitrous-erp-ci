package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// FIN-04: cartão de crédito da empresa. Tudo em 2020, para não depender do relógio.
//
//	cartão: fecha dia 10, vence dia 20, limite 5.000,00
//	A  compra 05/03 300,00 (Aluguel)            -> fatura 03 (fecha 10/03, vence 20/03)
//	B  compra 10/03 200,00 (dia do fechamento)  -> fatura 03
//	E  estorno 09/03 50,00 da compra A          -> fatura 03        => fatura 03 = 450,00
//	C  compra 11/03  90,00 (depois do fechamento) -> fatura 04 (fecha 10/04, vence 20/04)
//	D  compra 08/03 100,00 em 3x (33,33 / 33,33 / 33,34) -> faturas 03, 04 e 05, competência 08/03, 08/04 e 08/05
//	fatura 03 = 300 + 200 - 50 + 33,33 = 483,33
func montarCartao(t *testing.T, c *client, b finBase) (cartao string, itens map[string]string) {
	t.Helper()
	r := c.do("POST", "/v1/financeiro/cartoes", map[string]any{"nome": "Visa Empresa", "dia_fechamento": 10, "dia_vencimento": 20, "limite": "5.000,00"})
	expect(t, r, 201)
	cartao = r.M()["id"].(string)
	itens = map[string]string{}
	lanca := func(nome string, corpo map[string]any) []any {
		t.Helper()
		corpo["descricao"], corpo["plano_conta_id"] = nome, b.despesa
		r := c.do("POST", "/v1/financeiro/cartoes/"+cartao+"/itens", corpo)
		expect(t, r, 201)
		var l []any
		r.JSON(&l)
		itens[nome] = l[0].(map[string]any)["id"].(string)
		return l
	}
	lanca("A", map[string]any{"data": "2020-03-05", "valor": "300,00"})
	lanca("B", map[string]any{"data": "2020-03-10", "valor": "200,00"})
	re := c.do("POST", "/v1/financeiro/cartoes/itens/"+itens["A"]+"/estorno", map[string]any{"data": "2020-03-09", "valor": "50,00", "descricao": "E"})
	expect(t, re, 201)
	var el []any
	re.JSON(&el)
	itens["E"] = el[0].(map[string]any)["id"].(string)
	lanca("C", map[string]any{"data": "2020-03-11", "valor": "90,00"})
	d := lanca("D", map[string]any{"data": "2020-03-08", "valor": "100,00", "parcelas": 3})
	if len(d) != 3 || d[0].(map[string]any)["valor"] != "33.33" || d[2].(map[string]any)["valor"] != "33.34" || d[1].(map[string]any)["competencia"] != "2020-04-08" {
		t.Fatalf("parcelas do cartão: %v", d)
	}
	return cartao, itens
}

func faturaDoMes(t *testing.T, c *client, cartao, ref string) map[string]any {
	t.Helper()
	for _, x := range c.do("GET", "/v1/financeiro/cartoes/faturas?cartao_id="+cartao, nil).M()["items"].([]any) {
		if f := x.(map[string]any); f["ref"] == ref {
			return f
		}
	}
	t.Fatalf("sem fatura %s", ref)
	return nil
}

func TestCartaoEmpresaFaturaSemDuplicar(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Cartao")
	b := montarFin(t, c)
	cartao, itens := montarCartao(t, c, b)

	// limite: usado = 300 + 200 - 50 + 90 + 100 = 640
	cs := lista(t, c, "/v1/financeiro/cartoes")
	if len(cs) != 1 || cs[0]["limite_usado"] != "640.00" || cs[0]["limite_disponivel"] != "4360.00" {
		t.Fatalf("limite: %v", cs)
	}
	expect(t, c.do("POST", "/v1/financeiro/cartoes/"+cartao+"/itens", map[string]any{"data": "2020-03-12", "valor": "4.400,00", "descricao": "Grande", "plano_conta_id": b.despesa}), 422) // passa do limite

	// cada compra caiu na fatura certa (a do dia 10 inclusive; a do dia 11 na seguinte; parcelas nas três primeiras)
	f03, f04, f05 := faturaDoMes(t, c, cartao, "2020-03-01"), faturaDoMes(t, c, cartao, "2020-04-01"), faturaDoMes(t, c, cartao, "2020-05-01")
	if f03["total"] != "483.33" || f03["fechamento"] != "2020-03-10" || f03["vencimento"] != "2020-03-20" || f03["status"] != "aberta" {
		t.Fatalf("fatura 03: %v", f03)
	}
	if f04["total"] != "123.33" || f04["vencimento"] != "2020-04-20" || f05["total"] != "33.34" {
		t.Fatalf("faturas 04 e 05: %v %v", f04, f05)
	}

	// antes de fechar: a despesa já está na DRE por competência (março: 300+200-50+90+33,33), mas não no caixa nem no fluxo
	dre := func(por string) map[string]any {
		r := c.do("GET", "/v1/financeiro/dre?de=2020-03&ate=2020-05&buscar_por="+por, nil)
		expect(t, r, 200)
		return r.M()
	}
	confereLinha(t, dre("competencia"), "Despesas administrativas", 2, "-573.33", "-33.33", "-33.34")
	confereLinha(t, dre("movimentacao"), "Despesas administrativas", 2, "0.00", "0.00", "0.00")
	// LX-14a: os itens de fatura entram na lista por trás da célula, com a mesma soma
	if n := conferirCelulasDRE(t, c, "de=2020-03&ate=2020-05&buscar_por=competencia"); n == 0 {
		t.Error("DRE do cartão: nenhuma célula com valor")
	}
	abril := c.do("GET", "/v1/financeiro/dre/lancamentos?de=2020-03&ate=2020-05&buscar_por=competencia&mes=2020-04", nil)
	if corpo := string(abril.Body); !strings.Contains(corpo, `"origem":"cartao"`) {
		t.Errorf("itens do cartão na lista da DRE: %s", corpo)
	}
	// sem ver contas a pagar, a compra do cartão não aparece (tela e MCP): o valor vem numa linha só e a soma continua a da célula
	const competencia = "/v1/financeiro/dre/lancamentos?de=2020-03&ate=2020-05&buscar_por=competencia&per_page=500"
	semPagar, _ := usuarioNoGrupo(t, h, c, "So relatorios", []string{"financeiro.relatorios.ver", "config.chaves_api"})
	visto := semPagar.do("GET", competencia, nil)
	expect(t, visto, 200)
	admin := c.do("GET", competencia, nil).M()
	if x := visto.M(); x["soma"] != admin["soma"] || x["total"].(float64) != 1 {
		t.Errorf("soma e linha única: %v, admin %v", x, admin["soma"])
	}
	mcpSemPagar, _ := h.sessaoMCP(t, semPagar).CallTool(context.Background(), &mcp.CallToolParams{Name: "consultar_lancamentos_dre",
		Arguments: map[string]any{"de": "2020-03", "ate": "2020-05", "buscar_por": "competencia"}})
	if mcpSemPagar.IsError {
		t.Fatalf("consultar_lancamentos_dre: %s", textoMCP(mcpSemPagar))
	}
	for _, corpo := range []string{string(visto.Body), textoMCP(mcpSemPagar)} {
		if strings.Contains(corpo, `"origem":"cartao"`) || strings.Contains(corpo, `"descricao":"A"`) || strings.Contains(corpo, "Visa Empresa") || !strings.Contains(corpo, "Fora do seu alcance") {
			t.Errorf("compra do cartão visível sem ver contas a pagar: %s", corpo)
		}
	}
	fluxo := func() map[string]any {
		r := c.do("GET", "/v1/financeiro/fluxo-de-caixa?de=2020-03-01&ate=2020-05-31", nil)
		expect(t, r, 200)
		return r.M()["cartoes"].(map[string]any)["pagamentos"].(map[string]any)
	}
	// o fluxo já prevê as três faturas abertas no vencimento delas (20/03, 20/04, 20/05)
	if p := fluxo(); p["total"] != "640.00" || p["aberto"] != "640.00" || p["quantidade"].(float64) != 3 {
		t.Fatalf("fluxo antes de fechar: %v", p)
	}

	// fechar a fatura 03: vira UMA conta a pagar com a soma dos itens e o vencimento do cartão
	r := c.do("POST", "/v1/financeiro/cartoes/faturas/"+f03["id"].(string)+"/fechar", nil)
	expect(t, r, 200)
	f := r.M()
	if f["status"] != "fechada" || f["total"] != "483.33" || f["lancamento_id"] == nil {
		t.Fatalf("fechar: %v", f)
	}
	conta := f["lancamento_id"].(string)
	l := c.do("GET", "/v1/financeiro/contas-a-pagar/"+conta, nil).M()
	if l["origem"] != "fatura_cartao" || l["vencimento"] != "2020-03-20" || l["valor"] != "483.33" || l["descricao"] != "Fatura Visa Empresa Mar/2020" {
		t.Fatalf("conta da fatura: %v", l)
	}
	// a conta da fatura não se edita, cancela, exclui nem paga em parte
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+conta+"/cancelar", nil), 409)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/excluir", map[string]any{"ids": []string{conta}}), 409)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+conta+"/baixas", map[string]any{"valor": "100,00", "data": "2020-03-20"}), 409)
	// fatura fechada não recebe item nem perde item; fechar de novo não vale
	expect(t, c.do("DELETE", "/v1/financeiro/cartoes/itens/"+itens["A"], nil), 409)
	expect(t, c.do("POST", "/v1/financeiro/cartoes/"+cartao+"/itens", map[string]any{"data": "2020-03-02", "valor": "10,00", "descricao": "Tarde", "plano_conta_id": b.despesa}), 409)
	expect(t, c.do("POST", "/v1/financeiro/cartoes/faturas/"+f03["id"].(string)+"/fechar", nil), 409)

	// o fluxo vê a fatura uma vez só (483,33 em aberto); a DRE continua igual e o caixa ainda não tem despesa
	// (a fatura fechada deixa de ser previsão e vira a conta a pagar: o total do fluxo não muda, só cai o que é previsão)
	if p := fluxo(); p["total"] != "640.00" || p["aberto"] != "640.00" || p["quitado"] != "0.00" || p["quantidade"].(float64) != 3 {
		t.Fatalf("fluxo com a fatura fechada: %v", p)
	}
	if cx := c.do("GET", "/v1/financeiro/fluxo-de-caixa?de=2020-03-01&ate=2020-05-31", nil).M()["cartoes"].(map[string]any); cx["faturas_abertas"] != "156.67" {
		t.Fatalf("faturas abertas na previsão: %v", cx["faturas_abertas"])
	}
	// a conta a pagar da fatura é classificada pelos itens (rateio), na loja do cartão
	if rt := l["rateio"].([]any); len(rt) != 1 || rt[0].(map[string]any)["plano_conta_id"] != b.despesa || l["loja_id"] != lista(t, c, "/v1/financeiro/cartoes")[0]["loja_id"] {
		t.Fatalf("rateio da fatura: %v", l["rateio"])
	}
	confereLinha(t, dre("competencia"), "Despesas administrativas", 2, "-573.33", "-33.33", "-33.34")
	confereLinha(t, dre("movimentacao"), "Despesas administrativas", 2, "0.00", "0.00", "0.00")

	// pagar a fatura inteira, com tarifa de R$ 2,00 (despesa de verdade, que a DRE de caixa mostra)
	r = c.do("POST", "/v1/financeiro/cartoes/faturas/"+f03["id"].(string)+"/pagar", map[string]any{"data": "2020-03-20", "tarifa": "2,00"})
	expect(t, r, 200)
	if r.M()["status"] != "paga" || r.M()["paga_em"] != "2020-03-20" {
		t.Fatalf("pagar: %v", r.M())
	}
	// caixa: os itens da fatura entram na data do pagamento (março) e o pagamento em si não repete o valor
	cx := dre("movimentacao")
	confereLinha(t, cx, "Despesas administrativas", 2, "-483.33", "0.00", "0.00")
	confereLinha(t, cx, "Taxas/tarifas bancárias", 2, "-2.00", "0.00", "0.00")
	// LX-14a: pela movimentação o item de cartão vem com a data do pagamento da fatura, a da coluna
	conferirCelulasDRE(t, c, "de=2020-03&ate=2020-05")
	pagos := string(c.do("GET", "/v1/financeiro/dre/lancamentos?de=2020-03&ate=2020-05&per_page=500", nil).Body)
	if !strings.Contains(pagos, `"origem":"cartao"`) || !strings.Contains(pagos, `"data":"2020-03-20"`) || strings.Contains(pagos, `"data":"2020-03-05"`) {
		t.Errorf("data do item de cartão pela movimentação: %s", pagos)
	}
	// competência: segue igual (a baixa só soma o que é dela: a tarifa)
	cp := dre("competencia")
	confereLinha(t, cp, "Despesas administrativas", 2, "-573.33", "-33.33", "-33.34")
	confereLinha(t, cp, "Taxas/tarifas bancárias", 2, "-2.00", "0.00", "0.00")
	// fluxo: pago 483,33 uma vez
	if p := fluxo(); p["total"] != "640.00" || p["quitado"] != "483.33" || p["aberto"] != "156.67" {
		t.Fatalf("fluxo depois de pagar: %v", p)
	}
	// o saldo da conta caiu só uma vez (483,33 + tarifa)
	if c0 := c.do("GET", "/v1/financeiro/contas-bancarias", nil).M(); c0["saldo_total"] != "514.67" {
		t.Fatalf("saldo total: %v", c0["saldo_total"])
	}
	// o limite devolveu o que foi pago
	if cs := lista(t, c, "/v1/financeiro/cartoes"); cs[0]["limite_usado"] != "156.67" {
		t.Fatalf("limite depois de pagar: %v", cs[0])
	}
	// fatura paga: não reabre sem estornar o pagamento; estornar reabre a conta (volta a fechada) e a DRE de caixa zera
	expect(t, c.do("POST", "/v1/financeiro/cartoes/faturas/"+f03["id"].(string)+"/reabrir", nil), 409)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+conta+"/cancelar-confirmacao", map[string]any{}), 200)
	if f := faturaDoMes(t, c, cartao, "2020-03-01"); f["status"] != "fechada" || f["paga_em"] != nil {
		t.Fatalf("depois de estornar: %v", f)
	}
	confereLinha(t, dre("movimentacao"), "Despesas administrativas", 2, "0.00", "0.00", "0.00")

	// pagamento parcial da fatura não vale; reabrir (ainda não paga) tira a conta a pagar e devolve a fatura aberta
	expect(t, c.do("POST", "/v1/financeiro/cartoes/faturas/"+f03["id"].(string)+"/pagar", map[string]any{"valor": "100,00", "data": "2020-03-20"}), 409)
	r = c.do("POST", "/v1/financeiro/cartoes/faturas/"+f03["id"].(string)+"/reabrir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "aberta" || r.M()["lancamento_id"] != nil {
		t.Fatalf("reabrir: %v", r.M())
	}
	expect(t, c.do("GET", "/v1/financeiro/contas-a-pagar/"+conta, nil), 404)
	if p := fluxo(); p["total"] != "640.00" || p["quantidade"].(float64) != 3 {
		t.Fatalf("fluxo depois de reabrir: %v", p)
	}
	// reaberta, aceita item de novo; excluir uma parcela leva o parcelamento inteiro (as faturas seguintes estão abertas)
	expect(t, c.do("DELETE", "/v1/financeiro/cartoes/itens/"+itens["D"], nil), 204)
	if f := faturaDoMes(t, c, cartao, "2020-03-01"); f["total"] != "450.00" {
		t.Fatalf("depois de excluir a parcela: %v", f)
	}
	if f := faturaDoMes(t, c, cartao, "2020-05-01"); f["total"] != "0.00" {
		t.Fatalf("a parcela 3/3 deveria ter saído: %v", f)
	}

	// período fechado do financeiro: não entra despesa de cartão nem reabre fatura cujos itens estão nele
	f03b := faturaDoMes(t, c, cartao, "2020-03-01")
	expect(t, c.do("POST", "/v1/financeiro/cartoes/faturas/"+f03b["id"].(string)+"/fechar", nil), 200)
	expect(t, c.do("PUT", "/v1/config/fechamento", map[string]any{"area": "financeiro", "bloqueado_ate": "2020-03-31"}), 200)
	expect(t, c.do("POST", "/v1/financeiro/cartoes/"+cartao+"/itens", map[string]any{"data": "2020-03-30", "valor": "10,00", "descricao": "Fechado", "plano_conta_id": b.despesa}), 409)
	expect(t, c.do("POST", "/v1/financeiro/cartoes/faturas/"+f03b["id"].(string)+"/reabrir", nil), 409)
	expect(t, c.do("DELETE", "/v1/financeiro/cartoes/itens/"+itens["A"], nil), 409)
}

// Mês de 28 dias, fechamento no dia 31, fatura zerada e as recusas.
func TestCartaoEmpresaDatasEBordas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Cartao Datas")
	b := montarFin(t, c)
	r := c.do("POST", "/v1/financeiro/cartoes", map[string]any{"nome": "Master", "dia_fechamento": 31, "dia_vencimento": 5})
	expect(t, r, 201)
	cartao := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/cartoes", map[string]any{"nome": "Master", "dia_fechamento": 1, "dia_vencimento": 5}), 422) // nome repetido
	expect(t, c.do("POST", "/v1/financeiro/cartoes", map[string]any{"nome": "Ruim", "dia_fechamento": 32, "dia_vencimento": 5}), 422)
	// sem limite definido (zero) não barra
	expect(t, c.do("POST", "/v1/financeiro/cartoes/"+cartao+"/itens", map[string]any{"data": "2021-02-28", "valor": "70,00", "descricao": "Fev", "plano_conta_id": b.despesa}), 201)
	expect(t, c.do("POST", "/v1/financeiro/cartoes/"+cartao+"/itens", map[string]any{"data": "2021-03-01", "valor": "30,00", "descricao": "Mar", "plano_conta_id": b.despesa}), 201)
	fev, mar := faturaDoMes(t, c, cartao, "2021-02-01"), faturaDoMes(t, c, cartao, "2021-03-01")
	// fevereiro fecha no dia 28 (não existe 31) e vence em 05/03; março fecha em 31/03 e vence em 05/04
	if fev["fechamento"] != "2021-02-28" || fev["vencimento"] != "2021-03-05" || mar["fechamento"] != "2021-03-31" || mar["vencimento"] != "2021-04-05" {
		t.Fatalf("datas: %v %v", fev, mar)
	}
	// compra estornada por inteiro: a fatura fica com total zero e fecha direto como paga, sem conta a pagar
	rf := c.do("GET", "/v1/financeiro/cartoes/faturas/"+faturaDoMes(t, c, cartao, "2021-02-01")["id"].(string), nil)
	expect(t, rf, 200)
	fevItem := rf.M()["itens"].([]any)[0].(map[string]any)["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/cartoes/itens/"+fevItem+"/estorno", map[string]any{"data": "2021-02-28", "valor": "70,01"}), 422) // passa do que resta
	expect(t, c.do("POST", "/v1/financeiro/cartoes/itens/"+fevItem+"/estorno", map[string]any{"data": "2021-02-28", "valor": "70,00"}), 201)
	fev = faturaDoMes(t, c, cartao, "2021-02-01")
	r = c.do("POST", "/v1/financeiro/cartoes/faturas/"+fev["id"].(string)+"/fechar", nil)
	expect(t, r, 200)
	if r.M()["status"] != "paga" || r.M()["lancamento_id"] != nil || r.M()["total"] != "0.00" {
		t.Fatalf("fatura zerada: %v", r.M())
	}
	// fatura que ainda não chegou no fechamento não fecha
	expect(t, c.do("POST", "/v1/financeiro/cartoes/"+cartao+"/itens", map[string]any{"data": "2099-01-05", "valor": "10,00", "descricao": "Futuro", "plano_conta_id": b.despesa}), 201)
	futura := faturaDoMes(t, c, cartao, "2099-01-01")
	expect(t, c.do("POST", "/v1/financeiro/cartoes/faturas/"+futura["id"].(string)+"/fechar", nil), 409)
	// plano de recebimento não serve para despesa do cartão
	expect(t, c.do("POST", "/v1/financeiro/cartoes/"+cartao+"/itens", map[string]any{"data": "2021-03-02", "valor": "10,00", "descricao": "Errado", "plano_conta_id": b.receita}), 422)
	// só desativa sem fatura em aberto
	r = c.do("PUT", "/v1/financeiro/cartoes/"+cartao, map[string]any{"nome": "Master", "dia_fechamento": 31, "dia_vencimento": 5, "ativo": false})
	expect(t, r, 409)
}

func TestIsolamentoCartaoEmpresa(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Cartao A")
	bb, _ := h.empresa("Cartao B")
	fa := montarFin(t, a)
	cartao, itens := montarCartao(t, a, fa)
	fat := faturaDoMes(t, a, cartao, "2020-03-01")["id"].(string)

	if n := len(lista(t, bb, "/v1/financeiro/cartoes")); n != 0 {
		t.Fatalf("B viu cartões da A: %d", n)
	}
	if n := len(bb.do("GET", "/v1/financeiro/cartoes/faturas", nil).M()["items"].([]any)); n != 0 {
		t.Fatalf("B viu faturas da A: %d", n)
	}
	expect(t, bb.do("GET", "/v1/financeiro/cartoes/"+cartao, nil), 404)
	expect(t, bb.do("GET", "/v1/financeiro/cartoes/faturas/"+fat, nil), 404)
	expect(t, bb.do("POST", "/v1/financeiro/cartoes/faturas/"+fat+"/fechar", nil), 404)
	expect(t, bb.do("POST", "/v1/financeiro/cartoes/faturas/"+fat+"/reabrir", nil), 404)
	expect(t, bb.do("POST", "/v1/financeiro/cartoes/faturas/"+fat+"/pagar", map[string]any{}), 404)
	expect(t, bb.do("DELETE", "/v1/financeiro/cartoes/itens/"+itens["A"], nil), 404)
	expect(t, bb.do("PUT", "/v1/financeiro/cartoes/"+cartao, map[string]any{"nome": "X", "dia_fechamento": 1, "dia_vencimento": 2}), 404)
	fb := montarFin(t, bb)
	expect(t, bb.do("POST", "/v1/financeiro/cartoes/"+cartao+"/itens", map[string]any{"data": "2020-03-02", "valor": "10,00", "descricao": "Invasão", "plano_conta_id": fb.despesa}), 404)
	// o plano de contas da A não vale na B
	rb := bb.do("POST", "/v1/financeiro/cartoes", map[string]any{"nome": "Cartão B", "dia_fechamento": 5, "dia_vencimento": 15})
	expect(t, rb, 201)
	expect(t, bb.do("POST", "/v1/financeiro/cartoes/"+rb.M()["id"].(string)+"/itens", map[string]any{"data": "2020-03-02", "valor": "10,00", "descricao": "Plano da A", "plano_conta_id": fa.despesa}), 422)

	ctx := context.Background()
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Cartao B'`).Scan(&tenantB)
	// FK composta: nem direto no banco um item da B aponta para fatura da A
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO cartao_itens (id, tenant_id, fatura_id, cartao_id, loja_id, data, competencia, descricao, valor, plano_conta_id)
		SELECT gen_random_uuid(), $1, $2, c.id, l.id, now(), now(), 'x', 1, p.id FROM cartoes c, lojas l, plano_contas p
		WHERE c.tenant_id = $1 AND l.tenant_id = $1 AND p.tenant_id = $1 AND p.nivel = 3 LIMIT 1`, tenantB, fat)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	for _, tabela := range []string{"cartoes", "cartao_faturas", "cartao_itens"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}

func TestMCPFaturasCartao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Cartao MCP")
	b := montarFin(t, c)
	cartao, _ := montarCartao(t, c, b)
	s := h.sessaoMCP(t, c, "mcp:read")
	res, _ := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_faturas_cartao", Arguments: map[string]any{"cartao_id": cartao}})
	txt := textoMCP(res)
	if res.IsError || !strings.Contains(txt, `"total":"483.33"`) || !strings.Contains(txt, `"limite_disponivel":"4360.00"`) {
		t.Fatalf("listar_faturas_cartao: %s", txt)
	}
}

func itensFatura(t *testing.T, c *client, fatura string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, x := range c.do("GET", "/v1/financeiro/cartoes/faturas/"+fatura, nil).M()["itens"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

// H1: estorno ligado à compra, parcelas, saldo credor que passa para a fatura seguinte.
func TestCartaoEmpresaEstornos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Cartao Estorno")
	b := montarFin(t, c)
	r := c.do("POST", "/v1/financeiro/cartoes", map[string]any{"nome": "Visa", "dia_fechamento": 10, "dia_vencimento": 20})
	expect(t, r, 201)
	cartao := r.M()["id"].(string)
	compra := func(desc, data, valor string, parcelas int) []any {
		r := c.do("POST", "/v1/financeiro/cartoes/"+cartao+"/itens", map[string]any{"data": data, "valor": valor, "descricao": desc, "plano_conta_id": b.despesa, "parcelas": parcelas})
		expect(t, r, 201)
		var l []any
		r.JSON(&l)
		return l
	}
	estorno := func(item, data, valor string, quer int) []any {
		r := c.do("POST", "/v1/financeiro/cartoes/itens/"+item+"/estorno", map[string]any{"data": data, "valor": valor})
		expect(t, r, quer)
		var l []any
		if quer == 201 {
			r.JSON(&l)
		}
		return l
	}
	id := func(l []any, i int) string { return l[i].(map[string]any)["id"].(string) }
	total := func(ref string) string { return faturaDoMes(t, c, cartao, ref)["total"].(string) }
	dre := func() map[string]any {
		r := c.do("GET", "/v1/financeiro/dre?de=2020-03&ate=2020-05&buscar_por=competencia", nil)
		expect(t, r, 200)
		return r.M()
	}

	// 1) compra em março, fatura fechada; estorno total em abril e uma compra em abril: a fatura de abril fica negativa
	p1 := compra("P1", "2020-03-05", "300,00", 1)
	f03 := faturaDoMes(t, c, cartao, "2020-03-01")["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/cartoes/faturas/"+f03+"/fechar", nil), 200)
	estorno(id(p1, 0), "2020-04-02", "300,01", 422) // passa do que resta
	expect(t, c.do("POST", "/v1/financeiro/cartoes/itens/"+id(p1, 0)+"/estorno", map[string]any{"valor": "0"}), 422)
	est := estorno(id(p1, 0), "2020-04-02", "300,00", 201)
	estorno(id(p1, 0), "2020-04-02", "0,01", 422)   // já estornada por inteiro
	estorno(id(est, 0), "2020-04-02", "10,00", 422) // estorno não se estorna
	compra("Q", "2020-04-03", "100,00", 1)
	expect(t, c.do("DELETE", "/v1/financeiro/cartoes/itens/"+id(p1, 0), nil), 409) // a compra tem estorno (e a fatura está fechada)
	f04 := faturaDoMes(t, c, cartao, "2020-04-01")
	if f04["total"] != "-200.00" {
		t.Fatalf("fatura de abril: %v", f04)
	}
	// a fatura negativa fecha como paga e o saldo credor vai para a fatura de maio como crédito
	r = c.do("POST", "/v1/financeiro/cartoes/faturas/"+f04["id"].(string)+"/fechar", nil)
	expect(t, r, 200)
	if r.M()["status"] != "paga" || r.M()["lancamento_id"] != nil || r.M()["total"] != "-200.00" {
		t.Fatalf("fechar negativa: %v", r.M())
	}
	f05 := faturaDoMes(t, c, cartao, "2020-05-01")
	its := itensFatura(t, c, f05["id"].(string))
	if len(its) != 1 || its[0]["natureza"] != "credito" || its[0]["valor"] != "200.00" || f05["total"] != "-200.00" {
		t.Fatalf("crédito na fatura de maio: %v %v", f05, its)
	}
	expect(t, c.do("DELETE", "/v1/financeiro/cartoes/itens/"+its[0]["id"].(string), nil), 409) // o crédito não se exclui
	// uma compra de maio consome o crédito; a fatura de maio vira conta a pagar só do que sobra (250 - 200)
	compra("R", "2020-05-02", "250,00", 1)
	expect(t, c.do("POST", "/v1/financeiro/cartoes/faturas/"+f05["id"].(string)+"/fechar", nil), 200)
	if f := faturaDoMes(t, c, cartao, "2020-05-01"); f["total"] != "50.00" || f["status"] != "fechada" {
		t.Fatalf("fatura de maio: %v", f)
	}
	// o crédito não mexe na DRE: março -300, abril +300 (estorno) -100, maio -250
	confereLinha(t, dre(), "Despesas administrativas", 2, "-300.00", "200.00", "-250.00")
	// reabrir abril com maio já fechada não vale; reabrindo maio e depois abril, o crédito some
	expect(t, c.do("POST", "/v1/financeiro/cartoes/faturas/"+f04["id"].(string)+"/reabrir", nil), 409)
	expect(t, c.do("POST", "/v1/financeiro/cartoes/faturas/"+f05["id"].(string)+"/reabrir", nil), 200)
	expect(t, c.do("POST", "/v1/financeiro/cartoes/faturas/"+f04["id"].(string)+"/reabrir", nil), 200)
	if total("2020-05-01") != "250.00" || total("2020-04-01") != "-200.00" {
		t.Fatalf("depois de reabrir: maio %s abril %s", total("2020-05-01"), total("2020-04-01"))
	}

	// 2) compra parcelada 300 em 3x (jun, jul, ago); estorno total no dia seguinte cancela as parcelas futuras abertas e estorna só a cobrada
	p2 := compra("P2", "2020-06-05", "300,00", 3)
	if len(p2) != 3 {
		t.Fatalf("parcelas: %v", p2)
	}
	if its := itensFatura(t, c, faturaDoMes(t, c, cartao, "2020-06-01")["id"].(string)); its[0]["restante"] != "300.00" {
		t.Fatalf("restante da compra parcelada: %v", its)
	}
	est2 := estorno(id(p2, 0), "2020-06-06", "300,00", 201)
	if len(est2) != 1 || est2[0].(map[string]any)["valor"] != "100.00" {
		t.Fatalf("estorno total da parcelada: %v", est2)
	}
	if total("2020-06-01") != "0.00" || total("2020-07-01") != "0.00" || total("2020-08-01") != "0.00" {
		t.Fatalf("parcelas futuras deveriam ter saído: %s %s %s", total("2020-06-01"), total("2020-07-01"), total("2020-08-01"))
	}

	// 3) compra parcelada 300 em 3x (set, out, nov); estorno parcial de 150 se espalha pelas 3 parcelas que restam (n/N)
	p3 := compra("P3", "2020-09-05", "300,00", 3)
	est3 := estorno(id(p3, 0), "2020-09-06", "150,00", 201)
	if len(est3) != 3 || est3[1].(map[string]any)["parcela"].(float64) != 2 || est3[1].(map[string]any)["parcelas"].(float64) != 3 || est3[1].(map[string]any)["valor"] != "50.00" {
		t.Fatalf("estorno parcial espalhado: %v", est3)
	}
	if total("2020-09-01") != "50.00" || total("2020-10-01") != "50.00" || total("2020-11-01") != "50.00" {
		t.Fatalf("faturas depois do parcial: %s %s %s", total("2020-09-01"), total("2020-10-01"), total("2020-11-01"))
	}
	if its := itensFatura(t, c, faturaDoMes(t, c, cartao, "2020-09-01")["id"].(string)); its[0]["restante"] != "150.00" {
		t.Fatalf("restante depois do parcial: %v", its)
	}
}

// M1: edição de plano e centro; M2/M3: rateio da conta da fatura; L: vencimento; M4: previsão; M6: loja.
func TestCartaoEmpresaEdicaoRateioEVencimento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Cartao Rateio")
	b := montarFin(t, c)
	r := c.do("POST", "/v1/financeiro/cartoes", map[string]any{"nome": "Visa", "dia_fechamento": 10, "dia_vencimento": 20})
	expect(t, r, 201)
	cartao := r.M()["id"].(string)
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	if r.M()["loja_id"] != loja {
		t.Fatalf("o cartão deveria nascer na loja ativa: %v", r.M()["loja_id"])
	}
	var ids []string
	for _, x := range []struct{ d, v, p string }{{"X", "300,00", b.despesa}, {"Y", "100,00", b.despesa2}} {
		r := c.do("POST", "/v1/financeiro/cartoes/"+cartao+"/itens", map[string]any{"data": "2020-03-05", "valor": x.v, "descricao": x.d, "plano_conta_id": x.p})
		expect(t, r, 201)
		var l []any
		r.JSON(&l)
		ids = append(ids, l[0].(map[string]any)["id"].(string))
	}
	f03 := faturaDoMes(t, c, cartao, "2020-03-01")["id"].(string)
	// editar enquanto aberta: Y passa a ser Aluguel com centro de custo
	expect(t, c.do("PUT", "/v1/financeiro/cartoes/itens/"+ids[1], map[string]any{"descricao": "Y2", "plano_conta_id": b.despesa, "centro_custo_id": b.centro}), 200)
	expect(t, c.do("PUT", "/v1/financeiro/cartoes/itens/"+ids[1], map[string]any{"descricao": "Y2", "plano_conta_id": b.receita}), 422) // plano de recebimento
	rt := func(lanc string) []any {
		return c.do("GET", "/v1/financeiro/contas-a-pagar/"+lanc, nil).M()["rateio"].([]any)
	}
	fe := c.do("POST", "/v1/financeiro/cartoes/faturas/"+f03+"/fechar", nil)
	expect(t, fe, 200)
	lanc := fe.M()["lancamento_id"].(string)
	if l := rt(lanc); len(l) != 2 || l[0].(map[string]any)["percentual"] != "75.0000" || l[1].(map[string]any)["percentual"] != "25.0000" || l[1].(map[string]any)["centro_custo_id"] != b.centro {
		t.Fatalf("rateio da fatura: %v", l)
	}
	// editar com a fatura fechada reclassifica a conta a pagar (rateio novo) e fica no histórico
	expect(t, c.do("PUT", "/v1/financeiro/cartoes/itens/"+ids[1], map[string]any{"descricao": "Y3", "plano_conta_id": b.despesa2}), 200)
	if l := rt(lanc); len(l) != 2 || l[1].(map[string]any)["plano_conta_codigo"] != "1.1.2" {
		t.Fatalf("rateio depois da edição: %v", l)
	}
	if ev := c.do("GET", "/v1/financeiro/contas-a-pagar/"+lanc+"/eventos", nil); ev.Status != 200 {
		t.Fatalf("eventos: %s", ev.Body)
	}
	// a DRE não conta a conta da fatura (nem com rateio): março competência = 400, uma vez
	r = c.do("GET", "/v1/financeiro/dre?de=2020-03&ate=2020-03&buscar_por=competencia", nil)
	expect(t, r, 200)
	confereLinha(t, r.M(), "Despesas administrativas", 2, "-400.00")
	// fechamento do financeiro vale para a edição
	expect(t, c.do("PUT", "/v1/config/fechamento", map[string]any{"area": "financeiro", "bloqueado_ate": "2020-03-31"}), 200)
	expect(t, c.do("PUT", "/v1/financeiro/cartoes/itens/"+ids[1], map[string]any{"descricao": "Y4", "plano_conta_id": b.despesa}), 409)
	expect(t, c.do("PUT", "/v1/config/fechamento", map[string]any{"area": "financeiro", "bloqueado_ate": ""}), 200)

	// vencimento: a conta da fatura só aceita mudar a data
	l := c.do("GET", "/v1/financeiro/contas-a-pagar/"+lanc, nil).M()
	corpo := map[string]any{"descricao": l["descricao"], "vencimento": "2020-03-25", "valor": "400,00", "plano_conta_id": b.despesa, "forma_pagamento_id": b.boleto, "conta_bancaria_id": b.conta}
	expect(t, c.do("PUT", "/v1/financeiro/contas-a-pagar/"+lanc, corpo), 200)
	if f := faturaDoMes(t, c, cartao, "2020-03-01"); f["vencimento"] != "2020-03-25" {
		t.Fatalf("a fatura deveria acompanhar o vencimento: %v", f)
	}
	corpo["valor"] = "401,00"
	expect(t, c.do("PUT", "/v1/financeiro/contas-a-pagar/"+lanc, corpo), 409)
}

// M5/M6: o cartão é da loja; quem só tem outra loja não o vê; sem permissão do contas a pagar, nada.
func TestCartaoEmpresaLojasEPermissoes(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Cartao Lojas")
	b := montarFin(t, x.admin)
	r := x.admin.do("POST", "/v1/financeiro/cartoes", map[string]any{"nome": "Cartão B", "dia_fechamento": 10, "dia_vencimento": 20, "loja_id": x.lojaB})
	expect(t, r, 201)
	cartaoB := r.M()["id"].(string)
	r = x.admin.do("POST", "/v1/financeiro/cartoes", map[string]any{"nome": "Cartão A", "dia_fechamento": 10, "dia_vencimento": 20})
	expect(t, r, 201)
	if r.M()["loja_id"] != x.lojaA {
		t.Fatalf("loja padrão: %v", r.M()["loja_id"])
	}
	cartaoA := r.M()["id"].(string)
	expect(t, x.admin.do("PUT", "/v1/financeiro/cartoes/"+cartaoA, map[string]any{"nome": "Cartão A", "dia_fechamento": 10, "dia_vencimento": 20, "loja_id": x.lojaB}), 409) // não troca de loja
	for _, id := range []string{cartaoA, cartaoB} {
		expect(t, x.admin.do("POST", "/v1/financeiro/cartoes/"+id+"/itens", map[string]any{"data": "2020-03-05", "valor": "10,00", "descricao": "Item", "plano_conta_id": b.despesa}), 201)
	}
	// só A: vê o cartão A e a fatura dele; o B é 403 (loja sem acesso) e some da lista
	if l := lista(t, x.soA, "/v1/financeiro/cartoes"); len(l) != 1 || l[0]["id"] != cartaoA {
		t.Fatalf("soA viu: %v", l)
	}
	if n := len(x.soA.do("GET", "/v1/financeiro/cartoes/faturas", nil).M()["items"].([]any)); n != 1 {
		t.Fatalf("soA viu %d faturas", n)
	}
	expect(t, x.soA.do("GET", "/v1/financeiro/cartoes/"+cartaoB, nil), 403)
	expect(t, x.soA.do("POST", "/v1/financeiro/cartoes/"+cartaoB+"/itens", map[string]any{"data": "2020-03-05", "valor": "10,00", "descricao": "Invasão", "plano_conta_id": b.despesa}), 403)
	if l := lista(t, x.ambas, "/v1/financeiro/cartoes"); len(l) != 2 {
		t.Fatalf("ambas viu: %v", l)
	}
	// a conta a pagar da fatura nasce na loja do cartão (B), mesmo fechada por quem está na loja A
	fb := faturaDoMes(t, x.admin, cartaoB, "2020-03-01")
	fe := x.admin.do("POST", "/v1/financeiro/cartoes/faturas/"+fb["id"].(string)+"/fechar", nil)
	expect(t, fe, 200)
	var lojas []map[string]any
	x.admin.do("GET", "/v1/lojas", nil).JSON(&lojas)
	if got := x.adminB.do("GET", "/v1/financeiro/contas-a-pagar/"+fe.M()["lancamento_id"].(string), nil).M()["loja_id"]; got != x.lojaB {
		t.Fatalf("a conta da fatura deveria ser da loja B: %v", got)
	}
	// sem financeiro.pagar.ver nada se lê
	sem := usuarioComLojas(t, h, x.admin, "Só auxiliares", []string{"financeiro.auxiliares.ver", "financeiro.auxiliares.criar"}, []string{x.lojaA})
	expect(t, sem.do("GET", "/v1/financeiro/cartoes", nil), 403)
	expect(t, sem.do("GET", "/v1/financeiro/cartoes/faturas", nil), 403)
	expect(t, sem.do("GET", "/v1/financeiro/cartoes/faturas/"+fb["id"].(string), nil), 403)
}

// M4: aviso de fatura que passou do fechamento e ninguém fechou.
func TestCartaoEmpresaAvisoFaturaAberta(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Cartao Aviso")
	us := usuariosDosAvisos(t, x.admin)
	ambas := us["Usuário Ambas"]
	b := montarFin(t, x.admin)
	r := x.admin.do("POST", "/v1/financeiro/cartoes", map[string]any{"nome": "Visa Aviso", "dia_fechamento": 10, "dia_vencimento": 20})
	expect(t, r, 201)
	expect(t, x.admin.do("POST", "/v1/financeiro/cartoes/"+r.M()["id"].(string)+"/itens", map[string]any{"data": "2020-03-05", "valor": "123,45", "descricao": "Compra", "plano_conta_id": b.despesa}), 201)
	expect(t, x.admin.do("PUT", "/v1/config/avisos-email", map[string]any{"avisos": []any{aviso("pagar", true, 3, ambas.ID)}}), 200)
	if err := h.app.Avisos.Rodar(ctx); err != nil {
		t.Fatal(err)
	}
	m := emailsPara(h, ambas.Email, "contas a pagar")
	if len(m) != 1 || !strings.Contains(m[0].Corpo, "Fatura do cartão Visa Aviso ainda aberta") || !strings.Contains(m[0].Corpo, "R$ 123,45") {
		t.Fatalf("aviso da fatura aberta: %+v", m)
	}
}

// FIN-04 × FIN-08: o realizado do orçamento de despesas conta a compra do cartão pelo mês do item e não conta de novo a conta a pagar da fatura.
func TestCartaoEmpresaOrcamentoSemDuplicar(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Cartao Orc")
	b := montarFin(t, c)
	r := c.do("POST", "/v1/financeiro/cartoes", map[string]any{"nome": "Visa Orçamento", "dia_fechamento": 10, "dia_vencimento": 20, "limite": "5.000,00"})
	expect(t, r, 201)
	cartao := r.M()["id"].(string)
	compra := func(data, valor string) string {
		rc := c.do("POST", "/v1/financeiro/cartoes/"+cartao+"/itens", map[string]any{"data": data, "valor": valor, "descricao": "Compra", "plano_conta_id": b.despesa})
		expect(t, rc, 201)
		var l []any
		rc.JSON(&l)
		return l[0].(map[string]any)["id"].(string)
	}
	item := compra("2026-11-05", "300,00")
	realizadoNov := func() float64 {
		o := salvarOrcamento(t, c, orcamentoGeral(b, "avisar", 150000), 200)
		return o["realizado_centavos"].([]any)[10].(float64)
	}
	if got := realizadoNov(); got != 30000 {
		t.Fatalf("a compra do cartão entra no realizado de novembro: %v", got)
	}
	// estorno parcial abate o realizado
	expect(t, c.do("POST", "/v1/financeiro/cartoes/itens/"+item+"/estorno", map[string]any{"data": "2026-11-06", "valor": "50,00", "descricao": "E"}), 201)
	if got := realizadoNov(); got != 25000 {
		t.Fatalf("o estorno abate o realizado: %v", got)
	}
	// fechar a fatura gera a conta a pagar; o realizado não dobra
	fat := faturaDoMes(t, c, cartao, "2026-11-01")["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/cartoes/faturas/"+fat+"/fechar", nil), 200)
	if got := realizadoNov(); got != 25000 {
		t.Fatalf("a conta a pagar da fatura não conta de novo no orçamento: %v", got)
	}
}

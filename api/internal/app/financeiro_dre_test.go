package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Fixture da DRE e do fluxo de caixa: tudo em março e abril de 2020, para não depender do relógio.
//
//	R1 receber 1.000,00  comp 03/03 venc 15/03  paga em 20/03
//	R2 receber   500,00  comp 25/03 venc 10/04  baixa em 12/04 com juros 10, multa 5, desconto 3, tarifa 2
//	R4 receber   200,00 + juros 20 - desconto 5 = 215,00  comp 02/04 venc 20/04  em aberto (atrasada)
//	R5 receber    80,00  comp 03/04 venc 2099 em aberto (a vencer)
//	P1 pagar     300,00  comp 01/03 venc 05/03  baixa em 02/04 com juros 2, desconto 5, tarifa 1,50
//	P2 pagar     200,00  comp 05/04 venc 30/04  em aberto (atrasada)
//	P3 pagar     100,01  rateado 50% Aluguel / 50% Combustível (centro), comp 20/04 venc 20/04, pago em 20/04
//	T  transferência de 50,00 em 18/03
type dreFix struct {
	finBase
	combustivel string
	catAdm      string // categoria "Despesas administrativas"
}

func montarDRE(t *testing.T, c *client) dreFix {
	t.Helper()
	b := montarFin(t, c)
	f := dreFix{finBase: b}
	for _, p := range lista(t, c, "/v1/financeiro/plano-contas") {
		if p["codigo"] == "1.1.4" {
			f.combustivel = p["id"].(string)
		}
	}
	for _, x := range lista(t, c, "/v1/financeiro/categorias-dre") {
		if x["nome"] == "Despesas administrativas" {
			f.catAdm = x["id"].(string)
		}
	}
	criar := func(tipo string, corpo map[string]any) string {
		t.Helper()
		r := c.do("POST", "/v1/financeiro/contas-a-"+tipo, corpo)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	criar("receber", b.receber(map[string]any{"descricao": "R1", "valor": "1.000,00", "competencia": "2020-03-10", "vencimento": "2020-03-15", "pago": true, "data_pagamento": "2020-03-20"}))
	r2 := criar("receber", b.receber(map[string]any{"descricao": "R2", "valor": "500,00", "competencia": "2020-03-25", "vencimento": "2020-04-10"}))
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+r2+"/baixas", map[string]any{"data": "2020-04-12", "juros": "10,00", "multa": "5,00", "desconto": "3,00", "tarifa": "2,00"}), 200)
	criar("receber", b.receber(map[string]any{"descricao": "R4", "valor": "200,00", "juros": "20,00", "desconto": "5,00", "competencia": "2020-04-02", "vencimento": "2020-04-20"}))
	criar("receber", b.receber(map[string]any{"descricao": "R5", "valor": "80,00", "competencia": "2020-04-03", "vencimento": "2099-01-01"}))
	p1 := criar("pagar", b.pagar(map[string]any{"descricao": "P1", "valor": "300,00", "competencia": "2020-03-01", "vencimento": "2020-03-05"}))
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+p1+"/baixas", map[string]any{"data": "2020-04-02", "juros": "2,00", "desconto": "5,00", "tarifa": "1,50"}), 200)
	criar("pagar", b.pagar(map[string]any{"descricao": "P2", "valor": "200,00", "competencia": "2020-04-05", "vencimento": "2020-04-30"}))
	criar("pagar", b.pagar(map[string]any{"descricao": "P3", "valor": "100,01", "competencia": "2020-04-20", "vencimento": "2020-04-20", "pago": true, "data_pagamento": "2020-04-20",
		"plano_conta_id": nil, "rateio": []map[string]any{{"plano_conta_id": b.despesa, "percentual": "50"}, {"plano_conta_id": f.combustivel, "centro_custo_id": b.centro, "percentual": "50"}}}))
	expect(t, c.do("POST", "/v1/financeiro/transferencias", map[string]any{"conta_origem_id": b.conta2, "conta_destino_id": b.conta, "valor": "50,00", "forma_pagamento_id": b.din,
		"vencimento": "2020-03-18", "competencia": "2020-03-18"}), 201)
	return f
}

func dreLinha(t *testing.T, dre map[string]any, nome string, nivel int) map[string]any {
	t.Helper()
	for _, x := range dre["linhas"].([]any) {
		l := x.(map[string]any)
		if l["nome"] == nome && int(l["nivel"].(float64)) == nivel {
			return l
		}
	}
	t.Fatalf("linha %q (nível %d) não está na DRE: %v", nome, nivel, dre["linhas"])
	return nil
}

func valoresDe(l map[string]any) []string {
	var out []string
	for _, v := range l["valores"].([]any) {
		out = append(out, v.(string))
	}
	return out
}

func confereLinha(t *testing.T, dre map[string]any, nome string, nivel int, quer ...string) {
	t.Helper()
	l := dreLinha(t, dre, nome, nivel)
	if got := fmt.Sprint(valoresDe(l)); got != fmt.Sprint(quer) {
		t.Errorf("DRE %q: meses %s, esperava %v", nome, got, quer)
	}
}

func TestDREGerencial(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin DRE")
	f := montarDRE(t, c)

	// ---- pela data de movimentação (baixa), março e abril ----
	r := c.do("GET", "/v1/financeiro/dre?de=2020-03&ate=2020-04", nil)
	expect(t, r, 200)
	dre := r.M()
	if dre["buscar_por"] != "movimentacao" || dre["de"] != "2020-03-01" || dre["ate"] != "2020-04-30" || len(dre["meses"].([]any)) != 2 ||
		dre["meses"].([]any)[0].(map[string]any)["rotulo"] != "Mar/2020" {
		t.Fatalf("cabeçalho da DRE: %v", dre)
	}
	confereLinha(t, dre, "Receita bruta", 1, "1000.00", "500.00")
	confereLinha(t, dre, "Receitas de vendas", 2, "1000.00", "500.00")
	confereLinha(t, dre, "Deduções", 1, "0.00", "0.00")
	confereLinha(t, dre, "Receita líquida", 1, "1000.00", "500.00")
	confereLinha(t, dre, "Despesas administrativas", 2, "0.00", "-350.00") // P1 (300) + metade rateada de P3
	confereLinha(t, dre, "Despesas operacionais", 2, "0.00", "-50.01")     // a outra metade (sobra de centavos na última linha)
	confereLinha(t, dre, "Despesas operacionais", 1, "0.00", "-400.01")
	confereLinha(t, dre, "Lucro operacional", 1, "1000.00", "99.99")
	// juros/multas, descontos e tarifas das baixas caem nas categorias padrão
	confereLinha(t, dre, "Juros/multas recebidos", 2, "0.00", "15.00")
	confereLinha(t, dre, "Descontos recebidos", 2, "0.00", "5.00")
	confereLinha(t, dre, "Receitas financeiras", 1, "0.00", "20.00")
	confereLinha(t, dre, "Juros/multas pagos", 2, "0.00", "-2.00")
	confereLinha(t, dre, "Descontos concedidos", 2, "0.00", "-3.00")
	confereLinha(t, dre, "Taxas/tarifas bancárias", 2, "0.00", "-3.50")
	confereLinha(t, dre, "Despesas financeiras", 1, "0.00", "-8.50")
	// a transferência entra em "Ajuste de caixa" (outras receitas e despesas) e se anula
	confereLinha(t, dre, "Outras receitas", 2, "50.00", "0.00")
	confereLinha(t, dre, "Outras despesas", 2, "-50.00", "0.00")
	confereLinha(t, dre, "Lucro/prejuízo", 1, "1000.00", "111.49")
	if dre["resultado"] != "1111.49" || dre["fora_dre_total"] != "0.00" {
		t.Fatalf("resultado %v, fora da DRE %v", dre["resultado"], dre["fora_dre_total"])
	}
	if l := dreLinha(t, dre, "Lucro/prejuízo", 1); l["tipo"] != "totalizador" || l["total"] != "1111.49" {
		t.Fatalf("totalizador: %v", l)
	}
	if l := dreLinha(t, dre, "Juros/multas pagos", 2); l["padrao"] != "juros_pagos" || l["grupo_id"] == nil {
		t.Fatalf("linha padrão: %v", l)
	}

	// o resultado bate com o dinheiro que realmente se mexeu nas contas bancárias (saldo atual menos o inicial de R$ 1.000)
	var contas struct {
		SaldoTotal string `json:"saldo_total"`
	}
	r = c.do("GET", "/v1/financeiro/contas-bancarias", nil)
	r.JSON(&contas)
	if contas.SaldoTotal != "2111.49" {
		t.Fatalf("saldo das contas %s: o movimento de caixa não bate com a DRE", contas.SaldoTotal)
	}

	// sem transferências
	dre = c.do("GET", "/v1/financeiro/dre?de=2020-03&ate=2020-04&exibir_transferencias=false", nil).M()
	confereLinha(t, dre, "Outras receitas", 2, "0.00", "0.00")
	confereLinha(t, dre, "Outras despesas", 2, "0.00", "0.00")
	if dre["resultado"] != "1111.49" {
		t.Fatalf("a transferência se anula, o resultado não muda: %v", dre["resultado"])
	}

	// ---- pela competência ----
	dre = c.do("GET", "/v1/financeiro/dre?de=2020-03&ate=2020-04&buscar_por=competencia", nil).M()
	confereLinha(t, dre, "Receitas de vendas", 2, "1500.00", "295.00") // R1+R2 / R4 (total com juros e desconto) + R5
	confereLinha(t, dre, "Despesas administrativas", 2, "-300.00", "-250.00")
	confereLinha(t, dre, "Despesas operacionais", 2, "0.00", "-50.01")
	confereLinha(t, dre, "Receitas financeiras", 1, "0.00", "20.00") // o que é da baixa entra no mês da baixa
	confereLinha(t, dre, "Despesas financeiras", 1, "0.00", "-8.50")
	confereLinha(t, dre, "Lucro/prejuízo", 1, "1200.00", "6.49")
	if dre["resultado"] != "1206.49" || dre["buscar_por"] != "competencia" {
		t.Fatalf("competência: %v", dre["resultado"])
	}

	// situação do lançamento
	dre = c.do("GET", "/v1/financeiro/dre?de=2020-03&ate=2020-04&buscar_por=competencia&situacao=pago", nil).M()
	confereLinha(t, dre, "Receitas de vendas", 2, "1500.00", "0.00")
	dre = c.do("GET", "/v1/financeiro/dre?de=2020-03&ate=2020-04&buscar_por=competencia&situacao=em_atraso", nil).M()
	confereLinha(t, dre, "Receitas de vendas", 2, "0.00", "215.00") // R4
	confereLinha(t, dre, "Despesas administrativas", 2, "0.00", "-200.00")
	dre = c.do("GET", "/v1/financeiro/dre?de=2020-03&ate=2020-04&buscar_por=competencia&situacao=em_aberto", nil).M()
	confereLinha(t, dre, "Receitas de vendas", 2, "0.00", "80.00") // R5, que vence em 2099

	// centro de custo: só a metade rateada de P3
	dre = c.do("GET", "/v1/financeiro/dre?de=2020-03&ate=2020-04&centro_custo_id="+f.centro, nil).M()
	confereLinha(t, dre, "Despesas operacionais", 2, "0.00", "-50.01")
	confereLinha(t, dre, "Despesas administrativas", 2, "0.00", "0.00")
	confereLinha(t, dre, "Receitas de vendas", 2, "0.00", "0.00")

	// uma categoria só
	dre = c.do("GET", "/v1/financeiro/dre?de=2020-03&ate=2020-04&categoria_id="+f.catAdm, nil).M()
	confereLinha(t, dre, "Despesas administrativas", 2, "0.00", "-350.00")
	confereLinha(t, dre, "Receitas de vendas", 2, "0.00", "0.00")
	if dre["resultado"] != "-350.00" {
		t.Fatalf("resultado da categoria: %v", dre["resultado"])
	}

	// um mês só e período que não pega nada
	dre = c.do("GET", "/v1/financeiro/dre?de=2020-04&ate=2020-04", nil).M()
	confereLinha(t, dre, "Lucro/prejuízo", 1, "111.49")
	dre = c.do("GET", "/v1/financeiro/dre?de=2021-01&ate=2021-02", nil).M()
	if dre["resultado"] != "0.00" {
		t.Fatalf("período vazio: %v", dre["resultado"])
	}

	// categoria inativa some da DRE, e o valor aparece em "fora da DRE" (resultado + fora = movimento total)
	var cat map[string]any
	for _, x := range lista(t, c, "/v1/financeiro/categorias-dre") {
		if x["id"] == f.catAdm {
			cat = x
		}
	}
	var contasIDs []string
	for _, x := range cat["contas"].([]any) {
		contasIDs = append(contasIDs, x.(map[string]any)["id"].(string))
	}
	expect(t, c.do("PUT", "/v1/financeiro/categorias-dre/"+f.catAdm, map[string]any{"nome": cat["nome"], "tipo": "despesa", "parent_id": cat["parent_id"], "ativo": false, "conta_ids": contasIDs}), 200)
	dre = c.do("GET", "/v1/financeiro/dre?de=2020-03&ate=2020-04", nil).M()
	for _, x := range dre["linhas"].([]any) {
		if x.(map[string]any)["id"] == f.catAdm {
			t.Fatal("categoria inativa não pode aparecer")
		}
	}
	if dre["fora_dre_total"] != "-350.00" || dre["resultado"] != "1461.49" {
		t.Fatalf("categoria inativa: resultado %v, fora da DRE %v", dre["resultado"], dre["fora_dre_total"])
	}

	// validações
	expect(t, c.do("GET", "/v1/financeiro/dre?buscar_por=outro", nil), 422)
	expect(t, c.do("GET", "/v1/financeiro/dre?de=2020-05&ate=2020-04", nil), 422)
	expect(t, c.do("GET", "/v1/financeiro/dre?de=2010-01&ate=2020-04", nil), 422)
	expect(t, c.do("GET", "/v1/financeiro/dre?de=abril", nil), 422)
}

func TestFluxoDeCaixa(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Fluxo")
	f := montarDRE(t, c)
	url := func(rel, extra string) string {
		return "/v1/financeiro/fluxo-de-caixa?de=2020-03-01&ate=2020-04-30&relatorio=" + rel + extra
	}

	// ---- cartões (valem para todas as abas) ----
	r := c.do("GET", url("saldo", ""), nil)
	expect(t, r, 200)
	fx := r.M()
	cart := fx["cartoes"].(map[string]any)
	rec, pag := cart["recebimentos"].(map[string]any), cart["pagamentos"].(map[string]any)
	if rec["total"] != "1765.00" || rec["quitado"] != "1550.00" || rec["aberto"] != "215.00" || rec["quantidade"].(float64) != 4 {
		t.Fatalf("recebimentos: %v", rec)
	}
	if pag["total"] != "650.01" || pag["quitado"] != "450.01" || pag["aberto"] != "200.00" || pag["quantidade"].(float64) != 4 {
		t.Fatalf("pagamentos: %v", pag)
	}
	if cart["saldo"] != "1099.99" || cart["saldo_previsto"] != "1114.99" || cart["saldo_anterior"] != "1000.00" || cart["saldo_anterior_incluido"] != false {
		t.Fatalf("saldos: %v", cart)
	}
	// os mesmos números do resumo (que já existia) e dos lançamentos
	res := c.do("GET", "/v1/financeiro/resumo?de=2020-03-01&ate=2020-04-30", nil).M()
	if res["resultado_previsto"] != "1114.99" || res["resultado_quitado"] != "1099.99" {
		t.Fatalf("o fluxo tem de bater com o resumo: %v", res)
	}

	// aba Saldo: a lista traz tudo do período, por vencimento (R5 vence em 2099 e fica de fora)
	itens := fx["itens"].([]any)
	if len(itens) != 8 || fx["itens_limitado"] != false {
		t.Fatalf("itens: %d", len(itens))
	}
	if itens[0].(map[string]any)["descricao"] != "P1" || itens[0].(map[string]any)["vencimento"] != "2020-03-05" {
		t.Fatalf("primeiro item: %v", itens[0])
	}
	soma := map[string]float64{}
	for _, x := range itens {
		l := x.(map[string]any)
		var v float64
		fmt.Sscan(l["valor"].(string), &v)
		soma[l["tipo"].(string)] += v
	}
	if fmt.Sprintf("%.2f %.2f", soma["receber"], soma["pagar"]) != "1765.00 650.01" {
		t.Fatalf("a soma da lista tem de dar o total dos cartões: %v", soma)
	}

	// com o saldo anterior
	cart = c.do("GET", url("resumo", "&incluir_saldo_anterior=true"), nil).M()["cartoes"].(map[string]any)
	if cart["saldo"] != "2099.99" || cart["saldo_previsto"] != "2114.99" || cart["saldo_anterior_incluido"] != true {
		t.Fatalf("saldo anterior incluído: %v", cart)
	}
	// o que veio antes do período entra no saldo anterior: em maio o saldo anterior é o de março e abril
	cart = c.do("GET", "/v1/financeiro/fluxo-de-caixa?de=2020-05-01&ate=2020-05-31", nil).M()["cartoes"].(map[string]any)
	if cart["saldo_anterior"] != "2111.49" {
		t.Fatalf("saldo anterior de maio: %v", cart["saldo_anterior"])
	}

	// ---- Diário ----
	dias := c.do("GET", url("diario", "&incluir_saldo_anterior=true"), nil).M()["dias"].([]any)
	if len(dias) != 61 {
		t.Fatalf("dias: %d", len(dias))
	}
	dia := func(data string) map[string]any {
		for _, d := range dias {
			if d.(map[string]any)["data"] == data {
				return d.(map[string]any)
			}
		}
		t.Fatalf("dia %s não veio", data)
		return nil
	}
	if d := dia("2020-03-05"); d["saldo"] != "700.00" || d["pagamentos"] != "300.00" || d["lancamentos"].(float64) != 1 { // 1000 anterior - 300 (P1)
		t.Fatalf("dia 05/03: %v", d)
	}
	if d := dia("2020-03-15"); d["saldo"] != "1700.00" { // + R1
		t.Fatalf("dia 15/03: %v", d)
	}
	if d := dia("2020-04-30"); d["saldo"] != "2114.99" { // fim do período = saldo previsto com o anterior
		t.Fatalf("dia 30/04: %v", d)
	}

	// ---- Estatísticas ----
	fx = c.do("GET", url("estatisticas", ""), nil).M()
	meses := fx["meses"].([]any)
	m0, m1 := meses[0].(map[string]any), meses[1].(map[string]any)
	if m0["rotulo"] != "Mar/2020" || m0["recebimentos"] != "1050.00" || m0["pagamentos"] != "350.00" || m0["saldo"] != "700.00" ||
		m1["recebimentos"] != "715.00" || m1["pagamentos"] != "300.01" || m1["saldo"] != "414.99" {
		t.Fatalf("meses: %v", meses)
	}
	if fx["saldo_periodo"] != "1114.99" || fx["media_mensal"] != "557.50" {
		t.Fatalf("saldo do período %v, média %v", fx["saldo_periodo"], fx["media_mensal"])
	}
	cs := fx["contas"].([]any)
	if len(cs) != 2 || cs[0].(map[string]any)["valor"] != "1164.99" || cs[1].(map[string]any)["nome"] != "Banco Teste PJ" || cs[1].(map[string]any)["valor"] != "-50.00" {
		t.Fatalf("contas: %v", cs)
	}

	// ---- Demonstrativo por plano de contas ----
	fx = c.do("GET", url("demonstrativo", ""), nil).M()
	dem := map[string]string{}
	for _, x := range fx["demonstrativo"].([]any) {
		l := x.(map[string]any)
		dem[l["codigo"].(string)] = l["valor"].(string)
	}
	quer := map[string]string{"1.1": "-600.01", "1.1.1": "-550.00", "1.1.4": "-50.01", "1.5": "-50.00", "1.5.2": "-50.00", "2.1": "1715.00", "2.1.1": "1715.00", "2.3": "50.00", "2.3.1": "50.00", "1.2": "0.00"}
	for k, v := range quer {
		if dem[k] != v {
			t.Errorf("demonstrativo %s = %q, esperava %q (tudo: %v)", k, dem[k], v, dem)
		}
	}
	if _, ok := dem["1.1.2"]; ok {
		t.Error("conta sem movimento não aparece no demonstrativo")
	}
	if fx["demonstrativo_total"] != "1114.99" {
		t.Fatalf("o demonstrativo tem de fechar com o saldo previsto: %v", fx["demonstrativo_total"])
	}

	// ---- filtros ----
	cart = c.do("GET", url("saldo", "&conta_bancaria_id="+f.conta2), nil).M()["cartoes"].(map[string]any)
	if cart["recebimentos"].(map[string]any)["quantidade"].(float64) != 0 || cart["pagamentos"].(map[string]any)["total"] != "50.00" { // só a saída da transferência
		t.Fatalf("filtro por conta: %v", cart)
	}
	if cart["saldo_anterior"] != "1000.00" {
		t.Fatalf("saldo anterior da conta: %v", cart["saldo_anterior"])
	}
	cart = c.do("GET", url("saldo", "&centro_custo_id="+f.centro), nil).M()["cartoes"].(map[string]any)
	if cart["pagamentos"].(map[string]any)["total"] != "100.01" { // P3 inteiro: o filtro vale para o lançamento
		t.Fatalf("filtro por centro: %v", cart)
	}

	// validações
	expect(t, c.do("GET", url("outra", ""), nil), 422)
	expect(t, c.do("GET", "/v1/financeiro/fluxo-de-caixa?de=2020-05-01&ate=2020-04-01", nil), 422)
	expect(t, c.do("GET", "/v1/financeiro/fluxo-de-caixa?de=2015-01-01&ate=2020-04-01", nil), 422)
	expect(t, c.do("GET", "/v1/financeiro/fluxo-de-caixa?conta_bancaria_id=x", nil), 422)
}

func TestRelatoriosFinanceiroPermissoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Rel Perm")
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	entra := func(nome, email string, perms []string) *client {
		r := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": nome, "permissoes": perms})
		expect(t, r, 201)
		r = c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []string{loja},
			"acesso": map[string]any{"permitir": true, "grupo_id": r.M()["id"], "senha": "relatorio-123"}})
		expect(t, r, 201)
		r = h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "relatorio-123"})
		expect(t, r, 200)
		return &client{h: h, token: r.M()["access_token"].(string)}
	}
	sem := entra("Só contas", "contas@rel.nitrous.test", []string{"financeiro.pagar.ver", "financeiro.receber.ver", "financeiro.auxiliares.ver"})
	expect(t, sem.do("GET", "/v1/financeiro/dre", nil), 403)
	expect(t, sem.do("GET", "/v1/financeiro/fluxo-de-caixa", nil), 403)
	com := entra("Diretoria", "diretoria@rel.nitrous.test", []string{"financeiro.relatorios.ver"})
	expect(t, com.do("GET", "/v1/financeiro/dre", nil), 200)
	expect(t, com.do("GET", "/v1/financeiro/fluxo-de-caixa", nil), 200)
	// quem só tem o relatório não passa a ver as listas
	expect(t, com.do("GET", "/v1/financeiro/contas-a-pagar", nil), 403)
}

func TestIsolamentoRelatoriosFinanceiro(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Rel A")
	bc, _ := h.empresa("Rel B")
	fa := montarDRE(t, a)
	montarFin(t, bc)

	dre := bc.do("GET", "/v1/financeiro/dre?de=2020-03&ate=2020-04", nil).M()
	if dre["resultado"] != "0.00" || dre["fora_dre_total"] != "0.00" {
		t.Fatalf("B viu a DRE da A: %v", dre["resultado"])
	}
	for _, x := range dre["linhas"].([]any) {
		if l := x.(map[string]any); l["tipo"] != "totalizador" && l["total"] != "0.00" {
			t.Fatalf("B viu valores da A: %v", l)
		}
	}
	for _, rel := range []string{"saldo", "diario", "estatisticas", "demonstrativo"} {
		fx := bc.do("GET", "/v1/financeiro/fluxo-de-caixa?de=2020-03-01&ate=2020-04-30&relatorio="+rel, nil).M()
		cart := fx["cartoes"].(map[string]any)
		if cart["recebimentos"].(map[string]any)["quantidade"].(float64) != 0 || cart["pagamentos"].(map[string]any)["quantidade"].(float64) != 0 || cart["saldo_previsto"] != "0.00" ||
			len(fx["itens"].([]any)) != 0 || fx["demonstrativo_total"] != "0.00" {
			t.Fatalf("B viu o fluxo da A (%s): %v", rel, fx)
		}
	}
	// ids da A nos filtros da B não trazem nada nem vazam
	fx := bc.do("GET", "/v1/financeiro/fluxo-de-caixa?de=2020-03-01&ate=2020-04-30&conta_bancaria_id="+fa.conta, nil).M()
	if fx["cartoes"].(map[string]any)["saldo_anterior"] != "0.00" {
		t.Fatalf("a conta da A vazou o saldo: %v", fx["cartoes"])
	}
}

func TestMCPRelatoriosFinanceiro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin MCP Rel")
	montarDRE(t, c)
	s := h.sessaoMCP(t, c)
	ctx := context.Background()

	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_dre", Arguments: map[string]any{"de": "2020-03", "ate": "2020-04"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"resultado":"1111.49"`) || !strings.Contains(textoMCP(res), "Lucro/prejuízo") {
		t.Fatalf("consultar_dre: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_dre", Arguments: map[string]any{"de": "2020-03", "ate": "2020-04", "buscar_por": "competencia", "ocultar_transferencias": true}})
	if res.IsError || !strings.Contains(textoMCP(res), `"resultado":"1206.49"`) {
		t.Fatalf("consultar_dre por competência: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_fluxo_de_caixa", Arguments: map[string]any{"de": "2020-03-01", "ate": "2020-04-30"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"saldo_previsto":"1114.99"`) || !strings.Contains(textoMCP(res), `"media_mensal":"557.50"`) {
		t.Fatalf("consultar_fluxo_de_caixa: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_fluxo_de_caixa", Arguments: map[string]any{"de": "2020-03-01", "ate": "2020-04-30", "relatorio": "demonstrativo"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"demonstrativo_total":"1114.99"`) {
		t.Fatalf("fluxo demonstrativo: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_dre", Arguments: map[string]any{"buscar_por": "outro"}})
	if !res.IsError {
		t.Fatal("buscar_por inválido deveria dar erro")
	}
}

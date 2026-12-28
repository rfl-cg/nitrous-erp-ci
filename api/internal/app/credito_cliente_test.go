package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// OE-29b: adiantamento e crédito do cliente. O dinheiro entra no caixa uma vez só (no adiantamento); a baixa paga com crédito não move
// dinheiro, mas reconhece a receita; DRE e fluxo não contam o mesmo valor duas vezes.
func TestCreditoClienteAdiantamentoBaixaEstorno(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Credito Cliente")
	b := montarFin(t, c)
	r := c.do("POST", "/v1/clientes", clientePJ("42407426000104", "Mercado Credito"))
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	r = c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Outro Cliente"))
	expect(t, r, 201)
	outro := r.M()["id"].(string)

	adiantar := func(cliente, valor, data string, esperado int) map[string]any {
		t.Helper()
		r := c.do("POST", "/v1/financeiro/creditos-cliente", map[string]any{"cliente_id": cliente, "valor": valor, "data": data, "conta_bancaria_id": b.conta, "forma_pagamento_id": b.din})
		expect(t, r, esperado)
		return r.M()
	}
	saldoCredito := func(cliente string) string {
		t.Helper()
		return c.do("GET", "/v1/financeiro/clientes/"+cliente+"/credito", nil).M()["saldo"].(string)
	}
	receber := func(valor, comp, venc, cliente string) string {
		t.Helper()
		r := c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"valor": valor, "competencia": comp, "vencimento": venc, "pessoa_id": cliente}))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	baixar := func(lid string, corpo map[string]any, esperado int) map[string]any {
		t.Helper()
		r := c.do("POST", "/v1/financeiro/contas-a-receber/"+lid+"/baixas", corpo)
		expect(t, r, esperado)
		return r.M()
	}

	// adiantamento: entra na conta, vira crédito, não é receita
	if adiantar(cli, "0", "2020-05-10", 422); contaSaldo(t, c, b.conta) != "0.00" {
		t.Fatal("adiantamento zerado não pode mexer no caixa")
	}
	adiantar("00000000-0000-0000-0000-000000000000", "10,00", "2020-05-10", 422)
	a := adiantar(cli, "300,00", "2020-05-10", 201)
	if a["valor"] != "300.00" || a["saldo"] != "300.00" || a["utilizado"] != "0.00" || a["origem"] != "adiantamento" {
		t.Fatalf("adiantamento: %v", a)
	}
	if s := contaSaldo(t, c, b.conta); s != "300.00" {
		t.Fatalf("saldo da conta depois do adiantamento: %s", s)
	}
	dre := c.do("GET", "/v1/financeiro/dre?de=2020-05&ate=2020-05", nil).M()
	if dre["resultado"] != "0.00" || dre["fora_dre_total"] != "0.00" {
		t.Fatalf("adiantamento não é receita: %v %v", dre["resultado"], dre["fora_dre_total"])
	}

	// uso parcial: 200 do crédito pagam parte da conta; o caixa não se mexe
	r1 := receber("500,00", "2020-05-05", "2020-05-20", cli)
	baixar(r1, map[string]any{"usar_credito": true, "valor": "200,00", "data": "2020-05-01"}, 422)                    // antes do recebimento do crédito
	baixar(r1, map[string]any{"usar_credito": true, "valor": "301,00", "data": "2020-05-12"}, 422)                    // passa do crédito
	baixar(r1, map[string]any{"usar_credito": true, "valor": "10,00", "desconto": "1,00", "data": "2020-05-12"}, 422) // sem desconto
	baixar(r1, map[string]any{"usar_credito": true, "excedente": "1,00", "data": "2020-05-12"}, 422)
	l := baixar(r1, map[string]any{"usar_credito": true, "valor": "200,00", "data": "2020-05-12"}, 200)
	if l["valor_pago"] != "200.00" || l["saldo"] != "300.00" || l["status"] == "confirmado" {
		t.Fatalf("uso parcial: %v", l)
	}
	baixa1 := l["baixas"].([]any)[0].(map[string]any)
	if baixa1["efeito"] != "0.00" {
		t.Fatalf("a baixa com crédito não move dinheiro: %v", baixa1)
	}
	if s, sc := contaSaldo(t, c, b.conta), saldoCredito(cli); s != "300.00" || sc != "100.00" {
		t.Fatalf("depois do uso parcial: conta %s, crédito %s", s, sc)
	}
	// crédito de um cliente não paga conta de outro
	ro := receber("50,00", "2020-05-05", "2020-05-20", outro)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+ro+"/baixas", map[string]any{"usar_credito": true, "data": "2020-05-12"}), 409)
	// uso do que resta (valor vazio = o menor entre o saldo da conta e o crédito)
	l = baixar(r1, map[string]any{"usar_credito": true, "data": "2020-05-14"}, 200)
	if l["valor_pago"] != "300.00" || l["saldo"] != "200.00" || saldoCredito(cli) != "0.00" {
		t.Fatalf("uso total do crédito: %v / %s", l, saldoCredito(cli))
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+r1+"/baixas", map[string]any{"usar_credito": true, "data": "2020-05-14"}), 409) // sem crédito

	// DRE e fluxo no meio do caminho: a receita (300) vem das baixas com crédito; o caixa tem só o adiantamento (300)
	dre = c.do("GET", "/v1/financeiro/dre?de=2020-05&ate=2020-05", nil).M()
	if dre["resultado"] != "300.00" || dre["fora_dre_total"] != "0.00" {
		t.Fatalf("DRE por movimentação: %v", dre["resultado"])
	}
	cart := c.do("GET", "/v1/financeiro/fluxo-de-caixa?de=2020-05-01&ate=2020-05-31", nil).M()["cartoes"].(map[string]any)
	rec := cart["recebimentos"].(map[string]any)
	if rec["quitado"] != "300.00" || rec["total"] != "550.00" || rec["aberto"] != "250.00" {
		t.Fatalf("fluxo (adiantamento 300 + conta 200 + outro 50): %v", rec)
	}
	// o resto da conta, em dinheiro: caixa 300 + 200; DRE por movimentação 500; por competência 500 + 50 (a outra conta)
	baixar(r1, map[string]any{"data": "2020-05-20"}, 200)
	if s := contaSaldo(t, c, b.conta); s != "500.00" {
		t.Fatalf("caixa depois de receber o resto: %s", s)
	}
	dre = c.do("GET", "/v1/financeiro/dre?de=2020-05&ate=2020-05", nil).M()
	if dre["resultado"] != "500.00" {
		t.Fatalf("DRE por movimentação sem contar duas vezes: %v", dre["resultado"])
	}
	dre = c.do("GET", "/v1/financeiro/dre?de=2020-05&ate=2020-05&buscar_por=competencia", nil).M()
	if dre["resultado"] != "550.00" {
		t.Fatalf("DRE por competência: %v", dre["resultado"])
	}
	cart = c.do("GET", "/v1/financeiro/fluxo-de-caixa?de=2020-05-01&ate=2020-05-31", nil).M()["cartoes"].(map[string]any)
	if rec = cart["recebimentos"].(map[string]any); rec["quitado"] != "500.00" || rec["total"] != "550.00" {
		t.Fatalf("fluxo depois de quitar: %v", rec)
	}

	// estorno da baixa paga com crédito devolve o saldo (e o caixa não muda)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+r1+"/cancelar-confirmacao", map[string]any{"baixa_id": baixa1["id"]}), 200)
	if sc, s := saldoCredito(cli), contaSaldo(t, c, b.conta); sc != "200.00" || s != "500.00" {
		t.Fatalf("depois do estorno: crédito %s, conta %s", sc, s)
	}
	ex := c.do("GET", "/v1/financeiro/clientes/"+cli+"/credito", nil).M()
	linhas := ex["linhas"].([]any)
	if len(linhas) != 4 || ex["saldo"] != "200.00" || linhas[3].(map[string]any)["tipo"] != "estorno_uso" || linhas[3].(map[string]any)["saldo_apos"] != "200.00" {
		t.Fatalf("extrato: %v", ex)
	}
	// o recebimento do adiantamento não se desfaz pela baixa comum
	lidA := a["lancamento_id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+lidA+"/cancelar-confirmacao", map[string]any{}), 409)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/excluir", map[string]any{"ids": []string{lidA}}), 409)
	// crédito já usado não se cancela
	expect(t, c.do("POST", "/v1/financeiro/creditos-cliente/"+a["id"].(string)+"/cancelar", nil), 409)

	// excedente: dinheiro recebido a mais vira crédito
	r2 := receber("100,00", "2020-06-01", "2020-06-10", cli)
	baixar(r2, map[string]any{"data": "2020-06-10", "excedente": "-5"}, 422)
	l = baixar(r2, map[string]any{"data": "2020-06-10", "valor": "100,00", "excedente": "25,00", "conta_bancaria_id": b.conta}, 200)
	if l["status"] != "confirmado" || saldoCredito(cli) != "225.00" || contaSaldo(t, c, b.conta) != "625.00" {
		t.Fatalf("excedente: %v / crédito %s / conta %s", l["status"], saldoCredito(cli), contaSaldo(t, c, b.conta))
	}
	var lista struct {
		Items      []map[string]any
		SaldoTotal string `json:"saldo_total"`
		Clientes   []map[string]any
	}
	c.do("GET", "/v1/financeiro/creditos-cliente?com_saldo=true", nil).JSON(&lista)
	if len(lista.Items) != 2 || lista.SaldoTotal != "225.00" || len(lista.Clientes) != 1 || lista.Clientes[0]["cliente_id"] != cli {
		t.Fatalf("lista: %+v", lista)
	}

	// período fechado: nada de uso, estorno, adiantamento nem cancelamento com data nele
	b2 := adiantar(cli, "50,00", "2020-05-10", 201)
	fecharArea(t, c, "financeiro", "2020-05-15")
	adiantar(cli, "10,00", "2020-05-14", 409)
	r3 := receber("80,00", "2020-05-16", "2020-05-30", cli)
	baixar(r3, map[string]any{"usar_credito": true, "valor": "10,00", "data": "2020-05-14"}, 409)
	expect(t, c.do("POST", "/v1/financeiro/creditos-cliente/"+b2["id"].(string)+"/cancelar", nil), 409)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+r1+"/cancelar-confirmacao", map[string]any{}), 409) // baixas de 12 a 20/05
	// fora do período fechado funciona: usa o crédito (225 + 50) numa data aberta
	l = baixar(r3, map[string]any{"usar_credito": true, "valor": "80,00", "data": "2020-05-20"}, 200)
	if l["status"] != "confirmado" || saldoCredito(cli) != "195.00" {
		t.Fatalf("uso depois do fechamento: %v / %s", l["status"], saldoCredito(cli))
	}
	// cancelar um adiantamento aberto e sem uso estorna o recebimento
	fecharArea(t, c, "financeiro", "2020-01-01")
	b3 := adiantar(outro, "40,00", "2020-07-01", 201)
	antes := contaSaldo(t, c, b.conta)
	expect(t, c.do("POST", "/v1/financeiro/creditos-cliente/"+b3["id"].(string)+"/cancelar", nil), 200)
	if saldoCredito(outro) != "0.00" || contaSaldo(t, c, b.conta) == antes {
		t.Fatalf("cancelamento: crédito %s, conta %s (antes %s)", saldoCredito(outro), contaSaldo(t, c, b.conta), antes)
	}
	expect(t, c.do("POST", "/v1/financeiro/creditos-cliente/"+b3["id"].(string)+"/cancelar", nil), 409)
}

func TestIsolamentoCreditoCliente(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Credito Iso A")
	bc, _ := h.empresa("Credito Iso B")
	fa := montarFin(t, a)
	montarFin(t, bc)
	r := a.do("POST", "/v1/clientes", clientePJ("42407426000104", "Cliente da A"))
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	r = a.do("POST", "/v1/financeiro/creditos-cliente", map[string]any{"cliente_id": cli, "valor": "70,00", "conta_bancaria_id": fa.conta})
	expect(t, r, 201)
	id := r.M()["id"].(string)

	expect(t, bc.do("GET", "/v1/financeiro/clientes/"+cli+"/credito", nil), 404)
	expect(t, bc.do("POST", "/v1/financeiro/creditos-cliente/"+id+"/cancelar", nil), 404)
	expect(t, bc.do("POST", "/v1/financeiro/creditos-cliente", map[string]any{"cliente_id": cli, "valor": "5,00"}), 422)
	var lista struct{ Total int }
	bc.do("GET", "/v1/financeiro/creditos-cliente", nil).JSON(&lista)
	if lista.Total != 0 {
		t.Fatal("empresa B viu créditos da A")
	}
	ctx := context.Background()
	var tenantB, lojaB, lancA string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Credito Iso B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenantB).Scan(&lojaB)
	// um lançamento da A que ainda não é de nenhum crédito: assim a FK composta barra antes do índice único de lancamento_id
	r = a.do("POST", "/v1/financeiro/contas-a-receber", fa.receber(map[string]any{"valor": "10,00", "competencia": "2020-05-05", "vencimento": "2020-05-20", "pessoa_id": cli}))
	expect(t, r, 201)
	lancA = r.M()["id"].(string)
	// FK composta: o crédito de B não aponta para cliente nem lançamento da A
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO creditos_cliente (id, tenant_id, loja_id, cliente_id, lancamento_id, origem, valor, data)
		VALUES (gen_random_uuid(), $1, $2, $3, $4, 'adiantamento', 1, now())`, tenantB, lojaB, cli, lancA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	for _, tabela := range []string{"creditos_cliente", "credito_devolucoes"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil || n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant (%v)", tabela, n, err)
		}
	}
}

// O agente faz o mesmo que o HTTP: leitura pelo credito_cliente, escrita só com mcp:write.
func TestMCPCreditoCliente(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Credito MCP")
	b := montarFin(t, c)
	r := c.do("POST", "/v1/clientes", clientePJ("42407426000104", "Cliente MCP"))
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	ctx := context.Background()
	texto := textoMCP

	sl := h.sessaoMCPNome(t, c, "Agente leitura", "mcp:read")
	if res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "registrar_adiantamento_cliente", Arguments: map[string]any{"cliente_id": cli, "valor": "30,00"}}); err == nil && !res.IsError {
		t.Fatalf("a chave só de leitura não grava: %s", texto(res))
	}
	if res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "credito_cliente", Arguments: map[string]any{"cliente_id": cli}}); err != nil || res.IsError || !strings.Contains(texto(res), `"saldo_total":"0.00"`) {
		t.Fatalf("credito_cliente: %v %v", err, res)
	}
	if res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "extrato_credito_cliente", Arguments: map[string]any{"cliente_id": cli}}); err != nil || res.IsError || !strings.Contains(texto(res), `"saldo":"0.00"`) {
		t.Fatalf("extrato_credito_cliente: %v %v", err, res)
	}

	s := h.sessaoMCPNome(t, c, "Agente escrita", "mcp:read", "mcp:write")
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "registrar_adiantamento_cliente", Arguments: map[string]any{"cliente_id": cli, "valor": "30,00", "conta_bancaria_id": b.conta}})
	if err != nil {
		t.Fatal(err)
	}
	// a escrita do MCP espera a aprovação de uma pessoa (padrão da empresa): nada entra antes disso
	if !strings.Contains(texto(res), "aprova") && !strings.Contains(texto(res), `"saldo":"30.00"`) {
		t.Fatalf("registrar_adiantamento_cliente: %s", texto(res))
	}
}

package app_test

import (
	"context"
	"strings"
	"sync"
	"testing"
)

// FIN-10: adiantamento a fornecedor (pagamento antecipado que vira crédito e abate as contas a pagar seguintes).

func saldoConta(t *testing.T, c *client, id string) string {
	t.Helper()
	var l struct{ Items []map[string]any }
	c.do("GET", "/v1/financeiro/contas-bancarias", nil).JSON(&l)
	for _, x := range l.Items {
		if x["id"] == id {
			return x["saldo"].(string)
		}
	}
	t.Fatalf("conta %s não encontrada", id)
	return ""
}

func adiantar(t *testing.T, c *client, b finBase, forn, valor string) map[string]any {
	t.Helper()
	r := c.do("POST", "/v1/financeiro/adiantamentos", map[string]any{"fornecedor_id": forn, "valor": valor, "conta_bancaria_id": b.conta2, "forma_pagamento_id": b.din, "data": "2026-12-01"})
	expect(t, r, 201)
	return r.M()
}

func saldoForn(t *testing.T, c *client, forn string) string {
	t.Helper()
	r := c.do("GET", "/v1/financeiro/adiantamentos/saldo?fornecedor_id="+forn, nil)
	expect(t, r, 200)
	return r.M()["saldo"].(string)
}

func TestAdiantamentoFornecedorAbate(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Adiantamento")
	b := montarFin(t, c)
	forn := fornecedor(t, c, "42407426000104", "Fornecedor Adiantado")
	rc := c.do("POST", "/v1/clientes", clientePJ("11444777000161", "Cliente Qualquer"))
	expect(t, rc, 201)
	cliente := rc.M()["id"].(string)

	// só fornecedor recebe adiantamento
	expect(t, c.do("POST", "/v1/financeiro/adiantamentos", map[string]any{"fornecedor_id": cliente, "valor": "10,00", "conta_bancaria_id": b.conta2, "forma_pagamento_id": b.din}), 422)
	expect(t, c.do("POST", "/v1/financeiro/adiantamentos", map[string]any{"fornecedor_id": forn, "valor": "0", "conta_bancaria_id": b.conta2, "forma_pagamento_id": b.din}), 422)

	// o dinheiro sai uma vez da conta
	a := adiantar(t, c, b, forn, "300,00")
	if a["valor"] != "300.00" || a["saldo"] != "300.00" || a["situacao"] != "ativo" || saldoConta(t, c, b.conta2) != "700.00" || saldoForn(t, c, forn) != "300.00" {
		t.Fatalf("adiantamento: %v conta=%s", a, saldoConta(t, c, b.conta2))
	}
	adID := a["id"].(string)
	// a saída é uma baixa comum, na conta (a conciliação enxerga como qualquer pagamento)
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1 AND conta_id = $2 AND NOT sem_caixa AND estornada_em IS NULL`, a["lancamento_id"], b.conta2).Scan(&n)
	if n != 1 {
		t.Fatalf("a saída deveria ser uma baixa na conta: %d", n)
	}
	// o lançamento do adiantamento não se mexe pela tela comum
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+a["lancamento_id"].(string)+"/cancelar-confirmacao", map[string]any{}), 409)

	// a conta a pagar do fornecedor
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"pessoa_id": forn, "valor": "1.000,00", "conta_bancaria_id": b.conta2}))
	expect(t, r, 201)
	lid := r.M()["id"].(string)

	// abatimento maior que o crédito: recusado; maior que a conta: recusado
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/abater-adiantamento", map[string]any{"valor": "300,01"}), 409)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/abater-adiantamento", map[string]any{"valor": "0"}), 422)
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"pessoa_id": forn, "valor": "50,00", "conta_bancaria_id": b.conta2}))
	expect(t, r, 201)
	pequena := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+pequena+"/abater-adiantamento", map[string]any{"valor": "60,00"}), 422)

	// parcial: o saldo da conta cai, o crédito cai, e NÃO sai dinheiro de novo
	r = c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/abater-adiantamento", map[string]any{"valor": "100,00", "data": "2026-12-02"})
	expect(t, r, 200)
	l := r.M()
	if l["saldo"] != "900.00" || l["valor_pago"] != "100.00" || saldoForn(t, c, forn) != "200.00" || saldoConta(t, c, b.conta2) != "700.00" {
		t.Fatalf("abatimento parcial: %v conta=%s", l, saldoConta(t, c, b.conta2))
	}
	baixas := l["baixas"].([]any)
	if len(baixas) != 1 || baixas[0].(map[string]any)["sem_caixa"] != true || baixas[0].(map[string]any)["efeito"] != "0.00" {
		t.Fatalf("a baixa do abatimento deveria ser sem caixa: %v", baixas)
	}
	baixaID := baixas[0].(map[string]any)["id"].(string)

	// o adiantamento não pode ser estornado com abatimento ativo
	expect(t, c.do("POST", "/v1/financeiro/adiantamentos/"+adID+"/estornar", nil), 409)

	// estornar a baixa do abatimento devolve o crédito
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/cancelar-confirmacao", map[string]any{"baixa_id": baixaID}), 200)
	if saldoForn(t, c, forn) != "300.00" || saldoConta(t, c, b.conta2) != "700.00" {
		t.Fatalf("o crédito deveria voltar: %s", saldoForn(t, c, forn))
	}

	// abate o total do crédito: o adiantamento vira «usado»
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/abater-adiantamento", map[string]any{"valor": "300,00"}), 200)
	var det map[string]any
	c.do("GET", "/v1/financeiro/adiantamentos/"+adID, nil).JSON(&det)
	if det["situacao"] != "usado" || det["saldo"] != "0.00" || det["usado"] != "300.00" || len(det["abatimentos"].([]any)) != 2 {
		t.Fatalf("adiantamento usado: %v", det)
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+pequena+"/abater-adiantamento", map[string]any{"valor": "1,00"}), 409)

	// outro fornecedor não usa o crédito
	outro := fornecedor(t, c, "11222333000181", "Outro Fornecedor")
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"pessoa_id": outro, "valor": "20,00", "conta_bancaria_id": b.conta2}))
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+r.M()["id"].(string)+"/abater-adiantamento", map[string]any{"valor": "20,00"}), 409)
}

func TestAdiantamentoFornecedorEstorno(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Adiant Estorno")
	b := montarFin(t, c)
	forn := fornecedor(t, c, "42407426000104", "Fornecedor Estorno")
	a := adiantar(t, c, b, forn, "250,00")
	if saldoConta(t, c, b.conta2) != "750.00" {
		t.Fatalf("saldo depois do adiantamento: %s", saldoConta(t, c, b.conta2))
	}
	r := c.do("POST", "/v1/financeiro/adiantamentos/"+a["id"].(string)+"/estornar", nil)
	expect(t, r, 200)
	if r.M()["situacao"] != "estornado" || saldoConta(t, c, b.conta2) != "1000.00" || saldoForn(t, c, forn) != "0.00" {
		t.Fatalf("estorno: %v conta=%s", r.M(), saldoConta(t, c, b.conta2))
	}
	expect(t, c.do("POST", "/v1/financeiro/adiantamentos/"+a["id"].(string)+"/estornar", nil), 409)
	var l struct {
		Total      int
		SaldoTotal string `json:"saldo_total"`
	}
	c.do("GET", "/v1/financeiro/adiantamentos?situacao=estornado", nil).JSON(&l)
	if l.Total != 1 || l.SaldoTotal != "0.00" {
		t.Fatalf("lista: %+v", l)
	}
}

// Duas baixas ao mesmo tempo não gastam o mesmo crédito: o adiantamento é travado antes da baixa.
func TestAdiantamentoFornecedorSimultaneo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Adiant Corrida")
	b := montarFin(t, c)
	forn := fornecedor(t, c, "42407426000104", "Fornecedor Corrida")
	adiantar(t, c, b, forn, "300,00")
	var ids []string
	for i := 0; i < 2; i++ {
		r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"pessoa_id": forn, "valor": "300,00", "conta_bancaria_id": b.conta2}))
		expect(t, r, 201)
		ids = append(ids, r.M()["id"].(string))
	}
	var wg sync.WaitGroup
	status := make([]int, len(ids))
	for i, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status[i] = c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/abater-adiantamento", map[string]any{"valor": "300,00"}).Status
		}()
	}
	wg.Wait()
	if !((status[0] == 200 && status[1] == 409) || (status[0] == 409 && status[1] == 200)) {
		t.Fatalf("só uma baixa pode gastar o crédito: %v", status)
	}
	if saldoForn(t, c, forn) != "0.00" {
		t.Fatalf("saldo: %s", saldoForn(t, c, forn))
	}
}

func TestAdiantamentoFornecedorNaoEntraNaDRE(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Adiant DRE")
	b := montarFin(t, c)
	forn := fornecedor(t, c, "42407426000104", "Fornecedor DRE")
	adiantar(t, c, b, forn, "300,00")
	r := c.do("GET", "/v1/financeiro/dre?buscar_por=movimentacao&de=2026-12&ate=2026-12", nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "300.00") {
		t.Fatalf("o adiantamento não é despesa: %s", r.Body)
	}
}

func TestIsolamentoAdiantamentoFornecedor(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Adiant Iso A")
	bb, _ := h.empresa("Adiant Iso B")
	fa := montarFin(t, a)
	forn := fornecedor(t, a, "42407426000104", "Fornecedor A")
	ad := adiantar(t, a, fa, forn, "100,00")
	fb := montarFin(t, bb)
	fornB := fornecedor(t, bb, "11222333000181", "Fornecedor B")

	var l struct{ Total int }
	bb.do("GET", "/v1/financeiro/adiantamentos", nil).JSON(&l)
	if l.Total != 0 {
		t.Fatal("B viu adiantamento da A")
	}
	expect(t, bb.do("GET", "/v1/financeiro/adiantamentos/"+ad["id"].(string), nil), 404)
	expect(t, bb.do("POST", "/v1/financeiro/adiantamentos/"+ad["id"].(string)+"/estornar", nil), 404)
	expect(t, bb.do("GET", "/v1/financeiro/adiantamentos/saldo?fornecedor_id="+forn, nil), 422)
	// fornecedor de outra empresa recusado; conta de outra empresa recusada
	expect(t, bb.do("POST", "/v1/financeiro/adiantamentos", map[string]any{"fornecedor_id": forn, "valor": "10,00", "conta_bancaria_id": fb.conta2, "forma_pagamento_id": fb.din}), 422)
	expect(t, bb.do("POST", "/v1/financeiro/adiantamentos", map[string]any{"fornecedor_id": fornB, "valor": "10,00", "conta_bancaria_id": fa.conta2, "forma_pagamento_id": fb.din}), 422)
	r := bb.do("POST", "/v1/financeiro/contas-a-pagar", fb.pagar(map[string]any{"pessoa_id": fornB, "valor": "10,00"}))
	expect(t, r, 201)
	expect(t, bb.do("POST", "/v1/financeiro/contas-a-pagar/"+r.M()["id"].(string)+"/abater-adiantamento", map[string]any{"valor": "10,00"}), 409)

	ctx := context.Background()
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Adiant Iso B'`).Scan(&tenantB)
	// o lançamento é um de B sem adiantamento (o de A bateria antes no índice único de lancamento_id); loja, fornecedor e conta
	// continuam os de A, que a FK composta tem de barrar
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO adiantamentos_fornecedor (id, tenant_id, loja_id, fornecedor_id, conta_id, lancamento_id, data, valor, saldo)
		SELECT gen_random_uuid(), $1, loja_id, fornecedor_id, conta_id, $3, data, valor, saldo FROM adiantamentos_fornecedor WHERE id = $2`, tenantB, ad["id"], r.M()["id"])
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	for _, tabela := range []string{"adiantamentos_fornecedor", "adiantamento_abatimentos"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
	// o saldo não pode passar do valor nem ficar negativo
	_, err = h.db.Sys.Exec(ctx, `UPDATE adiantamentos_fornecedor SET saldo = valor + 1 WHERE id = $1`, ad["id"])
	if err == nil || !strings.Contains(err.Error(), "adiantamento_saldo_ck") {
		t.Fatalf("o CHECK do saldo deveria barrar: %v", err)
	}
}

func TestMCPAdiantamentoFornecedor(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Adiantamento")
	b := montarFin(t, c)
	forn := fornecedor(t, c, "42407426000104", "Fornecedor MCP")
	aprov, _ := usuarioNoGrupo(t, h, c, "Aprovador Adiant", []string{"mcp.aprovar", "mcp.aprovacoes.ver", "financeiro.pagar.criar", "financeiro.pagar.ver", "financeiro.baixar"})
	regrasMCP(t, c, true, map[string]string{"financeiro": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente Adiantamento")

	id := pendenteDe(t, ag.chama("registrar_adiantamento_fornecedor", map[string]any{"campos": map[string]any{"fornecedor_id": forn, "valor": "120,00", "conta_bancaria_id": b.conta2, "forma_pagamento_id": b.din, "data": "2026-12-01"}}))
	if saldoConta(t, c, b.conta2) != "1000.00" {
		t.Fatal("nenhum dinheiro sai antes da aprovação")
	}
	expect(t, aprov.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 200)
	if saldoConta(t, c, b.conta2) != "880.00" || saldoForn(t, c, forn) != "120.00" {
		t.Fatalf("depois da aprovação: conta=%s forn=%s", saldoConta(t, c, b.conta2), saldoForn(t, c, forn))
	}
	// a consulta é leitura: não pede aprovação
	res := ag.chama("consultar_adiantamentos_fornecedor", map[string]any{"fornecedor_id": forn})
	if res.IsError || !strings.Contains(textoMCP(res), "120.00") {
		t.Fatalf("consulta: %s", textoMCP(res))
	}
}

// H1: o adiantamento passa pela alçada de pagamento como qualquer saída de dinheiro; acima dela vira conta a pagar comum.
func TestAdiantamentoFornecedorAlcada(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Adiant Alcada")
	b := montarFin(t, c)
	forn := fornecedor(t, c, "42407426000104", "Fornecedor Alcada")
	definirAlcada(t, c, "pagamento", "200,00", true, nil)
	corpo := func(v string) map[string]any {
		return map[string]any{"fornecedor_id": forn, "valor": v, "conta_bancaria_id": b.conta2, "forma_pagamento_id": b.din, "data": "2026-12-01"}
	}
	expect(t, c.do("POST", "/v1/financeiro/adiantamentos", corpo("300,00")), 409)
	if saldoConta(t, c, b.conta2) != "1000.00" || saldoForn(t, c, forn) != "0.00" {
		t.Fatal("acima da alçada nada pode sair da conta")
	}
	expect(t, c.do("POST", "/v1/financeiro/adiantamentos", corpo("150,00")), 201)
	if saldoConta(t, c, b.conta2) != "850.00" {
		t.Fatalf("abaixo da alçada sai normalmente: %s", saldoConta(t, c, b.conta2))
	}
	// o abatimento não move dinheiro e não pede aprovação
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"pessoa_id": forn, "valor": "100,00", "conta_bancaria_id": b.conta2}))
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+r.M()["id"].(string)+"/abater-adiantamento", map[string]any{"valor": "100,00"}), 200)
}

// M1: o abatimento (baixa sem caixa) não é lançamento de caixa na exportação contábil.
func TestAdiantamentoFornecedorForaDaExportacaoContabil(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Adiant Contab")
	b := montarFin(t, c)
	forn := fornecedor(t, c, "42407426000104", "Fornecedor Contab")
	adiantar(t, c, b, forn, "300,00")
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"pessoa_id": forn, "valor": "123,00", "conta_bancaria_id": b.conta2}))
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+r.M()["id"].(string)+"/abater-adiantamento", map[string]any{"valor": "123,00", "data": "2026-12-02"}), 200)
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador Adiant", emailContador("adiant"), nil), senhaContador, true)
	ce := abrirEmpresa(t, ct, ctTenant(t, h, "Fin Adiant Contab"))
	g := ce.do("POST", "/v1/contador/exportacoes", map[string]any{"competencia": "2026-12"})
	expect(t, g, 200)
	arq := ce.do("GET", "/v1/contador/arquivos/"+g.M()["id"].(string)+"/arquivo", nil)
	expect(t, arq, 200)
	txt := string(arq.Body)
	if !strings.Contains(txt, "300,00") || strings.Contains(txt, "123,00") {
		t.Fatalf("a saída do adiantamento entra; o abatimento (sem caixa) não: %s", txt)
	}
}

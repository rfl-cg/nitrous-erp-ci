package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// X-58 (f): antecipação parcial do ICMS (Lei 7.014/96, art. 12-A) nas compras interestaduais da loja na Bahia.

func lojaNaBahia(t *testing.T, h *harness, nome string, crt int) (*client, base, string, string) {
	t.Helper()
	c, _ := h.empresa(nome)
	b := carregarBase(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"uf": "BA", "cidade": "Salvador", "codigo_municipio": "2927408", "cep": "40020000", "crt": crt})), 200)
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	return c, b, sits[0]["id"].(string), sits[2]["id"].(string)
}

func fornecedorEm(t *testing.T, c *client, doc, nome, uf string) string {
	t.Helper()
	f := clientePJ(doc, nome)
	f["enderecos"] = []map[string]any{{"cep": "01310-100", "logradouro": "Avenida Paulista", "numero": "1", "bairro": "Bela Vista", "cidade": "Cidade", "uf": uf, "principal": true}}
	r := c.do("POST", "/v1/fornecedores", f)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

// vencAntecipacaoDeHoje é o vencimento da antecipação parcial de uma compra de hoje: dia 25 do mês seguinte (data civil, em UTC). A
// redução de ME/EPP só vale até esse dia: com a compra e o vencimento fixos em 2026 a conta nasceria «vencida» depois de 25/12/2026.
func vencAntecipacaoDeHoje() time.Time {
	h := relogioDia()
	return time.Date(h.Year(), h.Month()+1, 25, 0, 0, 0, 0, time.UTC)
}

func comprarPara(t *testing.T, c *client, b base, forn, sit, quantidade, custo string) map[string]any {
	t.Helper()
	return comprarParaEm(t, c, b, forn, sit, quantidade, custo, "2026-11-18")
}

func comprarParaEm(t *testing.T, c *client, b base, forn, sit, quantidade, custo, data string) map[string]any {
	t.Helper()
	r := c.do("POST", "/v1/produtos", produto(b, "Produto "+forn[:6]+quantidade, nil))
	expect(t, r, 201)
	item := r.M()["id"].(string)
	r = c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": data, "situacao_id": sit, "forma_pagamento": "avista",
		"itens": []map[string]any{{"item_id": item, "quantidade": quantidade, "custo_unit": custo}}})
	expect(t, r, 201)
	return r.M()
}

func contasAntecipacao(t *testing.T, c *client) []map[string]any {
	t.Helper()
	var l struct {
		Items []map[string]any `json:"items"`
	}
	r := c.do("GET", "/v1/financeiro/contas-a-pagar?origem=antecipacao_parcial&per_page=100", nil)
	expect(t, r, 200)
	r.JSON(&l)
	return l.Items
}

func TestAntecipacaoParcialCalculoEContaDoMes(t *testing.T) {
	h := setup(t)
	c, b, aberto, confirmada := lojaNaBahia(t, h, "Antecipacao BA Normal", 3)
	sp := fornecedorEm(t, c, "04221987000125", "Fornecedor Paulista", "SP")
	pe := fornecedorEm(t, c, "11444777000161", "Fornecedor Pernambuco", "PE")
	ba := fornecedorEm(t, c, "12345678000195", "Fornecedor Baiano", "BA")

	// Compra em aberto não lança financeiro: nada é devido ainda.
	if a := comprarPara(t, c, b, sp, aberto, "10", "100,00"); a["antecipacao_parcial"] != nil {
		t.Fatalf("compra em aberto: %v", a["antecipacao_parcial"])
	}
	if len(contasAntecipacao(t, c)) != 0 {
		t.Fatal("compra em aberto não gera conta")
	}
	// SP → BA (7%): (20,5% − 7%) × 1.000,00 = 135,00; vence em 25/12/2026.
	compra := comprarPara(t, c, b, sp, confirmada, "10", "100,00")
	a, _ := compra["antecipacao_parcial"].(map[string]any)
	if a == nil || a["base"] != "1000.00" || a["icms_destacado"] != "70.00" || a["apurado"] != "135.00" || a["devido"] != "135.00" || a["vencimento"] != "2026-12-25" || a["codigo_receita"] != "2175" || a["competencia"] != "2026-11" {
		t.Fatalf("SP: %v", compra["antecipacao_parcial"])
	}
	contas := contasAntecipacao(t, c)
	if a["estimado"] != true || len(contas) != 1 || !strings.Contains(contas[0]["descricao"].(string), "ICMS destacado estimado") {
		t.Fatalf("sem XML o ICMS destacado é estimado e a conta diz isso: %v %v", a["estimado"], contas)
	}
	if len(contas) != 1 || contas[0]["valor"] != "135.00" || !strings.Contains(contas[0]["descricao"].(string), "antecipação parcial 11/2026") {
		t.Fatalf("conta do mês: %v", contas)
	}
	// Outra compra do mesmo mês (PE, 12%): (20,5% − 12%) × 500 = 42,50. A conta do mês é UMA, com a soma.
	pe2 := comprarPara(t, c, b, pe, confirmada, "5", "100,00")
	if x, _ := pe2["antecipacao_parcial"].(map[string]any); x == nil || x["devido"] != "42.50" || x["total_do_mes"] != "177.50" {
		t.Fatalf("PE: %v", pe2["antecipacao_parcial"])
	}
	if contas = contasAntecipacao(t, c); len(contas) != 1 || contas[0]["valor"] != "177.50" {
		t.Fatalf("conta agrupada: %v", contas)
	}
	// Fornecedor da Bahia: sem antecipação.
	if x := comprarPara(t, c, b, ba, confirmada, "3", "100,00"); x["antecipacao_parcial"] != nil {
		t.Fatalf("compra interna: %v", x["antecipacao_parcial"])
	}
	// Excluir a compra de SP reduz a conta; sem nenhuma, a conta some.
	expect(t, c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{compra["id"].(string)}}), 200)
	if contas = contasAntecipacao(t, c); len(contas) != 1 || contas[0]["valor"] != "42.50" {
		t.Fatalf("depois de excluir: %v", contas)
	}
	expect(t, c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{pe2["id"].(string)}}), 200)
	if contas = contasAntecipacao(t, c); len(contas) != 0 {
		t.Fatalf("sem compras: %v", contas)
	}

	// Isolamento: a outra empresa não vê a linha (RLS).
	comprarPara(t, c, b, sp, confirmada, "1", "100,00")
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM antecipacoes_parciais`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS: %d linhas sem tenant (%v)", n, err)
	}
}

func TestAntecipacaoParcialReducaoMEEPP(t *testing.T) {
	h := setup(t)
	c, b, _, confirmada := lojaNaBahia(t, h, "Antecipacao BA Simples", 1)
	sp := fornecedorEm(t, c, "04221987000125", "Fornecedor Paulista", "SP")
	venc := vencAntecipacaoDeHoje()
	compra := comprarParaEm(t, c, b, sp, confirmada, "10", "100,00", diaRelogio(0))
	a, _ := compra["antecipacao_parcial"].(map[string]any)
	// Simples Nacional: 135,00 com 20% de redução SE pago até o vencimento (dia 25 do mês seguinte) = 108,00. A conta mostra o valor
	// reduzido e a descrição traz o integral.
	if a == nil || a["apurado"] != "135.00" || a["reducao_pct"] != "20.00" || a["devido"] != "108.00" {
		t.Fatalf("ME/EPP: %v", compra["antecipacao_parcial"])
	}
	contas := contasAntecipacao(t, c)
	if len(contas) != 1 || contas[0]["valor"] != "108.00" || !strings.Contains(contas[0]["descricao"].(string), "se pago até "+venc.Format("02/01/2006")) || !strings.Contains(contas[0]["descricao"].(string), "valor integral R$ 135,00") {
		t.Fatalf("conta dentro do prazo: %v", contas)
	}
	// Mês já vencido (setembro/2026, vence em 25/10): a conta nasce com o valor integral, porque a redução exige pagar no prazo.
	comprarParaEm(t, c, b, sp, confirmada, "10", "100,00", "2026-09-10")
	var vencida map[string]any
	for _, ct := range contasAntecipacao(t, c) {
		if strings.Contains(ct["descricao"].(string), "09/2026") {
			vencida = ct
		}
	}
	if vencida == nil || vencida["valor"] != "135.00" || !strings.Contains(vencida["descricao"].(string), "só vale se paga até o vencimento") {
		t.Fatalf("conta vencida: %v", vencida)
	}
}

// ICMS destacado REAL da linha do XML (vICMS); fornecedor do Simples (CSOSN) destaca zero. Sem XML, estima (testado acima).
func TestAntecipacaoParcialUsaOIcmsDestacadoDoXML(t *testing.T) {
	h := setup(t)
	c, b, _, confirmada := lojaNaBahia(t, h, "Antecipacao BA XML", 3)
	sp := fornecedorEm(t, c, "04221987000125", "Espumil", "SP")
	produto := c.do("POST", "/v1/produtos", produto(b, "Produto do XML", nil))
	expect(t, produto, 201)
	comXML := func(numero int, icms string) map[string]any {
		t.Helper()
		xml := string(xmlNFeTeste("04221987000125", "Espumil", cnpjLoja, "Mercado", numero, true))
		if icms != "" {
			xml = strings.Replace(xml, `<ICMS><ICMSSN102><orig>0</orig><CSOSN>102</CSOSN></ICMSSN102></ICMS>`, icms, 1)
		}
		r := c.upload("/v1/compras/xml", fmt.Sprintf("compra%d.xml", numero), []byte(xml))
		expect(t, r, 200)
		previa := r.M()
		r = c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": sp, "situacao_id": confirmada, "data_emissao": "2026-11-05", "nfe_chave": previa["nfe_chave"], "comprovante_xml": previa["comprovante_xml"],
			"itens": []map[string]any{{"item_id": produto.M()["id"], "quantidade": "2", "custo_unit": "10", "n_item_xml": 1}}})
		expect(t, r, 201)
		a, _ := r.M()["antecipacao_parcial"].(map[string]any)
		return a
	}
	// vICMS 2,40 no XML (12% de 20,00): 20,5% × 20,00 = 4,10 − 2,40 = 1,70, sem estimativa.
	a := comXML(9101, `<ICMS><ICMS00><orig>0</orig><CST>00</CST><modBC>3</modBC><vBC>20.00</vBC><pICMS>12.0000</pICMS><vICMS>2.40</vICMS></ICMS00></ICMS>`)
	if a == nil || a["icms_destacado"] != "2.40" || a["devido"] != "1.70" || a["estimado"] != false {
		t.Fatalf("vICMS do XML: %v", a)
	}
	// Fornecedor do Simples (CSOSN 102): sem destaque, nada a deduzir: 4,10.
	a = comXML(9102, "")
	if a == nil || a["icms_destacado"] != "0.00" || a["devido"] != "4.10" || a["estimado"] != false {
		t.Fatalf("CSOSN: %v", a)
	}
}

// Conta do mês já paga nunca é editada: a mudança vira uma conta de ajuste separada.
func TestAntecipacaoParcialContaPagaGeraAjuste(t *testing.T) {
	h := setup(t)
	c, b, _, confirmada := lojaNaBahia(t, h, "Antecipacao BA Ajuste", 3)
	sp := fornecedorEm(t, c, "04221987000125", "Fornecedor Paulista", "SP")
	primeira := comprarPara(t, c, b, sp, confirmada, "10", "100,00") // 135,00
	contas := contasAntecipacao(t, c)
	if len(contas) != 1 || contas[0]["valor"] != "135.00" {
		t.Fatalf("conta do mês: %v", contas)
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+contas[0]["id"].(string)+"/baixas", map[string]any{}), 200)
	segunda := comprarPara(t, c, b, sp, confirmada, "5", "100,00") // + 67,50
	contas = contasAntecipacao(t, c)
	if len(contas) != 2 {
		t.Fatalf("conta paga + ajuste: %v", contas)
	}
	valores := map[string]string{}
	for _, ct := range contas {
		valores[ct["valor"].(string)] = ct["descricao"].(string)
	}
	if valores["135.00"] == "" || !strings.Contains(valores["67.50"], "ajuste 1") {
		t.Fatalf("a paga fica intacta e a diferença vira ajuste: %v", valores)
	}
	// Excluir a segunda compra tira o ajuste; a conta paga continua como estava.
	expect(t, c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{segunda["id"].(string)}}), 200)
	if contas = contasAntecipacao(t, c); len(contas) != 1 || contas[0]["valor"] != "135.00" {
		t.Fatalf("sem o ajuste: %v", contas)
	}
	_ = primeira
}

// RLS e FK composta da tabela antecipacoes_parciais.
func TestIsolamentoAntecipacaoParcial(t *testing.T) {
	h := setup(t)
	a, b, _, confirmada := lojaNaBahia(t, h, "Antecipacao Isola A", 3)
	sp := fornecedorEm(t, a, "04221987000125", "Fornecedor Paulista", "SP")
	compra := comprarPara(t, a, b, sp, confirmada, "10", "100,00")
	outra, _ := h.empresa("Antecipacao Isola B")
	if len(contasAntecipacao(t, outra)) != 0 {
		t.Fatal("B viu a conta da A")
	}
	expect(t, outra.do("GET", "/v1/compras-produtos/"+compra["id"].(string), nil), 404)
	ctx := context.Background()
	var tenantB, lojaB string
	h.db.Sys.QueryRow(ctx, `SELECT t.id::text, l.id::text FROM tenants t JOIN lojas l ON l.tenant_id = t.id WHERE t.nome = 'Antecipacao Isola B' LIMIT 1`).Scan(&tenantB, &lojaB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO antecipacoes_parciais (tenant_id, loja_id, compra_id, competencia, uf_origem, base, aliquota_interna, icms_destacado, apurado, devido, vencimento)
		SELECT $1, $2, compra_id, competencia, uf_origem, base, aliquota_interna, icms_destacado, apurado, devido, vencimento FROM antecipacoes_parciais LIMIT 1`, tenantB, lojaB)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar a compra de outra empresa: %v", err)
	}
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM antecipacoes_parciais`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS: %d linhas sem tenant (%v)", n, err)
	}
}

// ME/EPP: a conta com a redução de 20% volta ao valor integral quando o vencimento passa sem baixa; a conta paga nunca é tocada.
func TestAntecipacaoParcialRotinaTiraReducaoVencida(t *testing.T) {
	h := setup(t)
	c, b, _, confirmada := lojaNaBahia(t, h, "Antecipacao BA Rotina", 1)
	sp := fornecedorEm(t, c, "04221987000125", "Fornecedor Paulista", "SP")
	venc := vencAntecipacaoDeHoje() // compra de hoje: vence no dia 25 do mês seguinte, 108,00 com a redução
	comprarParaEm(t, c, b, sp, confirmada, "10", "100,00", diaRelogio(0))
	// outra loja do Simples com a conta já paga dentro do prazo
	c2, b2, _, conf2 := lojaNaBahia(t, h, "Antecipacao BA Rotina Paga", 1)
	sp2 := fornecedorEm(t, c2, "04221987000125", "Fornecedor Paulista", "SP")
	comprarParaEm(t, c2, b2, sp2, conf2, "10", "100,00", diaRelogio(0))
	paga := contasAntecipacao(t, c2)
	expect(t, c2.do("POST", "/v1/financeiro/contas-a-pagar/"+paga[0]["id"].(string)+"/baixas", map[string]any{}), 200)

	ctx := context.Background()
	if _, err := h.app.Estoque.RenovarAntecipacoesVencidas(ctx, venc.Format("2006-01-02")); err != nil { // ainda no prazo
		t.Fatal(err)
	}
	if cs := contasAntecipacao(t, c); len(cs) != 1 || cs[0]["valor"] != "108.00" {
		t.Fatalf("no prazo a redução fica: %v", cs)
	}
	if _, err := h.app.Estoque.RenovarAntecipacoesVencidas(ctx, venc.AddDate(0, 0, 1).Format("2006-01-02")); err != nil {
		t.Fatal(err)
	}
	cs := contasAntecipacao(t, c)
	if len(cs) != 1 || cs[0]["valor"] != "135.00" || !strings.Contains(cs[0]["descricao"].(string), "só vale se paga até o vencimento") {
		t.Fatalf("vencida sem baixa volta ao integral: %v", cs)
	}
	if cs := contasAntecipacao(t, c2); len(cs) != 1 || cs[0]["valor"] != "108.00" {
		t.Fatalf("a conta paga não pode ser editada nem gerar ajuste: %v", cs)
	}
}

package app_test

import "testing"

// TEST-114: a comissão «ao receber» fecha quando não resta nada a receber da venda? A fração é o recebido sobre a soma
// das parcelas do pedido; a devolução abate as contas a receber (não as parcelas, ROB-140) e a baixa com desconto de antecipação
// quita o principal com menos dinheiro. Os dois casos usam o Bruno do montarComissoes (10 %, ao receber), em vendas de hoje.

// comissaoDaVendaDeHoje cria uma venda de arroz (15,60) do vendedor ao receber, datada de hoje.
func comissaoDaVendaDeHoje(t *testing.T, c *client, f comFix, parcela map[string]any, qtd string, valores ...string) string {
	t.Helper()
	return vendaAPrazoCom(t, c, f.cenarioVenda, map[string]any{"vendedor_id": f.bruno, "data": diaRelogio(0)}, parcela, qtd, valores...)
}

// conferirComissaoAoReceber lê a comissão do Bruno nos dias em volta de hoje (só as vendas do teste; as do
// montarComissoes são de 2020): o líquido do relatório de comissões e os cartões liberada/pendente do financeiro.
func conferirComissaoAoReceber(t *testing.T, c *client, f comFix, recebido, base, comissao, abatido, pendente string) {
	t.Helper()
	q := "?de=" + diaRelogio(-1) + "&ate=" + diaRelogio(1) + "&vendedor_id=" + f.bruno
	b := comissaoDe(t, c.do("GET", "/v1/vendas/comissoes"+q, nil).M(), "Bruno Reis")
	vs := b["vendas"].([]any)
	if len(vs) != 1 || vs[0].(map[string]any)["recebido"] != recebido || b["base"] != base || b["comissao"] != comissao || b["abatido"] != abatido {
		t.Fatalf("comissão (esperado recebido %s, base %s, comissão %s, abatido %s): %v", recebido, base, comissao, abatido, b)
	}
	rel := gerarRel(t, c, "/v1/relatorios/comissao-financeira"+q)
	if rel.Cartoes[1]["valor"] != comissao || rel.Cartoes[2]["valor"] != pendente {
		t.Fatalf("liberada e pendente (esperado %s e %s): %v", comissao, pendente, rel.Cartoes)
	}
}

// baixarParcela recebe o saldo inteiro da parcela de número n da venda.
func baixarParcela(t *testing.T, c *client, venda string, n int) {
	t.Helper()
	for _, x := range contasDaOrigem(t, c, "receber", "venda", venda) {
		if x["parcela"] == float64(n) {
			expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+x["id"].(string)+"/baixas", map[string]any{}), 200)
			return
		}
	}
	t.Fatalf("a venda não tem a parcela %d", n)
}

// devolverConferindo devolve a quantidade da linha 1 em dinheiro e confere quanto abateu e quanto volta ao cliente.
func devolverConferindo(t *testing.T, c *client, venda, qtd, abatido, aDevolver string) {
	t.Helper()
	r := devolverItem(c, venda, qtd, "estorno")
	expect(t, r, 201)
	if r.M()["abatido"] != abatido || r.M()["a_devolver"] != aDevolver {
		t.Fatalf("devolução (esperado abatido %s e a devolver %s): %s", abatido, aDevolver, r.Body)
	}
}

// ROB-140 (achado do TEST-114): a devolução abate contas a receber e a fração passa a valer sobre o que segue lançado.
// Venda de 31,20 em 2 × 15,60, 1 unidade devolvida (abate a 2ª parcela) e a 1ª recebida inteira: não sobra nada a receber,
// então a comissão do que o cliente ficou fecha.
func TestComissaoAoReceberComDevolucaoFecha(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Comissao Devolucao Saldo")
	f := montarComissoes(t, h, c)
	venda := comissaoDaVendaDeHoje(t, c, f, nil, "2", "15,60", "15,60")
	devolverConferindo(t, c, venda, "1", "15.60", "0.00")
	cs := contasDaOrigem(t, c, "receber", "venda", venda)
	if len(cs) != 1 || cs[0]["valor"] != "15.60" {
		t.Fatalf("contas depois da devolução: %v", cs)
	}
	baixarParcela(t, c, venda, 1)
	if cs = contasDaOrigem(t, c, "receber", "venda", venda); cs[0]["status"] != "confirmado" {
		t.Fatalf("tudo o que restou foi recebido: %v", cs)
	}

	conferirComissaoAoReceber(t, c, f, "15.60", "15.60", "1.56", "0.00", "0.00")
}

// Tudo recebido antes da devolução: não há o que abater, o dinheiro volta e a comissão do item devolvido sai inteira.
func TestComissaoAoReceberDevolucaoDepoisDeReceberTudo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Comissao Devolucao Recebida")
	f := montarComissoes(t, h, c)
	venda := comissaoDaVendaDeHoje(t, c, f, nil, "2", "15,60", "15,60")
	baixarParcela(t, c, venda, 1)
	baixarParcela(t, c, venda, 2)
	devolverConferindo(t, c, venda, "1", "0.00", "15.60")

	conferirComissaoAoReceber(t, c, f, "31.20", "15.60", "1.56", "1.56", "0.00")
}

// Duas devoluções: a cada uma a comissão é refeita sobre o que segue lançado.
func TestComissaoAoReceberDuasDevolucoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Comissao Duas Devolucoes")
	f := montarComissoes(t, h, c)
	venda := comissaoDaVendaDeHoje(t, c, f, nil, "3", "15,60", "15,60", "15,60")
	baixarParcela(t, c, venda, 1)
	devolverConferindo(t, c, venda, "1", "15.60", "0.00")
	conferirComissaoAoReceber(t, c, f, "15.60", "15.60", "1.56", "0.00", "1.56")

	devolverConferindo(t, c, venda, "1", "15.60", "0.00")
	conferirComissaoAoReceber(t, c, f, "15.60", "15.60", "1.56", "0.00", "0.00")
}

// Devolução total depois de uma parcela recebida: a comissão vai a zero e nada fica pendente.
func TestComissaoAoReceberDevolucaoTotal(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Comissao Devolucao Total")
	f := montarComissoes(t, h, c)
	venda := comissaoDaVendaDeHoje(t, c, f, nil, "2", "15,60", "15,60")
	baixarParcela(t, c, venda, 1)
	devolverConferindo(t, c, venda, "2", "15.60", "15.60")

	conferirComissaoAoReceber(t, c, f, "15.60", "0.00", "0.00", "1.56", "0.00")
}

// Parcela com 5 % de desconto por antecipação: entram 14,82 e a baixa (valor 15,60 e desconto 0,78, como a tela envia)
// quita o principal. A comissão libera inteira, sobre o valor da venda.
func TestComissoesBaixaComDescontoDeAntecipacaoLiberaInteira(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Comissao Antecipacao")
	f := montarComissoes(t, h, c)
	venda := comissaoDaVendaDeHoje(t, c, f, map[string]any{"desconto_pct": "5", "desconto_ate": diaRelogio(30)}, "1", "15,60")
	cs := contasDaOrigem(t, c, "receber", "venda", venda)
	if len(cs) != 1 {
		t.Fatalf("contas da venda: %v", cs)
	}
	id := cs[0]["id"].(string)
	r := c.do("GET", "/v1/financeiro/condicoes-pagamento/contas/"+id+"/desconto", nil)
	expect(t, r, 200)
	if r.M()["desconto"] != "0.78" || r.M()["valor_a_pagar"] != "14.82" {
		t.Fatalf("desconto sugerido: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+id+"/baixas", map[string]any{"valor": "15,60", "desconto": "0,78"}), 200)
	if cs = contasDaOrigem(t, c, "receber", "venda", venda); cs[0]["status"] != "confirmado" {
		t.Fatalf("parcela quitada com o desconto: %v", cs)
	}

	conferirComissaoAoReceber(t, c, f, "15.60", "15.60", "1.56", "0.00", "0.00")
}

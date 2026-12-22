package app_test

import (
	"context"
	"testing"
	"time"
)

// Lote 3: conferências do encontro entre o S-08 (custo só com relatorios.custos.ver) e a reposição (OE-12/13), e entre a
// devolução ao fornecedor (OE-20) e a régua de cobrança (OE-17).

// A sugestão de compra estima o custo pelo cadastro do produto quando não há fornecedor com preço nem compra anterior:
// sem relatorios.custos.ver, nem o custo unitário, nem o valor das linhas, nem os totais saem. A quantidade segue igual.
func TestS08ReposicaoOcultaCusto(t *testing.T) {
	h := setup(t)
	s := montarRepos(t, h, "Repos S08")
	c, b := s.c, s.b
	base := []string{"estoque.compras.ver", "estoque.compras.criar", "itens.produtos.ver"}
	lojas := []string{b.loja}
	semCusto := usuarioComLojas(t, h, c, "Comprador sem custo", base, lojas)
	comCusto := usuarioComLojas(t, h, c, "Comprador com custo", append([]string{"relatorios.custos.ver"}, base...), lojas)

	vis := func(cl *client) map[string]any {
		r := cl.do("GET", "/v1/estoque/reposicao", nil)
		expect(t, r, 200)
		return r.M()
	}
	m := vis(comCusto)
	esp := itemDe(t, grupoDe(t, m, "Espumil LTDA"), "Esponja dupla")
	if esp["custo_unit"] != "10.00" || esp["valor"] != "460.00" || m["total"] == "" {
		t.Fatalf("com custo: %v", esp)
	}
	m = vis(semCusto)
	g := grupoDe(t, m, "Espumil LTDA")
	if g["total"] != "" || m["total"] != "" {
		t.Fatalf("totais vazaram: grupo %v, geral %v", g["total"], m["total"])
	}
	for _, gr := range m["grupos"].([]any) {
		for _, i := range gr.(map[string]any)["itens"].([]any) {
			l := i.(map[string]any)
			if l["custo_unit"] != "" || l["valor"] != "" {
				t.Fatalf("linha vazou o custo: %v", l)
			}
		}
	}
	if itemDe(t, g, "Esponja dupla")["sugerida"] != esp["sugerida"] {
		t.Fatalf("a quantidade sugerida não pode mudar")
	}

	// as compras geradas também não devolvem o total (de um item só, ele revela o custo)
	r := semCusto.do("POST", "/v1/estoque/reposicao/compras", map[string]any{"itens": []map[string]any{{"item_id": s.esp}}})
	expect(t, r, 201)
	for _, x := range r.M()["compras"].([]any) {
		if x.(map[string]any)["total"] != "" {
			t.Fatalf("total da compra gerada vazou: %v", x)
		}
	}
}

// O preço combinado com o fornecedor (OE-12) é custo de compra: o cadastro do produto só o mostra a quem vê o custo do item.
func TestS08PrecoDoFornecedorNoProduto(t *testing.T) {
	h := setup(t)
	s := montarRepos(t, h, "Repos Forn S08")
	c, b := s.c, s.b
	lojas := []string{b.loja}
	somenteVer := usuarioComLojas(t, h, c, "Só vê produtos", []string{"itens.produtos.ver"}, lojas)
	comCusto := usuarioComLojas(t, h, c, "Vê custo", []string{"itens.produtos.ver", "relatorios.custos.ver"}, lojas)
	forn := func(cl *client) map[string]any {
		var p map[string]any
		expect(t, cl.do("GET", "/v1/produtos/"+s.det, nil), 200)
		cl.do("GET", "/v1/produtos/"+s.det, nil).JSON(&p)
		return p["fornecedores"].([]any)[0].(map[string]any)
	}
	if f := forn(comCusto); f["preco"] != "3.5000" || f["prazo_dias"].(float64) != 4 {
		t.Fatalf("quem vê o custo: %v", f)
	}
	f := forn(somenteVer)
	if _, tem := f["preco"]; tem || f["prazo_dias"].(float64) != 4 || f["qtd_minima"] != "24.000" {
		t.Fatalf("quem só vê produtos: preço some, prazo e mínimo ficam: %v", f)
	}
}

// O crédito que o fornecedor deve por uma devolução de compra (origem devolucao_compra) é conta a receber, mas não é cobrança
// de cliente: sem multa e juros de atraso, sem cobrança manual e sem passo da régua.
func TestCobrancaIgnoraCreditoDeDevolucaoCompra(t *testing.T) {
	h := setup(t)
	preparaTempo(t, h)
	x := montarDevCompra(t, h, "Cobranca Dev Compra")
	c := x.c
	id := x.comprar(t, x.confirm)
	for _, p := range contasDaOrigem(t, c, "pagar", "compra", id) {
		expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+p["id"].(string)+"/baixas", map[string]any{}), 200)
	}
	r := x.devolver(id, "3")
	expect(t, r, 201)
	cs := contasDaOrigem(t, c, "receber", "devolucao_compra", r.M()["id"].(string))
	if len(cs) != 1 {
		t.Fatalf("crédito do fornecedor: %v", cs)
	}
	credito := cs[0]["id"].(string)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lancamentos SET vencimento = $2::date WHERE id = $1`, credito, diaRelogio(-10)); err != nil {
		t.Fatal(err)
	}
	agora := relogioFixo(t)
	h.app.Cobranca.DefinirHoje(func() time.Time { return agora }) // como em novaCobranca: régua e preparo no mesmo dia
	cob := cobrancaCen{c: c, loja: x.b.loja, fin: montarFin(t, c), agora: agora}
	cob.politica(t, "2", "1", 0, true, true, "")
	cob.passos(t, passoT(1, "Venceu {numero}", "Oi {cliente}, venceu em {vencimento}"))

	e := cob.encargos(t, credito, "")
	if e["aplicavel"] != false || e["multa"] != "0.00" || e["juros"] != "0.00" {
		t.Fatalf("o crédito do fornecedor não tem encargos: %v", e)
	}
	expect(t, c.do("POST", "/v1/financeiro/cobranca/contas/"+credito+"/contatos", map[string]any{"canal": "whatsapp_manual"}), 409)

	// conta de controle: a de um cliente, também vencida, entra na régua; o crédito do fornecedor não
	cliente, _ := cob.novoCliente(t, "Mercado Controle", "04.221.987/0001-25", "controle@nitrous.test")
	cob.receberVencida(t, h, cliente, "100,00", -10)
	if res := rodaTempo(t, h, agora); res.Cobranca != 1 {
		t.Fatalf("a régua deve publicar só o passo da conta do cliente: %+v", res)
	}
}

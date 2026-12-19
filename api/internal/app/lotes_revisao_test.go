package app_test

import (
	"context"
	"strings"
	"testing"
)

// OE-26, revisão: a escolha de lotes confere com a quantidade, o que deixou de controlar lote sai de «A vencer», a validade de um lote
// existente só muda por «Corrigir datas» (com de/para), o acesso às lojas vale para o lote e a loja com saldo de lote não sai do produto.

// A soma dos lotes tem de ser a quantidade da linha (venda); no ajuste e na transferência cada linha leva um lote e a quantidade dele.
func TestLoteSomaDosLotesConfereComAQuantidade(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Lotes Soma")
	x := montarVendas(t, c)
	b := x.b
	p := produtoLote(t, c, b, "Leite", "0", nil)
	outro := produtoLote(t, c, b, "Suco", "0", nil)
	expect(t, entradaLote(c, p, "10", "S1", diaEm(20)), 201)
	expect(t, entradaLote(c, p, "10", "S2", diaEm(40)), 201)
	expect(t, entradaLote(c, outro, "10", "O1", diaEm(40)), 201)
	s1 := lotesDe(t, c, b.loja, p)["S1"]["id"].(string)
	s2 := lotesDe(t, c, b.loja, p)["S2"]["id"].(string)
	o1 := lotesDe(t, c, b.loja, outro)["O1"]["id"].(string)

	r := vendaLote(c, x, p, "5", []map[string]any{{"lote_id": s1, "quantidade": "3"}, {"lote_id": s2, "quantidade": "1"}})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "A soma dos lotes") {
		t.Fatalf("mensagem da soma: %s", r.Body)
	}
	expect(t, vendaLote(c, x, p, "5", []map[string]any{{"lote_id": s1, "quantidade": "3"}, {"lote_id": s2, "quantidade": "3"}}), 422)
	if saldosLote(t, c, b.loja, p) != "S1=10 S2=10" {
		t.Fatalf("a recusa não mexe nos lotes: %s", saldosLote(t, c, b.loja, p))
	}
	// o lote de outro produto na saída do ajuste e da transferência
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": p, "quantidade": "2", "lote_id": o1}}}), 422)
	r = c.do("POST", "/v1/lojas", map[string]any{"nome": "Loja Soma Destino"})
	expect(t, r, 201)
	destino := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": b.loja, "loja_destino_id": destino,
		"itens": []map[string]any{{"item_id": p, "quantidade": "2", "lote_id": o1}}}), 422)
	// duas linhas do mesmo produto, uma por lote, valem (é o que a tela manda quando o usuário divide a saída)
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{
		{"item_id": p, "quantidade": "3", "lote_id": s1}, {"item_id": p, "quantidade": "2", "lote_id": s2}}}), 201)
	if saldosLote(t, c, b.loja, p) != "S1=7 S2=8" {
		t.Fatalf("saída dividida: %s", saldosLote(t, c, b.loja, p))
	}
}

// Produto que deixou de controlar lote não aparece em «A vencer» nem entra no valor em risco.
func TestLotesAVencerIgnoraProdutoQueNaoControlaMais(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Lotes Deixou")
	x := montarVendas(t, c)
	b := x.b
	p := produtoLote(t, c, b, "Pão", "0", nil)
	q := produtoLote(t, c, b, "Bolo", "0", nil)
	expect(t, entradaLote(c, p, "5", "P1", diaEm(-3)), 201)
	expect(t, entradaLote(c, q, "4", "Q1", diaEm(-3)), 201)
	r := c.do("GET", "/v1/lotes-estoque?prazo_dias=60", nil)
	if r.M()["total"].(float64) != 2 || r.M()["resumo"].(map[string]any)["vencidos"].(float64) != 2 {
		t.Fatalf("antes: %s", r.Body)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE itens SET controla_lote = false WHERE id = $1`, p); err != nil {
		t.Fatal(err)
	}
	r = c.do("GET", "/v1/lotes-estoque?prazo_dias=60", nil)
	rs := r.M()["resumo"].(map[string]any)
	if r.M()["total"].(float64) != 1 || rs["vencidos"].(float64) != 1 || rs["vencidos_qtd"] != "4" || rs["valor_em_risco"] != "40.00" || rs["controlam_lote"].(float64) != 1 {
		t.Fatalf("depois: %s", r.Body)
	}
}

// Compra, recebimento ou ajuste só preenchem a validade que o lote não tem; mudar a que existe é «Corrigir datas», com de/para.
func TestLoteValidadeSoMudaPorCorrigirDatas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Lotes Validade")
	x := montarVendas(t, c)
	b := x.b
	p := produtoLote(t, c, b, "Queijo", "0", map[string]any{"validade_obrigatoria": false})
	expect(t, entradaLote(c, p, "5", "Q1", diaEm(10)), 201)
	expect(t, entradaLote(c, p, "5", "Q1", diaEm(50)), 201) // outra validade para o mesmo código: o lote guarda a primeira
	l := lotesDe(t, c, b.loja, p)["Q1"]
	if l["validade"] != diaEm(10) || l["saldo"] != "10" {
		t.Fatalf("a entrada não troca a validade: %v", l)
	}
	// o lote sem validade recebe a primeira informada
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": p, "quantidade": "2", "lote": "Q2"}}}), 201)
	if lotesDe(t, c, b.loja, p)["Q2"]["validade"] != "" {
		t.Fatalf("Q2 nasce sem validade: %v", lotesDe(t, c, b.loja, p)["Q2"])
	}
	expect(t, entradaLote(c, p, "1", "Q2", diaEm(30)), 201)
	if lotesDe(t, c, b.loja, p)["Q2"]["validade"] != diaEm(30) {
		t.Fatalf("Q2 recebe a validade que faltava: %v", lotesDe(t, c, b.loja, p)["Q2"])
	}
	// corrigir as datas muda e deixa o de/para
	id := l["id"].(string)
	expect(t, c.do("PUT", "/v1/lotes-estoque/"+id, map[string]any{"validade": diaEm(70)}), 200)
	if lotesDe(t, c, b.loja, p)["Q1"]["validade"] != diaEm(70) {
		t.Fatalf("corrigir muda a validade: %v", lotesDe(t, c, b.loja, p)["Q1"])
	}
	var dados string
	err := h.db.Sys.QueryRow(context.Background(), `SELECT dados::text FROM audit_log WHERE entidade = 'lote' AND entidade_id = $1 AND acao = 'editado'`, id).Scan(&dados)
	if err != nil || !strings.Contains(dados, `"mudancas"`) || !strings.Contains(dados, diaEm(10)) || !strings.Contains(dados, diaEm(70)) {
		t.Fatalf("auditoria de/para: %v %s", err, dados)
	}
}

// S-04: quem só tem a loja A não corrige as datas de um lote que só existe na B.
func TestLoteCorrigirDatasConfereAcessoALoja(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Seg Lojas Lote")
	b := carregarBase(t, x.admin)
	r := x.admin.do("POST", "/v1/produtos", map[string]any{"nome": "Iogurte S04", "unidade_id": b.un, "custo": "10,00", "controle_lote": controleLote(nil),
		"lojas": []map[string]any{{"loja_id": x.lojaA, "atual": "0"}, {"loja_id": x.lojaB, "atual": "0"}}})
	expect(t, r, 201)
	p := r.M()["id"].(string)
	expect(t, entradaLote(x.adminB, p, "5", "B1", diaEm(10)), 201) // o lote só tem saldo na loja B
	id := lotesDe(t, x.adminB, x.lojaB, p)["B1"]["id"].(string)
	ehProblema403(t, x.soA.do("PUT", "/v1/lotes-estoque/"+id, map[string]any{"validade": diaEm(20)}), "corrigir lote só da B")
	expect(t, x.ambas.do("PUT", "/v1/lotes-estoque/"+id, map[string]any{"validade": diaEm(20)}), 200)
}

// A loja com saldo de lote não sai da lista de lojas do produto.
func TestProdutoNaoTiraLojaComSaldoDeLote(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Lotes Tira Loja")
	b := carregarBase(t, x.admin)
	corpo := func(lojas ...string) map[string]any {
		ls := []map[string]any{}
		for _, l := range lojas {
			ls = append(ls, map[string]any{"loja_id": l})
		}
		return map[string]any{"nome": "Manteiga", "unidade_id": b.un, "custo": "10,00", "controle_lote": controleLote(nil), "lojas": ls}
	}
	r := x.admin.do("POST", "/v1/produtos", corpo(x.lojaA, x.lojaB))
	expect(t, r, 201)
	p := r.M()["id"].(string)
	expect(t, entradaLote(x.adminB, p, "5", "M1", diaEm(10)), 201)
	r = x.admin.do("PUT", "/v1/produtos/"+p, corpo(x.lojaA))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "ainda há saldo em lotes") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	// zerado o saldo do lote, a loja pode sair
	expect(t, x.adminB.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": p, "quantidade": "5"}}}), 201)
	expect(t, x.admin.do("PUT", "/v1/produtos/"+p, corpo(x.lojaA)), 200)
}

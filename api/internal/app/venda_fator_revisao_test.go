package app_test

import (
	"strings"
	"testing"
)

// Segunda revisão do fator-61b.

// documentoVivo lê o orçamento que o Assistente está montando.
func (k cenarioCaixa) documentoVivo(o map[string]any) map[string]any {
	k.t.Helper()
	r := k.c.do("GET", "/v1/orcamentos/"+pedidoVivoDe(o)["pedido_id"].(string), nil)
	expect(k.t, r, 200)
	return r.M()
}

func (k cenarioCaixa) lerArquivo(quantidade, unidade string) map[string]any {
	k.t.Helper()
	r := k.c.do("POST", "/v1/ia/pedido-vivo/ler-arquivo/aplicar", map[string]any{"linhas": []map[string]any{{"item_id": k.item, "quantidade": quantidade, "unidade": unidade}}})
	expect(k.t, r, 200)
	return r.M()
}

// Embalagem excluída do cadastro: o cartão do Assistente continua contando caixas, que é o que o «mais» e o «menos» gravam; e o arquivo
// que pede unidades não soma na linha da caixa.
func TestVendaFatorAssistenteCaixaExcluida(t *testing.T) {
	h := setup(t)
	novoAppLerPedido(t, h, &llmFalso{roteiro: func(int, map[string]any) string { return respTexto("{}") }})
	k := montarCaixa(t, h, "Mercado Fator Cartao")
	comandoVivo(t, k.c, map[string]any{"toque": map[string]any{"tipo": "cliente", "cliente_id": k.x.cliente}})
	comandoVivo(t, k.c, map[string]any{"toque": map[string]any{"tipo": "adicionar", "item_id": k.item, "embalagem_id": k.caixa, "quantidade": "2"}})
	expect(t, k.c.do("DELETE", "/v1/produtos/"+k.item+"/embalagens/"+k.caixa, nil), 200)

	cartao := linhasVivo(map[string]any{"pedido": estadoVivo(t, k.c)})[0].(map[string]any)
	if cartao["quantidade"] != "2" || cartao["unidade"] != "CX" {
		t.Errorf("o cartão conta caixas: %v %v", cartao["quantidade"], cartao["unidade"])
	}
	o := comandoVivo(t, k.c, map[string]any{"toque": map[string]any{"tipo": "quantidade", "linha": 0, "quantidade": "3"}})
	k.confere("mais uma caixa", k.documentoVivo(o), "60.00", "36/12/3/20.00/60.00")
	o = comandoVivo(t, k.c, map[string]any{"toque": map[string]any{"tipo": "desfazer"}})
	k.confere("desfazer", k.documentoVivo(o), "40.00", salva2cx)
	k.confere("3 unidades do arquivo", k.documentoVivo(k.lerArquivo("3", "")), "86.80", salva2cx, "3////46.80")
}

// O arquivo que pede caixas depois de o fator mudar abre uma linha na caixa de hoje.
func TestVendaFatorLerPedidoOutraCaixa(t *testing.T) {
	h := setup(t)
	novoAppLerPedido(t, h, &llmFalso{roteiro: func(int, map[string]any) string { return respTexto("{}") }})
	k := montarCaixa(t, h, "Mercado Fator Arquivo")
	comandoVivo(t, k.c, map[string]any{"toque": map[string]any{"tipo": "cliente", "cliente_id": k.x.cliente}})
	comandoVivo(t, k.c, map[string]any{"toque": map[string]any{"tipo": "adicionar", "item_id": k.item, "embalagem_id": k.caixa, "quantidade": "2"}})
	k.trocar("24", "40,00")
	k.confere("3 caixas do arquivo", k.documentoVivo(k.lerArquivo("3", "cx")), "160.00", salva2cx, "72/24/3/40.00/120.00")
}

// Sem «fator», uma linha nova antes da salva não troca as caixas de lugar; a edição simples segue gravando.
func TestVendaFatorLinhaNovaSemFator(t *testing.T) {
	h := setup(t)
	k := montarCaixa(t, h, "Mercado Fator Nova")
	orc := "/v1/orcamentos/" + k.orcar(k.linha("2", "20,00"))
	k.trocar("6", "10,00")
	r := k.c.do("PUT", orc, k.corpo("a", k.linha("1", "10,00"), k.linha("3", "40,00")))
	if r.Status != 422 || !strings.Contains(string(r.Body), "«fator»") {
		t.Errorf("linha nova antes da salva pede o fator: %d %s", r.Status, r.Body)
	}
	k.salvar("a mesma linha, outra quantidade", orc, k.corpo("b", k.linha("3", "20,00")), "60.00", "36/12/3/20.00/60.00")
	k.trocar("12", "20,00")
	k.salvar("fator igual ao de hoje", orc, k.corpo("c", k.linha("1", "20,00"), k.linha("4", "20,00")), "100.00", "12/12/1/20.00/20.00", "48/12/4/20.00/80.00")
}

// «Gerar cópia» com o fator da caixa trocado: a linha copiada usa o preço de hoje; as outras ficam como estão. «Refazer» avisa o estoque
// pela caixa de hoje.
func TestVendaFatorCopia(t *testing.T) {
	h := setup(t)
	k := montarCaixa(t, h, "Mercado Fator Copia")
	avulso := map[string]any{"item_id": k.x.arroz, "quantidade": "1", "valor_unit": "10,00"}
	orc := "/v1/orcamentos/" + k.orcar(k.linha("5", "20,00"), avulso)
	r := k.c.do("POST", "/v1/vendas", k.corpo("", k.linha("5", "20,00")))
	expect(t, r, 201)
	venda := "/v1/vendas/" + r.M()["id"].(string)
	copiar := func() map[string]any {
		r := k.c.do("POST", orc+"/copia", nil)
		expect(t, r, 201)
		return r.M()
	}
	m := copiar()
	k.confere("cópia sem troca", m, "110.00", "60/12/5/20.00/100.00", "1////10.00")
	if m["aviso_preco_hoje"] != nil {
		t.Errorf("sem troca não há aviso: %v", m["aviso_preco_hoje"])
	}
	k.trocar("24", "40,00")
	m = copiar()
	k.confere("cópia na caixa de hoje", m, "210.00", "120/24/5/40.00/200.00", "1////10.00")
	if a, _ := m["aviso_preco_hoje"].(string); !strings.Contains(a, "Biscoito") {
		t.Errorf("a cópia avisa o preço de hoje: %v", m["aviso_preco_hoje"])
	}
	r = k.c.do("POST", venda+"/recompra", nil)
	expect(t, r, 201)
	avisos := r.M()["avisos"].([]any)
	if len(avisos) != 1 || avisos[0].(map[string]any)["necessario"] != "120" {
		t.Errorf("o «refazer» conta a caixa de hoje: %v", avisos)
	}
}

// As regras do vendedor valem para a linha que a cópia precificou de novo, como no «Refazer»; a cópia sem troca segue como antes.
func TestVendaFatorCopiaRegrasDoVendedor(t *testing.T) {
	h := setup(t)
	x := montar9(t, h, "Perm Fator Copia")
	c, vc := x.k.dono, x.vendedor
	caixa := func(fator, preco string) map[string]any {
		return emb("Caixa", "CX", fator, "", map[string]any{"preco_venda": preco, "uso": "venda"})
	}
	expect(t, c.do("POST", "/v1/produtos/"+x.k.x.arroz+"/embalagens", caixa("12", "180,00")), 201)
	cx := embalagensDe(t, c, x.k.x.arroz)[0]["id"].(string)
	r := vc.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.k.x.cliente, "data": "2026-11-08",
		"itens": []map[string]any{{"item_id": x.k.x.arroz, "embalagem_id": cx, "quantidade": "1", "valor_unit": "180,00"}}})
	expect(t, r, 201)
	orc := r.M()["id"].(string)
	var funcionarios struct{ Items []map[string]any }
	c.do("GET", "/v1/funcionarios?q=Vera+Nove", nil).JSON(&funcionarios)
	var vera string
	for _, f := range funcionarios.Items {
		if f["nome"] == "Vera Nove" {
			vera = f["id"].(string)
		}
	}
	expect(t, c.do("PUT", "/v1/funcionarios/"+vera+"/regras-venda",
		map[string]any{"pedido_minimo": "1000", "preco_travado": false, "formas": []string{}, "tabelas": []string{}}), 200)
	// a regra está valendo para quem vai copiar: um orçamento novo abaixo do mínimo é recusado
	expect(t, vc.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.k.x.cliente, "data": "2026-11-08",
		"itens": []map[string]any{{"item_id": x.k.x.arroz, "quantidade": "1"}}}), 422)
	expect(t, vc.do("POST", "/v1/orcamentos/"+orc+"/copia", nil), 201)
	expect(t, c.do("PUT", "/v1/produtos/"+x.k.x.arroz+"/embalagens/"+cx, caixa("6", "90,00")), 200)
	r = vc.do("POST", "/v1/orcamentos/"+orc+"/copia", nil)
	if r.Status != 422 || !strings.Contains(string(r.Body), "mínimo") {
		t.Errorf("o preço de hoje passa pelas regras do vendedor: %d %s", r.Status, r.Body)
	}
}

// A prévia das promoções de uma linha salva sem preço conta a caixa da linha, como a gravação.
func TestVendaFatorPreviaPromocao(t *testing.T) {
	h := setup(t)
	k := montarCaixa(t, h, "Mercado Fator Previa")
	k.trocar("6", "10,00")
	r := k.c.do("POST", "/v1/promocoes/simular", map[string]any{"loja_id": k.x.b.loja,
		"itens": []map[string]any{{"item_id": k.item, "embalagem_id": k.caixa, "quantidade": "24", "fator": "12"}}})
	expect(t, r, 200)
	if r.M()["total"] != "40.00" {
		t.Errorf("2 caixas de 12 a 20,00: %s", r.Body)
	}
}

// Numa compra já lançada, escolher de novo a caixa (2 → 3 unidades, mesmo custo) muda o que entra no estoque: pede aprovação, e o
// resumo diz o fator.
func TestCompraFatorResumoDaAprovacao(t *testing.T) {
	k := montar57L(t, "Alt Fator Caixa", false)
	definirAlcada(t, k.c, "compra", "100,00", true, nil)
	caixa := func(fator string) map[string]any {
		return emb("Caixa", "CX", fator, "", map[string]any{"uso": "compra"})
	}
	expect(t, k.c.do("POST", "/v1/produtos/"+k.al.prod+"/embalagens", caixa("2")), 201)
	cx := embalagensDe(t, k.c, k.al.prod)[0]["id"].(string)
	compra := func(situacao, fator string) map[string]any {
		return map[string]any{"fornecedor_id": k.al.forn, "data_emissao": "2026-11-12", "situacao_id": situacao,
			"itens": []map[string]any{{"item_id": k.al.prod, "embalagem_id": cx, "quantidade": "2", "custo_unit": "60,00", "fator": fator}}}
	}
	r := k.c.do("POST", "/v1/compras-produtos", compra(k.al.emAberto, "2"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	k.aprovar(t, "compra", id)
	expect(t, k.lancar(id), 200)
	expect(t, k.c.do("PUT", "/v1/produtos/"+k.al.prod+"/embalagens/"+cx, caixa("3")), 200)
	recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, compra(k.al.confirm, "3")), "outra caixa", "itens")
	k.pedidoDaAlteracao(t, "compra", id, "embalagem CX com 2 → CX com 3")
}

// Terceira revisão: a linha nova sem «fator» leva a caixa de hoje, mesmo com as salvas mandando o delas.
func TestVendaFatorNovaEntreSalvasComFator(t *testing.T) {
	h := setup(t)
	k := montarCaixa(t, h, "Mercado Fator Duas Salvas")
	orc := "/v1/orcamentos/" + k.orcar(k.linha("2", "20,00"), k.linha("1", "20,00"))
	k.trocar("6", "10,00")
	k.salvar("duas salvas com o fator e uma nova sem", orc,
		k.corpo("a", k.linha("2", "20,00", "fator", "12"), k.linha("1", "20,00", "fator", "12"), k.linha("1", "10,00")),
		"70.00", salva2cx, "12/12/1/20.00/20.00", "6/6/1/10.00/10.00")
}

// «+1 caixa» no Assistente, com duas linhas salvas na caixa antiga, entra na caixa de hoje.
func TestVendaFatorAssistenteDuasSalvas(t *testing.T) {
	h := setup(t)
	k := montarCaixa(t, h, "Mercado Fator Mais Uma")
	comandoVivo(t, k.c, map[string]any{"toque": map[string]any{"tipo": "cliente", "cliente_id": k.x.cliente}})
	mais := func(qtd string) map[string]any {
		return comandoVivo(t, k.c, map[string]any{"toque": map[string]any{"tipo": "adicionar", "item_id": k.item, "embalagem_id": k.caixa, "quantidade": qtd}})
	}
	vivo := "/v1/orcamentos/" + pedidoVivoDe(mais("2"))["pedido_id"].(string)
	expect(t, k.c.do("PUT", vivo, k.corpo("", k.linha("2", "20,00"), k.linha("1", "20,00"))), 200)
	k.trocar("6", "10,00")
	k.confere("mais uma caixa", k.documentoVivo(mais("1")), "70.00", salva2cx, "12/12/1/20.00/20.00", "6/6/1/10.00/10.00")
}

// «Gerar cópia» de uma caixa que passou a levar 1 unidade também usa o preço de hoje.
func TestVendaFatorCopiaCaixaDeUm(t *testing.T) {
	h := setup(t)
	k := montarCaixa(t, h, "Mercado Fator Um")
	orc := "/v1/orcamentos/" + k.orcar(k.linha("2", "20,00"))
	k.trocar("1", "2,00")
	r := k.c.do("POST", orc+"/copia", nil)
	expect(t, r, 201)
	k.confere("caixa de uma unidade", r.M(), "4.00", "2/1/2/2.00/4.00")
	if a, _ := r.M()["aviso_preco_hoje"].(string); !strings.Contains(a, "Biscoito") {
		t.Errorf("a cópia avisa o preço de hoje: %v", r.M()["aviso_preco_hoje"])
	}
}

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
	k.confere("3 unidades do arquivo", k.documentoVivo(k.lerArquivo("3", "")), "45.10", salva2cx, "3////5.10")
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
	c.do("GET", "/v1/funcionarios?q=Vera", nil).JSON(&funcionarios)
	expect(t, c.do("PUT", "/v1/funcionarios/"+funcionarios.Items[0]["id"].(string)+"/regras-venda",
		map[string]any{"pedido_minimo": "1000", "preco_travado": false, "formas": []string{}, "tabelas": []string{}}), 200)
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
	k.trocar("6", "20,00")
	r := k.c.do("POST", "/v1/promocoes/simular", map[string]any{"loja_id": k.x.b.loja,
		"itens": []map[string]any{{"item_id": k.item, "embalagem_id": k.caixa, "quantidade": "24", "fator": "12"}}})
	expect(t, r, 200)
	if r.M()["total"] != "40.00" {
		t.Errorf("2 caixas de 12 a 20,00: %s", r.Body)
	}
}

// O resumo do pedido de aprovação mostra a troca de fator da caixa.
func TestVendaFatorResumoDaAprovacao(t *testing.T) {
	k := montar57L(t, "Alt Fator Caixa", false)
	x := montarVendas(t, k.c)
	expect(t, k.c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "70,00", "ativo": true}), 200)
	caixa := func(fator string) map[string]any {
		return emb("Caixa", "CX", fator, "", map[string]any{"preco_venda": "80,00", "uso": "venda"})
	}
	expect(t, k.c.do("POST", "/v1/produtos/"+x.arroz+"/embalagens", caixa("2")), 201)
	cx := embalagensDe(t, k.c, x.arroz)[0]["id"].(string)
	venda := func(situacao, fator string) map[string]any {
		return map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": x.sitVen[situacao],
			"itens":    []map[string]any{{"item_id": x.arroz, "embalagem_id": cx, "quantidade": "1", "valor_unit": "80,00", "fator": fator}},
			"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "80,00", "forma_id": x.formaDinheiro}}}
	}
	r := k.c.do("POST", "/v1/vendas", venda("Em aberto", "2"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	k.aprovar(t, "venda", id)
	expect(t, k.c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
	expect(t, k.c.do("PUT", "/v1/produtos/"+x.arroz+"/embalagens/"+cx, caixa("3")), 200)
	recusaAlteracao(t, k.c.do("PUT", "/v1/vendas/"+id, venda("Concretizada", "3")), "outra caixa", "CX × 2 → CX × 3")
}

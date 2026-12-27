package app_test

import (
	"strings"
	"testing"
)

// fator-61b: a linha em embalagem de um orçamento ou de uma venda aberta guarda a caixa com que foi salva. Corrigir o cadastro depois
// (a caixa passou de 12 para 6) não pode mudar a quantidade, o fator, o preço nem o total quando o documento é salvo de novo sem mexer
// na linha, nem quando ele é agrupado, restaurado ou alterado pelo Assistente.

type cenarioCaixa struct {
	t     *testing.T
	c     *client
	x     cenarioVenda
	item  string
	caixa string
}

// montarCaixa cria o biscoito (tabela a R$ 15,60 a unidade, 100 em estoque) com a caixa de venda de 12 a R$ 20,00.
func montarCaixa(t *testing.T, h *harness, nome string) cenarioCaixa {
	t.Helper()
	c, _ := h.empresa(nome)
	k := cenarioCaixa{t: t, c: c, x: montarVendas(t, c)}
	r := c.do("POST", "/v1/produtos", produto(k.x.b, "Biscoito", map[string]any{"valor_venda": "1,70", "lojas": []map[string]any{{"loja_id": k.x.b.loja, "atual": "100"}}}))
	expect(t, r, 201)
	k.item = r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/produtos/"+k.item+"/embalagens", k.embalagem("12", "20,00")), 201)
	k.caixa = embalagensDe(t, c, k.item)[0]["id"].(string)
	return k
}

func (k cenarioCaixa) embalagem(fator, preco string) map[string]any {
	return emb("Caixa", "CX", fator, "", map[string]any{"preco_venda": preco, "uso": "venda"})
}

// trocar muda o cadastro da caixa depois que o documento já foi salvo.
func (k cenarioCaixa) trocar(fator, preco string) {
	k.t.Helper()
	expect(k.t, k.c.do("PUT", "/v1/produtos/"+k.item+"/embalagens/"+k.caixa, k.embalagem(fator, preco)), 200)
}

// linha é a linha da caixa como a tela manda: a quantidade e o preço são os da caixa.
func (k cenarioCaixa) linha(qtd, preco string, extra ...any) map[string]any {
	m := map[string]any{"item_id": k.item, "embalagem_id": k.caixa, "quantidade": qtd, "valor_unit": preco}
	for i := 0; i+1 < len(extra); i += 2 {
		m[extra[i].(string)] = extra[i+1]
	}
	return m
}

func (k cenarioCaixa) corpo(obs string, linhas ...map[string]any) map[string]any {
	return map[string]any{"cliente_id": k.x.cliente, "data": "2026-11-08", "observacoes": obs, "itens": linhas}
}

func (k cenarioCaixa) orcar(linhas ...map[string]any) string {
	k.t.Helper()
	r := k.c.do("POST", "/v1/orcamentos", k.corpo("", linhas...))
	expect(k.t, r, 201)
	return r.M()["id"].(string)
}

// confere olha o documento devolvido: total e, por linha, «quantidade base/fator/quantidade de caixas/preço da caixa/subtotal».
func (k cenarioCaixa) confere(quando string, m map[string]any, total string, linhas ...string) {
	k.t.Helper()
	var achadas []string
	for _, x := range m["itens"].([]any) {
		l := x.(map[string]any)
		s := func(c string) string { v, _ := l[c].(string); return v }
		achadas = append(achadas, strings.Join([]string{s("quantidade"), s("embalagem_fator"), s("embalagem_quantidade"), s("embalagem_valor"), s("subtotal")}, "/"))
	}
	if m["total"] != total || strings.Join(achadas, " ") != strings.Join(linhas, " ") {
		k.t.Errorf("%s: total %v, linhas %v; esperado %s %v", quando, m["total"], achadas, total, linhas)
	}
}

func (k cenarioCaixa) salvar(quando, caminho string, corpo map[string]any, total string, linhas ...string) {
	k.t.Helper()
	r := k.c.do("PUT", caminho, corpo)
	expect(k.t, r, 200)
	k.confere(quando, r.M(), total, linhas...)
}

const salva2cx = "24/12/2/20.00/40.00"

func TestVendaAbertaFatorSalvo(t *testing.T) {
	h := setup(t)
	k := montarCaixa(t, h, "Mercado Fator Aberto")
	r := k.c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Em separação", "cor": "azul", "permite_edicao": true})
	expect(t, r, 201)
	sit := r.M()["id"].(string)

	orc := "/v1/orcamentos/" + k.orcar(k.linha("2", "20,00"))
	venda := k.corpo("", k.linha("2", "20,00"))
	venda["situacao_id"] = sit
	r = k.c.do("POST", "/v1/vendas", venda)
	expect(t, r, 201)
	if r.M()["travado"] == true {
		t.Fatalf("a venda em separação é aberta: %s", r.Body)
	}
	vid := "/v1/vendas/" + r.M()["id"].(string)

	k.trocar("6", "10,00")
	k.salvar("orçamento sem mexer (cliente antigo, sem o fator)", orc, k.corpo("a", k.linha("2", "20,00")), "40.00", salva2cx)
	k.salvar("orçamento sem mexer, com o fator da linha", orc, k.corpo("b", k.linha("2", "20,00", "fator", "12")), "40.00", salva2cx)
	k.salvar("venda aberta sem mexer", vid, k.corpo("c", k.linha("2", "20,00")), "40.00", salva2cx)

	r = k.c.do("PUT", orc, k.corpo("d", k.linha("2", "20,00", "fator", "7")))
	expect(t, r, 422)
	if msg := camposDe(t, r)["itens.0.fator"]; !strings.Contains(msg, "foi alterado no cadastro") {
		t.Errorf("fator que não é o da linha nem o do cadastro: %s", r.Body)
	}

	// a linha nova usa a caixa de hoje; a salva fica como estava
	k.salvar("linha salva e linha nova", orc, k.corpo("e", k.linha("2", "20,00", "fator", "12"), k.linha("1", "10,00", "fator", "6")), "50.00",
		salva2cx, "6/6/1/10.00/10.00")
	// e, sem o fator, o cliente antigo que reenvia as duas continua gravando as duas como estavam
	k.salvar("duas caixas diferentes, sem o fator", orc, k.corpo("f", k.linha("2", "20,00"), k.linha("1", "10,00")), "50.00",
		salva2cx, "6/6/1/10.00/10.00")

	// escolher a caixa de novo vale a de hoje
	k.salvar("caixa escolhida de novo", orc, k.corpo("g", k.linha("2", "10,00", "fator", "6")), "20.00", "12/6/2/10.00/20.00")
}

func TestVendaFatorConverterRestaurarAgrupar(t *testing.T) {
	h := setup(t)
	k := montarCaixa(t, h, "Mercado Fator Agrupa")

	converter := k.orcar(k.linha("2", "20,00"))
	velho := k.orcar(k.linha("2", "20,00"))
	restaurar := k.orcar(k.linha("2", "20,00"))
	expect(t, k.c.do("POST", "/v1/orcamentos/"+restaurar+"/revisoes", map[string]any{"motivo": "Com a caixa de 12"}), 201)
	k.salvar("orçamento com outra quantidade", "/v1/orcamentos/"+restaurar, k.corpo("", k.linha("5", "20,00")), "100.00", "60/12/5/20.00/100.00")

	k.trocar("6", "10,00")
	novo := k.orcar(k.linha("1", "10,00"))

	r := k.c.do("POST", "/v1/orcamentos/"+converter+"/gerar-venda", map[string]any{})
	expect(t, r, 200)
	k.confere("orçamento que virou venda", r.M(), "40.00", salva2cx)

	r = k.c.do("POST", "/v1/orcamentos/agrupar", map[string]any{"ids": []string{velho, novo}})
	expect(t, r, 201)
	k.confere("agrupado: cada linha na sua caixa", r.M(), "50.00", salva2cx, "6/6/1/10.00/10.00")

	expect(t, k.c.do("POST", "/v1/orcamentos/"+restaurar+"/revisoes/1/restaurar", map[string]any{}), 201)
	r = k.c.do("GET", "/v1/orcamentos/"+restaurar, nil)
	expect(t, r, 200)
	k.confere("revisão restaurada", r.M(), "40.00", salva2cx)

	// a cópia é um pedido novo: a caixa de hoje e, como o fator dela mudou, o preço de hoje (2 caixas de 6 a R$ 10,00)
	r = k.c.do("POST", "/v1/orcamentos/"+restaurar+"/copia", map[string]any{})
	expect(t, r, 201)
	k.confere("cópia", r.M(), "20.00", "12/6/2/10.00/20.00")
}

// Renomear a caixa junto com o fator (CX → CXB) não muda o nome da caixa na linha salva; e quem não informa o fator não troca duas
// caixas de lugar em silêncio.
func TestVendaFatorSiglaEDuasCaixas(t *testing.T) {
	h := setup(t)
	k := montarCaixa(t, h, "Mercado Fator Sigla")
	orc := "/v1/orcamentos/" + k.orcar(k.linha("2", "20,00"))
	r := k.c.do("POST", "/v1/vendas", k.corpo("", k.linha("2", "20,00")))
	expect(t, r, 201)
	vid := "/v1/vendas/" + r.M()["id"].(string)
	renomeada := k.embalagem("6", "10,00")
	renomeada["sigla"] = "CXB"
	expect(t, k.c.do("PUT", "/v1/produtos/"+k.item+"/embalagens/"+k.caixa, renomeada), 200)
	sigla := func(quando, caminho string, corpo map[string]any, querida string) {
		t.Helper()
		r := k.c.do("PUT", caminho, corpo)
		expect(t, r, 200)
		if s := r.M()["itens"].([]any)[0].(map[string]any)["embalagem_sigla"]; s != querida {
			t.Errorf("%s: sigla %v, esperada %s", quando, s, querida)
		}
	}
	sigla("venda lançada", vid, k.corpo("a", k.linha("2", "20,00")), "CX")
	sigla("orçamento", orc, k.corpo("b", k.linha("2", "20,00")), "CX")

	k.salvar("duas caixas", orc, k.corpo("c", k.linha("2", "20,00"), k.linha("5", "10,00", "fator", "6")), "90.00",
		salva2cx, "30/6/5/10.00/50.00")
	r = k.c.do("PUT", orc, k.corpo("d", k.linha("5", "20,00"), k.linha("7", "10,00")))
	if r.Status != 422 || !strings.Contains(string(r.Body), "«fator»") {
		t.Errorf("sem saber qual linha é qual, pede o fator: %d %s", r.Status, r.Body)
	}
}

// A embalagem excluída do cadastro: a linha salva segue com a sigla, o fator e o total.
func TestVendaFatorEmbalagemExcluida(t *testing.T) {
	h := setup(t)
	k := montarCaixa(t, h, "Mercado Fator Excluida")
	orc := "/v1/orcamentos/" + k.orcar(k.linha("2", "20,00"))
	expect(t, k.c.do("DELETE", "/v1/produtos/"+k.item+"/embalagens/"+k.caixa, nil), 200)
	l := map[string]any{"item_id": k.item, "quantidade": "2", "valor_unit": "20,00", "fator": "12"}
	k.salvar("sem a embalagem no cadastro", orc, k.corpo("a", l), "40.00", salva2cx)
	k.salvar("salvo outra vez", orc, k.corpo("b", l), "40.00", salva2cx)
}

// Pelo Assistente: mexer no orçamento não muda a caixa das linhas que já estavam, e a caixa pedida agora é a de hoje.
func TestVendaFatorPeloAssistente(t *testing.T) {
	h := setup(t)
	k := montarCaixa(t, h, "Mercado Fator Assistente")
	comandoVivo(t, k.c, map[string]any{"toque": map[string]any{"tipo": "cliente", "cliente_id": k.x.cliente}})
	cx := map[string]any{"toque": map[string]any{"tipo": "adicionar", "item_id": k.item, "embalagem_id": k.caixa, "quantidade": "2"}}
	o := comandoVivo(t, k.c, cx)
	if len(linhasVivo(o)) != 1 {
		t.Fatalf("o orçamento vivo não nasceu: %v", o)
	}
	k.trocar("6", "10,00")
	o = comandoVivo(t, k.c, map[string]any{"toque": map[string]any{"tipo": "adicionar", "item_id": k.x.arroz}})
	r := k.c.do("GET", "/v1/orcamentos/"+pedidoVivoDe(o)["pedido_id"].(string), nil)
	expect(t, r, 200)
	k.confere("depois de acrescentar outro produto", r.M(), "55.60", salva2cx, "1////15.60")

	// tirar a linha da caixa antiga e desfazer: ela volta como estava
	comandoVivo(t, k.c, map[string]any{"toque": map[string]any{"tipo": "remover", "linha": 0}})
	o = comandoVivo(t, k.c, map[string]any{"toque": map[string]any{"tipo": "desfazer"}})
	r = k.c.do("GET", "/v1/orcamentos/"+pedidoVivoDe(o)["pedido_id"].(string), nil)
	expect(t, r, 200)
	k.confere("desfazer a remoção", r.M(), "55.60", salva2cx, "1////15.60")

	o = comandoVivo(t, k.c, cx)
	r = k.c.do("GET", "/v1/orcamentos/"+pedidoVivoDe(o)["pedido_id"].(string), nil)
	expect(t, r, 200)
	k.confere("caixa pedida depois da troca: linha nova, de hoje", r.M(), "75.60", salva2cx, "1////15.60", "12/6/2/10.00/20.00")
}

// Os limites do vendedor olham a mesma caixa da linha: a linha que não mudou não passa a pedir aprovação porque o cadastro mudou.
func TestVendaFatorLimites(t *testing.T) {
	h := setup(t)
	x := montar9(t, h, "Perm Fator Caixa")
	c, vc := x.k.dono, x.vendedor
	arroz := x.k.x.arroz // R$ 15,60 a unidade
	caixa := func(fator, preco string) map[string]any {
		return emb("Caixa", "CX", fator, "", map[string]any{"preco_venda": preco, "uso": "venda"})
	}
	expect(t, c.do("POST", "/v1/produtos/"+arroz+"/embalagens", caixa("12", "180,00")), 201)
	cx := embalagensDe(t, c, arroz)[0]["id"].(string)
	x.limites(linha8("vendas.desconto_item_pct", "valor", "5", "20"), linha8("vendas.preco_minimo_tabela_pct", "valor", "5", "20"), linha8("vendas.editar_preco", "valor", "0", "1"))
	x.modo(`{"vendas":"ativo"}`)

	corpo := func(preco string) map[string]any {
		return map[string]any{"cliente_id": x.k.x.cliente, "data": "2026-11-08", "condicao": "avista",
			"itens": []map[string]any{{"item_id": arroz, "embalagem_id": cx, "quantidade": "1", "valor_unit": preco}}}
	}
	orcar := func() string {
		r := vc.do("POST", "/v1/orcamentos", corpo("180,00"))
		expect(t, r, 201)
		if a, _ := r.M()["aviso_aprovacao"].(string); a != "" {
			t.Fatalf("o preço da caixa não pede aprovação: %s", r.Body)
		}
		return r.M()["id"].(string)
	}
	converter := func(quando, id string) {
		r := vc.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{})
		if r.Status != 200 {
			t.Errorf("%s: a linha não mudou e a venda deveria sair: %d %s", quando, r.Status, r.Body)
		}
	}
	// o dono troca o fator e o preço da caixa juntos (6 unidades a R$ 90,00, os mesmos R$ 15,00 a unidade)
	a, b := orcar(), orcar()
	expect(t, c.do("PUT", "/v1/produtos/"+arroz+"/embalagens/"+cx, caixa("6", "90,00")), 200)
	r := vc.do("PUT", "/v1/orcamentos/"+a, corpo("180,00"))
	expect(t, r, 200)
	if av, _ := r.M()["aviso_aprovacao"].(string); av != "" {
		t.Errorf("salvar sem mexer passou a pedir aprovação: %s", av)
	}
	converter("fator e preço trocados", a)
	converter("fator e preço trocados, sem salvar antes", b)
	// e a linha salva não ganha um piso mais baixo: 20% abaixo dos R$ 15,00 de hoje pede aprovação
	d := vc.do("POST", "/v1/orcamentos", corpo("90,00"))
	expect(t, d, 201)

	// o dono troca só o fator e deixa o preço da caixa: a linha gravada continua sendo a caixa de 12 a R$ 180,00
	expect(t, c.do("PUT", "/v1/produtos/"+arroz+"/embalagens/"+cx, caixa("12", "180,00")), 200)
	e := orcar()
	expect(t, c.do("PUT", "/v1/produtos/"+arroz+"/embalagens/"+cx, caixa("6", "180,00")), 200)
	converter("só o fator trocado", e)
}

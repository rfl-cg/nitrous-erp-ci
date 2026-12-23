package app_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// OE-22 / LX-10: promoções e cupons que aplicam o preço no pedido. Arroz custa 12,00 e vende a 15,60 (varejo); copo, 15,60 também.

func novaPromo(t *testing.T, c *client, corpo map[string]any) resp {
	t.Helper()
	if corpo["escopo"] == nil {
		corpo["escopo"] = "pedido"
	}
	return c.do("POST", "/v1/promocoes", corpo)
}

func promoOK(t *testing.T, c *client, corpo map[string]any) string {
	t.Helper()
	r := novaPromo(t, c, corpo)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func alvosItem(ids ...string) []map[string]any {
	out := []map[string]any{}
	for _, id := range ids {
		out = append(out, map[string]any{"item_id": id})
	}
	return out
}

func pedidoPromo(t *testing.T, c *client, x cenarioVenda, rota string, extra map[string]any, itens ...map[string]any) resp {
	t.Helper()
	corpo := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": itens}
	if rota == "vendas" {
		corpo["situacao_id"] = x.sitVen["Em aberto"]
	}
	for k, v := range extra {
		corpo[k] = v
	}
	return c.do("POST", "/v1/"+rota, corpo)
}

func linhaDe(r resp, i int) map[string]any { return r.M()["itens"].([]any)[i].(map[string]any) }

func TestPromocaoConflitoNaoSalva(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo Conflito")
	x := montarVendas(t, c)
	promoOK(t, c, map[string]any{"nome": "Arroz 10%", "tipo": "percentual", "escopo": "item", "valor": "10", "alvos": alvosItem(x.arroz), "prioridade": 1, "inicio": "2026-12-01", "fim": "2026-12-31"})
	// mesma prioridade, mesmos dias e o item dentro de uma promoção do pedido todo: conflito
	r := novaPromo(t, c, map[string]any{"nome": "Tudo 5%", "tipo": "percentual", "valor": "5", "prioridade": 1, "inicio": "2026-12-15", "fim": "2027-01-15"})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Arroz 10%") || !strings.Contains(string(r.Body), "prioridade") {
		t.Fatalf("o conflito diz quem e como resolver: %s", r.Body)
	}
	// prioridade diferente resolve; dias que não se encontram também; outro item também
	promoOK(t, c, map[string]any{"nome": "Tudo 5%", "tipo": "percentual", "valor": "5", "prioridade": 2, "inicio": "2026-12-15"})
	promoOK(t, c, map[string]any{"nome": "Janeiro", "tipo": "percentual", "valor": "5", "prioridade": 1, "inicio": "2027-01-01", "fim": "2027-01-31", "escopo": "item", "alvos": alvosItem(x.arroz)})
	promoOK(t, c, map[string]any{"nome": "Copo 5%", "tipo": "percentual", "valor": "5", "prioridade": 1, "escopo": "item", "alvos": alvosItem(x.copo), "inicio": "2026-12-01", "fim": "2026-12-31"})
	// promoção desativada não conflita
	novaInativa := novaPromo(t, c, map[string]any{"nome": "Parada", "tipo": "percentual", "valor": "5", "prioridade": 1, "escopo": "item", "alvos": alvosItem(x.arroz), "inicio": "2026-12-01", "fim": "2026-12-31", "ativo": false})
	expect(t, novaInativa, 201)
	// e reativar a parada esbarra no conflito
	id := novaInativa.M()["id"].(string)
	r = c.do("PUT", "/v1/promocoes/"+id, map[string]any{"nome": "Parada", "tipo": "percentual", "escopo": "item", "valor": "5", "prioridade": 1, "alvos": alvosItem(x.arroz), "inicio": "2026-12-01", "fim": "2026-12-31", "ativo": true})
	expect(t, r, 422)
	// validações do tipo
	expect(t, novaPromo(t, c, map[string]any{"nome": "X", "tipo": "percentual", "valor": "150"}), 422)
	expect(t, novaPromo(t, c, map[string]any{"nome": "X", "tipo": "leve_n_pague_m", "leve_n": 3, "pague_m": 3}), 422)
	expect(t, novaPromo(t, c, map[string]any{"nome": "X", "tipo": "combo", "valor": "10", "escopo": "item", "alvos": alvosItem(x.arroz)}), 422)
	expect(t, novaPromo(t, c, map[string]any{"nome": "X", "tipo": "preco_fixo", "valor": "10"}), 422)
}

func TestPromocaoVigenciaPorDataELoja(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo Vigencia")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Promo"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	promoOK(t, c, map[string]any{"nome": "Matriz 20%", "tipo": "percentual", "valor": "20", "escopo": "item", "alvos": alvosItem(x.arroz), "inicio": "2026-12-10", "fim": "2026-12-12", "lojas": []string{x.b.loja}})
	sim := func(data, loja string) map[string]any {
		r := c.do("POST", "/v1/promocoes/simular", map[string]any{"data": data, "loja_id": loja, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
		expect(t, r, 200)
		return r.M()
	}
	for data, quer := range map[string]string{"2026-12-09": "0.00", "2026-12-10": "3.12", "2026-12-12": "3.12", "2026-12-13": "0.00"} {
		if got := sim(data, x.b.loja)["total_promocao"]; got != quer {
			t.Fatalf("matriz em %s: quero %s, veio %v", data, quer, got)
		}
	}
	if got := sim("2026-12-11", filial)["total_promocao"]; got != "0.00" {
		t.Fatalf("a promoção é só da matriz: %v", got)
	}
	// o pedido usa a data do documento
	r = pedidoPromo(t, c, x, "orcamentos", map[string]any{"data": "2026-12-11"}, map[string]any{"item_id": x.arroz, "quantidade": "1"})
	expect(t, r, 201)
	if it := linhaDe(r, 0); it["desconto_promocao"] != "3.12" || it["subtotal"] != "12.48" || it["promocao_origem"] != "Promoção Matriz 20% · 20%" {
		t.Fatalf("pedido dentro da vigência: %v", it)
	}
	r = pedidoPromo(t, c, x, "orcamentos", map[string]any{"data": "2026-12-20"}, map[string]any{"item_id": x.arroz, "quantidade": "1"})
	expect(t, r, 201)
	if it := linhaDe(r, 0); it["desconto_promocao"] != "0.00" || it["subtotal"] != "15.60" || it["promocao_origem"] != "" {
		t.Fatalf("pedido fora da vigência: %v", it)
	}
	// hoje (Brasília) também funciona sem data
	hoje := diaRelogio(0)
	promoOK(t, c, map[string]any{"nome": "Só hoje", "tipo": "percentual", "valor": "10", "escopo": "item", "alvos": alvosItem(x.copo), "inicio": hoje, "fim": hoje})
	rr := c.do("POST", "/v1/promocoes/simular", map[string]any{"itens": []map[string]any{{"item_id": x.copo, "quantidade": "1"}}})
	expect(t, rr, 200)
	if rr.M()["total_promocao"] != "1.56" {
		t.Fatalf("promoção de hoje: %s", rr.Body)
	}
}

func TestPromocaoPedidoRateadaSeparadaDoManual(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo Pedido")
	x := montarVendas(t, c)
	promoOK(t, c, map[string]any{"nome": "Semana do Arroz", "tipo": "percentual", "valor": "20", "escopo": "item", "alvos": alvosItem(x.arroz), "destaque": true})
	r := pedidoPromo(t, c, x, "orcamentos", nil,
		map[string]any{"item_id": x.arroz, "quantidade": "2", "desconto": "1,00", "desconto_tipo": "valor"},
		map[string]any{"item_id": x.copo, "quantidade": "1"})
	expect(t, r, 201)
	a, b := linhaDe(r, 0), linhaDe(r, 1)
	// 31,20 − manual 1,00 − promoção 6,24 (20% do valor da linha) = 23,96; o copo não entra na promoção
	if a["valor_unit"] != "15.60" || a["desconto"] != "1" || a["desconto_promocao"] != "6.24" || a["subtotal"] != "23.96" || a["promocao_origem"] != "Promoção Semana do Arroz · 20%" || a["promocao_id"] == nil {
		t.Fatalf("linha com promoção: %v", a)
	}
	if b["desconto_promocao"] != "0.00" || b["subtotal"] != "15.60" || b["promocao_id"] != nil {
		t.Fatalf("linha sem promoção: %v", b)
	}
	m := r.M()
	if m["total"] != "39.56" || m["desconto_promocoes"] != "6.24" || m["promo_versao"].(float64) != 1 {
		t.Fatalf("totais: %s", r.Body)
	}
	// lista de promoções com filtros
	var l struct{ Items []map[string]any }
	c.do("GET", "/v1/promocoes?situacao=vigente&tipo=percentual", nil).JSON(&l)
	if len(l.Items) != 1 || l.Items[0]["resumo"] != "20% de desconto" || l.Items[0]["destaque"] != true {
		t.Fatalf("lista: %v", l.Items)
	}
	c.do("GET", "/v1/promocoes?situacao=encerrada", nil).JSON(&l)
	if len(l.Items) != 0 {
		t.Fatalf("filtro de situação: %v", l.Items)
	}
	// preço digitado à mão não recebe promoção
	r = pedidoPromo(t, c, x, "orcamentos", nil, map[string]any{"item_id": x.arroz, "quantidade": "1", "valor_unit": "14,00", "preco_origem": "manual"})
	expect(t, r, 201)
	if it := linhaDe(r, 0); it["desconto_promocao"] != "0.00" || it["subtotal"] != "14.00" {
		t.Fatalf("manual não recebe promoção: %v", it)
	}
}

func TestPromocaoLeveTresPagueDoisEBrinde(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo Leve")
	x := montarVendas(t, c)
	promoOK(t, c, map[string]any{"nome": "3 por 2", "tipo": "leve_n_pague_m", "leve_n": 3, "pague_m": 2, "escopo": "item", "alvos": alvosItem(x.arroz)})
	r := pedidoPromo(t, c, x, "orcamentos", nil, map[string]any{"item_id": x.arroz, "quantidade": "7"})
	expect(t, r, 201)
	// 7 unidades: 2 grupos de 3, 2 de brinde → 109,20 − 31,20
	if it := linhaDe(r, 0); it["desconto_promocao"] != "31.20" || it["subtotal"] != "78.00" || it["promocao_origem"] != "Promoção 3 por 2 · leve 3 pague 2" {
		t.Fatalf("leve 3 pague 2: %v", it)
	}
	r = pedidoPromo(t, c, x, "orcamentos", nil, map[string]any{"item_id": x.arroz, "quantidade": "2"})
	expect(t, r, 201)
	if it := linhaDe(r, 0); it["desconto_promocao"] != "0.00" || it["subtotal"] != "31.20" {
		t.Fatalf("abaixo de 3: %v", it)
	}
	// brinde puro: leve 2 pague 0 no copo; a linha cobra zero (e por isso não paga comissão)
	promoOK(t, c, map[string]any{"nome": "Copo de brinde", "tipo": "leve_n_pague_m", "leve_n": 2, "pague_m": 0, "escopo": "item", "alvos": alvosItem(x.copo)})
	r = pedidoPromo(t, c, x, "orcamentos", nil, map[string]any{"item_id": x.copo, "quantidade": "2"}, map[string]any{"item_id": x.arroz, "quantidade": "1"})
	expect(t, r, 201)
	if it := linhaDe(r, 0); it["subtotal"] != "0.00" || r.M()["total"] != "15.60" {
		t.Fatalf("brinde: %s", r.Body)
	}
}

func TestPromocaoCombo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo Combo")
	x := montarVendas(t, c)
	// arroz 15,60 + 2 copos (31,20) = 46,80; combo por 40,00 → 6,80 rateados
	promoOK(t, c, map[string]any{"nome": "Kit mesa", "tipo": "combo", "valor": "40,00", "escopo": "item", "alvos": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}, {"item_id": x.copo, "quantidade": "2"}}})
	r := pedidoPromo(t, c, x, "orcamentos", nil, map[string]any{"item_id": x.arroz, "quantidade": "1"}, map[string]any{"item_id": x.copo, "quantidade": "2"})
	expect(t, r, 201)
	a, b := linhaDe(r, 0), linhaDe(r, 1)
	if a["desconto_promocao"] != "2.27" || b["desconto_promocao"] != "4.53" || r.M()["total"] != "40.00" || a["promocao_origem"] != "Promoção Kit mesa · combo" {
		t.Fatalf("combo: %s", r.Body)
	}
	// faltando um componente, não vale; nunca aparece linha negativa
	r = pedidoPromo(t, c, x, "orcamentos", nil, map[string]any{"item_id": x.arroz, "quantidade": "1"}, map[string]any{"item_id": x.copo, "quantidade": "1"})
	expect(t, r, 201)
	if r.M()["desconto_promocoes"] != "0.00" || r.M()["total"] != "31.20" {
		t.Fatalf("combo incompleto: %s", r.Body)
	}
}

func TestCupomValidaEAplica(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo Cupom")
	x := montarVendas(t, c)
	expect(t, c.do("POST", "/v1/cupons", map[string]any{"codigo": "x", "tipo": "valor", "valor": "5"}), 422)
	r := c.do("POST", "/v1/cupons", map[string]any{"codigo": "bem-vindo10", "tipo": "percentual", "valor": "10", "valor_minimo": "20", "fim": "2026-12-31"})
	expect(t, r, 201)
	if r.M()["codigo"] != "BEM-VINDO10" || r.M()["situacao"] != "encerrado" && r.M()["situacao"] != "vigente" {
		t.Fatalf("cupom: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/cupons", map[string]any{"codigo": "BEM-VINDO10", "tipo": "valor", "valor": "5"}), 422)
	// cupom inexistente, abaixo do mínimo e vencido
	expect(t, pedidoPromo(t, c, x, "orcamentos", map[string]any{"cupom_codigo": "NAOEXISTE"}, map[string]any{"item_id": x.arroz, "quantidade": "2"}), 422)
	expect(t, pedidoPromo(t, c, x, "orcamentos", map[string]any{"cupom_codigo": "bem-vindo10"}, map[string]any{"item_id": x.arroz, "quantidade": "1"}), 422)
	expect(t, pedidoPromo(t, c, x, "orcamentos", map[string]any{"cupom_codigo": "bem-vindo10", "data": "2027-01-02"}, map[string]any{"item_id": x.arroz, "quantidade": "2"}), 422)
	// vale: 10% de 31,20 = 3,12, rateado nas linhas (15,60 + 15,60)
	r = pedidoPromo(t, c, x, "orcamentos", map[string]any{"cupom_codigo": "bem-vindo10", "data": "2026-12-10"}, map[string]any{"item_id": x.arroz, "quantidade": "1"}, map[string]any{"item_id": x.copo, "quantidade": "1"})
	expect(t, r, 201)
	if r.M()["cupom_codigo"] != "BEM-VINDO10" || r.M()["desconto_cupom"] != "3.12" || r.M()["total"] != "28.08" || linhaDe(r, 0)["desconto_cupom"] != "1.56" {
		t.Fatalf("cupom aplicado: %s", r.Body)
	}
	// orçamento não gasta o uso; a edição sem o campo mantém o cupom e "" tira
	id := r.M()["id"].(string)
	edita := func(extra map[string]any) resp {
		corpo := map[string]any{"cliente_id": x.cliente, "data": "2026-12-10", "versao": r.M()["atualizado_em"], "observacoes": "editado",
			"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}, {"item_id": x.copo, "quantidade": "1"}}}
		for k, v := range extra {
			corpo[k] = v
		}
		return c.do("PUT", "/v1/orcamentos/"+id, corpo)
	}
	r2 := edita(nil)
	expect(t, r2, 200)
	if r2.M()["cupom_codigo"] != "BEM-VINDO10" || r2.M()["total"] != "28.08" {
		t.Fatalf("edição sem o campo mantém o cupom: %s", r2.Body)
	}
	r = r2
	r2 = edita(map[string]any{"cupom_codigo": "", "versao": r.M()["atualizado_em"]})
	expect(t, r2, 200)
	if r2.M()["cupom_codigo"] != "" || r2.M()["total"] != "31.20" {
		t.Fatalf("tirar o cupom: %s", r2.Body)
	}
	// usado em pedido não se exclui
	var cs struct{ Items []map[string]any }
	c.do("GET", "/v1/cupons?q=bem", nil).JSON(&cs)
	if len(cs.Items) != 1 {
		t.Fatalf("lista de cupons: %v", cs.Items)
	}
}

// Cupom de 1 uso e dois pedidos gravando ao mesmo tempo: um passa, o outro é recusado; gravar o mesmo pedido de novo não gasta outro uso.
func TestCupomLimiteComConcorrencia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo Cupom Corrida")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/cupons", map[string]any{"codigo": "UMSO", "tipo": "valor", "valor": "5", "limite_usos": 1})
	expect(t, r, 201)
	cupomID := r.M()["id"].(string)
	var wg sync.WaitGroup
	res := make([]resp, 2)
	for i := range res {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res[i] = pedidoPromo(t, c, x, "vendas", map[string]any{"cupom_codigo": "UMSO"}, map[string]any{"item_id": x.arroz, "quantidade": "1"})
		}()
	}
	wg.Wait()
	ok, recusado := 0, 0
	var vencedor resp
	for _, r := range res {
		switch r.Status {
		case 201:
			ok++
			vencedor = r
		case 422:
			recusado++
			if !strings.Contains(string(r.Body), "limite de usos") {
				t.Fatalf("mensagem: %s", r.Body)
			}
		default:
			t.Fatalf("status %d: %s", r.Status, r.Body)
		}
	}
	if ok != 1 || recusado != 1 {
		t.Fatalf("um passa e um é recusado: %d ok, %d recusados", ok, recusado)
	}
	var usos int
	h.db.Sys.QueryRow(context.Background(), `SELECT usos FROM cupons WHERE id = $1`, cupomID).Scan(&usos)
	if usos != 1 {
		t.Fatalf("usos = %d", usos)
	}
	// regravar o pedido vencedor (cupom batido no limite) segue valendo e não gasta outro uso
	id := vencedor.M()["id"].(string)
	e := c.do("PUT", "/v1/vendas/"+id, map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": x.sitVen["Em aberto"], "observacoes": "de novo", "versao": vencedor.M()["atualizado_em"],
		"cupom_codigo": "UMSO", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, e, 200)
	h.db.Sys.QueryRow(context.Background(), `SELECT usos FROM cupons WHERE id = $1`, cupomID).Scan(&usos)
	if usos != 1 || e.M()["desconto_cupom"] != "5.00" {
		t.Fatalf("regravar: usos %d, %s", usos, e.Body)
	}
	// excluir a venda devolve o uso, e o cupom passa a servir outro pedido
	expect(t, c.do("POST", "/v1/vendas/excluir", map[string]any{"ids": []string{id}}), 200)
	h.db.Sys.QueryRow(context.Background(), `SELECT usos FROM cupons WHERE id = $1`, cupomID).Scan(&usos)
	if usos != 0 {
		t.Fatalf("o uso volta ao excluir: %d", usos)
	}
	v2 := pedidoPromo(t, c, x, "vendas", map[string]any{"cupom_codigo": "UMSO"}, map[string]any{"item_id": x.arroz, "quantidade": "1"})
	expect(t, v2, 201)
	// cancelar a venda devolve o uso; reativar gasta de novo (o cupom é de um uso só: é esta mesma venda que cancela e reativa)
	id2 := v2.M()["id"].(string)
	h.db.Sys.QueryRow(context.Background(), `SELECT usos FROM cupons WHERE id = $1`, cupomID).Scan(&usos)
	if usos != 1 {
		t.Fatalf("usos antes de cancelar = %d", usos)
	}
	expect(t, c.do("PUT", "/v1/vendas/"+id2+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 200)
	h.db.Sys.QueryRow(context.Background(), `SELECT usos FROM cupons WHERE id = $1`, cupomID).Scan(&usos)
	if usos != 0 {
		t.Fatalf("o uso volta ao cancelar: %d", usos)
	}
	expect(t, c.do("PUT", "/v1/vendas/"+id2+"/situacao", map[string]any{"situacao_id": x.sitVen["Em aberto"]}), 200)
	h.db.Sys.QueryRow(context.Background(), `SELECT usos FROM cupons WHERE id = $1`, cupomID).Scan(&usos)
	if usos != 1 {
		t.Fatalf("reativar gasta o uso de novo: %d", usos)
	}
	// cupom usado não pode ser excluído, só desativado
	expect(t, c.do("DELETE", "/v1/cupons/"+cupomID, nil), 409)
}

// ROB-54: reativar a venda cancelada quando o cupom (de um uso só) já foi gasto por outra venda devolve a frase de «desde que esta venda
// foi cancelada», não o erro cru do cupom; a decisão sai do código do erro.
func TestReativarVendaCanceladaComCupomEsgotado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo Cupom Reativar")
	x := montarVendas(t, c)
	expect(t, c.do("POST", "/v1/cupons", map[string]any{"codigo": "UMSO", "tipo": "valor", "valor": "5", "limite_usos": 1}), 201)
	a := pedidoPromo(t, c, x, "vendas", map[string]any{"cupom_codigo": "UMSO"}, map[string]any{"item_id": x.arroz, "quantidade": "1"})
	expect(t, a, 201)
	idA := a.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/vendas/"+idA+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 200)
	// o uso voltou: outra venda gasta o cupom
	expect(t, pedidoPromo(t, c, x, "vendas", map[string]any{"cupom_codigo": "UMSO"}, map[string]any{"item_id": x.arroz, "quantidade": "1"}), 201)
	r := c.do("PUT", "/v1/vendas/"+idA+"/situacao", map[string]any{"situacao_id": x.sitVen["Em aberto"]})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "O cupom UMSO atingiu o limite de usos desde que esta venda foi cancelada. Remova o cupom da venda ou escolha outra situação.") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	if strings.Contains(string(r.Body), "map[") {
		t.Fatalf("o erro cru do cupom vazou: %s", r.Body)
	}
}

func TestPromocaoPedidoGravadoNaoMuda(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo Legado")
	x := montarVendas(t, c)
	// pedido de antes das promoções
	r := pedidoPromo(t, c, x, "orcamentos", nil, map[string]any{"item_id": x.arroz, "quantidade": "2"})
	expect(t, r, 201)
	if r.M()["total"] != "31.20" {
		t.Fatalf("sem promoção o pedido segue como sempre: %s", r.Body)
	}
	id := r.M()["id"].(string)
	// salvo hoje sem promoção, já leva a versão 1; o pedido legado (0) é simulado direto no banco
	if r.M()["promo_versao"].(float64) != 1 {
		t.Fatalf("pedido salvo sem promoção leva a versão do cálculo: %s", r.Body)
	}
	h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET promo_versao = 0 WHERE id = $1`, id)
	r = c.do("GET", "/v1/orcamentos/"+id, nil)
	promoOK(t, c, map[string]any{"nome": "Depois", "tipo": "percentual", "valor": "50", "escopo": "item", "alvos": alvosItem(x.arroz)})
	edita := func(qtd string, v resp) resp {
		return c.do("PUT", "/v1/orcamentos/"+id, map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "observacoes": "só observação", "versao": v.M()["atualizado_em"],
			"itens": []map[string]any{{"item_id": x.arroz, "quantidade": qtd, "valor_unit": "15,60"}}})
	}
	r2 := edita("2", r)
	expect(t, r2, 200)
	if r2.M()["total"] != "31.20" || r2.M()["desconto_promocoes"] != "0.00" {
		t.Fatalf("editar sem mexer nas linhas não aplica promoção nova: %s", r2.Body)
	}
	// mexeu na quantidade de um pedido antigo: continua sem a promoção de hoje (só cupom ou recalcular_precos pedem o cálculo)
	r3 := edita("3", r2)
	expect(t, r3, 200)
	if r3.M()["desconto_promocoes"] != "0.00" || r3.M()["total"] != "46.80" || r3.M()["promo_versao"].(float64) != 0 {
		t.Fatalf("pedido antigo editado não ganha promoção: %s", r3.Body)
	}
	// pedindo o recálculo, a promoção de hoje entra
	rc := c.do("PUT", "/v1/orcamentos/"+id, map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "versao": r3.M()["atualizado_em"], "recalcular_precos": true,
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "3"}}})
	expect(t, rc, 200)
	if rc.M()["desconto_promocoes"] != "23.40" || rc.M()["total"] != "23.40" {
		t.Fatalf("recalcular_precos aplica a promoção: %s", rc.Body)
	}
	r3 = rc
	// e a promoção acabar depois não altera o que foi gravado
	var l struct{ Items []map[string]any }
	c.do("GET", "/v1/promocoes", nil).JSON(&l)
	expect(t, c.do("DELETE", "/v1/promocoes/"+l.Items[0]["id"].(string), nil), 204)
	r4 := edita("3", r3)
	expect(t, r4, 200)
	if r4.M()["total"] != "23.40" || linhaDe(r4, 0)["promocao_origem"] != "Promoção Depois · 50%" {
		t.Fatalf("pedido gravado conserva a promoção: %s", r4.Body)
	}
}

func TestPromocaoPedidoSalvoSemPromocaoGanhaDepois(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo Versao Um")
	x := montarVendas(t, c)
	r := pedidoPromo(t, c, x, "orcamentos", nil, map[string]any{"item_id": x.arroz, "quantidade": "2"})
	expect(t, r, 201)
	if r.M()["promo_versao"].(float64) != 1 || r.M()["total"] != "31.20" {
		t.Fatalf("salvo sem promoção: %s", r.Body)
	}
	id := r.M()["id"].(string)
	promoOK(t, c, map[string]any{"nome": "Depois", "tipo": "percentual", "valor": "50", "escopo": "item", "alvos": alvosItem(x.arroz)})
	e := c.do("PUT", "/v1/orcamentos/"+id, map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "versao": r.M()["atualizado_em"],
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "3", "valor_unit": "15,60"}}})
	expect(t, e, 200)
	if e.M()["desconto_promocoes"] != "23.40" || e.M()["total"] != "23.40" {
		t.Fatalf("mexeu na linha de pedido de versão 1: a promoção entra: %s", e.Body)
	}
}

func TestPromocaoPedidoAntigoEditarUmaLinhaNaoMexeNasOutras(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo Legado Linhas")
	x := montarVendas(t, c)
	r := pedidoPromo(t, c, x, "orcamentos", nil, map[string]any{"item_id": x.arroz, "quantidade": "2"}, map[string]any{"item_id": x.limao, "quantidade": "1"})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET promo_versao = 0 WHERE id = $1`, id) // pedido legado
	// o UPDATE direto muda a versão (updated_at): edita a partir da atual, como o teste irmão
	lido := c.do("GET", "/v1/orcamentos/"+id, nil)
	promoOK(t, c, map[string]any{"nome": "Arroz 50", "tipo": "percentual", "valor": "50", "escopo": "item", "alvos": alvosItem(x.arroz)})
	e := c.do("PUT", "/v1/orcamentos/"+id, map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "versao": lido.M()["atualizado_em"],
		"itens": []map[string]any{
			{"item_id": x.arroz, "quantidade": "2", "valor_unit": linhaDe(r, 0)["valor_unit"]},
			{"item_id": x.limao, "quantidade": "4", "valor_unit": linhaDe(r, 1)["valor_unit"]}}})
	expect(t, e, 200)
	if e.M()["desconto_promocoes"] != "0.00" || linhaDe(e, 0)["subtotal"] != linhaDe(r, 0)["subtotal"] || linhaDe(e, 0)["promocao_id"] != nil {
		t.Fatalf("a linha que ninguém mexeu não ganha promoção: %s", e.Body)
	}
}

func TestPromocaoDevolucaoParcialRateada(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo Devolucao")
	x := montarVendas(t, c)
	promoOK(t, c, map[string]any{"nome": "Arroz 20%", "tipo": "percentual", "valor": "20", "escopo": "item", "alvos": alvosItem(x.arroz)})
	forma := formasPorTipo(t, c)
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": x.sitVen["Concretizada"],
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}, "parcelas": []map[string]any{{"vencimento": "2027-01-10", "valor": "24,96", "forma_id": forma["boleto"]}}})
	expect(t, r, 201)
	if r.M()["total"] != "24.96" {
		t.Fatalf("total com promoção: %s", r.Body)
	}
	// devolver 1 de 2: volta metade do que foi cobrado (12,48), não o preço cheio
	d := devolverItem(c, r.M()["id"].(string), "1", "estorno")
	expect(t, d, 201)
	if d.M()["valor"] != "12.48" {
		t.Fatalf("devolução parcial rateada: %s", d.Body)
	}
}

func TestPromocaoAbaixoDoCustoBloqueiaSemPermissao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo Abaixo Custo")
	x := montarVendas(t, c)
	b := x.b
	perfil := []string{"vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.orcamentos.editar", "vendas.vendas.ver", "vendas.vendas.criar", "vendas.vendas.editar", "cadastros.clientes.ver", "itens.produtos.ver"}
	g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Vendedor promo", "permissoes": perfil})
	expect(t, g, 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vendedor", "email": "promo.vendedor@nitrous.test", "lojas": []string{b.loja}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
	u := login(t, h, "promo.vendedor@nitrous.test", "senha-forte-123")
	var cfg map[string]any
	c.do("GET", "/v1/vendas-config", nil).JSON(&cfg)
	cfg["abaixo_custo"] = "bloquear"
	expect(t, c.do("PUT", "/v1/vendas-config", cfg), 200)
	// 60% de desconto: 6,24 por unidade, abaixo do custo de 12,00
	promoOK(t, c, map[string]any{"nome": "Queima", "tipo": "percentual", "valor": "60", "escopo": "item", "alvos": alvosItem(x.arroz)})
	r := pedidoPromo(t, u, x, "vendas", nil, map[string]any{"item_id": x.arroz, "quantidade": "1"})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "abaixo do mínimo permitido") || strings.Contains(string(r.Body), "abaixo do custo") {
		t.Fatalf("mensagem sem revelar custo: %s", r.Body)
	}
	// quem tem a permissão (o administrador) passa, com o aviso
	r = pedidoPromo(t, c, x, "vendas", nil, map[string]any{"item_id": x.arroz, "quantidade": "1"})
	expect(t, r, 201)
	if linhaDe(r, 0)["abaixo_custo"] != true {
		t.Fatalf("linha abaixo do custo: %s", r.Body)
	}
}

func TestIsolamentoPromocoes(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Promo Isola A")
	b, _ := h.empresa("Promo Isola B")
	x := montarVendas(t, a)
	id := promoOK(t, a, map[string]any{"nome": "Da A", "tipo": "percentual", "valor": "10", "escopo": "item", "alvos": alvosItem(x.arroz)})
	r := a.do("POST", "/v1/cupons", map[string]any{"codigo": "DAA", "tipo": "valor", "valor": "5"})
	expect(t, r, 201)
	cupom := r.M()["id"].(string)
	expect(t, b.do("GET", "/v1/promocoes/"+id, nil), 404)
	expect(t, b.do("DELETE", "/v1/promocoes/"+id, nil), 404)
	expect(t, b.do("DELETE", "/v1/cupons/"+cupom, nil), 404)
	var l struct{ Items []map[string]any }
	b.do("GET", "/v1/promocoes", nil).JSON(&l)
	var lc struct{ Items []map[string]any }
	b.do("GET", "/v1/cupons", nil).JSON(&lc)
	if len(l.Items) != 0 || len(lc.Items) != 0 {
		t.Fatalf("B vê dados da A: %v %v", l.Items, lc.Items)
	}
	// o cupom da A não vale na B (e o item da A nem existe para ela)
	expect(t, b.do("POST", "/v1/promocoes", map[string]any{"nome": "Roubo", "tipo": "percentual", "valor": "10", "escopo": "item", "alvos": alvosItem(x.arroz)}), 422)
	ctx := context.Background()
	for _, tabela := range []string{"promocoes", "promocao_itens", "promocao_lojas", "cupons", "cupom_usos"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil || n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant (%v)", tabela, n, err)
		}
	}
	// FK composta: linha da B não aponta para promoção nem item da A
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Promo Isola B'`).Scan(&tenantB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO promocao_itens (tenant_id, promocao_id, item_id) VALUES ($1, $2, $3)`, tenantB, id, x.arroz)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO cupom_usos (tenant_id, cupom_id, pedido_id) VALUES ($1, $2, gen_random_uuid())`, tenantB, cupom)
	if err == nil {
		t.Fatalf("uso de cupom de outra empresa deveria barrar")
	}
}

func TestMCPPromocoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo MCP")
	x := montarVendas(t, c)
	promoOK(t, c, map[string]any{"nome": "Arroz 20%", "tipo": "percentual", "valor": "20", "escopo": "item", "alvos": alvosItem(x.arroz)})
	expect(t, c.do("POST", "/v1/cupons", map[string]any{"codigo": "MCP5", "tipo": "valor", "valor": "5"}), 201)
	s := h.sessaoMCP(t, c)
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_promocoes", Arguments: map[string]any{"situacao": "vigente"}})
	if res.IsError || !strings.Contains(textoMCP(res), "Arroz 20%") {
		t.Fatalf("listar_promocoes: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "simular_cupom", Arguments: map[string]any{"cupom_codigo": "mcp5", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}}})
	// 31,20 − 6,24 (promoção) − 5,00 (cupom) = 19,96
	if res.IsError || !strings.Contains(textoMCP(res), `"total":"19.96"`) || !strings.Contains(textoMCP(res), `"desconto":"5.00"`) {
		t.Fatalf("simular_cupom: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "simular_cupom", Arguments: map[string]any{"cupom_codigo": "NAO", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}})
	if res.IsError || !strings.Contains(textoMCP(res), "cupom_erro") {
		t.Fatalf("cupom inválido explica o motivo: %s", textoMCP(res))
	}
	// o simulador não gasta uso
	var usos int
	h.db.Sys.QueryRow(ctx, `SELECT usos FROM cupons WHERE codigo = 'MCP5' AND tenant_id = (SELECT id FROM tenants WHERE nome = 'Promo MCP')`).Scan(&usos)
	if usos != 0 {
		t.Fatalf("simular não gasta uso: %d", usos)
	}
}

// Cliente que não conhece a promoção manda parcelas que somam o total sem ela: o servidor ajusta em vez de recusar.
func TestPromocaoClienteAntigoParcelasSemPromocao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo Cliente Antigo")
	x := montarVendas(t, c)
	promoOK(t, c, map[string]any{"nome": "Arroz 20%", "tipo": "percentual", "valor": "20", "escopo": "item", "alvos": alvosItem(x.arroz)})
	forma := formasPorTipo(t, c)
	corpo := func(p1, p2 string) map[string]any {
		return map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": x.sitVen["Em aberto"], "condicao": "parcelado",
			"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "2"}},
			"parcelas": []map[string]any{{"vencimento": "2027-01-10", "valor": p1, "forma_id": forma["boleto"]}, {"vencimento": "2027-02-10", "valor": p2, "forma_id": forma["boleto"]}}}
	}
	// total do servidor 24,96; o cliente antigo soma 31,20
	r := c.do("POST", "/v1/vendas", corpo("15,60", "15,60"))
	expect(t, r, 201)
	ps := r.M()["parcelas"].([]any)
	if r.M()["total"] != "24.96" || ps[0].(map[string]any)["valor"] != "12.48" || ps[1].(map[string]any)["valor"] != "12.48" {
		t.Fatalf("parcelas ajustadas: %s", r.Body)
	}
	if r.M()["aviso_promocao"] == nil || r.M()["aviso_promocao"] == "" {
		t.Fatalf("o ajuste das parcelas vem avisado: %s", r.Body)
	}
	// uma soma qualquer continua sendo recusada
	expect(t, c.do("POST", "/v1/vendas", corpo("10,00", "10,00")), 422)
}

// ROB-143: a simulação faz com o desconto manual em fração de centavo a conta da gravação (o motor recebe o desconto em centavos;
// a linha arredonda depois de tirar o desconto). Promoção de 100% expõe a base: 15,60 − 1,01 = 14,59.
func TestPromocaoSimulacaoArredondaComoAGravacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo Centavo")
	x := montarVendas(t, c)
	promoOK(t, c, map[string]any{"nome": "Tudo", "tipo": "percentual", "valor": "100", "escopo": "item", "alvos": alvosItem(x.arroz)})
	linha := map[string]any{"item_id": x.arroz, "quantidade": "1", "desconto": "1.005"}
	sim := c.do("POST", "/v1/promocoes/simular", map[string]any{"loja_id": x.b.loja, "itens": []map[string]any{linha}})
	expect(t, sim, 200)
	r := pedidoPromo(t, c, x, "orcamentos", nil, linha)
	expect(t, r, 201)
	s, g := linhaSimulada(sim, 0), linhaDe(r, 0)
	if g["desconto_promocao"] != "14.59" || g["subtotal"] != "0.01" || s["desconto_promocao"] != g["desconto_promocao"] || s["subtotal"] != g["subtotal"] {
		t.Fatalf("simulação %v, gravação %v", s, g)
	}
}

// ROB-146: linha de embalagem com o preço apagado. A simulação recebe o id da embalagem e faz a conta da gravação: o preço próprio
// dela ou o da unidade na tabela × fator, com o desconto em % sobre esse valor.
func TestPromocaoSimulacaoEmbalagemSemPreco(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo Fardo")
	x := montarVendas(t, c)
	expect(t, c.do("POST", "/v1/produtos/"+x.arroz+"/embalagens", emb("Fardo", "FD", "12", "", map[string]any{"preco_venda": "150,00"})), 201)
	expect(t, c.do("POST", "/v1/produtos/"+x.arroz+"/embalagens", emb("Pacote", "PCT", "6", "", nil)), 201)
	ids := map[string]string{}
	for _, e := range embalagensDe(t, c, x.arroz) {
		ids[e["sigla"].(string)] = e["id"].(string)
	}
	r := c.do("POST", "/v1/tabelas-preco", map[string]any{"nome": "Atacado", "lucro_pct": "10", "lojas": []string{x.b.loja}})
	expect(t, r, 201)
	atacado := r.M()["id"].(string)
	promoOK(t, c, map[string]any{"nome": "Arroz", "tipo": "percentual", "valor": "10", "escopo": "item", "alvos": alvosItem(x.arroz)})

	simular := func(linha map[string]any) resp {
		return c.do("POST", "/v1/promocoes/simular", map[string]any{"loja_id": x.b.loja, "itens": []map[string]any{linha}})
	}
	for _, caso := range []struct{ nome, sigla, base, tabela, cheio string }{
		{"preço próprio", "FD", "24", "", "300.00"},
		{"preço próprio noutra tabela", "FD", "24", atacado, "300.00"},
		{"unidade × fator", "PCT", "12", "", "187.20"},
		{"unidade × fator noutra tabela", "PCT", "12", atacado, ""},
	} {
		na := map[string]any{"item_id": x.arroz, "quantidade": "2", "embalagem_id": ids[caso.sigla], "desconto": "10", "desconto_tipo": "percentual"}
		base := map[string]any{"item_id": x.arroz, "quantidade": caso.base, "embalagem_id": ids[caso.sigla], "desconto": "10", "desconto_tipo": "percentual"}
		if caso.tabela != "" {
			na["tabela_id"], base["tabela_id"] = caso.tabela, caso.tabela
		}
		sim := simular(base)
		expect(t, sim, 200)
		grav := pedidoPromo(t, c, x, "orcamentos", nil, na)
		expect(t, grav, 201)
		s, g := linhaSimulada(sim, 0), linhaDe(grav, 0)
		if caso.cheio != "" && s["cheio"] != caso.cheio {
			t.Fatalf("%s: cheio %v, esperado %s", caso.nome, s["cheio"], caso.cheio)
		}
		if s["desconto_promocao"] != g["desconto_promocao"] || s["subtotal"] != g["subtotal"] {
			t.Fatalf("%s: simulação %v, gravação %v", caso.nome, s, g)
		}
	}

	r = simular(map[string]any{"item_id": x.copo, "quantidade": "12", "embalagem_id": ids["FD"]})
	expect(t, r, 422)
	if campoErro(r, "itens.0.embalagem_id") == "" {
		t.Fatalf("embalagem de outro produto: %s", r.Body)
	}
	r = simular(map[string]any{"item_id": x.arroz, "quantidade": "1", "tabela_id": "01990000-0000-7000-8000-000000000000"})
	expect(t, r, 422)
	if campoErro(r, "itens.0.tabela_id") == "" {
		t.Fatalf("tabela que não é da empresa: %s", r.Body)
	}
}

// ROB-146: linha simples com o preço apagado e regra por quantidade na tabela da linha. A simulação recebe a tabela e o percentual como
// digitado, e tira o desconto do preço da regra, como a gravação.
func TestPromocaoSimulacaoPercentualSobrePrecoDaRegra(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo Regra")
	x := montarVendas(t, c)
	expect(t, c.do("POST", "/v1/tabelas-preco/"+x.b.tabela+"/regras", map[string]any{"escopo": "geral", "qtd_minima": "10", "tipo_ajuste": "valor", "valor": "14,00"}), 201)
	promoOK(t, c, map[string]any{"nome": "Arroz", "tipo": "percentual", "valor": "10", "escopo": "item", "alvos": alvosItem(x.arroz)})
	linha := map[string]any{"item_id": x.arroz, "quantidade": "10", "tabela_id": x.b.tabela, "desconto": "10", "desconto_tipo": "percentual"}
	sim := c.do("POST", "/v1/promocoes/simular", map[string]any{"loja_id": x.b.loja, "itens": []map[string]any{linha}})
	expect(t, sim, 200)
	grav := pedidoPromo(t, c, x, "orcamentos", nil, linha)
	expect(t, grav, 201)
	s, g := linhaSimulada(sim, 0), linhaDe(grav, 0)
	if s["cheio"] != "140.00" || s["desconto_manual"] != "14.00" || s["desconto_promocao"] != g["desconto_promocao"] || s["subtotal"] != g["subtotal"] {
		t.Fatalf("simulação %v, gravação %v", s, g)
	}
}

// ROB-151: preço apagado noutra tabela que não a padrão, com regra nela. A linha nova vai vazia à simulação e à gravação, e as duas
// usam a regra. Na linha já gravada a tela manda o preço da tabela, ao qual a gravação volta, sem regra.
func TestPromocaoSimulacaoRegraNaTabelaEscolhida(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Promo Tabela")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/tabelas-preco", map[string]any{"nome": "Atacado", "lucro_pct": "10", "lojas": []string{x.b.loja}})
	expect(t, r, 201)
	atacado := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/tabelas-preco/"+atacado+"/regras", map[string]any{"escopo": "geral", "qtd_minima": "10", "tipo_ajuste": "valor", "valor": "11,00"}), 201)
	promoOK(t, c, map[string]any{"nome": "Arroz", "tipo": "percentual", "valor": "10", "escopo": "item", "alvos": alvosItem(x.arroz)})

	igual := func(sim resp, grav resp, valor string) {
		t.Helper()
		expect(t, sim, 200)
		s, g := linhaSimulada(sim, 0), linhaDe(grav, 0)
		if g["valor_unit"] != valor || s["desconto_promocao"] != g["desconto_promocao"] || s["subtotal"] != g["subtotal"] {
			t.Fatalf("simulação %v, gravação %v (unitário esperado %s)", s, g, valor)
		}
	}
	simular := func(linha map[string]any) resp {
		return c.do("POST", "/v1/promocoes/simular", map[string]any{"loja_id": x.b.loja, "itens": []map[string]any{linha}})
	}
	linha := map[string]any{"item_id": x.arroz, "quantidade": "10", "tabela_id": atacado, "desconto": "10", "desconto_tipo": "percentual"}
	nova := pedidoPromo(t, c, x, "orcamentos", nil, linha)
	expect(t, nova, 201)
	igual(simular(linha), nova, "11.00")

	// a linha gravada com o preço apagado volta ao preço da tabela (13,20), que é o que a tela manda à simulação
	p := nova.M()
	// o mesmo item repetido numa linha nova também conta como gravado: quem decide é o item (`jaTinha`), não a linha
	editada := c.do("PUT", "/v1/orcamentos/"+p["id"].(string), map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "versao": p["atualizado_em"], "itens": []map[string]any{linha, linha}})
	expect(t, editada, 200)
	gravada := map[string]any{"item_id": x.arroz, "quantidade": "10", "valor_unit": "13.20", "desconto": "13.2"}
	sim := c.do("POST", "/v1/promocoes/simular", map[string]any{"loja_id": x.b.loja, "itens": []map[string]any{gravada, gravada}})
	igual(sim, editada, "13.20")
	if s, g := linhaSimulada(sim, 1), linhaDe(editada, 1); g["valor_unit"] != "13.20" || s["subtotal"] != g["subtotal"] {
		t.Fatalf("linha repetida: simulação %v, gravação %v", s, g)
	}
}

func linhaSimulada(r resp, i int) map[string]any { return r.M()["linhas"].([]any)[i].(map[string]any) }

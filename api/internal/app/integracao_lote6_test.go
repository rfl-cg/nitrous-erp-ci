package app_test

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/br"
)

// Lote 6 (integração): o pedido do modo vendedor (campo) convive com lote e validade (OE-26) e com a condição de pagamento
// padrão (OE-11): o campo não manda lotes nem condição, e o envio idempotente de sempre continua valendo.
func TestIntegracaoLote6CampoComLoteECondicaoPadrao(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Lote Seis")
	c := k.dono

	// a empresa tem uma condição padrão e o cliente também: o servidor só aplica condição que o corpo pede pelo id
	padrao := criarCond(t, c, cond30_60_90("30/60/90", map[string]any{"padrao": true}))
	expect(t, c.do("PUT", "/v1/clientes/"+k.x.cliente, map[string]any{"tipo_pessoa": "PJ", "nome": "Mercado Serra", "razao_social": "Comercial Serra Ltda",
		"documento": "11222333000181", "email": "compras@serra.nitrous.test", "condicao_pagamento_id": padrao}), 200)

	// produto que controla lote, com dois lotes: o que vence antes é o que o servidor sugere (FEFO)
	iog := produtoLote(t, c, k.x.b, "Iogurte do campo", "0", nil)
	expect(t, entradaLote(c, iog, "30", "L-LONGO", diaEm(40)), 201)
	expect(t, entradaLote(c, iog, "10", "L-CURTO", diaEm(10)), 201)

	// o catálogo do campo lista o produto com lote; sem relatorios.custos.ver não leva custo
	r := k.vendedor.do("GET", "/v1/campo/catalogo?q=iogurte", nil)
	expect(t, r, 200)
	if len(r.M()["items"].([]any)) != 1 || strings.Contains(string(r.Body), `"custo"`) {
		t.Fatalf("catálogo do campo com lote: %s", r.Body)
	}

	// o pedido do campo: itens sem lotes, pagamento parcelado sem condicao_pagamento_id, com Idempotency-Key
	corpo := map[string]any{"cliente_id": k.x.cliente, "data": br.Hoje(), "condicao": "parcelado",
		"parcelas": []map[string]any{{"vencimento": diaEm(10), "valor": "20,00"}, {"vencimento": diaEm(40), "valor": "20,00"}},
		"itens":    []map[string]any{{"item_id": iog, "quantidade": "4", "valor_unit": "10,00"}}}
	r = k.vendedor.doChave("POST", "/v1/orcamentos", "campo-lote6-1", corpo)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if r.M()["condicao"] != "parcelado" || r.M()["condicao_pagamento_id"] != nil || len(r.M()["parcelas"].([]any)) != 2 {
		t.Fatalf("pedido do campo não deve receber a condição padrão: %s", r.Body)
	}
	// o mesmo envio de novo (rede ruim): o mesmo pedido, sem duplicar
	r = k.vendedor.doChave("POST", "/v1/orcamentos", "campo-lote6-1", corpo)
	expect(t, r, 201)
	if r.M()["id"] != id {
		t.Fatalf("repetição criou outro pedido: %s", r.Body)
	}
	if n := contar(t, h, `SELECT count(*) FROM pedidos WHERE id = $1`, id); n != 1 {
		t.Fatalf("pedidos: %d", n)
	}
	// orçamento não baixa estoque nem lote
	if saldosLote(t, c, k.x.b.loja, iog) != "L-CURTO=10 L-LONGO=30" {
		t.Fatalf("orçamento mexeu nos lotes: %s", saldosLote(t, c, k.x.b.loja, iog))
	}
	// virou venda: a saída sai por FEFO, sem o campo escolher lote
	expect(t, c.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{}), 200)
	if saldosLote(t, c, k.x.b.loja, iog) != "L-CURTO=6 L-LONGO=30" {
		t.Fatalf("FEFO na venda vinda do campo: %s", saldosLote(t, c, k.x.b.loja, iog))
	}
}

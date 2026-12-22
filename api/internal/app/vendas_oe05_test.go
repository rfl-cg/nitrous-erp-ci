package app_test

import (
	"strings"
	"testing"
)

// OE-05: aviso de venda no cliente e no produto (só informa) e alerta de pedido duplicado.
func TestAvisosDeVendaEDuplicado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Avisos Venda")
	x := montarVendas(t, c)

	// cliente e produto sem aviso: o pedido vem sem nenhum
	body := func(qtd string) map[string]any {
		return map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": qtd}}}
	}
	r := c.do("POST", "/v1/orcamentos", body("1"))
	expect(t, r, 201)
	o1 := r.M()
	if len(o1["avisos_cadastro"].([]any)) != 0 || o1["aviso_duplicado"] != nil && o1["aviso_duplicado"] != "" {
		t.Fatalf("sem aviso: %v %v", o1["avisos_cadastro"], o1["aviso_duplicado"])
	}

	// aviso no cliente: grava, volta na ficha e aparece no pedido; salvar sem o campo não apaga
	b := x.b
	fichaCli := func(extra map[string]any) map[string]any {
		m := map[string]any{"tipo_pessoa": "PJ", "nome": "Mercado Serra", "razao_social": "Comercial Serra Ltda", "documento": "11222333000181", "email": "compras@serra.nitrous.test"}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	var cli map[string]any
	c.do("GET", "/v1/clientes/"+x.cliente, nil).JSON(&cli)
	if cli["aviso_venda"] != "" {
		t.Fatalf("ficha sem aviso: %v", cli["aviso_venda"])
	}
	expect(t, c.do("PUT", "/v1/clientes/"+x.cliente, fichaCli(map[string]any{"aviso_venda": "Cliente com pendência no financeiro"})), 200)
	c.do("GET", "/v1/clientes/"+x.cliente, nil).JSON(&cli)
	if cli["aviso_venda"] != "Cliente com pendência no financeiro" {
		t.Fatalf("aviso do cliente: %v", cli["aviso_venda"])
	}
	expect(t, c.do("PUT", "/v1/clientes/"+x.cliente, fichaCli(nil)), 200)
	c.do("GET", "/v1/clientes/"+x.cliente, nil).JSON(&cli)
	if cli["aviso_venda"] != "Cliente com pendência no financeiro" {
		t.Fatalf("omitir o campo não pode apagar o aviso: %v", cli["aviso_venda"])
	}

	// aviso no produto
	var prod map[string]any
	expect(t, c.do("PUT", "/v1/produtos/"+x.arroz, produto(b, "Arroz 5 kg", map[string]any{"aviso_venda": "Produto descontinuado"})), 200)
	c.do("GET", "/v1/produtos/"+x.arroz, nil).JSON(&prod)
	if prod["aviso_venda"] != "Produto descontinuado" {
		t.Fatalf("aviso do produto: %v", prod["aviso_venda"])
	}

	// o pedido mostra os dois e a venda continua passando (só informa)
	r = c.do("POST", "/v1/vendas", body("1"))
	expect(t, r, 201)
	av := r.M()["avisos_cadastro"].([]any)
	if len(av) != 2 {
		t.Fatalf("avisos no pedido: %v", av)
	}
	textos := ""
	for _, a := range av {
		textos += a.(map[string]any)["origem"].(string) + ":" + a.(map[string]any)["texto"].(string) + "|"
	}
	if !strings.Contains(textos, "cliente:Cliente com pendência") || !strings.Contains(textos, "item:Produto descontinuado") {
		t.Fatalf("textos: %s", textos)
	}
	r = c.do("GET", "/v1/orcamentos/"+o1["id"].(string), nil)
	expect(t, r, 200)
	if len(r.M()["avisos_cadastro"].([]any)) != 2 {
		t.Fatalf("o orçamento antigo também mostra: %v", r.M()["avisos_cadastro"])
	}

	// duplicado: mesmo cliente, mesmos produtos e quantidades, ainda rascunho
	r = c.do("POST", "/v1/orcamentos", body("1"))
	expect(t, r, 201)
	if d, _ := r.M()["aviso_duplicado"].(string); !strings.Contains(d, "nº") {
		t.Fatalf("alerta de duplicado: %v", r.M()["aviso_duplicado"])
	}
	r = c.do("POST", "/v1/orcamentos", body("2")) // quantidade diferente: não é duplicado
	expect(t, r, 201)
	if d, _ := r.M()["aviso_duplicado"].(string); d != "" {
		t.Fatalf("quantidade diferente não duplica: %v", d)
	}
	// aviso removido (texto vazio)
	expect(t, c.do("PUT", "/v1/produtos/"+x.arroz, produto(b, "Arroz 5 kg", map[string]any{"aviso_venda": ""})), 200)
	r = c.do("POST", "/v1/vendas", body("1"))
	expect(t, r, 201)
	if len(r.M()["avisos_cadastro"].([]any)) != 1 {
		t.Fatalf("só o do cliente: %v", r.M()["avisos_cadastro"])
	}
}

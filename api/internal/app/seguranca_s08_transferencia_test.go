package app_test

import (
	"strings"
	"testing"
)

// S-08: o valor da transferência vem do custo do catálogo; só quem tem relatorios.custos.ver vê. Compras, ajustes e
// importação de XML seguem mostrando o valor digitado ou negociado.
func TestS08TransferenciaOcultaCusto(t *testing.T) {
	h := setup(t)
	dono, _ := h.empresa("Transferência S08")
	b := carregarBase(t, dono)
	r := dono.do("POST", "/v1/produtos", produto(b, "Produto de transferência", map[string]any{"lojas": []map[string]string{{"loja_id": b.loja, "atual": "10"}}}))
	expect(t, r, 201)
	item := r.M()["id"].(string)
	r = dono.do("POST", "/v1/lojas", map[string]any{"nome": "Filial S08"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)

	conferir := func(onde string, m map[string]any, visivel bool) {
		t.Helper()
		total, _ := m["total"].(string)
		if (total == "24.00") != visivel || (!visivel && total != "") {
			t.Fatalf("%s: total = %q, visível = %t", onde, total, visivel)
		}
		if itens, ok := m["itens"].([]any); ok {
			for _, i := range itens {
				l := i.(map[string]any)
				custo, subtotal := l["custo_unit"], l["subtotal"]
				if visivel && (custo != "12.00" || subtotal != "24.00") {
					t.Fatalf("%s: linha sem o valor: %v", onde, l)
				}
				if !visivel && (custo != "" || subtotal != "") {
					t.Fatalf("%s: linha vazou o custo: %v", onde, l)
				}
			}
		}
	}

	r = dono.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": b.loja, "loja_destino_id": filial, "itens": []map[string]any{{"item_id": item, "quantidade": "2"}}})
	expect(t, r, 201)
	conferir("dono criou", r.M(), true)
	id := r.M()["id"].(string)

	base := []string{"estoque.transferencias.ver", "estoque.transferencias.criar", "itens.produtos.ver"}
	lojas := []string{b.loja, filial}
	semCusto := usuarioComLojas(t, h, dono, "Transferidor", base, lojas)
	editor := usuarioComLojas(t, h, dono, "Editor de produtos", append([]string{"itens.produtos.editar"}, base...), lojas)
	comCusto := usuarioComLojas(t, h, dono, "Transferidor com custo", append([]string{"relatorios.custos.ver"}, base...), lojas)
	for nome, c := range map[string]*client{"sem custo": semCusto, "editor": editor, "com custo": comCusto} {
		visivel := nome == "com custo"
		r := c.do("GET", "/v1/transferencias/"+id, nil)
		expect(t, r, 200)
		conferir(nome+": detalhe", r.M(), visivel)
		r = c.do("GET", "/v1/transferencias", nil)
		expect(t, r, 200)
		itens := r.M()["items"].([]any)
		if len(itens) == 0 {
			t.Fatalf("%s: lista vazia", nome)
		}
		for _, t1 := range itens {
			conferir(nome+": lista", t1.(map[string]any), visivel)
		}
		r = c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": b.loja, "loja_destino_id": filial, "itens": []map[string]any{{"item_id": item, "quantidade": "2"}}})
		expect(t, r, 201)
		conferir(nome+": criar", r.M(), visivel)
		if !visivel && strings.Contains(string(r.Body), "12.00") {
			t.Fatalf("%s: custo no corpo: %s", nome, r.Body)
		}
	}
}

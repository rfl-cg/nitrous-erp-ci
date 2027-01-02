package app_test

import (
	"strings"
	"testing"
)

// S-08: o ajuste de estoque guarda o custo (digitado ou, se vazio, o do catálogo) para valorizar o estoque, mas só quem
// tem relatorios.custos.ver vê custo unitário, subtotal e total, em criar, detalhe, lista e zerar.
func TestS08AjusteOcultaCusto(t *testing.T) {
	h := setup(t)
	dono, _ := h.empresa("Ajuste S08")
	b := carregarBase(t, dono)
	r := dono.do("POST", "/v1/produtos", produto(b, "Produto de ajuste", map[string]any{"lojas": []map[string]string{{"loja_id": b.loja, "atual": "10"}}}))
	expect(t, r, 201)
	item := r.M()["id"].(string)

	conferir := func(onde string, m map[string]any, visivel bool) {
		t.Helper()
		total, _ := m["total"].(string)
		if visivel != (total != "" && total != "0.00") || (!visivel && total != "") {
			t.Fatalf("%s: total = %q, visível = %t", onde, total, visivel)
		}
		if itens, ok := m["itens"].([]any); ok {
			for _, i := range itens {
				l := i.(map[string]any)
				custo, subtotal := l["custo_unit"], l["subtotal"]
				if visivel && (custo == "" || custo == nil || subtotal == "" || subtotal == nil) {
					t.Fatalf("%s: linha sem o valor: %v", onde, l)
				}
				if !visivel && (custo != "" || subtotal != "") {
					t.Fatalf("%s: linha vazou o custo: %v", onde, l)
				}
			}
		}
	}
	nova := func() map[string]any {
		return map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": item, "quantidade": "2"}}}
	}

	r = dono.do("POST", "/v1/ajustes-estoque", nova())
	expect(t, r, 201)
	conferir("dono criou", r.M(), true)
	if r.M()["total"] != "24.00" {
		t.Fatalf("dono: total = %v, esperava 24.00", r.M()["total"])
	}
	id := r.M()["id"].(string)

	base := []string{"estoque.ajustes.ver", "estoque.ajustes.criar", "estoque.ajustes.zerar", "itens.produtos.ver"}
	semCusto := usuarioComLojas(t, h, dono, "Ajustador", base, []string{b.loja})
	editor := usuarioComLojas(t, h, dono, "Editor de produtos", append([]string{"itens.produtos.editar"}, base...), []string{b.loja})
	comCusto := usuarioComLojas(t, h, dono, "Ajustador com custo", append([]string{"relatorios.custos.ver"}, base...), []string{b.loja})
	for nome, c := range map[string]*client{"sem custo": semCusto, "editor": editor, "com custo": comCusto} {
		visivel := nome == "com custo"
		r := c.do("GET", "/v1/ajustes-estoque/"+id, nil)
		expect(t, r, 200)
		conferir(nome+": detalhe", r.M(), visivel)
		r = c.do("GET", "/v1/ajustes-estoque", nil)
		expect(t, r, 200)
		itens := r.M()["items"].([]any)
		if len(itens) == 0 {
			t.Fatalf("%s: lista vazia", nome)
		}
		for _, a := range itens {
			conferir(nome+": lista", a.(map[string]any), visivel)
		}
		// custo vazio (catálogo) e custo digitado: ambos ficam ocultos a quem não vê custo
		r = c.do("POST", "/v1/ajustes-estoque", nova())
		expect(t, r, 201)
		conferir(nome+": criar", r.M(), visivel)
		digitado := nova()
		digitado["itens"] = []map[string]any{{"item_id": item, "quantidade": "1", "custo_unit": "7"}}
		r = c.do("POST", "/v1/ajustes-estoque", digitado)
		expect(t, r, 201)
		conferir(nome+": criar com custo digitado", r.M(), visivel)
		if !visivel && (strings.Contains(string(r.Body), `"12.00`) || strings.Contains(string(r.Body), `"7.00`)) {
			t.Fatalf("%s: custo no corpo: %s", nome, r.Body)
		}
		r = c.do("POST", "/v1/ajustes-estoque/zerar", map[string]any{})
		expect(t, r, 201)
		conferir(nome+": zerar", r.M(), visivel)
		if !visivel && strings.Contains(string(r.Body), `"12.00`) {
			t.Fatalf("%s: zerar vazou custo: %s", nome, r.Body)
		}
		// repõe saldo para o próximo usuário zerar
		expect(t, dono.do("POST", "/v1/ajustes-estoque", nova()), 201)
	}
}

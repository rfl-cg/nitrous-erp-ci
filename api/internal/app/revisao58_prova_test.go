package app_test

import "testing"

// Prova do furo antigo, só com HTTP e ajudantes que já existiam no lote 57: compra lançada e venda concretizada que mudam de
// fornecedor, itens ou cliente sem subir o valor não podem gravar sem nova aprovação.
func TestRevisao58ProvaFuroAntigo(t *testing.T) {
	for nome, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
		t.Run(nome, func(t *testing.T) {
			k := montar57L(t, "Prova58 "+nome, ativo)
			definirAlcada(t, k.c, "compra", "100,00", true, nil)
			id := k.compra(t)
			k.aprovar(t, "compra", id)
			expect(t, k.lancar(id), 200)
			m := k.al.compra(k.al.confirm, "20")
			m["fornecedor_id"] = fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")
			if r := k.c.do("PUT", "/v1/compras-produtos/"+id, m); r.Status != 409 {
				t.Errorf("FURO fornecedor: %d", r.Status)
			}
			itens := k.al.compra(k.al.confirm, "20")
			itens["itens"] = []map[string]any{{"item_id": k.al.prod, "quantidade": "10", "custo_unit": "20,00"}}
			if r := k.c.do("PUT", "/v1/compras-produtos/"+id, itens); r.Status != 409 {
				t.Errorf("FURO itens: %d", r.Status)
			}

			x := montarVendas(t, k.c)
			expect(t, k.c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "70,00", "ativo": true}), 200)
			r := k.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Outro Cliente", "email": "outro58@nitrous.test"})
			expect(t, r, 201)
			outro := r.M()["id"].(string)
			venda := func(cliente, situacao string) map[string]any {
				return map[string]any{"cliente_id": cliente, "data": "2026-11-08", "situacao_id": x.sitVen[situacao],
					"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "5", "valor_unit": "15,60"}},
					"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "78,00", "forma_id": x.formaDinheiro}}}
			}
			r = k.c.do("POST", "/v1/vendas", venda(x.cliente, "Em aberto"))
			expect(t, r, 201)
			v := r.M()["id"].(string)
			k.aprovar(t, "venda", v)
			expect(t, k.c.do("PUT", "/v1/vendas/"+v+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
			if r := k.c.do("PUT", "/v1/vendas/"+v, venda(outro, "Concretizada")); r.Status != 409 {
				t.Errorf("FURO cliente: %d", r.Status)
			}
		})
	}
}

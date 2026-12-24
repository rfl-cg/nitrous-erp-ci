package app_test

import "testing"

// Sonda temporária: não vai para o branch.
func TestSonda57Producao(t *testing.T) {
	for _, modo := range []string{`{}`, `{"compras":"ativo"}`} {
		for _, junto := range []bool{false, true} {
			k := montar57(t, "Sonda57 "+modo+map[bool]string{true: "j", false: "s"}[junto], perms56Compra)
			k.modo(t, modo)
			definirAlcada(t, k.admin, "compra", "100,00", true, nil)
			id := k.compraAberta(t, k.a.c, "20")
			k.aprovado(t, "compra", id)
			outro := fornecedor(t, k.admin, "11444777000161", "Outro Fornecedor")
			corpo := k.al.compra(k.al.emAberto, "20")
			corpo["fornecedor_id"] = outro
			corpo["itens"] = []map[string]any{{"item_id": k.al.prod, "quantidade": "1", "custo_unit": "199,00"}}
			if junto {
				corpo["situacao_id"] = k.al.confirm
				r := k.a.c.do("PUT", "/v1/compras-produtos/"+id, corpo)
				t.Logf("SONDA modo=%s trocar e lançar juntos => %d", modo, r.Status)
				continue
			}
			expect(t, k.a.c.do("PUT", "/v1/compras-produtos/"+id, corpo), 200)
			t.Logf("SONDA modo=%s trocar e depois lançar => %d", modo, k.lancar(k.a.c, id).Status)
		}
		k := montar57(t, "Sonda57 receb "+modo, perms56Compra)
		k.modo(t, modo)
		definirAlcada(t, k.admin, "compra", "100,00", true, nil)
		id := k.compraAberta(t, k.a.c, "20")
		k.aprovado(t, "compra", id)
		um := k.a.c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"itens": []map[string]any{{"ordem": 1, "quantidade": "5"}}})
		dois := k.a.c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true})
		t.Logf("SONDA modo=%s dois recebimentos => %d %d", modo, um.Status, dois.Status)
	}
}

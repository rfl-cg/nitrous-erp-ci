package app_test

import "testing"

// MCP-68: a tela de aprovação mostra o «antes» de quem grava dentro de um envelope e o que o pedido apaga ou reativa sem citar.
func TestMCPAprovacaoMostraCamposOmitidos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Omitidos")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Espumil")
	r := c.do("POST", "/v1/servicos", map[string]any{"nome": "Frete omitido", "valor_venda": "50", "lojas": []map[string]any{{"loja_id": b.loja}}})
	expect(t, r, 201)
	compra := map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-06",
		"itens": []map[string]any{{"item_id": r.M()["id"], "quantidade": "2", "custo_unit": "150"}}}
	criada := c.do("POST", "/v1/compras-servicos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-06",
		"itens": compra["itens"], "frete": "12", "observacoes": "Entregar cedo"})
	expect(t, criada, 201)
	centro := c.do("POST", "/v1/centros-custo", map[string]any{"nome": "Centro parado", "ativo": false})
	expect(t, centro, 201)

	regrasMCP(t, c, true, map[string]string{"estoque": "pedir", "vendas_compras": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente omitidos")
	detalhes := func(pedido string) map[string][2]string {
		t.Helper()
		var p struct {
			Detalhes []struct{ Campo, Antes, Depois string }
		}
		c.do("GET", "/v1/aprovacoes-mcp/"+pedido, nil).JSON(&p)
		out := map[string][2]string{}
		for _, d := range p.Detalhes {
			out[d.Campo] = [2]string{d.Antes, d.Depois}
		}
		return out
	}

	compra["itens"] = []map[string]any{{"item_id": r.M()["id"], "quantidade": "3", "custo_unit": "150"}}
	d := detalhes(pendenteDe(t, ag.chama("atualizar_compra", map[string]any{"tipo": "servico", "id": criada.M()["id"], "compra": compra})))
	if q := d["Compra › itens[1] › quantidade"]; q[0] == "" || q[0] == "—" {
		t.Errorf("o «antes» de dentro do envelope não veio: %v", d)
	}
	if o := d["Compra › observacoes"]; o != [2]string{"Entregar cedo", "(vazio)"} {
		t.Errorf("observação omitida: %v em %v", o, d)
	}
	if f := d["Compra › frete"]; f[0] == "" || f[1] != "(vazio)" {
		t.Errorf("frete omitido: %v em %v", f, d)
	}
	for _, campo := range []string{"Compra › fornecedor id", "Compra › data emissao", "Compra › numero", "Compra › total"} {
		if v, ok := d[campo]; ok {
			t.Errorf("%s não muda e apareceu: %v", campo, v)
		}
	}

	// ferramenta salvar_ sem ver_: o estado vem da lista, e o «ativo» omitido reativa
	d = detalhes(pendenteDe(t, ag.chama("salvar_centro_custo", map[string]any{"id": centro.M()["id"], "nome": "Centro renomeado"})))
	if d["Nome"] != [2]string{"Centro parado", "Centro renomeado"} || d["Ativo"] != [2]string{"não", "sim"} {
		t.Errorf("centro de custo: %v", d)
	}
}

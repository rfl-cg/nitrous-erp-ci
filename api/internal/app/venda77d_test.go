package app_test

import "testing"

// Revisão do VENDA-77 (ficha no computador): limite cadastrado zero só vale como limite para quem tem a política de venda ativa que o
// aplica; para os demais é «sem limite». O cadastro informa qual é o caso. Dados inventados.
func TestCadastroInformaQuandoOLimiteZeroVale(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Limite Zero Na Ficha")
	x := montarVendas(t, c)
	execSys(t, h, `UPDATE pessoas SET limite_credito = 0 WHERE id = $1`, x.cliente)
	g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Venda Com Teto", "permissoes": []string{"cadastros.clientes.ver", "vendas.vendas.criar"}})
	expect(t, g, 201)
	grupo := g.M()["id"].(string)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vera Teto", "email": "vera.teto@nitrous.test", "lojas": []string{x.b.loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": grupo, "senha": "vendedor-123"}}), 201)
	vendedor := login(t, h, "vera.teto@nitrous.test", "vendedor-123")
	expect(t, limites8(c, "grupo", grupo, linha8("credito.exceder_limite_valor", "valor", "0", "")), 200)

	vale := func(quem *client) bool {
		t.Helper()
		r := quem.do("GET", "/v1/clientes/"+x.cliente, nil)
		expect(t, r, 200)
		v, _ := r.M()["limite_zero_vale"].(bool)
		return v
	}
	if vale(vendedor) {
		t.Fatal("sem a política ativa, limite zero é «sem limite»")
	}
	execSys(t, h, `UPDATE acesso_config SET modo = '{"vendas":"ativo"}'::jsonb WHERE tenant_id = (SELECT tenant_id FROM pessoas WHERE id = $1)`, x.cliente)
	if !vale(vendedor) {
		t.Fatal("com a política ativa, o limite zero vale")
	}
	execSys(t, h, `UPDATE pessoas SET limite_credito = NULL WHERE id = $1`, x.cliente)
	if vale(vendedor) {
		t.Fatal("limite em branco nunca é limite zero")
	}
}

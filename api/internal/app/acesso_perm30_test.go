package app_test

import "testing"

// PERM-30 (§23.1): a chave de API tem IPs próprios; o agente lê os limites de quem o conectou e o texto das escritas lembra o limite.
func TestAcessoPERM30ChaveComIPsProprios(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Perm30 IPs")
	expect(t, c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Lixo", "escopos": []string{"mcp:read"}, "ips": []string{"não é ip"}}), 422)

	r := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Fora", "escopos": []string{"mcp:read"}, "ips": []string{"10.9.9.9"}})
	expect(t, r, 201)
	if _, err := mcpSession(t, h, r.M()["chave"].(string)); err == nil {
		t.Fatal("a chave restrita a outro IP deveria ser recusada")
	}
	r = c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Dentro", "escopos": []string{"mcp:read"}, "ips": []string{"127.0.0.1", "::1"}})
	expect(t, r, 201)
	s, err := mcpSession(t, h, r.M()["chave"].(string))
	if err != nil {
		t.Fatalf("a chave com o IP da origem deveria entrar: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	r = c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Livre", "escopos": []string{"mcp:read"}})
	expect(t, r, 201)
	if l, _ := r.M()["ips"].([]any); len(l) != 0 {
		t.Fatalf("sem lista, qualquer IP: %v", r.M()["ips"])
	}
	var chaves []map[string]any
	c.do("GET", "/v1/chaves-api", nil).JSON(&chaves)
	com := 0
	for _, k := range chaves {
		if l, _ := k["ips"].([]any); len(l) > 0 {
			com++
		}
	}
	if com != 2 {
		t.Fatalf("a listagem deveria trazer os IPs de duas chaves: %v", chaves)
	}

	got, err := chamarMCP(s, "meus_limites", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := got.(map[string]any); m["linhas"] == nil {
		t.Fatalf("meus_limites sem linhas: %v", got)
	}
}

func TestAcessoPERM30PedidoAprovadoPorOutraPessoaGrava(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Perm30 Aprova")
	aprov, _ := usuarioNoGrupo(t, h, c, "Aprovador30", perfilAprovador)
	regrasMCP(t, c, true, map[string]string{"cadastros": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente30")
	id := pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Perm30"}))
	aprovarPedidoMCP(t, aprov, id)
	if totalClientes(t, c, "Perm30") != 1 {
		t.Fatal("o pedido aprovado deveria gravar o cliente")
	}
}

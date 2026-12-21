package app_test

import "testing"

// As três leituras de segurança do MCP (PERM-26 e PERM-27) chamam o mesmo service do HTTP e exigem config.seguranca.
func TestAcessoMCPTrilhaEEmergencias(t *testing.T) {
	x := novoP22(t, "MCP trilha")
	adm := x.h.sessaoMCP(t, x.admin)

	got, err := chamarMCP(adm, "listar_trilha_acesso", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if m, ok := got.(map[string]any); !ok || m["items"] == nil && m["itens"] == nil {
		t.Fatalf("listar_trilha_acesso: %v", got)
	}
	got, err = chamarMCP(adm, "verificar_trilha_acesso", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if m, ok := got.(map[string]any); !ok || m["integro"] != true {
		t.Fatalf("verificar_trilha_acesso: a cadeia recém-criada deveria estar íntegra: %v", got)
	}
	got, err = chamarMCP(adm, "listar_emergencias", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if want := jsonHTTP(t, x.admin, "/v1/acesso/emergencia"); !jsonIgual8(got, want) {
		t.Fatalf("listar_emergencias difere do HTTP:\nmcp:  %v\nhttp: %v", got, want)
	}

	// quem não tem a permissão de segurança não lê nenhuma das três
	semPerm, _ := x.pessoa(t, "Sem Seguranca", []string{"vendas.vendas.ver"})
	vendedor := x.h.sessaoMCP(t, semPerm)
	for _, nome := range []string{"listar_trilha_acesso", "verificar_trilha_acesso", "listar_emergencias"} {
		if _, err := chamarMCP(vendedor, nome, map[string]any{}); err == nil {
			t.Errorf("%s: quem não tem config.seguranca não deveria ler", nome)
		}
	}
}

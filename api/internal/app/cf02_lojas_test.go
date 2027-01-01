package app_test

import (
	"context"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"testing"
)

func TestCF02Lojas(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("CF02")
	r := a.do("GET", "/v1/auth/me", nil)
	id := r.M()["loja_atual"].(map[string]any)["id"].(string)
	expect(t, a.do("PUT", "/v1/lojas/"+id, map[string]any{"nome": "Matriz", "ativo": false}), 409)
	r = a.do("POST", "/v1/lojas", map[string]any{"nome": "Filial"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	expect(t, a.do("PUT", "/v1/lojas/"+filial, map[string]any{"nome": "Filial editada", "cnpj": "11222333000181"}), 200)
	// Um usuário com acesso só à filial não pode ficar sem loja ativa.
	usuarioComLojas(t, h, a, "Filial CF02", []string{"config.lojas"}, []string{filial})
	expect(t, a.do("PUT", "/v1/lojas/"+filial, map[string]any{"nome": "Filial", "ativo": false}), 409)
	// A matriz pode ser inativada porque o administrador também acessa a filial, mas não pela sessão que está nela.
	expect(t, a.do("PUT", "/v1/lojas/"+id, map[string]any{"nome": "Matriz", "ativo": false}), 409)
	l := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, l, 200)
	t2 := h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": l.M()["refresh_token"], "loja_id": filial})
	expect(t, t2, 200)
	naFilial := &client{h: h, token: t2.M()["access_token"].(string)}
	expect(t, naFilial.do("PUT", "/v1/lojas/"+id, map[string]any{"nome": "Matriz", "ativo": false}), 200)
	var lojas []map[string]any
	a.do("GET", "/v1/lojas", nil).JSON(&lojas)
	if len(lojas) != 1 || lojas[0]["id"] != filial {
		t.Fatalf("seletor contém inativas: %v", lojas)
	}
	a.do("GET", "/v1/lojas/gestao", nil).JSON(&lojas)
	if len(lojas) != 2 {
		t.Fatalf("gestão perdeu histórico: %v", lojas)
	}
	expect(t, naFilial.do("PUT", "/v1/lojas/"+id, map[string]any{"nome": "Matriz", "ativo": true}), 200)
	outro, _ := h.empresa("CF02 outra")
	expect(t, outro.do("PUT", "/v1/lojas/"+id, map[string]any{"nome": "Invasão"}), 404)
	restrito := usuarioComLojas(t, h, a, "Restrito CF02", []string{"config.lojas"}, []string{filial})
	expect(t, restrito.do("PUT", "/v1/lojas/"+id, map[string]any{"nome": "Sem acesso"}), 403)
	restrito.do("GET", "/v1/lojas/gestao", nil).JSON(&lojas)
	if len(lojas) != 1 {
		t.Fatalf("gestão vazou lojas: %v", lojas)
	}
	expect(t, a.do("PUT", "/v1/lojas/"+id, map[string]any{"nome": " "}), 422)
	expect(t, a.do("PUT", "/v1/lojas/"+id, map[string]any{"nome": "Matriz", "cnpj": "123"}), 422)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO fiscal_lojas (tenant_id,loja_id,bairro) SELECT tenant_id,id,'Centro' FROM lojas WHERE id=$1 ON CONFLICT (loja_id) DO UPDATE SET bairro='Centro'`, id); err != nil {
		t.Fatal(err)
	}
	expect(t, a.do("PUT", "/v1/lojas/"+id, map[string]any{"nome": "Matriz fiscal", "cnpj": "11222333000181"}), 409)
	expect(t, a.do("PUT", "/v1/lojas/"+id, map[string]any{"nome": "Matriz fiscal"}), 200)
	sess := h.sessaoMCP(t, a, "mcp:read", "mcp:write")
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "atualizar_loja", Arguments: map[string]any{"id": id, "nome": "Matriz MCP"}})
	if err != nil || res.IsError {
		t.Fatalf("MCP atualizar: %v %v", textoMCP(res), err)
	}
	res, err = sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_lojas_gestao", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("MCP listar: %v %v", res, err)
	}

}

package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/httpapi"
)

// naTela é o cliente HTTP que manda, como o app, a loja em que a tela foi aberta.
func naTela(c *client, loja, method, path string, body any) resp {
	c.h.t.Helper()
	var corpo string
	if body != nil {
		corpo = jsonTexto(body)
	}
	req, err := http.NewRequest(method, c.h.srv.URL+path, strings.NewReader(corpo))
	if err != nil {
		c.h.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("X-Nitrous-Loja", loja)
	return c.send(req)
}

// TROCA-LOJA-63: a tela aberta numa loja não grava em outra. Sem o cabeçalho nada muda; cadastro da empresa não depende da loja.
func TestLojaDaTela(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("Loja Tela")
	matriz := a.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	r := a.do("POST", "/v1/lojas", map[string]any{"nome": "Filial"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	l := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, l, 200)
	r = h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": l.M()["refresh_token"], "loja_id": filial})
	expect(t, r, 200)
	naFilial := &client{h: h, token: r.M()["access_token"].(string)}

	r = a.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente da Tela"})
	expect(t, r, 201)
	cliente := r.M()["id"].(string)
	r = a.do("POST", "/v1/servicos", map[string]any{"nome": "Serviço da tela", "custo": "1", "valor_venda": "100", "lojas": []map[string]any{{"loja_id": matriz}, {"loja_id": filial}}})
	expect(t, r, 201)
	orcamento := map[string]any{"cliente_id": cliente, "data": "2026-03-10", "itens": []map[string]any{{"item_id": r.M()["id"], "quantidade": "1"}}}
	quantos := func() (n int) {
		t.Helper()
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM pedidos`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// a sessão já está na filial e a tela é da matriz: 409 próprio, e nada é gravado
	r = naTela(naFilial, matriz, "POST", "/v1/orcamentos", orcamento)
	expect(t, r, 409)
	if tipo := r.M()["type"]; tipo != "/problemas/loja-mudou" {
		t.Fatalf("tipo do problema: %v", r.M())
	}
	if ct := r.Header.Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type: %s", ct)
	}
	// a numeração é de cada loja, apesar de morar nos ajustes
	expect(t, naTela(naFilial, matriz, "PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "loja"}), 409)
	// isolamento: a loja de outra empresa (ou lixo) também não passa, e não grava em nenhuma
	outra, _ := h.empresa("Loja Tela B")
	lojaB := outra.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	expect(t, naTela(a, lojaB, "POST", "/v1/orcamentos", orcamento), 409)
	expect(t, naTela(a, "nao-e-uma-loja", "POST", "/v1/orcamentos", orcamento), 409)
	if n := quantos(); n != 0 {
		t.Fatalf("gravou %d pedidos apesar do 409", n)
	}

	// cadastro da empresa e leitura não dependem da loja da tela
	expect(t, naTela(naFilial, matriz, "POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Outro cliente"}), 201)
	expect(t, naTela(naFilial, matriz, "GET", "/v1/orcamentos", nil), 200)

	// a tela da loja da sessão grava; sem o cabeçalho (chave, integração, aba antiga) também
	expect(t, naTela(naFilial, filial, "POST", "/v1/orcamentos", orcamento), 201)
	expect(t, naTela(a, matriz, "POST", "/v1/orcamentos", orcamento), 201)
	expect(t, naFilial.do("POST", "/v1/orcamentos", orcamento), 201)
	var naLoja int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM pedidos WHERE loja_id = $1`, filial).Scan(&naLoja); err != nil {
		t.Fatal(err)
	}
	if naLoja != 2 {
		t.Fatalf("pedidos na filial: %d", naLoja)
	}

	// MCP: a gravação por loja diz a loja num recurso embutido; o texto continua sendo só o JSON da resposta. Leitura e cadastro não mudam.
	s := h.sessaoMCP(t, a, "mcp:read", "mcp:write")
	chama := func(nome string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %v", nome, textoMCP(res), err)
		}
		return res
	}
	res := chama("criar_orcamento", orcamento)
	if len(res.Content) != 2 || !json.Valid([]byte(textoMCP(res))) {
		t.Fatalf("conteúdo: %v", textoMCP(res))
	}
	linha := res.Content[1].(*mcp.EmbeddedResource).Resource.Text
	if !strings.Contains(linha, "Loja desta sessão: ") || !strings.Contains(linha, matriz) {
		t.Fatalf("linha da loja: %q", linha)
	}
	for nome, args := range map[string]map[string]any{
		"listar_lojas_gestao": {},
		"criar_cliente":       {"tipo_pessoa": "PF", "nome": "Cliente do agente"},
	} {
		if res := chama(nome, args); len(res.Content) != 1 {
			t.Fatalf("%s não devia falar da loja: %v", nome, textoMCP(res))
		}
	}
}

// TROCA-LOJA-63: cada rota dispensada por só ler existe de verdade como POST; erro de grafia deixaria a tela recusada sem ninguém ver.
func TestLojaDaTelaSoLeituraExiste(t *testing.T) {
	h := setup(t)
	r := h.anon().do("GET", "/v1/openapi.json", nil)
	expect(t, r, 200)
	rotas, _ := r.M()["paths"].(map[string]any)
	for p := range httpapi.SoLeitura {
		if rota, _ := rotas[p].(map[string]any); rota["post"] == nil {
			t.Errorf("%s não é um POST da API", p)
		}
	}
}

package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestCadastrosTetoDeTexto (SEG-33): nome e observações grandes demais são recusados na API (schema), no MCP e no service;
// o que está no teto (contado em caracteres, não em bytes) continua entrando.
func TestCadastrosTetoDeTexto(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Teto Texto")

	cliente := func(nome, obs string) map[string]any {
		return map[string]any{"tipo_pessoa": "PF", "nome": nome, "observacoes": obs}
	}
	r := c.do("POST", "/v1/clientes", cliente(strings.Repeat("a", 151), ""))
	expect(t, r, 422)
	r = c.do("POST", "/v1/clientes", cliente("Ana", strings.Repeat("o", 2001)))
	expect(t, r, 422)
	// 150 letras acentuadas são 300 bytes: o teto conta caracteres
	expect(t, c.do("POST", "/v1/clientes", cliente(strings.Repeat("é", 150), strings.Repeat("ó", 2000))), 201)

	// MCP: não passa pelo Huma; o erro vem do schema da ferramenta ou do service, e nada é gravado
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "criar_cliente", Arguments: cliente(strings.Repeat("b", 151), "")})
	if err == nil && (res == nil || !res.IsError) {
		t.Fatalf("criar_cliente com nome de 151 caracteres devia falhar: %s", textoMCP(res))
	}

	b := carregarBase(t, c)
	expect(t, c.do("POST", "/v1/produtos", produto(b, strings.Repeat("p", 151), nil)), 422)
	expect(t, c.do("POST", "/v1/produtos", produto(b, strings.Repeat("p", 150), nil)), 201)
}

// TestTetoCamposAninhados (SEG-35): endereço e contato de cadastro, variação e código de barras de produto passam no teto
// e são recusados um caractere acima.
func TestTetoCamposAninhados(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Teto Aninhados")

	cliente := func(end map[string]any, contato map[string]any) map[string]any {
		return map[string]any{"tipo_pessoa": "PF", "nome": "Ana", "enderecos": []map[string]any{end}, "contatos": []map[string]any{contato}}
	}
	end := func(campo string, n int) map[string]any {
		return map[string]any{campo: strings.Repeat("é", n)}
	}
	ok := map[string]any{"valor": "ana@nitrous.test"}
	for campo, teto := range map[string]int{"logradouro": 120, "bairro": 120, "cidade": 120, "complemento": 60, "numero": 20} {
		expect(t, c.do("POST", "/v1/clientes", cliente(end(campo, teto+1), ok)), 422)
		expect(t, c.do("POST", "/v1/clientes", cliente(end(campo, teto), ok)), 201)
	}
	for campo, teto := range map[string]int{"nome": 150, "observacao": 500} {
		expect(t, c.do("POST", "/v1/clientes", cliente(map[string]any{}, map[string]any{"valor": "1", campo: strings.Repeat("c", teto+1)})), 422)
		expect(t, c.do("POST", "/v1/clientes", cliente(map[string]any{}, map[string]any{"valor": "1", campo: strings.Repeat("c", teto)})), 201)
	}

	b := carregarBase(t, c)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Com GTIN longo", map[string]any{"codigo_barras": strings.Repeat("7", 61)})), 422)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Com variação longa", map[string]any{"possui_variacoes": true,
		"variacoes": []map[string]any{{"variacao": strings.Repeat("v", 61)}}})), 422)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Com variação no teto", map[string]any{"possui_variacoes": true,
		"variacoes": []map[string]any{{"variacao": strings.Repeat("v", 60)}}})), 201)
}

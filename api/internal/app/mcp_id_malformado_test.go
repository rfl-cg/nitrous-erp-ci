package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// DUP-97: o MCP recusa loja_id malformado em vez de cair na loja ativa (prévia da migração e ferramentas fiscais).
func TestMCPIdMalformado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP id malformado")
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()
	for _, ch := range []struct {
		ferramenta, campo string
		args              map[string]any
	}{
		{"previa_migracao_gestaoclick", "loja_id", map[string]any{"tipo": "saldos", "conteudo_csv": "Código;Estoque\n1;2\n", "loja_id": "loja-errada"}},
		{"previa_migracao_gestaoclick", "conta_bancaria_id", map[string]any{"tipo": "contas", "tipo_conta": "receber", "conteudo_csv": "x\n", "conta_bancaria_id": "123"}},
		{"obter_dados_empresa", "loja_id", map[string]any{"loja_id": "loja-errada"}},
		{"opcoes_fiscais", "loja_id", map[string]any{"loja_id": "loja-errada"}},
	} {
		campo := ch.campo
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: ch.ferramenta, Arguments: ch.args})
		if err != nil {
			t.Fatalf("%s: %v", ch.ferramenta, err)
		}
		if !res.IsError || len(res.Content) == 0 || !strings.Contains(textoMCP(res), campo+" inválido") {
			t.Fatalf("%s com %s malformado: quer erro «%s inválido», veio %+v", ch.ferramenta, campo, campo, res.Content)
		}
	}
	// Vazio segue como antes: a loja ativa.
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "opcoes_fiscais", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("opcoes_fiscais sem loja_id: %v %+v", err, res)
	}
}

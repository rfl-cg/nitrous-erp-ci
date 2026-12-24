package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
)

// MCP-71: a escrita que só roda aprovada recusa o argumento inválido no porteiro, com o motivo (antes a ferramenta respondia «exige
// aprovação humana» sem olhar os argumentos, ou o pedido nascia e só falhava na aprovação). Sem banco: o serviço de aprovação zerado
// quebra se a chamada chegar a ele.
func TestArgumentoInvalidoNaoAbrePedidoEDizOMotivo(t *testing.T) {
	b := construir(depsComTudo())
	b.guarda = nil // a loja da sessão também pede banco
	chama := func(ferramenta, args string) (texto string, seguiu bool) {
		p := authctx.Principal{Tipo: "chave_api", Perms: append([]string{"*"}, perms.Escopos["mcp:write"]...)}
		req := &mcp.CallToolRequest{
			Params: &mcp.CallToolParamsRaw{Name: ferramenta, Arguments: json.RawMessage(args)},
			Extra:  &mcp.RequestExtra{TokenInfo: &auth.TokenInfo{Extra: map[string]any{principalKey: p}}},
		}
		next := func(context.Context, string, mcp.Request) (mcp.Result, error) { return nil, nil }
		defer func() {
			if recover() != nil {
				texto = "chegou ao serviço de aprovação"
			}
		}()
		r, _ := b.interceptar(&aprovacaomcp.Service{})(next)(context.Background(), "tools/call", req)
		if r == nil {
			return "", true
		}
		return r.(*mcp.CallToolResult).Content[0].(*mcp.TextContent).Text, false
	}
	id, zero := uuid.NewString(), uuid.Nil.String()
	ids := make([]string, maxIDsAcaoEmMassa+1)
	for i := range ids {
		ids[i] = uuid.NewString()
	}
	muitos, _ := json.Marshal(map[string]any{"ids": ids})
	for _, c := range []struct{ ferramenta, args, motivo string }{
		{"agrupar_orcamentos", string(muitos), "200"},
		{"agrupar_orcamentos", `{"ids":["` + id + `","a"]}`, "id inválido"},
		{"agrupar_vendas", `{"ids":["` + id + `","` + id + `"]}`, "pelo menos 2"},
		{"excluir_pedidos", `{"etapa":"compra","ids":["` + id + `"]}`, "etapa"},
		{"excluir_meta_venda", `{"id":"a"}`, "id inválido"},
		{"excluir_meta_venda", `{"id":""}`, "id inválido"},
		{"cancelar_vale_compra", `{"id":"` + zero + `"}`, "id inválido"},
		{"criar_vale_compra", `{"cliente_id":"a","valor":"10,00"}`, "cliente_id inválido"},
		{"gerar_remessa_boleto", `{"forma_pagamento_id":"` + id + `","boleto_ids":["a"]}`, "boleto_ids inválido"},
	} {
		if texto, seguiu := chama(c.ferramenta, c.args); seguiu || !strings.Contains(texto, c.motivo) {
			t.Errorf("%s %.80s: esperava «%s» sem pedido, veio %q (seguiu para a ferramenta: %v)", c.ferramenta, c.args, c.motivo, texto, seguiu)
		}
	}
	// o opcional vazio continua valendo: o pedido segue
	if texto, _ := chama("criar_vale_compra", `{"cliente_id":"","valor":"10,00"}`); texto != "chegou ao serviço de aprovação" {
		t.Errorf("criar_vale_compra sem cliente deve abrir o pedido: %q", texto)
	}
}

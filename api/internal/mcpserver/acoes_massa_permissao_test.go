package mcpserver

import (
	"encoding/json"
	"slices"
	"testing"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/perms"
)

// SEG-54: a permissão do pedido das ações em massa segue a «acao» (e o «papel»), com o que o service de cada uma confere.
func TestPermissaoDoPedidoDasAcoesEmMassa(t *testing.T) {
	casos := []struct{ nome, args, perm string }{
		{"acao_em_massa_produtos", `{"acao":"excluir"}`, "itens.produtos.excluir"},
		{"acao_em_massa_produtos", `{"acao":"ativar"}`, "itens.produtos.editar"},
		{"acao_em_massa_produtos", `{"acao":"inativar"}`, "itens.produtos.editar"},
		{"acao_em_massa_produtos", `{"acao":"trocar_grupo"}`, "itens.produtos.editar"},
		{"acao_em_massa_produtos", `{"acao":"ajustar"}`, "itens.produtos.editar"},
		{"acao_em_massa_servicos", `{"acao":"excluir"}`, "itens.servicos.excluir"},
		{"acao_em_massa_servicos", `{"acao":"inativar"}`, "itens.servicos.editar"},
		{"acao_em_massa_servicos", `{"acao":"trocar_grupo"}`, "itens.servicos.editar"},
		{"acao_em_massa_cadastros", `{"papel":"cliente","acao":"excluir"}`, "cadastros.clientes.excluir|cadastros.clientes.editar"},
		{"acao_em_massa_cadastros", `{"papel":"fornecedor","acao":"excluir"}`, "cadastros.fornecedores.excluir|cadastros.fornecedores.editar"},
		{"acao_em_massa_cadastros", `{"papel":"transportadora","acao":"excluir"}`, "cadastros.transportadoras.excluir|cadastros.transportadoras.editar"},
		{"acao_em_massa_cadastros", `{"papel":"cliente","acao":"trocar_vendedor"}`, "cadastros.clientes.editar"},
		{"acao_em_massa_cadastros", `{"papel":"fornecedor","acao":"ativar"}`, "cadastros.fornecedores.editar"},
		{"acao_em_massa_cadastros", `{"papel":"transportadora","acao":"inativar"}`, "cadastros.transportadoras.editar"},
	}
	for _, c := range casos {
		esc := escritaMCP{Escrita: catalogoEscritas[c.nome], risco: riscoPorArgs[c.nome], permissao: permissaoPorArgs[c.nome]}
		if got := esc.dosArgumentos(json.RawMessage(c.args)).PermissaoDoPedido; got != c.perm {
			t.Errorf("%s %s: permissão do pedido %q, esperava %q", c.nome, c.args, got, c.perm)
		}
	}
	// O «|editar» do excluir de cadastros só existe porque a chave de agente não tem como ter o «excluir»: se o escopo passar a levá-lo, tire a
	// alternativa de permEmMassaCadastros.
	for _, p := range cadastros.Papeis {
		if perm := cadastros.PermAcaoEmMassa(p, "excluir"); slices.Contains(perms.Escopos["mcp:write"], perm) {
			t.Errorf("%s entrou no mcp:write: o pedido de excluir deve exigir só ela (permEmMassaCadastros)", perm)
		}
	}
}

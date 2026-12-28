package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/buscaglobal"
	"nitrous/api/internal/platform/acesso"
)

// BuscaGeralIn é o pedido da busca geral.
type BuscaGeralIn struct {
	Busca string `json:"busca" jsonschema:"texto, número ou código a buscar (até 200 caracteres)"`
}

// registrarBuscaGeral (motor-63): a mesma busca geral da API. O perfil de IA da pessoa também vale grupo a grupo: o que o módulo não
// libera fica de fora, como nas ferramentas de cada lista.
func registrarBuscaGeral(b *builder, s *buscaglobal.Service) {
	b.em(acesso.IACadastros)
	def(b, &mcp.Tool{Name: "busca_geral", Description: "Busca simultaneamente em clientes, fornecedores, produtos, serviços, vendas, orçamentos, compras, contas a receber e a pagar, notas fiscais, notas de serviço e funcionários. Até 5 resultados por grupo, o mais semelhante primeiro (número ou código exato, início, trecho, semelhante: erro de digitação; em produtos, serviços, clientes e fornecedores também o som). São retornados apenas os grupos que o usuário pode ver; documentos são os da loja atual. Não salva nada.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in BuscaGeralIn) (buscaglobal.ResultadoBuscaGlobal, error) {
			return s.Buscar(ctx, in.Busca, func(m acesso.ModuloIA) bool { return acesso.ExigirModuloIA(ctx, m) == nil })
		}, exigeAcao(buscaglobal.Permissoes()))
}

package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/buscaglobal"
	"nitrous/api/internal/platform/acesso"
)

// BuscaGeralIn é o pedido da busca geral.
type BuscaGeralIn struct {
	Busca string `json:"busca" jsonschema:"texto, número ou código a procurar (até 200 letras)"`
}

// registrarBuscaGeral (motor-63): a mesma busca geral da API. O perfil de IA da pessoa também vale grupo a grupo: o que o módulo não
// libera fica de fora, como nas ferramentas de cada lista.
func registrarBuscaGeral(b *builder, s *buscaglobal.Service) {
	b.em(acesso.IACadastros)
	def(b, &mcp.Tool{Name: "busca_geral", Description: "Procura de uma vez em clientes, fornecedores, produtos, serviços, vendas, orçamentos, compras, contas a receber e a pagar, notas fiscais, notas de serviço e funcionários. Até 5 achados por grupo, o mais parecido primeiro (número ou código exato, começo, trecho, parecido: erro de digitação; em produtos, serviços, clientes e fornecedores também o som). Só vêm os grupos que a pessoa pode ver; documentos são os da loja atual. Não grava.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in BuscaGeralIn) (buscaglobal.ResultadoBuscaGlobal, error) {
			return s.Buscar(ctx, in.Busca, func(m acesso.ModuloIA) bool { return acesso.ExigirModuloIA(ctx, m) == nil })
		}, exigeAcao(buscaglobal.Permissoes()))
}

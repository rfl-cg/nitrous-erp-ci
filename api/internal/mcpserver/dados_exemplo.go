package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/dadosexemplo"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

// DEMO-01: dados de exemplo. As duas ferramentas chamam o mesmo service das rotas /dados-exemplo. Carregar mexe em muitos registros de
// uma vez: fica sempre com aprovação de uma pessoa (escritas.go). Remover não tem ferramenta: apagar cadastros não é do escopo do agente.
func addDadosExemplo(b *builder, d Deps) {
	b.em(acesso.IASistema)
	def(b, &mcp.Tool{Name: "status_dados_exemplo", Description: "Mostra os dados de exemplo da empresa: quantos clientes, fornecedores, produtos, vendas e contas de exemplo existem agora, o que uma carga completa cria, quando foi carregada e se a empresa está no período de teste. Exige config.dados_exemplo.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (dadosexemplo.StatusDadosExemplo, error) {
			return d.DadosExemplo.Status(ctx)
		})
	def(b, &mcp.Tool{Name: "carregar_dados_exemplo", Description: "Carrega os dados de exemplo para a pessoa conhecer o Nitrous: 20 produtos, 10 clientes, 2 fornecedores, 14 vendas e 6 contas dos últimos 30 dias, tudo marcado como exemplo, criado pelos mesmos fluxos das telas (estoque, numeração e fechamento valem). Não emite nota fiscal nem manda mensagem. Carregar de novo não duplica. Sempre com aprovação de uma pessoa. Exige config.dados_exemplo (ou config.empresa) e criar em cada módulo.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}},
		func(ctx context.Context, _ struct{}) (dadosexemplo.ResultadoCargaExemplo, error) {
			return d.DadosExemplo.Carregar(ctx)
		})
}

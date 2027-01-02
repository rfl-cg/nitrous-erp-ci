package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/emailconfig"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/platform/acesso"
)

// MCP-31 e CON-09: leituras de configuração (só leitura, escopo mcp:read), chamando os mesmos services das rotas HTTP.
//
// Ficam de propósito SEM ferramenta, e o motivo de cada uma está em mcpparidade/dominios_test.go (operacaoForaDoMCPConfig):
//   - definir-fechamento-periodo, abrir-excecao-fechamento e revogar-excecao-fechamento: o fechamento.soSessaoHumana recusa
//     chave de API e OAuth; o agente não se dá exceção nem reabre o próprio período.
//   - salvar-config-emails e testar-config-emails: trocam o servidor SMTP (host, usuário e senha) por onde sai o e-mail da empresa, e a
//     senha é segredo que nunca passa por agente. Quem lê vê só o estado (obter_config_emails), sem a senha.
//   - escolher-transporte-emails e testar-transporte-emails: decidem por qual conta sai o e-mail da empresa e mandam e-mail de verdade.
func addConfiguracao(b *builder, d Deps) {
	b.em(acesso.IASistema)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	if d.Fechamento != nil {
		def(b, &mcp.Tool{Name: "consultar_fechamento_periodo", Description: "Até quando cada área (vendas, compras, financeiro e estoque) está fechada: a data de bloqueio, quem definiu e quando, e as exceções abertas nos últimos 30 dias (usuários autorizados a lançar no período fechado, até quando, o motivo e se está ativa). Use quando um lançamento for recusado com «Período fechado». Somente leitura; sem parâmetros. Exige a permissão config.fechamento.ver (incluída no escopo mcp:read) ou a de definir/liberar exceções.", Annotations: ro},
			func(ctx context.Context, _ struct{}) (fechamento.EstadoFechamento, error) {
				return d.Fechamento.Obter(ctx)
			}, emModulo(acesso.IAFinanceiro))
	}
	if d.EmailConfig != nil {
		def(b, &mcp.Tool{Name: "obter_config_emails", Description: "Meio de envio dos e-mails da empresa: o servidor do sistema ou o SMTP próprio (servidor, porta, segurança, usuário e remetente), com «tem_senha» que apenas informa se há senha armazenada. A senha nunca é retornada. Útil para investigar por que os avisos por e-mail não chegam. Somente leitura; sem parâmetros. Exige a permissão config.email.ver (incluída no escopo mcp:read) ou config.email. Com Gmail ou Outlook escolhido, este SMTP não é usado: veja obter_transporte_emails.", Annotations: ro},
			func(ctx context.Context, _ struct{}) (emailconfig.ConfigEmailEmpresa, error) {
				return d.EmailConfig.Obter(ctx)
			})
	}
	if d.EmailTransporte != nil {
		def(b, &mcp.Tool{Name: "obter_transporte_emails", Description: "Meio de envio dos e-mails da empresa: o servidor do sistema, o SMTP próprio, o Gmail ou o Outlook, e o estado das contas conectadas (endereço, conectada, com erro ou pedindo reconexão, motivo do último erro e último envio bem-sucedido). Use quando e-mails não estiverem sendo enviados pelo Gmail ou Outlook. Nenhum token é retornado. Somente leitura; sem parâmetros. Exige a permissão config.email.ver (incluída no escopo mcp:read) ou config.email.", Annotations: ro},
			func(ctx context.Context, _ struct{}) (emailconfig.TransporteEmailEstado, error) {
				return d.EmailTransporte.Obter(ctx)
			})
	}
}

package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acessolog"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/seguranca"
)

type ListarAlertasSegurancaIn struct {
	Tipo       string `json:"tipo,omitempty" jsonschema:"chave do tipo de alerta (login_forca_bruta, login_aparelho_novo, permissao_alterada, varredura_rotas...); vazio: todos"`
	Severidade string `json:"severidade,omitempty" jsonschema:"alta, media ou baixa"`
	De         string `json:"de,omitempty" jsonschema:"AAAA-MM-DD"`
	Ate        string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD"`
	Page       int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

// Entradas das ferramentas da trilha de acesso (PERM-27).
type ListarTrilhaAcessoIn struct {
	De         string `json:"de,omitempty" jsonschema:"AAAA-MM-DD (Brasília)"`
	Ate        string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD, inclusive"`
	Evento     string `json:"evento,omitempty" jsonschema:"ver, listar, revelar, exportar, imprimir, enviar, negado, aprovado, rejeitado, emergencia ou politica; vazio: todos"`
	UsuarioID  string `json:"usuario_id,omitempty" jsonschema:"apenas as linhas desta pessoa (id)"`
	Dominio    string `json:"dominio,omitempty" jsonschema:"código do domínio, como clientes ou financeiro.receber"`
	Emergencia bool   `json:"emergencia,omitempty" jsonschema:"apenas as linhas feitas em acesso de emergência"`
	Page       int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type ListarEmergenciasIn struct {
	Pendentes bool `json:"pendentes,omitempty" jsonschema:"apenas as encerradas que aguardam a revisão de outra pessoa"`
	Page      int  `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type VerificarTrilhaAcessoIn struct {
	De  string `json:"de,omitempty" jsonschema:"AAAA-MM-DD (Brasília); padrão 30 dias antes do fim"`
	Ate string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD, inclusive; padrão agora"`
}

type MeuHistoricoAcessoIn struct {
	De   string `json:"de,omitempty" jsonschema:"AAAA-MM-DD (Brasília)"`
	Ate  string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD, inclusive"`
	Page int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

// addSeguranca (S-09): agentes só leem os alertas; configurar quem recebe é da tela, para o agente não se autoalertar nem calar o aviso.
// A chave mcp:read não leva config.seguranca (SEG-17): a ferramenta só responde com sessão da pessoa (OAuth/tela) que tenha a permissão.
func addSeguranca(b *builder, d Deps) {
	b.em(acesso.IASistema)
	def(b, &mcp.Tool{Name: "listar_alertas_seguranca", Description: "Lista os alertas de segurança da empresa (tentativas com senha incorreta, administrador acessando de um novo aparelho, alteração de permissões, 2FA desativado, chave de API criada, varredura de rotas), mais recentes primeiro, mantidos por 90 dias. O IP é mascarado e nunca há senha ou token. Somente leitura. Exige a permissão de segurança da pessoa: chave de API somente de leitura (mcp:read) recebe 403; consulte na tela Configurações › Segurança.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarAlertasSegurancaIn) (seguranca.AlertasSegurancaPagina, error) {
			return d.Seguranca.Listar(ctx, seguranca.Filtro{Tipo: in.Tipo, Severidade: in.Severidade, De: in.De, Ate: in.Ate, Page: in.Page})
		})
	// PERM-27: a trilha de acesso. As leituras do auditor exigem config.seguranca; o histórico é só de quem conectou o agente. Mudar a retenção é da tela.
	def(b, &mcp.Tool{Name: "listar_trilha_acesso", Description: "Lista a trilha de acesso da empresa: leituras sensíveis, exportações, impressões, revelações de campo, recusas, decisões de aprovação, acessos de emergência e mudanças de política, mais recentes primeiro. Só ids, contagens e códigos (nunca o valor lido); o IP é mascarado. Somente leitura. Exige a permissão de segurança da pessoa.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarTrilhaAcessoIn) (acessolog.PaginaTrilha, error) {
			f := seguranca.FiltroTrilhaIn{De: in.De, Ate: in.Ate, Evento: in.Evento, Dominio: in.Dominio, Emergencia: in.Emergencia, Page: in.Page}
			if in.UsuarioID != "" {
				id, err := uid(in.UsuarioID, "usuario_id")
				if err != nil {
					return acessolog.PaginaTrilha{}, apperr.InvalidMsg("usuario_id precisa ser um id válido.")
				}
				f.UsuarioID = id
			}
			return d.Seguranca.ListarTrilha(ctx, f)
		})
	def(b, &mcp.Tool{Name: "verificar_trilha_acesso", Description: "Recalcula a cadeia de hash da trilha de acesso da empresa no período (padrão: últimos 30 dias) e informa se está íntegra ou onde o primeiro elo se rompeu (linha alterada, excluída, fora de ordem ou âncora diferente). Somente leitura. Exige a permissão de segurança da pessoa.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in VerificarTrilhaAcessoIn) (acessolog.IntegridadeTrilha, error) {
			return d.Seguranca.VerificarTrilha(ctx, in.De, in.Ate)
		})
	def(b, &mcp.Tool{Name: "meu_historico_acesso", Description: "Mostra as ações do usuário que conectou o agente (e dos agentes dele) nos domínios sensíveis: leituras, exportações, impressões, revelações e recusas. Cada usuário vê apenas o próprio histórico. Somente leitura.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in MeuHistoricoAcessoIn) (acessolog.PaginaTrilha, error) {
			return d.Seguranca.MeuHistoricoAcesso(ctx, in.De, in.Ate, in.Page, 0)
		})
	// PERM-26: o agente só LÊ as emergências (quem usou, o motivo, o relatório e a revisão); entrar, encerrar e revisar são da pessoa, na tela.
	def(b, &mcp.Tool{Name: "listar_emergencias", Description: "Lista os acessos de emergência da empresa (usuário, motivo, relatório das ações e se a revisão por outra pessoa está pendente), mais recentes primeiro. Somente leitura. Exige a permissão de segurança da pessoa.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarEmergenciasIn) (seguranca.EmergenciaPagina, error) {
			return d.Seguranca.ListarEmergencias(ctx, in.Pendentes, in.Page, 0)
		})
}

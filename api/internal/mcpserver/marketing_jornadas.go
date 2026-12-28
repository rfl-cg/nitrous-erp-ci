package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/marketing"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/num"
)

// CRM-G13: jornadas por gatilho (aniversário, pós-venda, reativação) sobre a fila das promoções por e-mail. As ferramentas chamam o mesmo
// marketing.Service das rotas HTTP. Ativar uma jornada faz sair e-mail de verdade todos os dias, então só passa pela fila de aprovação
// (como enviar_promocao); desativar só para e cancela o que está na fila, e segue a regra da classe.

type JornadaEmailIDIn struct {
	ID uuid.UUID `json:"id" jsonschema:"id (uuid) da jornada de e-mail (listar_jornadas_email)"`
}

type SalvarJornadaEmailIn struct {
	ID *uuid.UUID `json:"id,omitempty" jsonschema:"id (uuid) da jornada; vazio: criar uma nova (criada desativada)"`
	marketing.SalvarJornadaMarketing
}

func addMarketingJornadas(b *builder, s *marketing.Service) {
	b.em(acesso.IAMarketing)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	def(b, &mcp.Tool{Name: "listar_jornadas_email", Description: "Lista as jornadas de e-mail por gatilho (aniversário, pós-venda e reativação), com o gatilho, a promoção modelo, se está ativa, quantidade de clientes já incluídos e o funil dos e-mails (enviados, entregues, abertos, cliques, descadastros). Exige marketing.promocoes.ver, marketing.promocoes.editar ou marketing.promocoes.enviar.", Annotations: ro},
		func(ctx context.Context, in struct {
			Busca   string `json:"busca,omitempty" jsonschema:"texto da busca no nome"`
			Gatilho string `json:"gatilho,omitempty" jsonschema:"apenas este gatilho. Valores: aniversario, pos_venda, reativacao"`
			Ativa   string `json:"ativa,omitempty" jsonschema:"sim: só as ativas; nao: só as desativadas"`
			Pagina  int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
		}) (httpapi.Page[marketing.JornadaMarketing], error) {
			return s.Jornadas(ctx, marketing.FiltrosJornadasMarketing{ListParams: httpapi.ListParams{Q: in.Busca, Page: in.Pagina}, Gatilho: in.Gatilho, Ativa: in.Ativa})
		})
	def(b, &mcp.Tool{Name: "ver_jornada_email", Description: "Mostra uma jornada de e-mail pelo id: regra, promoção modelo, situação, último erro da rotina, funil e versão (para editar). Exige marketing.promocoes.ver, marketing.promocoes.editar ou marketing.promocoes.enviar.", Annotations: ro},
		func(ctx context.Context, in JornadaEmailIDIn) (marketing.JornadaMarketing, error) {
			return s.Jornada(ctx, in.ID)
		})
	def(b, &mcp.Tool{Name: "salvar_jornada_email", Annotations: escrita, Description: "Cria uma jornada de e-mail por gatilho (sem id; criada desativada, nada é enviado) ou edita uma existente (com id e a versão lida em ver_jornada_email) e devolve a jornada. A promoção modelo (campanha_modelo_id) fornece assunto, remetente e conteúdo. Para ativar, use ativar_jornada_email. Exige marketing.promocoes.editar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in SalvarJornadaEmailIn) (marketing.JornadaMarketing, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return marketing.JornadaMarketing{}, err
			}
			return s.SalvarJornada(ctx, id, in.SalvarJornadaMarketing)
		})
	if b.aprov != nil {
		def(b, &mcp.Tool{Name: "ativar_jornada_email", Annotations: destrutiva, Description: "Ativa uma jornada de e-mail: a partir de agora, a rotina diária inclui na fila de promoções os clientes que atenderem ao gatilho (com consentimento, fora dos bloqueios e das 8h às 20h). Há envio real de e-mail: o agente apenas solicita e a ativação ocorre quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada. Devolve a jornada. Exige marketing.promocoes.enviar."},
			func(ctx context.Context, in JornadaEmailIDIn) (marketing.JornadaMarketing, error) {
				if err := soPelaAprovacao(ctx); err != nil {
					return marketing.JornadaMarketing{}, err
				}
				return s.AtivarJornada(ctx, in.ID)
			})
	}
	def(b, &mcp.Tool{Name: "desativar_jornada_email", Annotations: destrutiva, Description: "Desativa uma jornada de e-mail: a rotina não cria mais envios e o que a jornada ainda tinha na fila é cancelado. Devolve a jornada. Exige marketing.promocoes.enviar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in JornadaEmailIDIn) (marketing.JornadaMarketing, error) {
			return s.DesativarJornada(ctx, in.ID)
		})
}

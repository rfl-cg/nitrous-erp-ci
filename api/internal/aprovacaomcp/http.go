package aprovacaomcp

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type idPath struct {
	ID uuid.UUID `path:"id"`
}

func (s *Service) Register(api huma.API) {
	tag := []string{"Aprovações do MCP"}
	huma.Register(api, huma.Operation{OperationID: "obter-config-mcp", Method: "GET", Path: "/config/mcp", Summary: "Consultar o que os agentes de IA (MCP) podem fazer: liberar, pedir aprovação ou bloquear",
		Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body McpConfig }, error) {
			out, err := s.Config(ctx)
			return &struct{ Body McpConfig }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-config-mcp", Method: "PUT", Path: "/config/mcp", Summary: "Definir as regras do MCP, o prazo do pedido e quem pode aprovar",
		Description: "Padrão: toda gravação exige aprovação e a emissão e o cancelamento de nota ficam bloqueados. Somente usuário conectado.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body McpConfigInput }) (*struct{ Body McpConfig }, error) {
			out, err := s.SalvarConfig(ctx, in.Body)
			return &struct{ Body McpConfig }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-aprovacoes-mcp", Method: "GET", Path: "/aprovacoes-mcp", Summary: "Listar os pedidos de escrita dos agentes de IA",
		Description: "Exige a permissão mcp.aprovacoes.ver ou mcp.aprovar: mostra os pedidos das lojas a que a pessoa tem acesso. Chave de API ou acesso OAuth listam só os pedidos que eles mesmos fizeram. Quem conectou o agente, sem a permissão, vê um pedido dele pelo detalhe (GET /aprovacoes-mcp/{id}), não pela lista.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *McpPedidoFiltro) (*struct{ Body McpPedidoPagina }, error) {
			out, err := s.Listar(ctx, *in)
			return &struct{ Body McpPedidoPagina }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-aprovacao-mcp", Method: "GET", Path: "/aprovacoes-mcp/{id}", Summary: "Ver um pedido do agente, com os argumentos e o antes e depois",
		Description: "Quem tem mcp.aprovacoes.ver ou mcp.aprovar vê qualquer pedido das lojas a que tem acesso; o agente e a pessoa que o conectou veem os pedidos dele.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body McpPedido }, error) {
			out, err := s.Obter(ctx, in.ID)
			return &struct{ Body McpPedido }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "aprovar-aprovacao-mcp", Method: "POST", Path: "/aprovacoes-mcp/{id}/aprovar", Summary: "Aprovar e executar (somente usuário conectado)",
		Description: "Executa a ferramenta com os argumentos originais, como quem aprova, e no máximo uma vez. Se a regra do sistema recusar, o pedido fica «falhou», com o motivo, e nada é gravado; se quem aprova não tiver permissão para a ação, responde 403 e o pedido volta a «pendente» para outra pessoa decidir. No pedido que parou num limite do vendedor, «liberar_limite» aprova o limite e executa, para quem tem o código de gerente ou a alçada de aprovar (nunca quem pediu).",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID        `path:"id"`
			Body *McpAprovarInput `required:"false"`
		}) (*struct{ Body McpPedido }, error) {
			var corpo McpAprovarInput
			if in.Body != nil {
				corpo = *in.Body
			}
			out, err := s.AprovarCom(ctx, in.ID, corpo)
			return &struct{ Body McpPedido }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "rejeitar-aprovacao-mcp", Method: "POST", Path: "/aprovacoes-mcp/{id}/rejeitar", Summary: "Rejeitar, com o motivo que o agente vê (somente usuário conectado)",
		Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body McpDecisaoInput
		}) (*struct{ Body McpPedido }, error) {
			out, err := s.Rejeitar(ctx, in.ID, in.Body)
			return &struct{ Body McpPedido }{out}, httpapi.Err(ctx, err)
		})
}

package canais

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// registrarPrivacidade expõe os pedidos de dados de consumidores (LGPD) feitos pelos canais. Requer canais.configurar.
func (s *Service) registrarPrivacidade(api huma.API) {
	tag := []string{"Canais de venda"}
	huma.Register(api, huma.Operation{OperationID: "listar-privacidade-canais", Method: http.MethodGet, Path: "/canais/privacidade", Summary: "Pedidos de dados de consumidores (LGPD)",
		Description: "Pedidos que consumidores fizeram pelo canal de venda para ver os dados que a empresa armazena sobre eles. Requer canais.configurar.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []SolicitacaoPrivacidadeCanal }, error) {
			out, err := s.ListarPrivacidade(ctx)
			return &struct{ Body []SolicitacaoPrivacidadeCanal }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-privacidade-canal", Method: http.MethodGet, Path: "/canais/privacidade/{id}", Summary: "Exportação dos dados de um consumidor",
		Description: "A exportação que a empresa entrega ao consumidor. Requer canais.configurar; cada leitura vai para a auditoria.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct {
			Body SolicitacaoPrivacidadeDetalheCanal
		}, error) {
			out, err := s.ObterPrivacidade(ctx, in.ID)
			return &struct {
				Body SolicitacaoPrivacidadeDetalheCanal
			}{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "entregar-privacidade-canal", Method: http.MethodPost, Path: "/canais/privacidade/{id}/entregue", Summary: "Marcar o pedido de dados como entregue",
		Description: "Registra que a empresa entregou os dados ao consumidor. Requer canais.configurar.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, in *idPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.MarcarPrivacidadeEntregue(ctx, in.ID))
		})
}

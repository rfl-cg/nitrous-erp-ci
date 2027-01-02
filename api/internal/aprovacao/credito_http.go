package aprovacao

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
)

// registrarCredito expõe o crédito pré-autorizado (PERM-16b). Conceder, revogar e ligar são só de pessoa logada (o service confere).
func (s *Service) registrarCredito(api huma.API) {
	tag := []string{"Aprovações"}
	ver := acesso.Declarar(nil, permVerCredito)
	huma.Register(api, huma.Operation{OperationID: "obter-config-credito-preautorizado", Method: "GET", Path: "/creditos-preautorizados/config",
		Summary: "O crédito pré-autorizado está ativado?", Tags: tag, Security: httpapi.Bearer, Metadata: ver},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body CreditoConfig }, error) {
			out, err := s.ConfigCredito(ctx)
			return &struct{ Body CreditoConfig }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "definir-config-credito-preautorizado", Method: "PUT", Path: "/creditos-preautorizados/config",
		Summary: "Ativar ou desativar o crédito pré-autorizado", Description: "Desativado por padrão. Somente um usuário conectado que administra o acesso pode ativar. Desativado, nada muda nas vendas.",
		Tags: tag, Security: httpapi.Bearer, Metadata: acesso.Declarar(nil, "config.grupos")},
		func(ctx context.Context, in *struct{ Body CreditoInterruptor }) (*struct{ Body CreditoConfig }, error) {
			out, err := s.DefinirCredito(ctx, in.Body)
			return &struct{ Body CreditoConfig }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-creditos-preautorizados", Method: "GET", Path: "/creditos-preautorizados",
		Summary: "Créditos pré-autorizados concedidos aos vendedores", Tags: tag, Security: httpapi.Bearer, Metadata: ver},
		func(ctx context.Context, in *CreditoFiltro) (*struct{ Body CreditoPagina }, error) {
			out, err := s.Creditos(ctx, *in)
			return &struct{ Body CreditoPagina }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, idempotencia.Marcar(huma.Operation{OperationID: "conceder-credito-preautorizado", Method: "POST", Path: "/creditos-preautorizados",
		Summary: "Conceder a um vendedor um desconto extra acima do limite até uma data", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 201, Metadata: acesso.Declarar(nil, PermAprovar),
		Description: "Somente um usuário conectado que aprova concede, nunca a si mesma e nunca além do que ela mesma aprova. Opcionalmente para um cliente ou uma loja."}),
		func(ctx context.Context, in *struct{ Body CreditoEntrada }) (*struct{ Body CreditoConcedido }, error) {
			out, err := s.ConcederCredito(ctx, in.Body)
			return &struct{ Body CreditoConcedido }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "revogar-credito-preautorizado", Method: "POST", Path: "/creditos-preautorizados/{id}/revogar",
		Summary: "Revogar imediatamente um crédito pré-autorizado", Tags: tag, Security: httpapi.Bearer, Metadata: acesso.Declarar(nil, permCredito)},
		func(ctx context.Context, in *idPath) (*struct{ Body CreditoConcedido }, error) {
			out, err := s.RevogarCredito(ctx, in.ID)
			return &struct{ Body CreditoConcedido }{out}, httpapi.Err(ctx, err)
		})
}

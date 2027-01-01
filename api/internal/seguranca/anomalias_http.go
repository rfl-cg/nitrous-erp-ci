package seguranca

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarAnomalias(api huma.API) {
	tag := []string{"Segurança"}
	auditor := acesso.Declarar(nil, PermVer)
	huma.Register(api, huma.Operation{OperationID: "ler-config-anomalias", Method: "GET", Path: "/acesso/anomalias/config", Summary: "Detecção de comportamento fora do padrão",
		Description: "Desativada por padrão. Exige config.seguranca.", Tags: tag, Security: httpapi.Bearer, Metadata: auditor},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body ConfigAnomalias }, error) {
			out, err := s.LerConfigAnomalias(ctx)
			return &struct{ Body ConfigAnomalias }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-config-anomalias", Method: "PUT", Path: "/acesso/anomalias/config", Summary: "Ativar, desativar e ajustar a detecção de comportamento fora do padrão",
		Description: "A rotina avalia a trilha de acesso a cada 15 minutos, com a linha de base de cada pessoa recalculada à noite, e avisa os administradores pelos alertas de segurança. Exige config.seguranca.",
		Tags:        tag, Security: httpapi.Bearer, Metadata: auditor},
		func(ctx context.Context, in *struct{ Body ConfigAnomalias }) (*struct{ Body ConfigAnomalias }, error) {
			out, err := s.SalvarConfigAnomalias(ctx, in.Body)
			return &struct{ Body ConfigAnomalias }{out}, httpapi.Err(ctx, err)
		})
}

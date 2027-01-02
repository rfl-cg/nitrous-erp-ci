package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// registrarIAConsumo expõe o gasto com IA, os tetos e os desligamentos do console (CD-41).
func (s *Service) registrarIAConsumo(api huma.API) {
	huma.Register(api, opDono("plataforma-ia-consumo", http.MethodGet, "/ia-consumo", "CD-41: gasto com IA no mês, por função, modelo, empresa e dia, e os limites em vigor"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body IAConsumo }, error) {
			r, err := s.IAConsumo(ctx)
			return &struct{ Body IAConsumo }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-ia-limites-gerais", http.MethodPut, "/ia-limites", "CD-41: teto mensal, parar toda a IA e funções desativadas (com motivo; vai para a auditoria)"),
		func(ctx context.Context, in *struct{ Body IALimiteGeralEntrada }) (*struct{ Body IAConsumo }, error) {
			r, err := s.SalvarIAGeral(ctx, in.Body)
			return &struct{ Body IAConsumo }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-ia-limite-empresa", http.MethodPut, "/ia-limites/empresas/{id}", "CD-41: teto diário de IA definido pelo sistema para uma empresa (com motivo; vai para a auditoria)"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body IALimiteEmpresaEntrada
		}) (*struct{ Body IAConsumo }, error) {
			r, err := s.SalvarIAEmpresa(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body IAConsumo }{r}, httpapi.Err(ctx, err)
		})
}

package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarAlertas(api huma.API) {
	huma.Register(api, opDono("plataforma-alertas", http.MethodGet, "/alertas", "REG-07 e CD-43: o que gera alerta, os canais e os alertas recentes"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body AlertasPlataforma }, error) {
			r, err := s.Alertas(ctx)
			return &struct{ Body AlertasPlataforma }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-alertas-salvar", http.MethodPut, "/alertas", "Escolher os itens e os canais de alerta (com versão e motivo; vai para a auditoria)"),
		func(ctx context.Context, in *struct{ Body AlertasEntrada }) (*struct{ Body AlertasPlataforma }, error) {
			r, err := s.SalvarAlertas(ctx, in.Body)
			return &struct{ Body AlertasPlataforma }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-alertas-aparelho", http.MethodPost, "/alertas/aparelhos", "Registrar este aparelho para receber a notificação (com motivo)"),
		func(ctx context.Context, in *struct{ Body AparelhoDeAlertaEntrada }) (*struct{ Body AlertasPlataforma }, error) {
			r, err := s.RegistrarAparelho(ctx, in.Body)
			return &struct{ Body AlertasPlataforma }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-alertas-aparelho-remover", http.MethodPost, "/alertas/aparelhos/{id}/remover", "Remover um aparelho da notificação (com motivo)"),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body MotivoDeAlertaEntrada
		}) (*struct{ Body AlertasPlataforma }, error) {
			r, err := s.RemoverAparelho(ctx, in.ID, in.Body)
			return &struct{ Body AlertasPlataforma }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-alertas-teste", http.MethodPost, "/alertas/teste", "Enviar um alerta de teste pelos canais ligados (com motivo)"),
		func(ctx context.Context, in *struct{ Body MotivoDeAlertaEntrada }) (*struct{ Body TesteDeAlerta }, error) {
			r, err := s.TestarAlerta(ctx, in.Body)
			return &struct{ Body TesteDeAlerta }{r}, httpapi.Err(ctx, err)
		})
}

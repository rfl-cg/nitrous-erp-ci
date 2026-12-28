package vendas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// ASS-01: as rotas do envio em lote da e-Assinatura e do lembrete; a regra está em assinatura_envio.go (handler sem banco).

func (s *Service) registrarEnvioAssinatura(api huma.API) {
	for _, etapa := range []string{Orcamento, Venda} {
		etapa := etapa
		base := map[string]string{Orcamento: "/orcamentos", Venda: "/vendas"}[etapa]
		tag := map[string]string{Orcamento: "Orçamentos", Venda: "Vendas"}[etapa]
		huma.Register(api, huma.Operation{OperationID: "enviar-assinaturas-" + etapa, Method: http.MethodPost, Path: base + "/enviar-assinatura",
			Summary: "Gerar e-Assinaturas: enviar o link de assinatura aos clientes dos documentos que exigem (lote)", Tags: []string{"Vendas: " + tag}, Security: httpapi.Bearer},
			func(ctx context.Context, in *struct {
				Body struct {
					IDs []uuid.UUID `json:"ids" minItems:"1" maxItems:"200"`
					EnviarInput
				}
			}) (*httpapi.Corpo[AssinaturaLoteResultado], error) {
				r, err := s.EnviarParaAssinatura(ctx, etapa, in.Body.IDs, in.Body.EnviarInput)
				return httpapi.Ok(ctx, r, err)
			})
	}
	huma.Register(api, huma.Operation{OperationID: "ver-lembrete-assinatura", Method: http.MethodGet, Path: "/vendas/assinaturas/lembrete",
		Summary: "Lembrete automático da e-Assinatura (desativado por padrão)", Tags: []string{"Vendas: Orçamentos"}, Security: httpapi.Bearer},
		func(ctx context.Context, _ *struct{}) (*httpapi.Corpo[LembreteAssinatura], error) {
			r, err := s.LembreteAssinatura(ctx)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-lembrete-assinatura", Method: http.MethodPut, Path: "/vendas/assinaturas/lembrete",
		Summary: "Ativar, desativar e ajustar o lembrete automático da e-Assinatura", Tags: []string{"Vendas: Orçamentos"}, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body LembreteAssinatura }) (*httpapi.Corpo[LembreteAssinatura], error) {
			r, err := s.SalvarLembreteAssinatura(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
}

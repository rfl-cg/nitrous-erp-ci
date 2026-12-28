package vendas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarAssinaturaPresencial(api huma.API) {
	for _, etapa := range []string{Orcamento, Venda} {
		etapa := etapa
		base := map[string]string{Orcamento: "/orcamentos", Venda: "/vendas"}[etapa]
		tag := map[string]string{Orcamento: "Orçamentos", Venda: "Vendas"}[etapa]
		huma.Register(api, huma.Operation{OperationID: "assinar-presencial-" + etapa, Method: http.MethodPost, Path: base + "/{id}/assinatura-presencial",
			Summary: "Registrar a assinatura do cliente colhida na tela do vendedor (aceite presencial, mesmo hash do V-03). Repetir o mesmo envio não duplica", Tags: []string{"Vendas: " + tag},
			Security: httpapi.Bearer, MaxBodyBytes: 1_000_000},
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body AssinarPresencialInput
			}) (*httpapi.Corpo[AssinaturaDoc], error) {
				resultado, err := s.AssinarPresencial(ctx, etapa, uuid.MustParse(in.ID), in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, huma.Operation{OperationID: "imagem-assinatura-" + etapa, Method: http.MethodGet, Path: base + "/{id}/assinatura-presencial/imagem",
			Summary: "Traço da assinatura presencial (PNG)", Tags: []string{"Vendas: " + tag}, Security: httpapi.Bearer},
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.ArquivoOut, error) {
				b, err := s.ImagemAssinatura(ctx, etapa, uuid.MustParse(in.ID))
				if err != nil {
					return nil, httpapi.Err(ctx, err)
				}
				return httpapi.Imagem("image/png", b, httpapi.CacheNunca), nil
			})
		huma.Register(api, huma.Operation{OperationID: "foto-assinatura-" + etapa, Method: http.MethodGet, Path: base + "/{id}/assinatura-presencial/foto",
			Summary: "Foto da fachada colhida com a assinatura presencial (JPEG)", Tags: []string{"Vendas: " + tag}, Security: httpapi.Bearer},
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.ArquivoOut, error) {
				b, err := s.FotoAssinatura(ctx, etapa, uuid.MustParse(in.ID))
				if err != nil {
					return nil, httpapi.Err(ctx, err)
				}
				return httpapi.Imagem("image/jpeg", b, httpapi.CacheNunca), nil
			})
	}
}

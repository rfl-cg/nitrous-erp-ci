package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarWhatsAppPlataforma(api huma.API) {
	tag := []string{"Plataforma"}
	huma.Register(api, huma.Operation{OperationID: "whatsapp-plataforma-estado", Method: http.MethodGet, Path: "/plataforma/whatsapp", Summary: "Estado do número de WhatsApp da plataforma", Tags: tag, Security: httpapi.Bearer,
		Description: "Apenas para administradores da plataforma (NITROUS_ADMIN_PRODUTO_EMAILS)."},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body WhatsAppPlataformaEstado }, error) {
			o, err := s.EstadoWhatsAppPlataforma(ctx)
			return &struct{ Body WhatsAppPlataformaEstado }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "whatsapp-plataforma-conectar", Method: http.MethodPost, Path: "/plataforma/whatsapp/conectar", Summary: "Gerar o QR code para conectar o número", Tags: tag, Security: httpapi.Bearer,
		Description: "Exige a senha atual (e o código do aplicativo, se ativado). É registrado na auditoria."},
		func(ctx context.Context, in *struct{ Body PlataformaPassoInput }) (*struct{ Body WhatsAppPlataformaQR }, error) {
			o, err := s.ConectarWhatsAppPlataforma(ctx, in.Body)
			return &struct{ Body WhatsAppPlataformaQR }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "whatsapp-plataforma-desconectar", Method: http.MethodPost, Path: "/plataforma/whatsapp/desconectar", Summary: "Desconectar o número", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 204,
		Description: "Exige a senha atual (e o código do aplicativo, se ativado). Os códigos passam a ser enviados por e-mail até o número ser conectado novamente."},
		func(ctx context.Context, in *struct{ Body PlataformaPassoInput }) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.DesconectarWhatsAppPlataforma(ctx, in.Body))
		})
}

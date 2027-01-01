package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// registrarWhatsAppNumeros: CD-36, os números das empresas e a pausa dos envios.
func (s *Service) registrarWhatsAppNumeros(api huma.API) {
	huma.Register(api, opDono("plataforma-whatsapp-numeros", http.MethodGet, "/whatsapp-numeros", "CD-36: números das empresas, envios e limites do WhatsApp"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body WhatsAppNumeros }, error) {
			w, err := s.WhatsAppNumeros(ctx)
			return &struct{ Body WhatsAppNumeros }{w}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-whatsapp-pausa", http.MethodPut, "/whatsapp-pausa", "CD-36: pausar ou retomar os envios de WhatsApp das empresas"),
		func(ctx context.Context, in *struct{ Body EntradaPausaWhatsApp }) (*struct{ Body PausaWhatsApp }, error) {
			p, err := s.PausarWhatsApp(ctx, in.Body)
			return &struct{ Body PausaWhatsApp }{p}, httpapi.Err(ctx, err)
		})
}

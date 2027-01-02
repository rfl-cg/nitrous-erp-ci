package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarDominio(api huma.API) {
	huma.Register(api, opDono("plataforma-dominio", http.MethodGet, "/dominio", "CD-30: DNS, SPF, DKIM, DMARC, registro do domínio e certificados"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body DominioConsole }, error) {
			v, err := s.Dominio(ctx)
			return &struct{ Body DominioConsole }{v}, httpapi.Err(ctx, err)
		})
}

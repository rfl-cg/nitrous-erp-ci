package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// registrarVPS expõe a tela do servidor (só leitura).
func (s *Service) registrarVPS(api huma.API) {
	huma.Register(api, opDono("plataforma-vps", http.MethodGet, "/vps", "CD-03/CD-27: servidor em detalhe (núcleos, períodos, previsão e espaço em disco, serviços, versão e vencimentos)"),
		func(ctx context.Context, in *struct {
			Periodo string `query:"periodo" enum:"24h,7d,90d" default:"24h" required:"false"`
		}) (*struct{ Body VPSDetalhada }, error) {
			v, err := s.VPS(ctx, in.Periodo)
			return &struct{ Body VPSDetalhada }{v}, httpapi.Err(ctx, err)
		})
}

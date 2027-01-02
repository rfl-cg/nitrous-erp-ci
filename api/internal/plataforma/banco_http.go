package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarBancoRotina(api huma.API) {
	huma.Register(api, opDono("plataforma-banco-pedir", http.MethodPost, "/banco/pedidos", "CD-29: pedir backup ou teste de restauração ao script do servidor (com motivo; vai para a auditoria)", http.StatusAccepted),
		func(ctx context.Context, in *struct{ Body PedirRotinaEntrada }) (*struct{ Body RotinaConsole }, error) {
			v, err := s.PedirRotina(ctx, in.Body)
			return &struct{ Body RotinaConsole }{v}, httpapi.Err(ctx, err)
		})
}

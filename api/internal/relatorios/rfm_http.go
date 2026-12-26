package relatorios

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// Rota do selo RFM da ficha do cliente (LX-03). Fica fora de rfm.go: arquivo com handler não importa banco (arquitetura).

func (s *Service) registrarRFM(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "rfm-do-cliente", Method: http.MethodGet, Path: "/clientes/{id}/rfm", Summary: "Notas RFM e segmento do cliente (selo da ficha); segmento vazio = sem compras em 12 meses", Tags: []string{"Relatórios"}, Security: httpapi.Bearer},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body RFMCliente }, error) {
			cliente, err := idFiltro("id", in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			r, err := s.RFMDoCliente(ctx, cliente)
			return &struct{ Body RFMCliente }{r}, httpapi.Err(ctx, err)
		})
}

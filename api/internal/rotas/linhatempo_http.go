package rotas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// registrarLinhaTempo expõe a linha do tempo do cliente (CRM-G01). Mesmo service do MCP; nenhuma regra aqui.
func (s *Service) registrarLinhaTempo(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "linha-do-tempo-cliente", Method: http.MethodGet, Path: "/clientes/{id}/linha-do-tempo", Tags: []string{"Cadastros: Clientes"}, Security: httpapi.Bearer,
		Summary: "Linha do tempo do cliente: pedidos, notas, títulos, visitas, oportunidades, agenda e mensagens, do mais recente ao mais antigo (cursor)",
	}, func(ctx context.Context, in *struct {
		ID uuid.UUID `path:"id"`
		FiltroLinhaTempo
	}) (*httpapi.Corpo[PaginaLinhaTempo], error) {
		r, err := s.LinhaDoTempo(ctx, in.ID, in.FiltroLinhaTempo)
		return httpapi.Ok(ctx, r, err)
	})
}

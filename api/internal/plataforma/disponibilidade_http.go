package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarAvisoManutencao(api huma.API) {
	huma.Register(api, opDono("plataforma-status-incidente-avisar", http.MethodPost, "/status/incidentes/{id}/aviso", "CD-31: publicar no ERP a faixa de uma manutenção programada (com motivo; vai para a auditoria)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body AvisoDaManutencaoEntrada
		}) (*struct{ Body StatusConsole }, error) {
			v, err := s.AvisarManutencao(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body StatusConsole }{v}, httpapi.Err(ctx, err)
		})
}

package marketing

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarJornadas(api huma.API) {
	const base = "/marketing/jornadas"
	huma.Register(api, operacao("mk-listar-jornadas", http.MethodGet, base, "Listar jornadas por gatilho"),
		func(ctx context.Context, in *FiltrosJornadasMarketing) (*httpapi.Corpo[httpapi.Page[JornadaMarketing]], error) {
			out, err := s.Jornadas(ctx, *in)
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("mk-criar-jornada", http.MethodPost, base, "Criar jornada por gatilho (desativada)"),
		func(ctx context.Context, in *struct{ Body SalvarJornadaMarketing }) (*httpapi.Corpo[JornadaMarketing], error) {
			out, err := s.SalvarJornada(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("mk-ler-jornada", http.MethodGet, base+"/{id}", "Consultar jornada"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[JornadaMarketing], error) {
			out, err := s.Jornada(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("mk-editar-jornada", http.MethodPut, base+"/{id}", "Salvar jornada"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body SalvarJornadaMarketing
		}) (*httpapi.Corpo[JornadaMarketing], error) {
			out, err := s.SalvarJornada(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("mk-ativar-jornada", http.MethodPost, base+"/{id}/ativar", "Ativar jornada (passa a mandar e-mails)"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[JornadaMarketing], error) {
			out, err := s.AtivarJornada(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("mk-desativar-jornada", http.MethodPost, base+"/{id}/desativar", "Desativar jornada e cancelar o que está na fila"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[JornadaMarketing], error) {
			out, err := s.DesativarJornada(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, out, err)
		})
}

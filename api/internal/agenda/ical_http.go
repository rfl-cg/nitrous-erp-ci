package agenda

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// ---------- HTTP ----------

func (s *Service) registrarIcal(api huma.API, tag []string) {
	reg := func(id, method, path, resumo string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: resumo, Tags: tag, Security: httpapi.Bearer, DefaultStatus: status}
	}
	huma.Register(api, reg("estado-agenda-ical", http.MethodGet, "/agenda/ical", "Se a pessoa tem um link para assinar a agenda no calendário do celular", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[IcalEstado], error) {
			r, err := s.IcalEstado(ctx)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("gerar-agenda-ical", http.MethodPost, "/agenda/ical", "Gerar o link secreto da agenda (revoga o anterior); o token só aparece nesta resposta", 201),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[IcalLink], error) {
			r, err := s.IcalGerar(ctx)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("revogar-agenda-ical", http.MethodDelete, "/agenda/ical", "Revogar o link da agenda: o calendário que o assinava deixa de receber", 204),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{}, error) {
			if err := s.IcalRevogar(ctx); err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return nil, nil
		})
	// Rota pública: o segredo é o token no endereço. Sem Security, sem sessão.
	huma.Register(api, huma.Operation{OperationID: "feed-agenda-ical", Method: http.MethodGet, Path: "/agenda/ical/{arquivo}", Summary: "Feed iCal da agenda (sem sessão): «<token>.ics»", Tags: tag,
		Responses: map[string]*huma.Response{"200": {Description: "Calendário iCalendar (RFC 5545)", Content: map[string]*huma.MediaType{"text/calendar": {Schema: &huma.Schema{Type: "string"}}}}}},
		func(ctx context.Context, in *struct {
			Arquivo string `path:"arquivo" maxLength:"80"`
		}) (*httpapi.ArquivoOut, error) {
			b, err := s.Feed(ctx, in.Arquivo)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &httpapi.ArquivoOut{ContentType: "text/calendar; charset=utf-8", CacheControl: "private, max-age=300", ContentDisposition: httpapi.Disposicao("inline", "agenda.ics"), ReferrerPolicy: "no-referrer", Robots: "noindex", Body: b}, nil
		})
}

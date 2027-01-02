package emailconfig

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// Register expõe as rotas de «Enviar e-mails por».
func (s *Transporte) Register(api huma.API) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Configurações: e-mails"}, Security: httpapi.Bearer}
	}
	huma.Register(api, op("obter-transporte-emails", http.MethodGet, "/config/emails/transporte", "Servidor de envio dos e-mails (Nitrous, SMTP, Gmail ou Outlook) e contas conectadas"),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[TransporteEmailEstado], error) {
			r, err := s.Obter(ctx)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("escolher-transporte-emails", http.MethodPut, "/config/emails/transporte", "Escolher o servidor de envio dos e-mails da empresa"),
		func(ctx context.Context, in *httpapi.Corpo[TransporteEmailIn]) (*httpapi.Corpo[TransporteEmailEstado], error) {
			r, err := s.Selecionar(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("testar-transporte-emails", http.MethodPost, "/config/emails/transporte/testar", "Enviar um e-mail de teste pelo Gmail ou Outlook conectado"),
		func(ctx context.Context, in *httpapi.Corpo[TesteTransporteEmailIn]) (*httpapi.Corpo[TesteTransporteEmailOut], error) {
			r, err := s.Testar(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
}

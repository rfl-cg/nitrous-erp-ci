package emailconfig

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/mail"
)

// Register expõe as rotas. plataforma é o servidor de e-mail do sistema (usado só pelo teste do modo "sistema").
func (s *Service) Register(api huma.API, plataforma mail.Sender) {
	op := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Configurações: e-mails"}, Security: httpapi.Bearer, DefaultStatus: status}
	}
	huma.Register(api, op("obter-config-emails", http.MethodGet, "/config/emails", "Servidor de envio dos e-mails da empresa (nunca devolve a senha)", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[ConfigEmailEmpresa], error) {
			resultado, err := s.Obter(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("salvar-config-emails", http.MethodPut, "/config/emails", "Escolher o servidor do sistema ou o SMTP próprio", 0),
		func(ctx context.Context, in *httpapi.Corpo[ConfigEmailInput]) (*httpapi.Corpo[ConfigEmailEmpresa], error) {
			resultado, err := s.Salvar(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("testar-config-emails", http.MethodPost, "/config/emails/testar", "Enviar um e-mail de teste ao próprio usuário (não salva nada)", 0),
		func(ctx context.Context, in *httpapi.Corpo[ConfigEmailInput]) (*httpapi.Corpo[ResultadoTesteEmail], error) {
			resultado, err := s.Testar(ctx, in.Body, plataforma)
			return httpapi.Ok(ctx, resultado, err)
		})
}

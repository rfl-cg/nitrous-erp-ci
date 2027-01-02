package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarConfirmacao(api huma.API, tokens func(Tokens, string) *tokensOut) {
	op := func(id, method, caminho, resumo string) huma.Operation {
		// com o teste vencido (EMP-04) a confirmação continua: sem ela a pessoa nem consulta os próprios dados
		return httpapi.SemGuardaPlano(huma.Operation{OperationID: id, Method: method, Path: "/auth/email/" + caminho, Summary: resumo,
			Tags: []string{"Autenticação"}, Security: httpapi.Bearer,
			Metadata: map[string]any{httpapi.MetaConfirmacaoEmail: true}})
	}
	type estadoOut struct {
		Body *ConfirmacaoEmail
	}
	huma.Register(api, op("estado-confirmacao-email", http.MethodGet, "estado", "Consultar confirmação de e-mail"),
		func(ctx context.Context, _ *httpapi.Empty) (*estadoOut, error) {
			st, err := s.EstadoEmail(ctx)
			return &estadoOut{st}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("reenviar-confirmacao-email", http.MethodPost, "reenviar", "Reenviar o código de confirmação"),
		func(ctx context.Context, _ *httpapi.Empty) (*estadoOut, error) {
			st, err := s.AlterarCodigoEmail(ctx, "", "")
			return &estadoOut{st}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("trocar-email-confirmacao", http.MethodPost, "trocar", "Enviar confirmação para outro e-mail"),
		func(ctx context.Context, in *struct {
			Body struct {
				Email      string `json:"email" format:"email" maxLength:"254"`
				SenhaAtual string `json:"senha_atual" minLength:"1" writeOnly:"true"`
			}
		}) (*estadoOut, error) {
			st, err := s.AlterarCodigoEmail(ctx, in.Body.Email, in.Body.SenhaAtual)
			return &estadoOut{st}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("confirmar-email-codigo", http.MethodPost, "confirmar", "Confirmar o e-mail pelo código"),
		func(ctx context.Context, in *struct {
			ModoParam
			Cookie string `cookie:"nitrous_refresh"`
			Body   struct {
				Codigo string `json:"codigo" pattern:"^[0-9]{6}$" writeOnly:"true"`
			}
		}) (*tokensOut, error) {
			tk, err := s.ConfirmarEmailCodigo(ctx, in.Body.Codigo, in.Cookie)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			if tk.AccessToken == "" {
				return &tokensOut{}, nil
			}
			return tokens(tk, in.Modo), nil
		})
	type emailLinkIn struct {
		Cookie string `cookie:"nitrous_refresh"`
		Body   struct {
			Token string `json:"token" minLength:"1" maxLength:"200" writeOnly:"true"`
		}
	}
	huma.Register(api, huma.Operation{OperationID: "confirmar-email-link", Method: http.MethodPost,
		Path: "/auth/email/link", Summary: "Confirmar o e-mail pelo botão", Tags: []string{"Autenticação"}, DefaultStatus: 204},
		func(ctx context.Context, in *emailLinkIn) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ConfirmarEmailLink(ctx, in.Body.Token, in.Cookie))
		})
	huma.Register(api, huma.Operation{OperationID: "cancelar-troca-email-link", Method: http.MethodPost,
		Path: "/auth/email/cancelar", Summary: "Cancelar a alteração de e-mail pelo link", Tags: []string{"Autenticação"}, DefaultStatus: 204},
		func(ctx context.Context, in *emailLinkIn) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.CancelarTrocaEmailLink(ctx, in.Body.Token))
		})
}

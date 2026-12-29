package integracoes

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

type iniciarOut struct {
	Body      IntegIniciarOut
	SetCookie http.Cookie `header:"Set-Cookie"`
}

type retornoIn struct {
	Rota  string `path:"rota" maxLength:"40"`
	Code  string `query:"code" maxLength:"2000"`
	State string `query:"state" maxLength:"600"`
	Erro  string `query:"error" maxLength:"200"`
	Nonce string `cookie:"nitrous_integ_nonce"`
}

type retornoOut struct {
	Status       int
	Location     string      `header:"Location"`
	CacheControl string      `header:"Cache-Control"`
	SetCookie    http.Cookie `header:"Set-Cookie"`
}

// registrarOAuth publica o retorno público do OAuth. A segurança está no «state» cifrado e de uso único e no nonce do cookie.
func (s *Service) registrarOAuth(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "retorno-oauth-integracao", Method: http.MethodGet, Path: "/integracoes/retorno/{rota}", Summary: "Retorno da autorização de uma integração (público)",
		Description: "O provedor devolve o navegador aqui. O «state» cifrado e de uso único associa o retorno à conexão iniciada. Redireciona para a Central com o resultado.",
		Tags:        []string{"Integrações"}, DefaultStatus: http.StatusSeeOther, Errors: []int{}},
		func(ctx context.Context, in *retornoIn) (*retornoOut, error) {
			id, ok, msg := s.Retorno(ctx, in.Rota, in.Code, in.State, in.Nonce, in.Erro)
			resultado := "erro"
			if ok {
				resultado = "ok"
			}
			q := url.Values{"conexao": {resultado}, "mensagem": {msg}}
			if id != "" {
				q.Set("app", id)
			}
			tela := "/configuracoes/integracoes"
			if m, ok := metadadoDe(id); ok && m.Pessoal && m.RotaConfig != "" {
				tela = m.RotaConfig // a conta é da pessoa (CON-08): quem não administra integrações volta para a tela dela, não para a Central
			}
			apagar := httpapi.ApagarCookieNonceOAuth(NomeCookieNonce, "/v1/integracoes/retorno", s.configOAuth().publica)
			return &retornoOut{Status: http.StatusSeeOther, CacheControl: "no-store", SetCookie: apagar,
				Location: strings.TrimRight(s.configOAuth().app, "/") + tela + "?" + q.Encode()}, nil
		})
}

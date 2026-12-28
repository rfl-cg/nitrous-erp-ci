package iam

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/limite"
)

func oauthJSON(w http.ResponseWriter, status int, v any) {
	// Rotas públicas OAuth não usam cookies: descoberta e troca por clientes web.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func oauthErr(w http.ResponseWriter, e error) {
	var o *OAuthError
	if errors.As(e, &o) {
		oauthJSON(w, 400, map[string]string{"error": o.Code, "error_description": o.Description})
		return
	}
	if a, ok := apperr.As(e); ok && a.Kind == apperr.KindUnavailable {
		w.Header().Set("Retry-After", strconv.Itoa(limite.Segundos(a.Retry)))
		oauthJSON(w, 503, map[string]string{"error": "temporarily_unavailable", "error_description": a.Msg})
		return
	}
	oauthJSON(w, 500, map[string]string{"error": "server_error", "error_description": "Não foi possível completar a solicitação."})
}
func pedido(v url.Values) OAuthPedido {
	return OAuthPedido{v.Get("client_id"), v.Get("redirect_uri"), v.Get("response_type"), v.Get("code_challenge"), v.Get("code_challenge_method"), v.Get("state"), v.Get("scope"), v.Get("resource")}
}
func (o *OAuth) RegisterPublic(r chi.Router) {
	metadata := func(w http.ResponseWriter, r *http.Request) {
		oauthJSON(w, 200, map[string]any{"resource": o.Resource(), "authorization_servers": []string{o.PublicURL}, "scopes_supported": []string{"mcp:read", "mcp:write"}, "bearer_methods_supported": []string{"header"}})
	}
	r.Get("/.well-known/oauth-protected-resource", metadata)
	r.Get("/.well-known/oauth-protected-resource/mcp", metadata)
	r.Get("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		oauthJSON(w, 200, map[string]any{"issuer": o.PublicURL, "authorization_endpoint": o.PublicURL + "/oauth/authorize", "token_endpoint": o.PublicURL + "/oauth/token", "registration_endpoint": o.PublicURL + "/oauth/register", "revocation_endpoint": o.PublicURL + "/oauth/revoke", "scopes_supported": []string{"mcp:read", "mcp:write"}, "response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"}, "code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"none"}, "revocation_endpoint_auth_methods_supported": []string{"none"}})
	})
	r.Post("/oauth/register", func(w http.ResponseWriter, r *http.Request) {
		if retry, ok := o.registros.Permitir(limite.ChaveIP(r.RemoteAddr)); !ok { // SEG-14: teto de cadastros por IP no dia
			limite.Responder429(w, retry)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16384)
		var c OAuthClient
		dec := json.NewDecoder(r.Body)
		if e := dec.Decode(&c); e != nil {
			oauthErr(w, oe("invalid_client_metadata", "JSON inválido ou muito grande."))
			return
		}
		var extra any
		if dec.Decode(&extra) != io.EOF {
			oauthErr(w, oe("invalid_client_metadata", "Envie um único objeto."))
			return
		}
		c, e := o.Registrar(r.Context(), c)
		if e != nil {
			oauthErr(w, e)
			return
		}
		oauthJSON(w, 201, c)
	})
	r.Get("/oauth/authorize", func(w http.ResponseWriter, r *http.Request) {
		if len(r.URL.RawQuery) > 8192 {
			oauthErr(w, oe("invalid_request", "Solicitação muito grande."))
			return
		}
		v := r.URL.Query()
		for _, values := range v {
			if len(values) != 1 {
				oauthErr(w, oe("invalid_request", "Parâmetro repetido."))
				return
			}
		}
		c, _, e := o.Validar(r.Context(), pedido(v))
		if e != nil {
			oauthErr(w, e)
			return
		}
		v.Set("client_name", c.Nome)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		http.Redirect(w, r, o.AppURL+"/oauth/autorizar?"+v.Encode(), http.StatusFound)
	})
	form := func(w http.ResponseWriter, r *http.Request) bool {
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/x-www-form-urlencoded" {
			oauthErr(w, oe("invalid_request", "Use application/x-www-form-urlencoded."))
			return false
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16384)
		if e := r.ParseForm(); e != nil {
			oauthErr(w, oe("invalid_request", "Formulário inválido ou muito grande."))
			return false
		}
		for _, values := range r.PostForm {
			if len(values) != 1 {
				oauthErr(w, oe("invalid_request", "Parâmetro repetido."))
				return false
			}
		}
		return true
	}
	r.Post("/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		if !form(w, r) {
			return
		}
		t, e := o.Trocar(r.Context(), r.PostForm)
		if e != nil {
			oauthErr(w, e)
			return
		}
		oauthJSON(w, 200, t)
	})
	r.Post("/oauth/revoke", func(w http.ResponseWriter, r *http.Request) {
		if !form(w, r) {
			return
		}
		if e := o.RevogarToken(r.Context(), r.PostForm.Get("token"), r.PostForm.Get("client_id")); e != nil {
			oauthErr(w, e)
			return
		}
		w.WriteHeader(200)
	})
}
func (o *OAuth) Register(api huma.API) {
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "oauth-solicitacao", Method: "POST", Path: "/oauth/solicitacao", Security: httpapi.Bearer, Summary: "Consultar solicitação OAuth validada", Tags: []string{"OAuth"}}), func(ctx context.Context, in *struct{ Body OAuthPedido }) (*struct{ Body OAuthSolicitacao }, error) {
		c, escopos, e := o.Validar(ctx, in.Body)
		if e != nil {
			return nil, httpapi.Err(ctx, apperr.Invalid(map[string]string{"pedido": e.Error()}))
		}
		return &struct{ Body OAuthSolicitacao }{OAuthSolicitacao{c, escopos}}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "oauth-consentimento", Method: "POST", Path: "/oauth/consentimento", Security: httpapi.Bearer, Summary: "Autorizar ou recusar aplicativo MCP", Tags: []string{"OAuth"}, Metadata: map[string]any{httpapi.MetaSemGuardaLoja: true}}, func(ctx context.Context, in *struct{ Body OAuthConsentimento }) (*struct{ Body OAuthRedirect }, error) {
		v, e := o.Consentir(ctx, in.Body)
		return &struct{ Body OAuthRedirect }{v}, httpapi.Err(ctx, e)
	})
	huma.Register(api, huma.Operation{OperationID: "oauth-conexoes", Method: "GET", Path: "/oauth/conexoes", Security: httpapi.Bearer, Summary: "Listar aplicativos conectados", Tags: []string{"OAuth"}}, func(ctx context.Context, in *httpapi.ListParams) (*struct{ Body httpapi.Page[OAuthConexao] }, error) {
		v, e := o.Conexoes(ctx, *in)
		return &struct{ Body httpapi.Page[OAuthConexao] }{v}, httpapi.Err(ctx, e)
	})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "oauth-revogar-conexao", Method: "DELETE", Path: "/oauth/conexoes/{id}", Security: httpapi.Bearer, Summary: "Revogar aplicativo conectado", Tags: []string{"OAuth"}, DefaultStatus: 204}), func(ctx context.Context, in *struct {
		ID uuid.UUID `path:"id"`
	}) (*struct{}, error) {
		return nil, httpapi.Err(ctx, o.RevogarConexao(ctx, in.ID))
	})
}

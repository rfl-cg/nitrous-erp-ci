package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/httpapi"
)

// OrigemNavegador é exportado de propósito: o Huma ignora os parâmetros de um struct embutido não exportado.
type OrigemNavegador struct {
	Origem string `header:"Origin" doc:"Enviado pelo navegador"`
}

type passkeySessaoOut struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      iam.Tokens
}

// RegistrarPasskey expõe a passkey do console: três rotas públicas (estado e entrada) e as da conta. Só no host do console, como o
// resto de /v1/plataforma. O limite por IP das públicas está em app.grupoLimitadoPorIP.
func (s *Service) RegistrarPasskey(api huma.API, secureCookie bool) {
	tag := []string{"Plataforma (dono)"}
	publica := func(id, metodo, path, resumo string) huma.Operation {
		return huma.Operation{OperationID: id, Method: metodo, Path: "/plataforma" + path, Summary: resumo, Tags: tag}
	}
	conta := func(id, metodo, path, resumo string, status int) huma.Operation {
		o := publica(id, metodo, path, resumo)
		o.Security, o.DefaultStatus = httpapi.Bearer, status
		return o
	}
	huma.Register(api, publica("plataforma-passkey-estado", http.MethodGet, "/passkey", "Se a entrada com passkey está ligada no console"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body EstadoPasskey }, error) {
			e, err := s.EstadoPasskey(ctx)
			return &struct{ Body EstadoPasskey }{e}, httpapi.Err(ctx, err)
		})
	huma.Register(api, publica("plataforma-passkey-entrar-iniciar", http.MethodPost, "/passkey/entrar/iniciar", "Pedir o desafio para entrar com passkey (404 com a passkey desligada)"),
		func(ctx context.Context, in *OrigemNavegador) (*struct{ Body PasskeyDesafio }, error) {
			d, err := s.IniciarEntradaPasskey(ctx, in.Origem)
			return &struct{ Body PasskeyDesafio }{d}, httpapi.Err(ctx, err)
		})
	huma.Register(api, publica("plataforma-passkey-entrar", http.MethodPost, "/passkey/entrar", "Entrar no console com passkey (404 com a passkey desligada)"),
		func(ctx context.Context, in *struct {
			OrigemNavegador
			Body PasskeyConclusaoEntrada
		}) (*passkeySessaoOut, error) {
			t, err := s.EntrarComPasskey(ctx, in.Origem, in.Body)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			out := &passkeySessaoOut{SetCookie: iam.CookieDaSessao(t, secureCookie), Body: t}
			out.Body.RefreshToken = "" // só no cookie HttpOnly
			return out, nil
		})

	huma.Register(api, conta("plataforma-passkeys", http.MethodGet, "/passkeys", "Minhas passkeys do console e a chave geral", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PasskeysConsole }, error) {
			p, err := s.Passkeys(ctx)
			return &struct{ Body PasskeysConsole }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, conta("plataforma-passkeys-chave", http.MethodPut, "/passkeys/chave", "Ligar (com o código do aplicativo) ou desligar a entrada com passkey; com motivo, vai para a auditoria", 0),
		func(ctx context.Context, in *struct{ Body PasskeyChaveEntrada }) (*struct{ Body PasskeysConsole }, error) {
			p, err := s.LigarPasskey(ctx, in.Body)
			return &struct{ Body PasskeysConsole }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, conta("plataforma-passkeys-iniciar", http.MethodPost, "/passkeys/iniciar", "Começar o registro de uma passkey (exige o código atual do aplicativo autenticador)", 0),
		func(ctx context.Context, in *struct {
			OrigemNavegador
			Body PasskeyRegistroEntrada
		}) (*struct{ Body PasskeyDesafio }, error) {
			d, err := s.IniciarPasskey(ctx, in.Origem, in.Body)
			return &struct{ Body PasskeyDesafio }{d}, httpapi.Err(ctx, err)
		})
	huma.Register(api, conta("plataforma-passkeys-concluir", http.MethodPost, "/passkeys", "Concluir o registro de uma passkey", http.StatusCreated),
		func(ctx context.Context, in *struct {
			OrigemNavegador
			Body PasskeyConclusaoEntrada
		}) (*struct{ Body Passkey }, error) {
			p, err := s.ConcluirPasskey(ctx, in.Origem, in.Body)
			return &struct{ Body Passkey }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, conta("plataforma-passkeys-apagar", http.MethodPost, "/passkeys/{id}/apagar", "Remover uma passkey minha (com motivo; vai para a auditoria)", http.StatusNoContent),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body PasskeyApagarEntrada
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.RemoverPasskey(ctx, uuid.MustParse(in.ID), in.Body.Motivo))
		})
}

package plataforma

import (
	"context"
	"net/http"
	"strings"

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

// RotaEntrarPasskey conclui a entrada. Fica sob /v1/auth porque é lá que o navegador manda o cookie do aparelho (PERM-20), e
// continua só no host do console (app.rotaDoConsole).
const RotaEntrarPasskey = "/v1/auth/passkey/entrar"

// RegistrarPasskey expõe a passkey do console: três rotas públicas (estado e entrada) e as da conta, só no host do console; e as duas
// que o ERP usa ao encerrar as sessões. O limite por IP das públicas está em app.grupoLimitadoPorIP.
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
	huma.Register(api, publica("plataforma-passkey-estado", http.MethodGet, "/passkey", "Se a entrada com passkey está ativada no console"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body EstadoPasskey }, error) {
			e, err := s.EstadoPasskey(ctx)
			return &struct{ Body EstadoPasskey }{e}, httpapi.Err(ctx, err)
		})
	huma.Register(api, publica("plataforma-passkey-entrar-iniciar", http.MethodPost, "/passkey/entrar/iniciar", "Pedir o desafio para entrar com passkey (404 com a passkey desativada)"),
		func(ctx context.Context, in *OrigemNavegador) (*struct{ Body PasskeyDesafio }, error) {
			d, err := s.IniciarEntradaPasskey(ctx, in.Origem)
			return &struct{ Body PasskeyDesafio }{d}, httpapi.Err(ctx, err)
		})
	entrar := publica("plataforma-passkey-entrar", http.MethodPost, "", "Entrar no console com passkey (404 com a passkey desativada)")
	entrar.Path = strings.TrimPrefix(RotaEntrarPasskey, "/v1")
	huma.Register(api, entrar,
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

	doErp := func(id, metodo, path, resumo string) huma.Operation {
		return httpapi.SemGuardaPlano(huma.Operation{OperationID: id, Method: metodo, Path: path, Summary: resumo, Tags: []string{"Autenticação"},
			Security: httpapi.Bearer, Metadata: map[string]any{httpapi.MetaSemGuardaLoja: true}})
	}
	huma.Register(api, doErp("minhas-passkeys-do-console", http.MethodGet, "/eu/passkeys-console", "Quantas passkeys do console do dono eu tenho valendo"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PasskeysContadas }, error) {
			n, err := s.MinhasPasskeys(ctx)
			return &struct{ Body PasskeysContadas }{n}, httpapi.Err(ctx, err)
		})
	// como «Encerrar as outras»: tirar o próprio acesso vale também no aparelho ainda não confiável
	remover := doErp("remover-minhas-passkeys-do-console", http.MethodPost, "/eu/passkeys-console/apagar", "Remover todas as minhas passkeys do console do dono")
	remover.Metadata[httpapi.MetaAparelhoRestrito] = true
	huma.Register(api, remover,
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PasskeysContadas }, error) {
			n, err := s.RemoverMinhasPasskeys(ctx)
			return &struct{ Body PasskeysContadas }{n}, httpapi.Err(ctx, err)
		})

	huma.Register(api, conta("plataforma-passkeys", http.MethodGet, "/passkeys", "Minhas passkeys do console e a chave geral", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PasskeysConsole }, error) {
			p, err := s.Passkeys(ctx)
			return &struct{ Body PasskeysConsole }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, conta("plataforma-passkeys-chave", http.MethodPut, "/passkeys/chave", "Ativar (com o código do aplicativo) ou desativar a entrada com passkey;  com motivo, vai para a auditoria", 0),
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

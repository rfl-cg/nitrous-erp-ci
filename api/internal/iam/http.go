package iam

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
)

const cookieName = "nitrous_refresh"

type tokensOut struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      Tokens
}

type ModoParam struct {
	Modo string `query:"modo" enum:"cookie,token" default:"cookie" doc:"cookie: refresh token em cookie HttpOnly (navegador). token: refresh token no corpo (apps e integrações)."`
}

// CookieDaSessao é o cookie do refresh token de uma sessão recém-aberta (sem refresh token, apaga o cookie). Também usado pela
// entrada com passkey do console.
func CookieDaSessao(t Tokens, secureCookie bool) http.Cookie {
	c := httpapi.CookieSessao(cookieName, "/v1/auth", t.RefreshToken, refreshTTL, secureCookie)
	if t.RefreshToken == "" {
		c.MaxAge = -1
	}
	return c
}

func (s *Service) Register(api huma.API, secureCookie bool) {
	out := func(t Tokens, m string) *tokensOut {
		o := &tokensOut{Body: t}
		o.SetCookie = CookieDaSessao(t, secureCookie)
		if m != "token" {
			o.Body.RefreshToken = ""
		}
		return o
	}
	tag := []string{"Autenticação"}

	huma.Register(api, huma.Operation{OperationID: "cadastrar-empresa", Method: http.MethodPost, Path: "/auth/cadastro", Summary: "Cadastrar empresa e administrador", Tags: tag},
		func(ctx context.Context, in *struct {
			ModoParam
			IdempotencyKey string `header:"Idempotency-Key" doc:"Opcional, de 16 a 64 caracteres. Reenvio com a mesma chave, e-mail e senha devolve a sessão da conta já criada (48 horas)"`
			Body           CadastroInput
		}) (*tokensOut, error) {
			in.Body.chaveRepeticao = in.IdempotencyKey
			t, err := s.Cadastrar(ctx, in.Body)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return out(t, in.Modo), nil
		})

	huma.Register(api, huma.Operation{OperationID: "opcoes-de-entrada", Method: http.MethodGet, Path: "/auth/opcoes", Summary: "Opções da tela de entrada", Description: "Público. Informa se o servidor aceita cadastrar empresa nova (a tela de login só exibe \"Criar conta\" quando sim).", Tags: tag},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body OpcoesEntrada }, error) {
			aberto, err := s.cadastroPublicoAberto(ctx)
			if err != nil { // sem a resposta, vale o ambiente: o POST confere de novo
				slog.ErrorContext(ctx, "opções de cadastro", "err", err)
				aberto = s.CadastroAberto
			}
			o := OpcoesEntrada{CadastroAberto: aberto, TurnstileSiteKey: s.Turnstile.ChaveSite()}
			if aberto {
				ligada, err := s.escolhaDePlano(ctx)
				if err != nil { // sem a resposta, a tela segue com o cadastro de sempre
					slog.ErrorContext(ctx, "opções de cadastro", "err", err)
				}
				o.EscolhaDePlano = ligada
			}
			return &struct{ Body OpcoesEntrada }{o}, nil
		})

	type catalogoOut struct {
		CacheControl string `header:"Cache-Control"`
		Body         CatalogoDoCadastro
	}
	huma.Register(api, huma.Operation{OperationID: "planos-do-cadastro", Method: http.MethodGet, Path: "/auth/planos", Summary: "Planos e serviços oferecidos no cadastro", Description: "Público. Responde 404 enquanto a escolha de plano estiver desativada.", Tags: tag},
		func(ctx context.Context, _ *httpapi.Empty) (*catalogoOut, error) {
			c, err := s.CatalogoPublico(ctx)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &catalogoOut{CacheControl: "public, max-age=60", Body: c}, nil
		})

	huma.Register(api, huma.Operation{OperationID: "login", Method: http.MethodPost, Path: "/auth/login", Summary: "Entrar", Tags: tag},
		func(ctx context.Context, in *struct {
			ModoParam
			Body LoginInput
		}) (*tokensOut, error) {
			t, err := s.Login(ctx, in.Body)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return out(t, in.Modo), nil
		})

	type refreshIn struct {
		ModoParam
		Cookie string `cookie:"nitrous_refresh"`
		Body   struct {
			RefreshToken string    `json:"refresh_token,omitempty" required:"false"`
			LojaID       uuid.UUID `json:"loja_id,omitempty" required:"false" doc:"Trocar de loja ao renovar a sessão"`
		} `required:"false"`
	}
	huma.Register(api, huma.Operation{OperationID: "renovar-sessao", Method: http.MethodPost, Path: "/auth/refresh", Summary: "Renovar sessão (e opcionalmente trocar de loja)", Tags: tag},
		func(ctx context.Context, in *refreshIn) (*tokensOut, error) {
			rt := in.Body.RefreshToken
			if rt == "" {
				rt = in.Cookie
			}
			t, err := s.Refresh(ctx, rt, in.Body.LojaID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return out(t, in.Modo), nil
		})

	huma.Register(api, huma.Operation{OperationID: "logout", Method: http.MethodPost, Path: "/auth/logout", Summary: "Sair", Tags: tag, DefaultStatus: 204},
		func(ctx context.Context, in *refreshIn) (*struct {
			SetCookie http.Cookie `header:"Set-Cookie"`
		}, error) {
			rt := in.Body.RefreshToken
			if rt == "" {
				rt = in.Cookie
			}
			_ = s.Logout(ctx, rt)
			o := &struct {
				SetCookie http.Cookie `header:"Set-Cookie"`
			}{}
			o.SetCookie = httpapi.ApagarCookieSessao(cookieName, "/v1/auth", secureCookie)
			return o, nil
		})

	s.registrarEsqueciSenha(api)
	s.registrarConfirmacao(api, out)
	s.registrarDuasEtapas(api, out)
	s.registrarCodigos(api)
	s.registrarStepup(api)
	s.registrarWhatsAppPlataforma(api)
	s.registrarGrupoEconomico(api, out)

	huma.Register(api, huma.Operation{OperationID: "me", Method: http.MethodGet, Path: "/auth/me", Summary: "Usuário logado", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body Me }, error) {
			m, err := s.Me(ctx)
			return &struct{ Body Me }{m}, httpapi.Err(ctx, err)
		})

	s.registrarMinhaSenha(api)
	s.registrarSessoes(api)
	s.registrarPrimeiroAcesso(api)
	s.registrarAcessoPessoas(api)
	s.registrarSimulador(api)
	s.registrarContexto(api)
	s.registrarPolitica(api)
	s.registrarModelos(api)
	s.registrarLimites(api)
	s.registrarCampos(api)
	s.registrarDelegacoes(api)

	cfg := []string{"Configurações"}
	huma.Register(api, huma.Operation{OperationID: "listar-lojas", Method: http.MethodGet, Path: "/lojas", Summary: "Listar lojas", Tags: cfg, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []Loja }, error) {
			l, err := s.ListarLojas(ctx)
			return &struct{ Body []Loja }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "criar-loja", Method: http.MethodPost, Path: "/lojas", Summary: "Criar loja", Tags: cfg, Security: httpapi.Bearer, DefaultStatus: 201},
		func(ctx context.Context, in *struct{ Body LojaInput }) (*struct{ Body Loja }, error) {
			l, err := s.CriarLoja(ctx, in.Body)
			return &struct{ Body Loja }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "gestao-lojas", Method: http.MethodGet, Path: "/lojas/gestao", Summary: "Lojas ativas e inativas para gestão", Tags: cfg, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []LojaGestao }, error) {
			l, err := s.LojasGestao(ctx)
			return &struct{ Body []LojaGestao }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "atualizar-loja", Method: http.MethodPut, Path: "/lojas/{id}", Summary: "Editar ou inativar loja", Tags: cfg, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body LojaEdicao
		}) (*struct{ Body Loja }, error) {
			l, err := s.AtualizarLoja(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body Loja }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-grupos-acesso", Method: http.MethodGet, Path: "/grupos-acesso", Summary: "Listar grupos de acesso", Tags: cfg, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []Grupo }, error) {
			g, err := s.ListarGrupos(ctx)
			return &struct{ Body []Grupo }{g}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-grupo-acesso", Method: http.MethodGet, Path: "/grupos-acesso/{id}", Summary: "Visualizar grupo e usuários", Tags: cfg, Security: httpapi.Bearer},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body GrupoDetalhe }, error) {
			g, err := s.ObterGrupo(ctx, uuid.MustParse(in.ID))
			return &struct{ Body GrupoDetalhe }{g}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "criar-grupo-acesso", Method: http.MethodPost, Path: "/grupos-acesso", Summary: "Criar grupo de acesso", Tags: cfg, Security: httpapi.Bearer, DefaultStatus: 201},
		func(ctx context.Context, in *struct{ Body GrupoInput }) (*struct{ Body Grupo }, error) {
			g, err := s.SalvarGrupo(ctx, uuid.Nil, in.Body)
			return &struct{ Body Grupo }{g}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "atualizar-grupo-acesso", Method: http.MethodPut, Path: "/grupos-acesso/{id}", Summary: "Atualizar grupo de acesso", Tags: cfg, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body GrupoInput
		}) (*struct{ Body Grupo }, error) {
			g, err := s.SalvarGrupo(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body Grupo }{g}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "sugerir-permissoes-grupo", Method: http.MethodPost, Path: "/grupos/sugerir-permissoes", Summary: "Sugerir permissões de um grupo com IA (nada é salvo)", Tags: cfg, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body SugestaoPermissoesInput }) (*struct{ Body SugestaoPermissoes }, error) {
			o, err := s.SugerirPermissoes(ctx, in.Body)
			return &struct{ Body SugestaoPermissoes }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-permissoes", Method: http.MethodGet, Path: "/permissoes", Summary: "Catálogo de permissões", Tags: cfg, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []perms.ModuloPermissoes }, error) {
			return &struct{ Body []perms.ModuloPermissoes }{perms.Catalogo}, nil
		})
	huma.Register(api, huma.Operation{OperationID: "listar-chaves-api", Method: http.MethodGet, Path: "/chaves-api", Summary: "Listar chaves de API (MCP)", Tags: cfg, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []ChaveAPI }, error) {
			k, err := s.ListarChaves(ctx)
			return &struct{ Body []ChaveAPI }{k}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "criar-chave-api", Method: http.MethodPost, Path: "/chaves-api", Summary: "Criar chave de API (MCP)", Tags: cfg, Security: httpapi.Bearer, DefaultStatus: 201},
		func(ctx context.Context, in *struct{ Body ChaveInput }) (*struct{ Body ChaveAPI }, error) {
			k, err := s.CriarChave(ctx, in.Body)
			return &struct{ Body ChaveAPI }{k}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "revogar-chave-api", Method: http.MethodDelete, Path: "/chaves-api/{id}", Summary: "Revogar chave de API", Tags: cfg, Security: httpapi.Bearer, DefaultStatus: 204}),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.RevogarChave(ctx, uuid.MustParse(in.ID)))
		})
}

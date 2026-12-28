package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// registrarDuasEtapas expõe a verificação em duas etapas. As rotas da conta exigem sessão de navegador (JWT); as da entrada são
// públicas e só aceitam o desafio assinado que o login devolve quando a senha estava certa. Chaves de API não passam por aqui.
func (s *Service) registrarDuasEtapas(api huma.API, out func(Tokens, string) *tokensOut) {
	tag := []string{"Autenticação"}
	huma.Register(api, huma.Operation{OperationID: "duas-etapas-estado", Method: http.MethodGet, Path: "/auth/2fa", Summary: "Estado da verificação em duas etapas", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body DuasEtapasEstado }, error) {
			e, err := s.DuasEtapasEstado(ctx)
			return &struct{ Body DuasEtapasEstado }{e}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "duas-etapas-iniciar", Method: http.MethodPost, Path: "/auth/2fa/iniciar", Summary: "Iniciar a ativação da verificação em duas etapas (chave e QR code)", Tags: tag, Security: httpapi.Bearer}),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body DuasEtapasConfig }, error) {
			c, err := s.IniciarDuasEtapas(ctx)
			return &struct{ Body DuasEtapasConfig }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "duas-etapas-ativar", Method: http.MethodPost, Path: "/auth/2fa/ativar", Summary: "Confirmar o primeiro código e ativar; devolve os códigos de recuperação", Tags: tag, Security: httpapi.Bearer}),
		func(ctx context.Context, in *struct{ Body DuasEtapasCodigoInput }) (*struct{ Body DuasEtapasCodigosOut }, error) {
			c, err := s.AtivarDuasEtapas(ctx, in.Body.Codigo)
			return &struct{ Body DuasEtapasCodigosOut }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "duas-etapas-novos-codigos", Method: http.MethodPost, Path: "/auth/2fa/codigos", Summary: "Gerar novos códigos de recuperação (os antigos deixam de valer)", Tags: tag, Security: httpapi.Bearer}),
		func(ctx context.Context, in *struct{ Body DuasEtapasCodigoInput }) (*struct{ Body DuasEtapasCodigosOut }, error) {
			c, err := s.NovosCodigosRecuperacao(ctx, in.Body.Codigo)
			return &struct{ Body DuasEtapasCodigosOut }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "duas-etapas-desligar", Method: http.MethodPost, Path: "/auth/2fa/desligar", Summary: "Desativar a verificação em duas etapas", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 204}),
		func(ctx context.Context, in *struct{ Body DuasEtapasCodigoInput }) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.DesligarDuasEtapas(ctx, in.Body.Codigo))
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "duas-etapas-prova-oauth", Method: http.MethodPost, Path: "/auth/2fa/oauth", Summary: "Confirmar o código antes de conectar um aplicativo pelo OAuth do MCP", Tags: tag, Security: httpapi.Bearer}),
		func(ctx context.Context, in *struct{ Body DuasEtapasProvaInput }) (*struct{ Body DuasEtapasProva }, error) {
			p, err := s.ProvaOAuth(ctx, in.Body)
			return &struct{ Body DuasEtapasProva }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "duas-etapas-redefinir", Method: http.MethodPost, Path: "/usuarios/{id}/2fa/redefinir", Summary: "Redefinir a verificação em duas etapas de outra pessoa", Tags: []string{"Configurações"}, Security: httpapi.Bearer, DefaultStatus: 204},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.RedefinirDuasEtapas(ctx, uuid.MustParse(in.ID)))
		})

	huma.Register(api, huma.Operation{OperationID: "duas-etapas-verificar", Method: http.MethodPost, Path: "/auth/2fa/verificar", Summary: "Entrar com o código da verificação em duas etapas", Description: "Público. Usa o desafio devolvido por /auth/login quando a senha estava certa.", Tags: tag},
		func(ctx context.Context, in *struct {
			ModoParam
			Body DuasEtapasVerificarInput
		}) (*tokensOut, error) {
			t, err := s.VerificarEntrada(ctx, in.Body)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return out(t, in.Modo), nil
		})
	huma.Register(api, huma.Operation{OperationID: "duas-etapas-configurar-entrada", Method: http.MethodPost, Path: "/auth/2fa/configurar", Summary: "Iniciar a ativação da verificação na entrada (grupo que exige)", Description: "Público. Usa o desafio do tipo configurar.", Tags: tag},
		func(ctx context.Context, in *struct{ Body DuasEtapasDesafioInput }) (*struct{ Body DuasEtapasConfig }, error) {
			c, err := s.ConfigurarEntrada(ctx, in.Body.Desafio)
			return &struct{ Body DuasEtapasConfig }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "duas-etapas-confirmar-entrada", Method: http.MethodPost, Path: "/auth/2fa/configurar/confirmar", Summary: "Confirmar o primeiro código na entrada: ativa a verificação, devolve os códigos de recuperação e a sessão", Tags: tag},
		func(ctx context.Context, in *struct {
			ModoParam
			Body DuasEtapasVerificarInput
		}) (*tokensOut, error) {
			t, err := s.ConfirmarConfiguracaoEntrada(ctx, in.Body)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return out(t, in.Modo), nil
		})
}

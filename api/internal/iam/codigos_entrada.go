package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// ---------- HTTP ----------

func (s *Service) registrarCodigos(api huma.API) {
	tag := []string{"Autenticação"}
	huma.Register(api, huma.Operation{OperationID: "codigos-disponivel", Method: http.MethodGet, Path: "/auth/codigos", Summary: "Os códigos por WhatsApp ou e-mail estão ativados?", Tags: tag,
		Description: "Público. Apenas informa o que o ambiente envia (a tela «Esqueci a senha» exibe ou oculta a opção); não revela nada sobre contas."},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body CodigosDisponivelOut }, error) {
			return &struct{ Body CodigosDisponivelOut }{CodigosDisponivelOut{Disponivel: s.CodigosDisponivel() && s.emailAtivo(), WhatsApp: s.WhatsAppDisponivel()}}, nil
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "canal-codigos-definir", Method: http.MethodPost, Path: "/auth/codigos/canal", Summary: "Escolher o canal dos códigos (WhatsApp ou e-mail)", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 204,
		Description: "O e-mail vale sempre; o WhatsApp exige celular verificado. Se o WhatsApp falhar, o código segue por e-mail."}),
		func(ctx context.Context, in *struct{ Body CanalInput }) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.DefinirCanal(ctx, in.Body))
		})
	huma.Register(api, huma.Operation{OperationID: "atendente-whatsapp-definir", Method: http.MethodPut, Path: "/auth/celular/atendente", Summary: "Ativar ou desativar o Assistente pelo WhatsApp (WA-02)", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 204,
		Description: "Exige celular confirmado e a chave da empresa ativada em Assistente › Configurações. Alterar ou remover o celular desativa."},
		func(ctx context.Context, in *struct{ Body AtendenteInput }) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.DefinirAtendente(ctx, in.Body.Ligado))
		})
	huma.Register(api, huma.Operation{OperationID: "celular-estado", Method: http.MethodGet, Path: "/auth/celular", Summary: "Celular e canal dos códigos da conta", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body CelularEstado }, error) {
			e, err := s.CelularEstado(ctx)
			return &struct{ Body CelularEstado }{e}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "celular-definir", Method: http.MethodPost, Path: "/auth/celular", Summary: "Cadastrar ou alterar o celular e enviar o código de confirmação", Tags: tag, Security: httpapi.Bearer,
		Description: "Exige a senha atual. O número só é usado após a confirmação. Avisa por e-mail e gera alerta de segurança."}),
		func(ctx context.Context, in *struct{ Body CelularInput }) (*struct{ Body CodigoEnvioOut }, error) {
			o, err := s.DefinirCelular(ctx, in.Body)
			return &struct{ Body CodigoEnvioOut }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "celular-reenviar", Method: http.MethodPost, Path: "/auth/celular/reenviar", Summary: "Enviar outro código ao celular pendente", Tags: tag, Security: httpapi.Bearer}),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body CodigoEnvioOut }, error) {
			o, err := s.ReenviarCodigoCelular(ctx)
			return &struct{ Body CodigoEnvioOut }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "celular-verificar", Method: http.MethodPost, Path: "/auth/celular/verificar", Summary: "Confirmar o celular com o código recebido por WhatsApp", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 204}),
		func(ctx context.Context, in *struct{ Body CelularCodigoInput }) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.VerificarCelular(ctx, in.Body))
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "celular-remover", Method: http.MethodPost, Path: "/auth/celular/remover", Summary: "Remover o celular da conta", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 204,
		Description: "Exige a senha atual. Com o código por WhatsApp ativado como segundo fator, desative-o antes (ou escolha o e-mail como canal)."}),
		func(ctx context.Context, in *struct{ Body CelularRemoverInput }) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.RemoverCelular(ctx, in.Body))
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "duas-etapas-codigo-enviar", Method: http.MethodPost, Path: "/auth/2fa/codigo/enviar", Summary: "Enviar um código (pelo canal escolhido) para ativar ou desativar o código como segundo fator", Tags: tag, Security: httpapi.Bearer}),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body CodigoEnvioOut }, error) {
			o, err := s.EnviarCodigoConfirmacao(ctx)
			return &struct{ Body CodigoEnvioOut }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "duas-etapas-codigo-ligar", Method: http.MethodPost, Path: "/auth/2fa/codigo/ligar", Summary: "Ativar o código por WhatsApp ou e-mail como segundo fator", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 204,
		Description: "O aplicativo autenticador continua recomendado. Grupo que exige o aplicativo não aceita o código enviado."}),
		func(ctx context.Context, in *struct{ Body CelularCodigoInput }) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.LigarCodigo(ctx, in.Body))
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "duas-etapas-codigo-desligar", Method: http.MethodPost, Path: "/auth/2fa/codigo/desligar", Summary: "Desativar o código por WhatsApp ou e-mail como segundo fator", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 204}),
		func(ctx context.Context, in *struct{ Body CelularCodigoInput }) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.DesligarCodigo(ctx, in.Body))
		})
	huma.Register(api, huma.Operation{OperationID: "duas-etapas-codigo-entrada", Method: http.MethodPost, Path: "/auth/2fa/codigo/entrada", Summary: "Enviar o código de entrada (WhatsApp ou e-mail)", Tags: tag,
		Description: "Público. Usa o desafio devolvido por /auth/login quando a senha estava certa; depois confirme com /auth/2fa/verificar (metodo enviado)."},
		func(ctx context.Context, in *struct{ Body DuasEtapasDesafioInput }) (*struct{ Body CodigoEnvioOut }, error) {
			o, err := s.EnviarCodigoEntrada(ctx, in.Body.Desafio)
			return &struct{ Body CodigoEnvioOut }{o}, httpapi.Err(ctx, err)
		})
	s.registrarRecuperacaoCodigo(api)
}

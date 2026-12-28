package telegram

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// RegisterAPI expõe as rotas do Telegram para quem está logado (Meu perfil e Configurações). O webhook público é o Register.
func (s *Service) RegisterAPI(api huma.API) {
	tag := []string{"Telegram"}
	huma.Register(api, huma.Operation{OperationID: "telegram-estado", Method: http.MethodGet, Path: "/telegram", Summary: "O Telegram do usuário conectado: conectado ou não, bot e preferências do espelho", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body EstadoPessoa }, error) {
			o, err := s.Estado(ctx)
			return &struct{ Body EstadoPessoa }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "telegram-conectar", Method: http.MethodPost, Path: "/telegram/conectar", Summary: "Gerar o link de uso único para conectar o Telegram",
		Description: "O link vale poucos minutos e uma única vez (t.me/<bot>?start=<código>). Apenas sessão de usuário.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body LinkConexao }, error) {
			o, err := s.Conectar(ctx)
			return &struct{ Body LinkConexao }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "telegram-desconectar", Method: http.MethodPost, Path: "/telegram/desconectar", Summary: "Desconectar o Telegram da pessoa", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.Desconectar(ctx))
		})
	huma.Register(api, huma.Operation{OperationID: "telegram-preferencias", Method: http.MethodPut, Path: "/telegram/preferencias", Summary: "Escolher o que do sino é espelhado no Telegram", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body PreferenciasInput }) (*struct{ Body EstadoPessoa }, error) {
			o, err := s.SalvarPreferencias(ctx, in.Body)
			return &struct{ Body EstadoPessoa }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "telegram-empresa", Method: http.MethodGet, Path: "/telegram/empresa", Summary: "Configuração do Telegram da empresa (bot, chave, saúde)", Description: "Requer config.canais.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body EmpresaTelegram }, error) {
			o, err := s.Empresa(ctx)
			return &struct{ Body EmpresaTelegram }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "telegram-empresa-salvar", Method: http.MethodPut, Path: "/telegram/empresa", Summary: "Ativar ou desativar o Telegram da empresa e escolher o bot",
		Description: "No bot próprio o token é apenas recebido (cifrado no cofre) e o webhook é registrado no Telegram com um segredo novo. Requer config.canais.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body EmpresaTelegramInput }) (*struct{ Body EmpresaTelegram }, error) {
			o, err := s.SalvarEmpresa(ctx, in.Body)
			return &struct{ Body EmpresaTelegram }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "telegram-empresa-verificar", Method: http.MethodPost, Path: "/telegram/empresa/verificar", Summary: "Testar a conexão do bot (getMe e webhook)", Description: "Requer config.canais.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body EmpresaTelegram }, error) {
			o, err := s.Verificar(ctx)
			return &struct{ Body EmpresaTelegram }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "telegram-cliente-convite", Method: http.MethodPost, Path: "/telegram/clientes/{id}/convite", Summary: "Gerar o convite do Telegram de um cliente",
		Description: "O cliente só passa a receber avisos após ler o aviso e tocar em «Aceito» no bot (consentimento explícito). Requer cadastros.clientes.editar.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body ConviteCliente }, error) {
			o, err := s.ConviteDoCliente(ctx, uuid.MustParse(in.ID))
			return &struct{ Body ConviteCliente }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "telegram-cliente-status", Method: http.MethodGet, Path: "/telegram/clientes/{id}", Summary: "Situação do Telegram de um cliente (conectado e consentimento)", Description: "Requer cadastros.clientes.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body StatusCliente }, error) {
			o, err := s.StatusDoCliente(ctx, uuid.MustParse(in.ID))
			return &struct{ Body StatusCliente }{o}, httpapi.Err(ctx, err)
		})
}

package correio

// Rotas do console em /v1/plataforma/correio: só o dono (404 para os demais), fora do MCP. Os services conferem o dono.

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/plataforma"
	"nitrous/api/internal/platform/httpapi"
)

// maxCorpoEnvio cabe 4 MB de anexos em base64 mais o texto.
const maxCorpoEnvio = 7 << 20

type corpoDesfazer struct {
	Desfazer bool `json:"desfazer,omitempty"`
}

// RegisterConsole publica as rotas da tela «E-mail da empresa».
func (s *Service) RegisterConsole(api huma.API) {
	op := func(id, metodo, path, resumo string, status ...int) huma.Operation {
		o := plataforma.OpDono("plataforma-correio-"+id, metodo, "/correio"+path, "CD-35: "+resumo, status...)
		o.Tags = []string{"E-mail da empresa"}
		return o
	}
	envio := func(o huma.Operation) huma.Operation {
		o.MaxBodyBytes = maxCorpoEnvio
		return o
	}
	vazio := func(ctx context.Context, err error) (*struct{}, error) { return nil, httpapi.Err(ctx, err) }

	huma.Register(api, op("configuracao", http.MethodGet, "/configuracao", "o que está ligado, endereços, não lidas e espaço usado"),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[CorreioConfiguracao], error) {
			v, err := s.Configuracao(ctx)
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, op("conversas", http.MethodGet, "/conversas", "conversas de uma caixa, com busca"),
		func(ctx context.Context, in *struct {
			httpapi.ListParams
			Caixa string `query:"caixa" maxLength:"64" doc:"Parte local do endereço, «outros», «enviados», «arquivados» ou «descartados»"`
		}) (*httpapi.Corpo[CorreioPagina], error) {
			v, err := s.Lista(ctx, in.Caixa, in.Q, in.Page, in.PerPage)
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, op("conversa", http.MethodGet, "/conversas/{id}", "uma conversa com as mensagens (a leitura é registrada)"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[CorreioConversaConsole], error) {
			v, err := s.Detalhe(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, op("lida", http.MethodPost, "/conversas/{id}/lida", "marcar como lida", http.StatusNoContent),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return vazio(ctx, s.MarcarLida(ctx, uuid.MustParse(in.ID)))
		})
	type estadoIn struct {
		httpapi.IDPath
		Body corpoDesfazer
	}
	huma.Register(api, op("arquivar", http.MethodPost, "/conversas/{id}/arquivar", "arquivar ou desarquivar", http.StatusNoContent),
		func(ctx context.Context, in *estadoIn) (*struct{}, error) {
			return vazio(ctx, s.Arquivar(ctx, uuid.MustParse(in.ID), in.Body.Desfazer))
		})
	huma.Register(api, op("descartar", http.MethodPost, "/conversas/{id}/descartar", "descartar ou restaurar", http.StatusNoContent),
		func(ctx context.Context, in *estadoIn) (*struct{}, error) {
			return vazio(ctx, s.Descartar(ctx, uuid.MustParse(in.ID), in.Body.Desfazer))
		})
	huma.Register(api, op("excluir", http.MethodDelete, "/conversas/{id}", "excluir a conversa e os arquivos (com motivo)", http.StatusNoContent),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body struct {
				Motivo string `json:"motivo" minLength:"10" maxLength:"300"`
			}
		}) (*struct{}, error) {
			return vazio(ctx, s.ExcluirConversa(ctx, uuid.MustParse(in.ID), in.Body.Motivo))
		})
	huma.Register(api, envio(op("responder", http.MethodPost, "/conversas/{id}/responder", "responder (ou agendar a resposta) a uma mensagem")),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body CorreioResposta
		}) (*httpapi.Corpo[CorreioEnviado], error) {
			v, err := s.Responder(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, envio(op("escrever", http.MethodPost, "/mensagens", "escrever (ou agendar) uma mensagem nova")),
		func(ctx context.Context, in *struct{ Body CorreioNovaMensagem }) (*httpapi.Corpo[CorreioEnviado], error) {
			v, err := s.Escrever(ctx, in.Body)
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, op("cancelar", http.MethodPost, "/mensagens/{id}/cancelar", "cancelar um envio agendado", http.StatusNoContent),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return vazio(ctx, s.CancelarAgendada(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, op("chamado-previa", http.MethodGet, "/conversas/{id}/chamado", "o que o chamado aberto a partir da mensagem mostraria"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Mensagem string `query:"mensagem" format:"uuid" required:"true"`
		}) (*httpapi.Corpo[CorreioChamadoPrevia], error) {
			v, err := s.PreviaChamado(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.Mensagem))
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, op("chamado", http.MethodPost, "/conversas/{id}/chamado", "abrir chamado de suporte em nome do remetente confirmado"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body CorreioChamadoEntrada
		}) (*httpapi.Corpo[CorreioChamadoAberto], error) {
			v, err := s.AbrirChamado(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, op("anexo", http.MethodGet, "/anexos/{id}", "baixar um anexo (sempre como arquivo; não há antivírus)"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.ArquivoOut, error) {
			v, err := s.BaixarAnexo(ctx, uuid.MustParse(in.ID))
			return v, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("endereco", http.MethodPut, "/enderecos/{id}", "nome, assinatura e ativação de um endereço", http.StatusNoContent),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body CorreioEnderecoEntrada
		}) (*struct{}, error) {
			return vazio(ctx, s.AlterarEndereco(ctx, uuid.MustParse(in.ID), in.Body))
		})
	huma.Register(api, op("bloqueios", http.MethodGet, "/bloqueios", "remetentes bloqueados"),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]CorreioBloqueio], error) {
			v, err := s.ListarBloqueios(ctx)
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, op("bloquear", http.MethodPost, "/bloqueios", "bloquear um endereço ou domínio", http.StatusNoContent),
		func(ctx context.Context, in *struct {
			Body struct {
				Remetente string `json:"remetente" minLength:"2" maxLength:"320"`
				Motivo    string `json:"motivo" minLength:"10" maxLength:"300"`
			}
		}) (*struct{}, error) {
			return vazio(ctx, s.BloquearRemetente(ctx, in.Body.Remetente, in.Body.Motivo))
		})
	huma.Register(api, op("desbloquear", http.MethodDelete, "/bloqueios/{id}", "desbloquear um remetente", http.StatusNoContent),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return vazio(ctx, s.DesbloquearRemetente(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, op("modelos", http.MethodGet, "/modelos", "modelos de mensagem"),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]CorreioModelo], error) {
			v, err := s.Modelos(ctx)
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, op("modelo-criar", http.MethodPost, "/modelos", "criar modelo de mensagem", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body CorreioModeloEntrada }) (*httpapi.Corpo[CorreioModelo], error) {
			v, err := s.SalvarModelo(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, op("modelo-salvar", http.MethodPut, "/modelos/{id}", "alterar modelo de mensagem"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body CorreioModeloEntrada
		}) (*httpapi.Corpo[CorreioModelo], error) {
			v, err := s.SalvarModelo(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, op("modelo-excluir", http.MethodDelete, "/modelos/{id}", "excluir modelo de mensagem", http.StatusNoContent),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return vazio(ctx, s.ExcluirModelo(ctx, uuid.MustParse(in.ID)))
		})
}

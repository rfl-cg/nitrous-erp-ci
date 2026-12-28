package agendados

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
)

type RelAgendamentoPath struct {
	ID string `path:"id" doc:"Id do agendamento"`
}

func idDe(s string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, apperr.NotFound("Agendamento")
	}
	return id, nil
}

func (s *Service) Register(api huma.API) {
	tag := []string{"Relatórios agendados"}
	op := func(id, method, path, resumo string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: resumo, Tags: tag, Security: httpapi.Bearer, DefaultStatus: status}
	}
	huma.Register(api, op("listar-relatorios-agendados", http.MethodGet, "/relatorios-agendados", "Listar os envios agendados de relatórios de quem pergunta", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body RelAgendamentoLista }, error) {
			l, err := s.Listar(ctx)
			return &struct{ Body RelAgendamentoLista }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("opcoes-relatorios-agendados", http.MethodGet, "/relatorios-agendados/opcoes", "Quem pode receber um relatório agendado e o e-mail do contador", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body RelAgendamentoOpcoes }, error) {
			o, err := s.Opcoes(ctx)
			return &struct{ Body RelAgendamentoOpcoes }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("criar-relatorio-agendado", http.MethodPost, "/relatorios-agendados", "Agendar o envio de um relatório por e-mail (roda com as permissões de quem agenda)", 201),
		func(ctx context.Context, in *struct{ Body RelAgendamentoEntrada }) (*struct{ Body RelAgendamento }, error) {
			a, err := s.Criar(ctx, in.Body)
			return &struct{ Body RelAgendamento }{a}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("obter-relatorio-agendado", http.MethodGet, "/relatorios-agendados/{id}", "Consultar um envio agendado", 0),
		func(ctx context.Context, in *RelAgendamentoPath) (*struct{ Body RelAgendamento }, error) {
			id, err := idDe(in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			a, err := s.Obter(ctx, id)
			return &struct{ Body RelAgendamento }{a}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("atualizar-relatorio-agendado", http.MethodPut, "/relatorios-agendados/{id}", "Alterar um envio agendado (salvar também o retoma)", 0),
		func(ctx context.Context, in *struct {
			RelAgendamentoPath
			Body RelAgendamentoEntrada
		}) (*struct{ Body RelAgendamento }, error) {
			id, err := idDe(in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			a, err := s.Atualizar(ctx, id, in.Body)
			return &struct{ Body RelAgendamento }{a}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("excluir-relatorio-agendado", http.MethodDelete, "/relatorios-agendados/{id}", "Excluir um envio agendado e o histórico", 204),
		func(ctx context.Context, in *RelAgendamentoPath) (*struct{}, error) {
			id, err := idDe(in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return nil, httpapi.Err(ctx, s.Excluir(ctx, id))
		})
	huma.Register(api, op("pausar-relatorio-agendado", http.MethodPost, "/relatorios-agendados/{id}/pausar", "Pausar um envio agendado", 0),
		func(ctx context.Context, in *RelAgendamentoPath) (*struct{ Body RelAgendamento }, error) {
			id, err := idDe(in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			a, err := s.Pausar(ctx, id, false)
			return &struct{ Body RelAgendamento }{a}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("retomar-relatorio-agendado", http.MethodPost, "/relatorios-agendados/{id}/retomar", "Retomar um envio pausado (a partir do próximo horário)", 0),
		func(ctx context.Context, in *RelAgendamentoPath) (*struct{ Body RelAgendamento }, error) {
			id, err := idDe(in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			a, err := s.Pausar(ctx, id, true)
			return &struct{ Body RelAgendamento }{a}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("enviar-agora-relatorio-agendado", http.MethodPost, "/relatorios-agendados/{id}/enviar-agora", "Gerar e enviar agora, sem alterar o calendário", 0),
		func(ctx context.Context, in *RelAgendamentoPath) (*struct{ Body RelExecucao }, error) {
			id, err := idDe(in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			x, err := s.ExecutarAgora(ctx, id)
			return &struct{ Body RelExecucao }{x}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("historico-relatorio-agendado", http.MethodGet, "/relatorios-agendados/{id}/execucoes", "Histórico de envios (com as falhas)", 0),
		func(ctx context.Context, in *RelAgendamentoPath) (*struct{ Body RelExecucaoLista }, error) {
			id, err := idDe(in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			l, err := s.Execucoes(ctx, id)
			return &struct{ Body RelExecucaoLista }{l}, httpapi.Err(ctx, err)
		})
}

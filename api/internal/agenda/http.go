package agenda

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
)

// VisaoAgendaIn são os filtros da agenda de um intervalo.
type VisaoAgendaIn struct {
	De      string `query:"de" doc:"Primeiro dia (AAAA-MM-DD, Brasília)"`
	Ate     string `query:"ate" doc:"Último dia, inclusive. Até 93 dias depois de «de»"`
	Escopo  string `query:"escopo" enum:"minhas,equipe," doc:"«equipe» exige agenda.equipe.ver"`
	Pessoas string `query:"pessoas" doc:"Escopo equipe: ids de usuário separados por vírgula (vazio: todos)"`
	LojaID  string `query:"loja_id" doc:"Vazio ou «todas»: as lojas a que você tem acesso"`
	Camadas string `query:"camadas" doc:"Chaves separadas por vírgula (vazio: as que você não desativou nas preferências). Inclua «meus» para os itens próprios"`
	Tipos   string `query:"tipos" doc:"Itens próprios: compromisso, tarefa, lembrete, retorno (vírgula)"`
	Abertos bool   `query:"abertos" doc:"Só tarefas e retornos em aberto, de qualquer data até «ate». Tarefa ou retorno com repetição: as ocorrências não concluídas dos últimos 30 dias até «ate»"`
}

func csv(s string) []string {
	out := []string{}
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Filtro converte o pedido HTTP no filtro do service (compartilhado com o MCP).
func (in VisaoAgendaIn) Filtro() (AgendaFiltro, error) {
	f := AgendaFiltro{De: in.De, Ate: in.Ate, Escopo: in.Escopo, LojaID: in.LojaID, Camadas: csv(in.Camadas), Tipos: csv(in.Tipos), Abertos: in.Abertos}
	for _, p := range csv(in.Pessoas) {
		id, err := uuid.Parse(p)
		if err != nil {
			return f, apperr.Invalid(map[string]string{"pessoas": "Informe ids de usuário válidos."})
		}
		f.Pessoas = append(f.Pessoas, id)
	}
	return f, nil
}

func (s *Service) Register(api huma.API) {
	tag := []string{"Agenda"}
	reg := func(id, method, path, resumo string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: resumo, Tags: tag, Security: httpapi.Bearer, DefaultStatus: status}
	}
	huma.Register(api, reg("listar-agenda", http.MethodGet, "/agenda", "A agenda de um intervalo: itens próprios e as camadas do sistema", 0),
		func(ctx context.Context, in *VisaoAgendaIn) (*httpapi.ListaOut[AgendaVisao], error) {
			f, err := in.Filtro()
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return httpapi.ComTeto(ctx, func(ctx context.Context) (AgendaVisao, error) { return s.Visao(ctx, f) })
		})
	huma.Register(api, reg("agenda-por-origem", http.MethodGet, "/agenda/origem", "Tarefas e retornos vinculados a um registro (lançamento, compra, item ou nota), abertos e feitos: «Tarefas desta conta»", 0),
		func(ctx context.Context, in *struct {
			OrigemTipo string `query:"origem_tipo" enum:"lancamento,compra,item,nota" doc:"Tipo do registro"`
			OrigemID   string `query:"origem_id" format:"uuid" doc:"Id do registro"`
		}) (*httpapi.Corpo[AgendaPorOrigem], error) {
			itens, err := s.PorOrigem(ctx, in.OrigemTipo, in.OrigemID)
			return httpapi.Ok(ctx, AgendaPorOrigem{Itens: itens}, err)
		})
	huma.Register(api, reg("agenda-de-hoje", http.MethodGet, "/agenda/hoje", "Resumo do dia para o Painel: próximos itens e contadores de tarefas e retornos", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.ListaOut[AgendaHoje], error) {
			return httpapi.ComTeto(ctx, s.Hoje)
		})
	huma.Register(api, reg("agenda-pessoas", http.MethodGet, "/agenda/pessoas", "Pessoas cuja agenda é possível ver (escopo equipe)", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]AgendaPessoa], error) {
			r, err := s.Pessoas(ctx)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("agenda-disponibilidade", http.MethodGet, "/agenda/disponibilidade", "Faixas ocupadas das pessoas num dia, para marcar um compromisso (própria agenda sem «pessoas»; a de outras exige agenda.equipe.ver ou agenda.atribuir)", 0),
		func(ctx context.Context, in *struct {
			Pessoas string `query:"pessoas" doc:"Ids de usuário separados por vírgula (vazio: você)"`
			Dia     string `query:"dia" doc:"AAAA-MM-DD (Brasília)"`
		}) (*httpapi.Corpo[AgendaDisponibilidade], error) {
			ids, err := VisaoAgendaIn{Pessoas: in.Pessoas}.Filtro()
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			r, err := s.Disponibilidade(ctx, ids.Pessoas, in.Dia)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("obter-agenda-preferencias", http.MethodGet, "/agenda/preferencias", "Preferências da agenda de quem está logado", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[AgendaPreferencias], error) {
			r, err := s.Preferencias(ctx)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("salvar-agenda-preferencias", http.MethodPut, "/agenda/preferencias", "Salvar as preferências da agenda (camadas, visão, lembrete padrão, resumo diário por e-mail)", 0),
		func(ctx context.Context, in *httpapi.Corpo[AgendaPreferencias]) (*httpapi.Corpo[AgendaPreferencias], error) {
			r, err := s.SalvarPreferencias(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("criar-agenda-item", http.MethodPost, "/agenda/itens", "Criar um compromisso, tarefa, lembrete ou retorno", 201),
		func(ctx context.Context, in *httpapi.Corpo[AgendaItemInput]) (*httpapi.Corpo[AgendaItem], error) {
			r, err := s.Criar(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("obter-agenda-item", http.MethodGet, "/agenda/itens/{id}", "Ver um item da agenda", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[AgendaItem], error) {
			r, err := s.Obter(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("alterar-agenda-item", http.MethodPatch, "/agenda/itens/{id}", "Alterar um item próprio (também serve para reagendar)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body AgendaItemAlteracao
		}) (*httpapi.Corpo[AgendaItem], error) {
			r, err := s.Alterar(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("excluir-agenda-item", http.MethodDelete, "/agenda/itens/{id}", "Excluir um item próprio", 204),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Escopo     string `query:"escopo" enum:"so_esta,esta_e_proximas,todas," doc:"Item com repetição: o que excluir (padrão: todas)"`
			Ocorrencia string `query:"ocorrencia" doc:"Item com repetição: o dia (AAAA-MM-DD) da ocorrência, obrigatório em so_esta e esta_e_proximas"`
		}) (*struct{}, error) {
			if err := s.ExcluirOcorrencia(ctx, uuid.MustParse(in.ID), in.Escopo, in.Ocorrencia); err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return nil, nil
		})
	huma.Register(api, reg("concluir-agenda-item", http.MethodPost, "/agenda/itens/{id}/concluir", "Concluir uma tarefa ou um retorno (com o resultado)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body AgendaConcluirInput
		}) (*httpapi.Corpo[AgendaItem], error) {
			r, err := s.Concluir(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("reabrir-agenda-item", http.MethodPost, "/agenda/itens/{id}/reabrir", "Reabrir uma tarefa ou um retorno concluído", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Ocorrencia string `query:"ocorrencia" doc:"Item com repetição: o dia (AAAA-MM-DD) da ocorrência a reabrir"`
		}) (*httpapi.Corpo[AgendaItem], error) {
			r, err := s.ReabrirOcorrencia(ctx, uuid.MustParse(in.ID), in.Ocorrencia)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("atribuir-agenda-item", http.MethodPut, "/agenda/itens/{id}/participantes", "Atribuir a tarefa a uma pessoa ou convidar pessoas para o compromisso (só o dono; a lista substitui a atual)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body AgendaParticipantesInput
		}) (*httpapi.Corpo[AgendaItem], error) {
			r, err := s.AtribuirOuConvidar(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("responder-agenda-item", http.MethodPost, "/agenda/itens/{id}/resposta", "Aceitar ou recusar a tarefa atribuída ou o convite (avisa quem pediu no sino)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body AgendaRespostaInput
		}) (*httpapi.Corpo[AgendaItem], error) {
			r, err := s.Responder(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("soneca-agenda-item", http.MethodPost, "/agenda/itens/{id}/soneca", "Adiar o aviso do item: avisa novamente no sino daqui a alguns minutos", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body AgendaSonecaInput
		}) (*httpapi.Corpo[AgendaItem], error) {
			r, err := s.Soneca(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	s.registrarIcal(api, tag)
}

package rotas

import (
	"context"
	"net/http"
	"nitrous/api/internal/aprovacao"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
)

// registrarCRM3 expõe o CRM de campo, fase 3 (oportunidades e execução no ponto de venda). Mesmo service do MCP; nenhuma regra aqui.
func (s *Service) registrarCRM3(api huma.API) {
	sec := httpapi.Bearer
	op := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Vendas: CRM de campo"}, Security: sec, DefaultStatus: status}
	}
	type idPath struct {
		ID uuid.UUID `path:"id"`
	}
	// ---- Etapas e oportunidades ----
	huma.Register(api, op("etapas-oportunidade", http.MethodGet, "/crm-campo/oportunidade-etapas", "Etapas do funil de oportunidades, com a quantidade e o valor de cada uma", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]EtapaOport], error) {
			r, err := s.EtapasOport(ctx)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("criar-etapa-oportunidade", http.MethodPost, "/crm-campo/oportunidade-etapas", "Criar uma etapa aberta do funil", http.StatusCreated),
		func(ctx context.Context, in *httpapi.Corpo[EtapaOportInput]) (*httpapi.Corpo[EtapaOport], error) {
			r, err := s.CriarEtapaOport(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("salvar-etapa-oportunidade", http.MethodPut, "/crm-campo/oportunidade-etapas/{id}", "Alterar nome, cor, probabilidade, posição ou situação de uma etapa", 0),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body EtapaOportInput
		}) (*httpapi.Corpo[EtapaOport], error) {
			r, err := s.SalvarEtapaOport(ctx, in.ID, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("apagar-etapa-oportunidade", http.MethodDelete, "/crm-campo/oportunidade-etapas/{id}", "Excluir uma etapa aberta que nunca teve oportunidade", http.StatusNoContent),
		func(ctx context.Context, in *idPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ApagarEtapaOport(ctx, in.ID))
		})
	huma.Register(api, op("motivos-perda-oportunidade", http.MethodGet, "/crm-campo/oportunidade-motivos", "Motivos de perda (a lista dos orçamentos) para marcar uma oportunidade como perdida", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]IDNome], error) {
			r, err := s.MotivosPerdaCRM(ctx)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("resumo-oportunidades", http.MethodGet, "/crm-campo/oportunidades/resumo", "Em aberto, ganho no mês, taxa de ganho e o total de cada etapa", 0),
		func(ctx context.Context, in *struct {
			VendedorID string `query:"vendedor_id" doc:"Vazio: todos (gestor) ou o próprio vendedor"`
		}) (*httpapi.Corpo[ResumoOportunidades], error) {
			r, err := s.ResumoOportunidades(ctx, in.VendedorID)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("listar-oportunidades", http.MethodGet, "/crm-campo/oportunidades", "Oportunidades (negócios em negociação) por etapa, vendedor e cliente. O vendedor vê apenas as próprias", 0),
		func(ctx context.Context, in *FiltroOportunidades) (*httpapi.Corpo[PaginaOportunidades], error) {
			r, err := s.ListarOportunidades(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("exportar-oportunidades", http.MethodGet, "/crm-campo/oportunidades/exportar", "Exportar as oportunidades do filtro (xlsx ou csv), com os campos personalizados", 0),
		func(ctx context.Context, in *struct {
			FiltroOportunidades
			Formato string `query:"formato" enum:"xlsx,csv" default:"xlsx"`
			Motivo  string `header:"X-Motivo-Exportacao" maxLength:"3605"`
		}) (*httpapi.FileOutput, error) {
			b, nome, err := s.ExportarOportunidades(ctx, in.FiltroOportunidades, in.Formato, aprovacao.PedidoSaida{Motivo: in.Motivo})
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			mime := "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
			if in.Formato == "csv" {
				mime = "text/csv; charset=utf-8"
			}
			return &httpapi.FileOutput{ContentType: mime, ContentDisposition: httpapi.Disposicao("attachment", nome), Body: b}, nil
		})
	huma.Register(api, op("pedir-exportacao-oportunidades", http.MethodPost, "/crm-campo/oportunidades/exportar/aprovacao", "Solicitar autorização para exportar as oportunidades do filtro", http.StatusNoContent),
		func(ctx context.Context, in *struct {
			FiltroOportunidades
			Body struct {
				Motivo string `json:"motivo" minLength:"1" maxLength:"300"`
			}
		}) (*struct{}, error) {
			_, _, err := s.ExportarOportunidades(ctx, in.FiltroOportunidades, "xlsx", aprovacao.PedidoSaida{Motivo: in.Body.Motivo, Pedir: true})
			return nil, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("criar-oportunidade", http.MethodPost, "/crm-campo/oportunidades", "Abrir uma oportunidade para um cliente da carteira", http.StatusCreated),
		func(ctx context.Context, in *httpapi.Corpo[OportunidadeInput]) (*httpapi.Corpo[Oportunidade], error) {
			r, err := s.CriarOportunidade(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("ver-oportunidade", http.MethodGet, "/crm-campo/oportunidades/{id}", "Ver uma oportunidade", 0),
		func(ctx context.Context, in *idPath) (*httpapi.Corpo[Oportunidade], error) {
			r, err := s.VerOportunidade(ctx, in.ID)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("salvar-oportunidade", http.MethodPut, "/crm-campo/oportunidades/{id}", "Editar valor, previsão, próxima ação e observações de uma oportunidade aberta", 0),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body OportunidadeInput
		}) (*httpapi.Corpo[Oportunidade], error) {
			r, err := s.SalvarOportunidade(ctx, in.ID, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("mover-oportunidade", http.MethodPost, "/crm-campo/oportunidades/{id}/mover", "Mover a oportunidade de etapa. Perdida pede o motivo; ganha aceita o pedido originado nela", 0),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body MoverOportunidadeInput
		}) (*httpapi.Corpo[Oportunidade], error) {
			r, err := s.MoverOportunidade(ctx, in.ID, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("vincular-pedido-oportunidade", http.MethodPost, "/crm-campo/oportunidades/{id}/pedido", "Vincular à oportunidade ganha o orçamento ou a venda originados nela", 0),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body VincularPedidoInput
		}) (*httpapi.Corpo[Oportunidade], error) {
			r, err := s.VincularPedidoOportunidade(ctx, in.ID, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("apagar-oportunidade", http.MethodDelete, "/crm-campo/oportunidades/{id}", "Excluir uma oportunidade", http.StatusNoContent),
		func(ctx context.Context, in *idPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ApagarOportunidade(ctx, in.ID))
		})

	// ---- Execução no ponto de venda ----
	huma.Register(api, op("campanhas-execucao", http.MethodGet, "/crm-campo/execucao/campanhas", "Campanhas de execução no ponto de venda com o checklist e a pesquisa de cada uma (o vendedor vê apenas as vigentes)", 0),
		func(ctx context.Context, in *struct {
			Vigentes bool `query:"vigentes" doc:"Apenas as ativas e dentro do período"`
		}) (*httpapi.Corpo[[]CampanhaExec], error) {
			r, err := s.CampanhasExec(ctx, in.Vigentes)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("criar-campanha-execucao", http.MethodPost, "/crm-campo/execucao/campanhas", "Criar uma campanha de execução com checklist de presença e pesquisa rápida", http.StatusCreated),
		func(ctx context.Context, in *httpapi.Corpo[CampanhaExecInput]) (*httpapi.Corpo[CampanhaExec], error) {
			r, err := s.CriarCampanhaExec(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("salvar-campanha-execucao", http.MethodPut, "/crm-campo/execucao/campanhas/{id}", "Salvar a campanha e a lista de itens (na ordem da tela)", 0),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body CampanhaExecInput
		}) (*httpapi.Corpo[CampanhaExec], error) {
			r, err := s.SalvarCampanhaExec(ctx, in.ID, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("apagar-campanha-execucao", http.MethodDelete, "/crm-campo/execucao/campanhas/{id}", "Excluir uma campanha (as execuções já realizadas são mantidas)", http.StatusNoContent),
		func(ctx context.Context, in *idPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ApagarCampanhaExec(ctx, in.ID))
		})
	huma.Register(api, idempotencia.Marcar(op("salvar-execucao-pdv", http.MethodPost, "/campo/execucoes", "Salvar a execução no ponto de venda (rascunho ou concluída). O id vem do aparelho: reenviar não duplica", 0)),
		func(ctx context.Context, in *httpapi.Corpo[ExecucaoInput]) (*httpapi.Corpo[Execucao], error) {
			r, err := s.SalvarExecucao(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	fotoOp := op("enviar-foto-execucao-pdv", http.MethodPost, "/campo/execucoes/{id}/fotos/{foto_id}", "Enviar uma foto de gôndola da execução (até 8; só produtos e prateleiras, nunca pessoas)", 0)
	fotoOp.MaxBodyBytes = 1 << 20
	huma.Register(api, idempotencia.Marcar(fotoOp),
		func(ctx context.Context, in *struct {
			ID     uuid.UUID `path:"id"`
			FotoID uuid.UUID `path:"foto_id"`
			Body   FotoExecInput
		}) (*httpapi.Corpo[FotoExec], error) {
			r, err := s.EnviarFotoExec(ctx, in.ID, in.FotoID, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("listar-execucoes-pdv", http.MethodGet, "/crm-campo/execucoes", "Execuções no ponto de venda por período, cliente e vendedor (o vendedor vê apenas as próprias)", 0),
		func(ctx context.Context, in *FiltroExecucoes) (*httpapi.Corpo[PaginaExecucoes], error) {
			r, err := s.ListarExecucoes(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("resumo-execucao-pdv", http.MethodGet, "/crm-campo/execucoes/resumo", "Execuções feitas, rupturas por item, preço do concorrente e placar por vendedor", 0),
		func(ctx context.Context, in *struct {
			De         string `query:"de" doc:"AAAA-MM-DD. Padrão: 30 dias atrás"`
			Ate        string `query:"ate" doc:"AAAA-MM-DD. Padrão: hoje"`
			VendedorID string `query:"vendedor_id"`
		}) (*httpapi.Corpo[ResumoExecucao], error) {
			r, err := s.ResumoExecucao(ctx, in.De, in.Ate, in.VendedorID)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("ver-execucao-pdv", http.MethodGet, "/crm-campo/execucoes/{id}", "Uma execução com respostas e fotos", 0),
		func(ctx context.Context, in *idPath) (*httpapi.Corpo[Execucao], error) {
			r, err := s.VerExecucao(ctx, in.ID)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("foto-execucao-pdv", http.MethodGet, "/crm-campo/execucoes/{id}/fotos/{foto_id}", "A foto de gôndola de uma execução", 0),
		func(ctx context.Context, in *struct {
			ID     uuid.UUID `path:"id"`
			FotoID uuid.UUID `path:"foto_id"`
		}) (*httpapi.ArquivoOut, error) {
			b, tipo, err := s.FotoDaExecucao(ctx, in.ID, in.FotoID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return httpapi.Imagem(tipo, b, httpapi.CacheNunca), nil
		})
}

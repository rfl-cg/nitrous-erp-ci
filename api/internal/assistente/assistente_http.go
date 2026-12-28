package assistente

import (
	"context"
	"net/http"
	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/platform/acesso"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/platform/httpapi"
)

// ---------- HTTP ----------

type idPath struct {
	ID uuid.UUID `path:"id"`
}

func (s *Service) Register(api huma.API) {
	tag := []string{"Inteligência artificial"}
	huma.Register(api, huma.Operation{OperationID: "relatorio-uso-ia", Method: http.MethodGet, Path: "/ia/uso/relatorio", Summary: "Uso agregado de IA", Tags: tag, Security: httpapi.Bearer, Metadata: acesso.Declarar(nil, "ia.ver|config.ia")}, func(ctx context.Context, in *FiltroUsoIA) (*struct{ Body iagasto.RelatorioUsoIA }, error) {
		o, err := s.RelatorioUso(ctx, *in)
		return &struct{ Body iagasto.RelatorioUsoIA }{o}, httpapi.Err(ctx, err)
	})
	huma.Register(api, huma.Operation{OperationID: "meu-uso-ia", Method: http.MethodGet, Path: "/eu/ia/uso", Summary: "Gasto pessoal de IA no dia e no mês", Tags: tag, Security: httpapi.Bearer, Metadata: acesso.Declarar(nil, "ia.usar|ia.ver")}, func(ctx context.Context, in *FiltroMeuUsoIA) (*struct{ Body iagasto.UsoPessoalIA }, error) {
		o, err := s.MeuUso(ctx, in.De, in.Ate)
		return &struct{ Body iagasto.UsoPessoalIA }{o}, httpapi.Err(ctx, err)
	})
	huma.Register(api, huma.Operation{OperationID: "listar-provedores-ia", Method: http.MethodGet, Path: "/ia/provedores", Summary: "Provedores de IA suportados e configurados", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []ai.ProviderInfo }, error) {
			return &struct{ Body []ai.ProviderInfo }{s.Provedores()}, nil
		})
	huma.Register(api, huma.Operation{OperationID: "conversar-ia", Method: http.MethodPost, Path: "/ia/conversar", Summary: "Conversar com o assistente (consulta dados e propõe ações para confirmar)", Tags: tag, Security: httpapi.Bearer, Metadata: map[string]any{httpapi.MetaSemGuardaPlano: true}},
		func(ctx context.Context, in *struct{ Body ConversarInput }) (*struct{ Body ConversarOutput }, error) {
			o, err := s.Conversar(ctx, in.Body)
			return &struct{ Body ConversarOutput }{o}, httpapi.Err(ctx, err)
		})
	op := huma.Operation{OperationID: "conversar-ia-stream", Method: http.MethodPost, Path: "/ia/conversar/stream", Tags: tag, Security: httpapi.Bearer, Metadata: map[string]any{httpapi.MetaSemGuardaPlano: true},
		Summary: "Conversar com o assistente em tempo real (SSE: texto, ferramenta, limpar, fim, erro); somente com o recurso «stream» ativado",
		Responses: map[string]*huma.Response{"200": {Description: "Fluxo de eventos: «texto» {delta}, «ferramenta» {nome, rotulo}, «limpar», «fim» (o mesmo corpo de /ia/conversar) ou «erro» {mensagem}",
			Content: map[string]*huma.MediaType{"text/event-stream": {Schema: &huma.Schema{Type: "string"}}}}}}
	huma.Register(api, op, func(ctx context.Context, in *struct{ Body ConversarInput }) (*huma.StreamResponse, error) {
		t, err := s.ConversarEmTempoReal(ctx, in.Body)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			fluxo := httpapi.IniciarSSE(hc)
			t.Transmitir(fluxo.Enviar, fluxo.Pulso)
		}}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "votar-resposta-ia", Method: http.MethodPut, Path: "/ia/mensagens/{id}/voto", Summary: "Avaliar uma resposta do Assistente, positiva ou negativamente (somente com o recurso «joinha»)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body IAVotoInput
		}) (*struct{ Body IAVoto }, error) {
			o, err := s.Votar(ctx, in.ID, in.Body)
			return &struct{ Body IAVoto }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "resumo-joinha-ia", Method: http.MethodGet, Path: "/ia/joinha/resumo", Summary: "Votos nas respostas do Assistente nos últimos 30 dias, por ferramenta", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body IAJoinhaResumo }, error) {
			o, err := s.ResumoJoinha(ctx)
			return &struct{ Body IAJoinhaResumo }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "exportar-joinha-ia", Method: http.MethodGet, Path: "/ia/joinha/exportar", Summary: "Votos dos últimos 30 dias para o conjunto de avaliação (sem o texto das conversas)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []IAJoinhaLinha }, error) {
			o, err := s.ExportarJoinha(ctx)
			return &struct{ Body []IAJoinhaLinha }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-memoria-ia", Method: http.MethodGet, Path: "/ia/memoria", Summary: "As suas preferências armazenadas pelo Assistente (visíveis apenas para você)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body IAMemoriaLista }, error) {
			o, err := s.ListarMemoria(ctx)
			return &struct{ Body IAMemoriaLista }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-memoria-ia", Method: http.MethodPost, Path: "/ia/memoria", Summary: "Armazena uma preferência sua para o Assistente considerar (somente com o recurso «memoria»)", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusCreated},
		func(ctx context.Context, in *struct{ Body IAMemoriaInput }) (*struct{ Body IAMemoriaItem }, error) {
			o, err := s.SalvarMemoria(ctx, in.Body)
			return &struct{ Body IAMemoriaItem }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "apagar-memoria-ia", Method: http.MethodDelete, Path: "/ia/memoria/{id}", Summary: "Exclui uma preferência sua armazenada pelo Assistente", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, in *idPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ApagarMemoria(ctx, in.ID))
		})
	huma.Register(api, huma.Operation{OperationID: "listar-conversas-ia", Method: http.MethodGet, Path: "/ia/conversas", Summary: "Suas conversas com o assistente", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []IAConversaResumo }, error) {
			o, err := s.ListarConversas(ctx)
			return &struct{ Body []IAConversaResumo }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "ver-conversa-ia", Method: http.MethodGet, Path: "/ia/conversas/{id}", Summary: "Uma conversa sua, com as mensagens e as ações propostas", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body IAConversa }, error) {
			o, err := s.ObterConversa(ctx, in.ID)
			return &struct{ Body IAConversa }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "uso-ia", Method: http.MethodGet, Path: "/ia/uso", Summary: "Gasto de IA de hoje, teto da empresa e propostas abertas", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body IAUso }, error) {
			o, err := s.Uso(ctx)
			return &struct{ Body IAUso }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "ler-config-ia", Method: http.MethodGet, Path: "/ia/config", Summary: "Teto diário e ativação da IA da empresa", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body IAConfig }, error) {
			o, err := s.LerConfig(ctx)
			return &struct{ Body IAConfig }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-config-ia", Method: http.MethodPut, Path: "/ia/config", Summary: "Alterar o teto diário e ativar ou desativar a IA da empresa", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body IAConfig }) (*struct{ Body IAConfig }, error) {
			o, err := s.SalvarConfig(ctx, in.Body)
			return &struct{ Body IAConfig }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "ler-recursos-ia", Method: http.MethodGet, Path: "/ia/recursos", Summary: "Novos recursos do Assistente ativados na empresa (IA-V2)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body IARecursos }, error) {
			o, err := s.LerRecursos(ctx)
			return &struct{ Body IARecursos }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-recursos-ia", Method: http.MethodPut, Path: "/ia/recursos", Summary: "Ativar ou desativar os novos recursos do Assistente (somente usuário conectado)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body IARecursosInput }) (*struct{ Body IARecursos }, error) {
			o, err := s.SalvarRecursos(ctx, in.Body)
			return &struct{ Body IARecursos }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-acoes-ia", Method: http.MethodGet, Path: "/ia/acoes", Summary: "Ações propostas pelo assistente (as suas)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			Estado string `query:"estado" enum:"proposta,confirmada,cancelada,expirada,falhou," doc:"Vazio: todas"`
		}) (*struct{ Body []IAAcao }, error) {
			o, err := s.ListarAcoes(ctx, in.Estado)
			return &struct{ Body []IAAcao }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "ver-acao-ia", Method: http.MethodGet, Path: "/ia/acoes/{id}", Summary: "Uma ação proposta pelo assistente", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body IAAcao }, error) {
			o, err := s.ObterAcao(ctx, in.ID)
			return &struct{ Body IAAcao }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "confirmar-acao-ia", Method: http.MethodPost, Path: "/ia/acoes/{id}/confirmar", Summary: "Confirmar a ação: executa pelo mesmo service da tela (somente usuário conectado)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body IAConfirmacao }, error) {
			o, err := s.Confirmar(ctx, in.ID)
			return &struct{ Body IAConfirmacao }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "editar-acao-ia", Method: http.MethodPatch, Path: "/ia/acoes/{id}", Summary: "Editar campos do cartão (revalida, sem usar a IA)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body IAEditarInput
		}) (*struct{ Body IAAcao }, error) {
			o, err := s.Editar(ctx, in.ID, in.Body)
			return &struct{ Body IAAcao }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "cancelar-acao-ia", Method: http.MethodPost, Path: "/ia/acoes/{id}/cancelar", Summary: "Cancelar uma proposta", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body IAAcao }, error) {
			o, err := s.Cancelar(ctx, in.ID)
			return &struct{ Body IAAcao }{o}, httpapi.Err(ctx, err)
		})
}

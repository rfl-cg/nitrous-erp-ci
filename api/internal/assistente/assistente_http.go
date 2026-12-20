package assistente

import (
	"context"
	"net/http"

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
		Summary: "Conversar com o assistente em tempo real (SSE: texto, ferramenta, limpar, fim, erro); só com o recurso «stream» ligado",
		Responses: map[string]*huma.Response{"200": {Description: "Fluxo de eventos: «texto» {delta}, «ferramenta» {nome, rotulo}, «limpar», «fim» (o mesmo corpo de /ia/conversar) ou «erro» {mensagem}",
			Content: map[string]*huma.MediaType{"text/event-stream": {Schema: &huma.Schema{Type: "string"}}}}}}
	huma.Register(api, op, func(ctx context.Context, in *struct{ Body ConversarInput }) (*huma.StreamResponse, error) {
		t, err := s.ConversarEmTempoReal(ctx, in.Body)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			t.Transmitir(httpapi.IniciarSSE(hc).Enviar)
		}}, nil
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
	huma.Register(api, huma.Operation{OperationID: "ler-config-ia", Method: http.MethodGet, Path: "/ia/config", Summary: "Teto diário e liga/desliga da IA da empresa", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body IAConfig }, error) {
			o, err := s.LerConfig(ctx)
			return &struct{ Body IAConfig }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-config-ia", Method: http.MethodPut, Path: "/ia/config", Summary: "Mudar o teto diário e ligar ou desligar a IA da empresa", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body IAConfig }) (*struct{ Body IAConfig }, error) {
			o, err := s.SalvarConfig(ctx, in.Body)
			return &struct{ Body IAConfig }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "ler-recursos-ia", Method: http.MethodGet, Path: "/ia/recursos", Summary: "Recursos novos do Assistente ligados na empresa (IA-V2)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body IARecursos }, error) {
			o, err := s.LerRecursos(ctx)
			return &struct{ Body IARecursos }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-recursos-ia", Method: http.MethodPut, Path: "/ia/recursos", Summary: "Ligar ou desligar os recursos novos do Assistente (só pessoa logada)", Tags: tag, Security: httpapi.Bearer},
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
	huma.Register(api, huma.Operation{OperationID: "confirmar-acao-ia", Method: http.MethodPost, Path: "/ia/acoes/{id}/confirmar", Summary: "Confirmar a ação: executa pelo mesmo service da tela (só pessoa logada)", Tags: tag, Security: httpapi.Bearer},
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

package atendimentoia

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// Register expõe a configuração das respostas automáticas e o controle por conversa.
func (s *Service) Register(api huma.API) {
	tag := []string{"Atendimento por IA"}
	huma.Register(api, huma.Operation{OperationID: "ver-atendimento-ia", Method: http.MethodGet, Path: "/atendimento-ia/config", Summary: "Configuração das respostas automáticas de IA aos clientes",
		Description: "Desativada por padrão. Requer config.canais.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body ConfigAtendimentoResposta }, error) {
			out, err := s.ConfigAtendimento(ctx)
			return &struct{ Body ConfigAtendimentoResposta }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-atendimento-ia", Method: http.MethodPut, Path: "/atendimento-ia/config", Summary: "Configurar as respostas automáticas de IA",
		Description: "A ativação exige o canal de WhatsApp ativado. A IA apenas consulta (preço, estoque, horário, pedidos do próprio cliente) e transfere a um atendente o que não souber responder. Requer config.canais.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body ConfigAtendimento }) (*struct{ Body ConfigAtendimentoResposta }, error) {
			out, err := s.SalvarConfig(ctx, in.Body)
			return &struct{ Body ConfigAtendimentoResposta }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "definir-ia-conversa", Method: http.MethodPost, Path: "/conversas/{id}/ia", Summary: "Devolver a conversa à IA ou assumir por uma pessoa",
		Description: "estado «auto» devolve à IA (remove de «precisa de atendente»); «humano» assume e a IA deixa de responder. Requer conversas.responder.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body struct {
				Estado string `json:"estado" enum:"auto,humano"`
			}
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.DefinirEstado(ctx, in.ID, in.Body.Estado))
		})
}

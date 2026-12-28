package webhooks

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/httpapi"
)

// Operações da automação aberta que aceitam também a chave de API (Zapier, Make e n8n não têm login de pessoa): app.go liga
// estas ids ao verificador que entende «nk_…» (o mesmo da entrada de XML) ou a sessão. As demais rotas seguem só com login.
const (
	OperacaoGatilhos    = "listar-gatilhos-de-automacao"
	OperacaoAmostras    = "amostras-de-gatilho-de-automacao"
	OperacaoAssinar     = "assinar-gatilho-de-automacao"
	OperacaoAssinaturas = "listar-assinaturas-de-automacao"
	OperacaoCancelar    = "cancelar-assinatura-de-automacao"
	OperacaoExemplo     = "enviar-exemplo-de-automacao"
)

// OperacoesAutomacao são as ids acima, para o app ligar o verificador de chave de API.
var OperacoesAutomacao = []string{OperacaoGatilhos, OperacaoAmostras, OperacaoAssinar, OperacaoAssinaturas, OperacaoCancelar, OperacaoExemplo}

type gatilhoPath struct {
	Tipo string `path:"tipo" doc:"Tipo do evento (venda.criada) ou grupo (venda.*)"`
}

// RegisterAutomacao expõe os gatilhos e as assinaturas. Exige config.webhooks (chave de API: escopo «automacao»).
func (s *Service) RegisterAutomacao(api huma.API) {
	tag := []string{"Automação"}
	huma.Register(api, huma.Operation{OperationID: OperacaoGatilhos, Method: http.MethodGet, Path: "/automacao/gatilhos", Summary: "Catálogo de gatilhos com exemplo",
		Description: "Os eventos que Zapier, Make e n8n podem assinar, cada um com título, campos e um exemplo do envelope. Os mais usados vêm primeiro. Requer config.webhooks ou config.webhooks.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []AutomacaoGatilho }, error) {
			out, err := s.Gatilhos(ctx)
			return &struct{ Body []AutomacaoGatilho }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: OperacaoAmostras, Method: http.MethodGet, Path: "/automacao/gatilhos/{tipo}/amostras", Summary: "Exemplo de um gatilho",
		Description: "Lista com o exemplo do evento (um por tipo, se for um grupo): é o que o Zapier mostra ao mapear campos. Requer config.webhooks ou config.webhooks.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *gatilhoPath) (*struct{ Body []eventos.EventoSistema }, error) {
			out, err := s.Amostras(ctx, in.Tipo)
			return &struct{ Body []eventos.EventoSistema }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: OperacaoAssinar, Method: http.MethodPost, Path: "/automacao/assinaturas", Summary: "Assinar um gatilho (REST hook)",
		Description: "Cria um webhook para o evento, no endereço que a plataforma gerou. Devolve o id (para cancelar) e o segredo de assinatura, uma única vez. Requer config.webhooks.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusCreated},
		func(ctx context.Context, in *struct{ Body AutomacaoAssinaturaIn }) (*struct{ Body AutomacaoAssinatura }, error) {
			out, err := s.Assinar(ctx, in.Body)
			return &struct{ Body AutomacaoAssinatura }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: OperacaoAssinaturas, Method: http.MethodGet, Path: "/automacao/assinaturas", Summary: "Listar as assinaturas de automação",
		Description: "Os webhooks criados por Zapier, Make e n8n (não inclui os cadastrados manualmente). Requer config.webhooks ou config.webhooks.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			Plataforma string `query:"plataforma" enum:"zapier,make,n8n,outro" doc:"Apenas desta plataforma"`
		}) (*struct{ Body []AutomacaoAssinatura }, error) {
			out, err := s.Assinaturas(ctx, in.Plataforma)
			return &struct{ Body []AutomacaoAssinatura }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: OperacaoCancelar, Method: http.MethodDelete, Path: "/automacao/assinaturas/{id}", Summary: "Cancelar uma assinatura (REST hook)",
		Description: "Exclui a assinatura e o histórico de entregas dela. Não altera os webhooks cadastrados manualmente. Requer config.webhooks.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, in *struct {
			ID         uuid.UUID `path:"id"`
			Plataforma string    `query:"plataforma" enum:"zapier,make,n8n,outro" doc:"Se informada, cancela apenas assinatura desta plataforma"`
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.Cancelar(ctx, in.ID, in.Plataforma))
		})
	huma.Register(api, huma.Operation{OperationID: OperacaoExemplo, Method: http.MethodPost, Path: "/automacao/assinaturas/{id}/exemplo", Summary: "Enviar exemplo",
		Description: "Envia imediatamente o exemplo do evento assinado ao endereço da assinatura (assinado, uma tentativa, marcado como teste). Requer config.webhooks.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body ResultadoTeste }, error) {
			out, err := s.Exemplo(ctx, in.ID)
			return &struct{ Body ResultadoTeste }{out}, httpapi.Err(ctx, err)
		})
}

package webhooks

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/httpapi"
)

type idPath struct {
	ID uuid.UUID `path:"id"`
}

type entregaPath struct {
	ID        uuid.UUID `path:"id"`
	EntregaID uuid.UUID `path:"entrega_id"`
}

type entregasIn struct {
	ID           uuid.UUID `path:"id"`
	ApenasFalhas bool      `query:"apenas_falhas" doc:"Apenas as que falharam, foram canceladas ou aguardam nova tentativa"`
	Tipo         string    `query:"tipo" doc:"Tipo completo (nota.autorizada) ou apenas o grupo (nota)"`
	De           string    `query:"de" format:"date" doc:"A partir desta data (AAAA-MM-DD, horário de Brasília)"`
	Ate          string    `query:"ate" format:"date" doc:"Até esta data (AAAA-MM-DD)"`
	Page         int       `query:"page" default:"1" minimum:"1"`
	PerPage      int       `query:"per_page" default:"25" minimum:"1" maximum:"200"`
}

// Register expõe os webhooks na API. As leituras (listar, ver, tipos de evento e entregas) aceitam config.webhooks ou config.webhooks.ver; as demais exigem config.webhooks.
func (s *Service) Register(api huma.API) {
	tag := []string{"Webhooks"}
	huma.Register(api, huma.Operation{OperationID: "listar-webhooks", Method: http.MethodGet, Path: "/webhooks", Summary: "Listar os webhooks de saída",
		Description: "Cada webhook com a situação, a taxa de sucesso e a última entrega dos últimos 7 dias. Requer config.webhooks ou config.webhooks.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []Webhook }, error) {
			out, err := s.Listar(ctx)
			return &struct{ Body []Webhook }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "tipos-de-evento-de-webhook", Method: http.MethodGet, Path: "/webhooks/eventos", Summary: "Tipos de evento que um webhook pode assinar",
		Description: "O catálogo de eventos sem os tipos internos. Em eventos, use o tipo inteiro, o grupo (venda.*) ou * para todos. Requer config.webhooks ou config.webhooks.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []eventos.TipoEvento }, error) {
			out, err := s.Tipos(ctx)
			return &struct{ Body []eventos.TipoEvento }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "criar-webhook", Method: http.MethodPost, Path: "/webhooks", Summary: "Cadastrar um webhook",
		Description: "O endereço precisa ser HTTPS e público. A resposta traz o segredo de assinatura (HMAC-SHA256) uma única vez. Requer config.webhooks.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusCreated},
		func(ctx context.Context, in *struct{ Body WebhookInput }) (*struct{ Body WebhookCriado }, error) {
			out, err := s.Criar(ctx, in.Body)
			return &struct{ Body WebhookCriado }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-webhook", Method: http.MethodGet, Path: "/webhooks/{id}", Summary: "Ver um webhook", Description: "Requer config.webhooks ou config.webhooks.ver. O segredo nunca é devolvido.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body Webhook }, error) {
			out, err := s.Obter(ctx, in.ID)
			return &struct{ Body Webhook }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "atualizar-webhook", Method: http.MethodPut, Path: "/webhooks/{id}", Summary: "Alterar nome, endereço, loja, versão e eventos de um webhook", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body WebhookInput
			httpapi.VersaoQuery
		}) (*struct{ Body Webhook }, error) {
			out, err := s.Atualizar(ctx, in.ID, in.Body, in.VersaoEsperada())
			return &struct{ Body Webhook }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "excluir-webhook", Method: http.MethodDelete, Path: "/webhooks/{id}", Summary: "Excluir um webhook e o histórico dele", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, in *idPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.Excluir(ctx, in.ID))
		})
	huma.Register(api, huma.Operation{OperationID: "pausar-webhook", Method: http.MethodPost, Path: "/webhooks/{id}/pausar", Summary: "Pausar um webhook",
		Description: "Interrompe os envios. As entregas que aguardavam nova tentativa são canceladas (é possível reenviar depois de reativar).", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body Webhook }, error) {
			out, err := s.DefinirAtivo(ctx, in.ID, false)
			return &struct{ Body Webhook }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "religar-webhook", Method: http.MethodPost, Path: "/webhooks/{id}/religar", Summary: "Reativar um webhook",
		Description: "Também reativa o que o sistema desativou após muitas falhas, e zera a contagem de falhas.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body Webhook }, error) {
			out, err := s.DefinirAtivo(ctx, in.ID, true)
			return &struct{ Body Webhook }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "girar-segredo-de-webhook", Method: http.MethodPost, Path: "/webhooks/{id}/segredo", Summary: "Girar o segredo de assinatura",
		Description: "Gera outro segredo e o devolve uma única vez. O anterior continua assinando por 24 horas (o cabeçalho leva as duas assinaturas).", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body WebhookCriado }, error) {
			out, err := s.GirarSegredo(ctx, in.ID)
			return &struct{ Body WebhookCriado }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "testar-webhook", Method: http.MethodPost, Path: "/webhooks/{id}/teste", Summary: "Enviar um evento de teste",
		Description: "Envia imediatamente webhook.teste ao destino (uma tentativa) e devolve o resultado. Não passa pela base de eventos nem conta para a desativação automática.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body ResultadoTeste }, error) {
			out, err := s.Testar(ctx, in.ID)
			return &struct{ Body ResultadoTeste }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-entregas-de-webhook", Method: http.MethodGet, Path: "/webhooks/{id}/entregas", Summary: "Histórico de entregas de um webhook",
		Description: "Uma linha por evento: tentativas, resposta HTTP, tempo e erro da última tentativa. O segredo nunca aparece. Requer config.webhooks ou config.webhooks.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *entregasIn) (*struct{ Body PaginaEntregas }, error) {
			out, err := s.ListarEntregas(ctx, in.ID, FiltroEntregas{ApenasFalhas: in.ApenasFalhas, Tipo: in.Tipo, De: in.De, Ate: in.Ate, Page: in.Page, PerPage: in.PerPage})
			return &struct{ Body PaginaEntregas }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-entrega-de-webhook", Method: http.MethodGet, Path: "/webhooks/{id}/entregas/{entrega_id}", Summary: "Ver uma entrega, com o corpo enviado", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *entregaPath) (*struct{ Body EntregaDetalhe }, error) {
			out, err := s.ObterEntrega(ctx, in.ID, in.EntregaID)
			return &struct{ Body EntregaDetalhe }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "reenviar-canceladas-de-webhook", Method: http.MethodPost, Path: "/webhooks/{id}/reenviar-canceladas", Summary: "Reenviar as entregas canceladas",
		Description: "Devolve à fila, de uma só vez, as entregas canceladas enquanto o webhook esteve pausado ou desativado (as que ainda estão no histórico e que ele continua assinando). Exige o webhook ativo. Repetir não reenvia novamente.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body ReenvioCanceladas }, error) {
			out, err := s.ReenviarCanceladas(ctx, in.ID)
			return &struct{ Body ReenvioCanceladas }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "reenviar-entrega-de-webhook", Method: http.MethodPost, Path: "/webhooks/{id}/entregas/{entrega_id}/reenviar", Summary: "Reenviar uma entrega",
		Description: "Devolve a entrega à fila com as tentativas zeradas; o mesmo Nitrous-Event-Id é usado, por isso o receptor pode deduplicar.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusAccepted},
		func(ctx context.Context, in *entregaPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.Reenviar(ctx, in.ID, in.EntregaID))
		})
}

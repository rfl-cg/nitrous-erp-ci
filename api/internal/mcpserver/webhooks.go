package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/webhooks"
)

type ListarWebhooksOut struct {
	Items []webhooks.Webhook `json:"items"`
}

type ListarGatilhosOut struct {
	Items []webhooks.AutomacaoGatilho `json:"items"`
}

type EntregasWebhookIn struct {
	WebhookID    string `json:"webhook_id" jsonschema:"id (uuid) do webhook"`
	ApenasFalhas bool   `json:"apenas_falhas,omitempty" jsonschema:"apenas as entregas que falharam, foram canceladas ou aguardam nova tentativa"`
	Tipo         string `json:"tipo,omitempty" jsonschema:"tipo completo (nota.autorizada) ou apenas o grupo (nota)"`
	Pagina       int    `json:"pagina,omitempty" jsonschema:"página (começa em 1; 25 por página)"`
}

type CriarWebhookIn struct {
	Nome    string   `json:"nome" jsonschema:"nome para reconhecer o webhook"`
	URL     string   `json:"url" jsonschema:"endereço HTTPS público que recebe os eventos"`
	Eventos []string `json:"eventos" maxItems:"500" jsonschema:"tipos de evento (nota.autorizada), grupos (nota.*) ou * para todos"`
	LojaID  string   `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja; vazio recebe os eventos de todas as lojas"`
}

type DesligarWebhookIn struct {
	WebhookID string `json:"webhook_id" jsonschema:"id (uuid) do webhook"`
}

type EntregaWebhookIn struct {
	WebhookID string `json:"webhook_id" jsonschema:"id (uuid) do webhook"`
	EntregaID string `json:"entrega_id" jsonschema:"id (uuid) da entrega, como em listar_entregas_webhook"`
}

// TiposEventoWebhookOut embrulha o catálogo de eventos assináveis (a lista solta não é um objeto JSON).
type TiposEventoWebhookOut struct {
	Items []eventos.TipoEvento `json:"items"`
}

func addWebhooks(b *builder, d Deps) {
	b.em(acesso.IASistema)
	def(b, &mcp.Tool{Name: "listar_webhooks", Description: "Lista os webhooks de saída da empresa (endereço, eventos, situação, taxa de sucesso dos últimos 7 dias e última entrega). O segredo nunca é mostrado. Exige config.webhooks ou config.webhooks.ver (a segunda está incluída no escopo mcp:read).", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (ListarWebhooksOut, error) {
			l, err := d.Webhooks.Listar(ctx)
			return ListarWebhooksOut{Items: l}, err
		})
	def(b, &mcp.Tool{Name: "listar_entregas_webhook", Description: "Histórico de entregas de um webhook: evento, tentativas, resposta HTTP, tempo e erro da última tentativa (25 por página, da mais nova para a mais antiga). Exige config.webhooks ou config.webhooks.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in EntregasWebhookIn) (webhooks.PaginaEntregas, error) {
			id, err := uid(in.WebhookID, "webhook_id")
			if err != nil {
				return webhooks.PaginaEntregas{}, err
			}
			return d.Webhooks.ListarEntregas(ctx, id, webhooks.FiltroEntregas{ApenasFalhas: in.ApenasFalhas, Tipo: in.Tipo, Page: in.Pagina, PerPage: 25})
		})
	def(b, &mcp.Tool{Name: "criar_webhook", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Cadastra um webhook de saída. O endereço precisa ser HTTPS e público. A resposta traz o segredo de assinatura (HMAC-SHA256) uma única vez: entregue-o ao responsável pelo receptor e não o registre em outro lugar. Exige config.webhooks."},
		func(ctx context.Context, in CriarWebhookIn) (webhooks.WebhookCriado, error) {
			e := webhooks.WebhookInput{Nome: in.Nome, URL: in.URL, Eventos: in.Eventos}
			if in.LojaID != "" {
				id, err := uid(in.LojaID, "loja_id")
				if err != nil {
					return webhooks.WebhookCriado{}, err
				}
				e.LojaID = &id
			}
			return d.Webhooks.Criar(ctx, e)
		})
	def(b, &mcp.Tool{Name: "listar_gatilhos_automacao", Description: "Catálogo de gatilhos para Zapier, Make e n8n (CON-06): cada evento com título, campos e um exemplo do envelope, os mais usados primeiro. Para assinar, use a API REST (POST /automacao/assinaturas) com uma chave de automação. Exige config.webhooks ou config.webhooks.ver (a segunda está incluída no escopo mcp:read).", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (ListarGatilhosOut, error) {
			l, err := d.Webhooks.Gatilhos(ctx)
			return ListarGatilhosOut{Items: l}, err
		})
	def(b, &mcp.Tool{Name: "desligar_webhook", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Pausa um webhook: ele deixa de enviar. A reativação é feita na tela de Webhooks ou pela API."},
		func(ctx context.Context, in DesligarWebhookIn) (webhooks.Webhook, error) {
			id, err := uid(in.WebhookID, "webhook_id")
			if err != nil {
				return webhooks.Webhook{}, err
			}
			return d.Webhooks.DefinirAtivo(ctx, id, false)
		})
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "obter_webhook", Description: "Devolve um webhook de saída: endereço, loja, versão da carga, eventos assinados, situação (ativo, com falhas, pausado ou desativado pelo sistema, com o motivo), falhas seguidas e a taxa de sucesso dos últimos 7 dias. O segredo nunca é mostrado, apenas os 4 últimos caracteres, e o endereço é retornado apenas com esquema e servidor (https://servidor/…) para quem não tem config.webhooks. Exige config.webhooks ou config.webhooks.ver (a segunda está incluída no escopo mcp:read).", Annotations: ro},
		func(ctx context.Context, in DesligarWebhookIn) (webhooks.Webhook, error) {
			id, err := uid(in.WebhookID, "webhook_id")
			if err != nil {
				return webhooks.Webhook{}, err
			}
			return d.Webhooks.Obter(ctx, id)
		})
	def(b, &mcp.Tool{Name: "tipos_evento_webhook", Description: "Devolve os tipos de evento que um webhook pode assinar (sem os tipos internos do sistema). Em criar_webhook, use o tipo inteiro (venda.criada), o grupo (venda.*) ou * para todos. Exige config.webhooks ou config.webhooks.ver (a segunda está incluída no escopo mcp:read).", Annotations: ro},
		func(ctx context.Context, _ struct{}) (TiposEventoWebhookOut, error) {
			l, err := d.Webhooks.Tipos(ctx)
			return TiposEventoWebhookOut{Items: l}, err
		})
	def(b, &mcp.Tool{Name: "obter_entrega_webhook", Description: "Devolve uma entrega de webhook com o destino e o corpo (envelope JSON) que foi enviado, além de tentativas, resposta HTTP, tempo e erro. Use para conferir o que o receptor recebeu; para a lista, use listar_entregas_webhook. O segredo não é exibido e o destino é retornado apenas com esquema e servidor para quem não tem config.webhooks. Exige config.webhooks ou config.webhooks.ver (a segunda está incluída no escopo mcp:read).", Annotations: ro},
		func(ctx context.Context, in EntregaWebhookIn) (webhooks.EntregaDetalhe, error) {
			id, err := uid(in.WebhookID, "webhook_id")
			if err != nil {
				return webhooks.EntregaDetalhe{}, err
			}
			entrega, err := uid(in.EntregaID, "entrega_id")
			if err != nil {
				return webhooks.EntregaDetalhe{}, err
			}
			return d.Webhooks.ObterEntrega(ctx, id, entrega)
		})
}

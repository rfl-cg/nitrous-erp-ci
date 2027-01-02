// Package receptor é a rota única do webhook da Evolution. Fica fora de platform/whatsapp (o cliente) porque registra rota.
package receptor

// Receptor único do webhook da Evolution (regra 8): POST /publico/whatsapp/evolution recebe os eventos de TODAS as instâncias e
// entrega cada um ao dono pelo nome da instância: o da plataforma vai para o Assistente (WA-02); os demais, para os canais das
// empresas (CH), que conferem a assinatura da instância.
//
// Autenticidade. A Evolution não assina o corpo do webhook; o que ela oferece é enviar cabeçalhos escolhidos por nós em cada chamada
// (campo `headers` do webhook da instância). Por isso a rota só aceita `Authorization: Bearer <NITROUS_WHATSAPP_WEBHOOK_SEGREDO>`,
// comparado em tempo constante e ANTES de ler o corpo; sem segredo configurado ela responde 404. Documentação consultada em
// 30/11/2026: https://doc.evolution-api.com/v2/ (webhooks e eventos) e https://github.com/EvolutionAPI/evolution-api/pull/1318.
// Pendência de conferência na primeira conexão real: a grafia do evento e o campo `remoteJidAlt`.

import (
	"context"
	"log/slog"
	"net"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/token"
	"nitrous/api/internal/platform/whatsapp"
)

// CaminhoWebhook é a rota que a Evolution chama (NITROUS_WHATSAPP_WEBHOOK_URL aponta para ela).
const CaminhoWebhook = "/publico/whatsapp/evolution"

const maxCorpoWebhook = 1 << 20

// Rota liga o webhook aos donos das instâncias.
type Rota struct {
	Segredo string
	// Instancia da plataforma (NITROUS_WHATSAPP_INSTANCIA) e quem trata os eventos dela (nil = ninguém).
	Instancia  string
	Plataforma func(ctx context.Context, corpo []byte)
	// Conexao recebe o estado da conexão (open, connecting ou close) da instância da plataforma (WA-03); nil = ninguém.
	Conexao func(ctx context.Context, instancia, estado string)
	// Empresas trata os eventos das demais instâncias. assinado diz se a assinatura da instância conferiu; sem ela o dono recusa
	// a chamada quando a instância é de alguma empresa (devolve recusar=true).
	Empresas func(ctx context.Context, instancia string, assinado bool, corpo []byte) (recusar bool)
}

// IPDoLog mascara o IP de quem chamou o webhook. Na conexão direta (a Evolution fala pela rede interna do Docker, sem
// X-Forwarded-For), httpapi.ClientIP guarda o RemoteAddr com a porta («172.18.0.5:4321»); sem tirar a porta, MascararIP
// não reconhece o endereço e o log ficaria vazio.
func IPDoLog(ip string) string {
	if host, _, err := net.SplitHostPort(ip); err == nil {
		ip = host
	}
	return rede.MascararIP(ip)
}

type entradaWebhook struct {
	Assinatura string `header:"X-Nitrous-Assinatura" doc:"HMAC-SHA256 (hex) do nome da instância com o segredo compartilhado (apenas as instâncias das empresas)"`
	RawBody    []byte `contentType:"application/json"`
}

func (r Rota) autorizado(cab string) bool {
	tok, ok := httpapi.BearerDoCabecalho(cab)
	return ok && r.Segredo != "" && token.Igual(tok, r.Segredo)
}

// Register publica a rota.
func (r Rota) Register(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "whatsapp-atendente-webhook", Method: http.MethodPost, Path: CaminhoWebhook,
		Summary: "Receber mensagens e recibos do WhatsApp (Evolution API)", Tags: []string{"WhatsApp da plataforma"},
		Description: "Chamado apenas pela Evolution. Envie o segredo compartilhado no cabeçalho Authorization: Bearer <segredo>. O nome da instância identifica o dono: " +
			"a da plataforma é do Assistente; as demais são das empresas e exigem também X-Nitrous-Assinatura. Responde 204.",
		MaxBodyBytes: maxCorpoWebhook, SkipValidateBody: true, Errors: []int{401, 404, 413},
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/json": {Schema: &huma.Schema{Type: "object"}}}},
		Middlewares: huma.Middlewares{func(ctx huma.Context, next func(huma.Context)) {
			if r.Segredo == "" || (r.Plataforma == nil && r.Empresas == nil) {
				_ = huma.WriteErr(api, ctx, http.StatusNotFound, "Webhook indisponível.")
				return
			}
			if !r.autorizado(ctx.Header("Authorization")) {
				// nunca o segredo nem o cabeçalho: só a rede de onde veio a tentativa
				slog.WarnContext(ctx.Context(), "whatsapp: webhook recusado (credencial inválida)", "ip", IPDoLog(authctx.IP(ctx.Context())))
				_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "Credencial do webhook inválida.")
				return
			}
			next(ctx)
		}},
	}, func(ctx context.Context, in *entradaWebhook) (*struct{}, error) {
		ev, ok := whatsapp.LerEvento(in.RawBody)
		if !ok {
			return nil, nil
		}
		if ev.Instancia == r.Instancia {
			if estado, ok := ev.Conexao(); ok {
				if r.Conexao != nil {
					r.Conexao(ctx, ev.Instancia, estado)
				}
				return nil, nil
			}
			if r.Plataforma != nil {
				r.Plataforma(ctx, in.RawBody)
			}
			return nil, nil
		}
		assinado := whatsapp.AssinaturaConfere(r.Segredo, ev.Instancia, in.Assinatura)
		if r.Empresas != nil && r.Empresas(ctx, ev.Instancia, assinado, in.RawBody) {
			slog.WarnContext(ctx, "whatsapp: webhook recusado (assinatura da instância inválida)", "ip", IPDoLog(authctx.IP(ctx)))
			return nil, huma.Error401Unauthorized("Assinatura da instância inválida.")
		}
		return nil, nil
	})
}

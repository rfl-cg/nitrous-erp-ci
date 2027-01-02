package correio

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/entradaassinada"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/segredo"
)

// Cabeçalhos do envelope que o Worker manda. Os endereços vão como em encodeURIComponent (cabeçalho é só ASCII).
const (
	CabecalhoTipo = "X-Nitrous-Correio" // TipoCompleta ou TipoResumo
	CabecalhoPara = "X-Nitrous-Para"
	CabecalhoDe   = "X-Nitrous-De"

	TipoCompleta = "completa" // o corpo é o conteúdo bruto (message/rfc822)
	TipoResumo   = "resumo"   // mensagem grande demais: o corpo é um JSON com remetente, assunto e tamanho

	// maxCorpo é o teto do que a rota lê; o Worker manda o bruto até 10 MiB.
	maxCorpo = 11 << 20
)

// Assinar calcula a assinatura de uma entrega: HMAC de carimbo, tipo, envelope (como vão nos cabeçalhos) e corpo, um por linha.
func Assinar(chave []byte, carimbo, tipo, para, de string, corpo []byte) string {
	return segredo.HMACHex(chave, partesAssinadas(carimbo, tipo, para, de, corpo)...)
}

func partesAssinadas(carimbo, tipo, para, de string, corpo []byte) [][]byte {
	return [][]byte{[]byte(carimbo + "\n" + tipo + "\n" + para + "\n" + de + "\n"), corpo}
}

func novaPorta(s *Service) entradaassinada.Porta {
	return entradaassinada.Porta{Segredo: s.cfg.Segredo, Agora: func() time.Time { return s.relogio() }, PorIP: limite.NovoLimitador(120, time.Minute),
		Corpos: limite.NovoSemaforo(entradaassinada.CorposSimultaneos), MaxCorpo: maxCorpo, Ocupada: "Muitos e-mails chegando agora. Tente novamente em instantes."}
}

type entradaIn struct {
	Carimbo    string `header:"X-Nitrous-Timestamp"`
	Assinatura string `header:"X-Nitrous-Signature"`
	Tipo       string `header:"X-Nitrous-Correio"`
	Para       string `header:"X-Nitrous-Para"`
	De         string `header:"X-Nitrous-De"`
	RawBody    []byte `contentType:"message/rfc822"`
}

// CorreioRecebido é a resposta ao Worker.
type CorreioRecebido struct {
	Resultado string `json:"resultado" enum:"guardada,repetida,bloqueada"`
	// ConteudoGuardado é falso quando só há cabeçalhos ou resumo: sem a cópia, o Worker adia a entrega.
	ConteudoGuardado bool `json:"conteudo_guardado"`
}

// RegisterPublico publica POST /v1/entrada/correio (só o Worker chama). Sem segredo configurado responde 404.
func (s *Service) RegisterPublico(api huma.API) {
	binario := &huma.MediaType{Schema: &huma.Schema{Type: "string", Format: "binary"}}
	huma.Register(api, huma.Operation{
		OperationID: "entrada-correio-receber", Method: http.MethodPost, Path: "/entrada/correio", Tags: []string{"E-mail da empresa"},
		Summary: "Receber um e-mail da empresa (só o Worker do Cloudflare)",
		Description: "Corpo: o e-mail bruto (" + CabecalhoTipo + ": " + TipoCompleta + ") ou o resumo em JSON de uma mensagem grande demais (" + TipoResumo + "). " +
			"Envelope em " + CabecalhoPara + " e " + CabecalhoDe + ". " + entradaassinada.CabecalhoCarimbo + " (segundos Unix, até 5 minutos de diferença) e " +
			entradaassinada.CabecalhoAssinatura + " (HMAC-SHA256 hex de carimbo, tipo, destinatário, remetente e corpo, um por linha).",
		MaxBodyBytes: maxCorpo, SkipValidateBody: true, Errors: []int{401, 404, 411, 413, 422, 429, 503},
		Middlewares: huma.Middlewares{s.porta.Antes(api)},
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"message/rfc822": binario, "application/json": binario}},
	}, func(ctx context.Context, in *entradaIn) (*httpapi.Corpo[CorreioRecebido], error) {
		if !s.Ativo() {
			return nil, httpapi.Err(ctx, apperr.NotFound("Rota"))
		}
		tipo, para, de := strings.TrimSpace(in.Tipo), strings.TrimSpace(in.Para), strings.TrimSpace(in.De)
		carimbo := strings.TrimSpace(in.Carimbo)
		if !s.porta.Confere(carimbo, in.Assinatura, partesAssinadas(carimbo, tipo, para, de, in.RawBody)...) {
			slog.WarnContext(ctx, "correio: chamada recusada (assinatura ou carimbo inválido)")
			return nil, httpapi.Err(ctx, apperr.Unauthorized("Assinatura inválida."))
		}
		if tipo != TipoCompleta && tipo != TipoResumo {
			return nil, httpapi.Err(ctx, apperr.InvalidMsg("Tipo de entrega desconhecido."))
		}
		para, errPara := url.PathUnescape(para)
		de, errDe := url.PathUnescape(de)
		if errPara != nil || errDe != nil {
			return nil, httpapi.Err(ctx, apperr.InvalidMsg("Envelope inválido."))
		}
		r, err := s.Receber(ctx, Entrega{Para: para, De: de, Resumo: tipo == TipoResumo, Corpo: in.RawBody})
		return httpapi.Ok(ctx, r, err)
	})
}

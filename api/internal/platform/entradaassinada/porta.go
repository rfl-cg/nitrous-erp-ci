// Package entradaassinada é a porta das rotas públicas que um programa nosso chama assinando o pedido (hoje, os Workers do
// Cloudflare: XML de compras e e-mail da empresa). O carimbo de tempo vale numa janela curta, a assinatura é HMAC-SHA256
// (hex) e, antes de a API ler o corpo na memória, o middleware confere o que dá para conferir sem ele: limite por IP, carimbo,
// forma da assinatura, Content-Length e quantos corpos são lidos ao mesmo tempo.
package entradaassinada

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/segredo"
)

const (
	CabecalhoCarimbo    = "X-Nitrous-Timestamp"
	CabecalhoAssinatura = "X-Nitrous-Signature"

	// Janela é a diferença máxima entre o carimbo e a hora do servidor (passado); para o futuro, 1 minuto.
	Janela = 5 * time.Minute

	// CorposSimultaneos e EsperaPorVaga: quem não tem o segredo também chega a fazer a API ler o corpo. Só poucos por vez, os
	// demais esperam na fila sem ocupar memória.
	CorposSimultaneos = 3
	EsperaPorVaga     = 30 * time.Second
)

// Porta é a configuração de uma rota assinada.
type Porta struct {
	Segredo  []byte
	Agora    func() time.Time
	PorIP    *limite.Limitador
	Corpos   limite.Semaforo
	MaxCorpo int64
	Ocupada  string // mensagem do 503 quando não há vaga
}

// Ativa diz se há segredo; sem ele a rota responde 404.
func (p Porta) Ativa() bool { return len(p.Segredo) > 0 }

// CarimboValido diz se o carimbo (segundos Unix) está dentro da janela.
func (p Porta) CarimboValido(carimbo string) bool {
	n, err := strconv.ParseInt(strings.TrimSpace(carimbo), 10, 64)
	if err != nil {
		return false
	}
	dif := p.Agora().Sub(time.Unix(n, 0))
	return dif <= Janela && dif >= -time.Minute
}

func hexValido(h string) bool {
	b, err := hex.DecodeString(strings.TrimSpace(h))
	return err == nil && len(b) == sha256.Size
}

// Confere diz se o carimbo vale e a assinatura é o HMAC das partes concatenadas (em tempo constante).
func (p Porta) Confere(carimbo, assinatura string, partes ...[]byte) bool {
	return p.CarimboValido(carimbo) && segredo.HMACHexIgual(p.Segredo, strings.TrimSpace(assinatura), partes...)
}

// Antes é o middleware da rota: recusa antes de o corpo ir para a memória. A assinatura em si só se confere com o corpo.
func (p Porta) Antes(api huma.API) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		erro := func(status int, msg string) { _ = huma.WriteErr(api, ctx, status, msg) }
		switch {
		case !p.Ativa():
			erro(http.StatusNotFound, "Rota não encontrada.")
			return
		case func() bool { _, ok := p.PorIP.Permitir(limite.ChaveIP(ctx.RemoteAddr())); return !ok }():
			erro(http.StatusTooManyRequests, "Muitas chamadas. Tente novamente em instantes.")
			return
		case !p.CarimboValido(ctx.Header(CabecalhoCarimbo)) || !hexValido(ctx.Header(CabecalhoAssinatura)):
			erro(http.StatusUnauthorized, "Assinatura inválida.")
			return
		}
		if cl := strings.TrimSpace(ctx.Header("Content-Length")); cl == "" {
			erro(http.StatusLengthRequired, "Informe o Content-Length.")
			return
		} else if n, err := strconv.ParseInt(cl, 10, 64); err != nil || n < 0 || n > p.MaxCorpo {
			erro(http.StatusRequestEntityTooLarge, "Corpo grande demais.")
			return
		}
		espera, cancelar := context.WithTimeout(ctx.Context(), EsperaPorVaga)
		defer cancelar()
		liberar, err := p.Corpos.Adquirir(espera)
		if err != nil {
			httpapi.MarcarPrevisto(ctx.Context()) // freio de carga, não é o sistema fora
			erro(http.StatusServiceUnavailable, p.Ocupada)
			return
		}
		defer liberar()
		next(ctx)
	}
}

package httpapi

import (
	"net/http"
	"strings"

	"nitrous/api/internal/platform/webstatic"
)

// Nosniff põe X-Content-Type-Options: nosniff em toda resposta (API, MCP e app web) e X-Permitted-Cross-Domain-Policies: none
// (Flash e PDF não leem política de domínio cruzado nossa; PEN-02, achado do nuclei).
func Nosniff(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Permitted-Cross-Domain-Policies", "none")
		next.ServeHTTP(w, r)
	})
}

// HSTS põe Strict-Transport-Security em toda resposta da API, do MCP e do app web, quando o ambiente fala HTTPS (ativo = false não faz nada).
func HSTS(ativo bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if !ativo {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Strict-Transport-Security", webstatic.ValorHSTS)
			next.ServeHTTP(w, r)
		})
	}
}

// SemCache põe Cache-Control: no-store antes do handler, nas rotas autenticadas da API (/v1) e no MCP: resposta com CPF, valores
// ou token não fica em cache de navegador nem de proxy (computador compartilhado, botão «voltar» depois de sair; SEG-21).
// Quem já define o próprio cabeçalho (ArquivoOut.CacheControl, miniatura do campo, feed iCal) sobrescreve, porque o handler
// escreve depois. Não leva Vary: o service worker do campo usa Cache.match, que respeita o Vary e deixaria de achar as fotos.
func SemCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", CacheNunca)
		next.ServeHTTP(w, r)
	})
}

// LinkSigiloso põe, nas respostas das rotas com um dos prefixos (links públicos que levam um segredo no endereço), os
// cabeçalhos que impedem o vazamento e a indexação: sem cache, sem Referer e fora dos buscadores. Vale para qualquer
// resposta da rota, inclusive os erros (um 404 igual para link errado e link vencido).
func LinkSigiloso(prefixos ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, p := range prefixos {
				if strings.HasPrefix(r.URL.Path, p) {
					h := w.Header()
					h.Set("Cache-Control", CacheNunca)
					h.Set("Referrer-Policy", "no-referrer")
					h.Set("X-Robots-Tag", "noindex, nofollow")
					break
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

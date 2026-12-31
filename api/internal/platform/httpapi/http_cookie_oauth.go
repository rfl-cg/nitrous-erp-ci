package httpapi

import (
	"net/http"
	"time"

	"nitrous/api/internal/platform/rede"
)

// vidaNonceOAuth é o prazo do cookie do nonce: o mesmo do estado cifrado do OAuth.
const vidaNonceOAuth = 600 * time.Second

// cookieHttpOnly é a base única dos cookies de segurança da API (sessão e nonce do OAuth): HttpOnly, SameSite=Lax,
// vale só no caminho dado e é Secure conforme seguro.
func cookieHttpOnly(nome, caminho, valor string, vida time.Duration, seguro bool) http.Cookie {
	return http.Cookie{Name: nome, Value: valor, Path: caminho, MaxAge: int(vida.Seconds()), HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: seguro}
}

// apagarCookie é o mesmo cookie vazio e vencido (MaxAge -1), enviado para limpar o navegador.
func apagarCookie(nome, caminho string, seguro bool) http.Cookie {
	c := cookieHttpOnly(nome, caminho, "", 0, seguro)
	c.MaxAge = -1
	return c
}

// CookieSessao monta o cookie da sessão (refresh token): HttpOnly, SameSite=Lax, vale só no caminho, vive vida e é
// Secure quando seguro.
func CookieSessao(nome, caminho, valor string, vida time.Duration, seguro bool) http.Cookie {
	return cookieHttpOnly(nome, caminho, valor, vida, seguro)
}

// ApagarCookieSessao é o cookie da sessão vazio e vencido (MaxAge -1), enviado na saída.
func ApagarCookieSessao(nome, caminho string, seguro bool) http.Cookie {
	return apagarCookie(nome, caminho, seguro)
}

// CookieNonceOAuth monta o cookie do nonce do OAuth (canais e integrações): vale só no caminho do retorno e é Secure
// quando a URL pública da API (urlPublica) é https. Os services devolvem só o nonce.
func CookieNonceOAuth(nome, caminho, nonce, urlPublica string) http.Cookie {
	return cookieHttpOnly(nome, caminho, nonce, vidaNonceOAuth, rede.EhHTTPS(urlPublica))
}

// ApagarCookieNonceOAuth é o cookie do nonce vazio e vencido (MaxAge -1), enviado no retorno.
func ApagarCookieNonceOAuth(nome, caminho, urlPublica string) http.Cookie {
	return apagarCookie(nome, caminho, rede.EhHTTPS(urlPublica))
}

package httpapi

import (
	"testing"
	"time"
)

func TestCookieNonceOAuthAtributos(t *testing.T) {
	c := CookieNonceOAuth("nitrous_canais_nonce", "/v1/canais/retorno", "abc", "https://api.exemplo.test")
	if got, want := c.String(), "nitrous_canais_nonce=abc; Path=/v1/canais/retorno; Max-Age=600; HttpOnly; Secure; SameSite=Lax"; got != want {
		t.Fatalf("canais https: %q != %q", got, want)
	}
	c = CookieNonceOAuth("nitrous_integ_nonce", "/v1/integracoes/retorno", "xyz", "http://localhost:8080")
	if got, want := c.String(), "nitrous_integ_nonce=xyz; Path=/v1/integracoes/retorno; Max-Age=600; HttpOnly; SameSite=Lax"; got != want {
		t.Fatalf("integracoes http: %q != %q", got, want)
	}
	c = ApagarCookieNonceOAuth("nitrous_integ_nonce", "/v1/integracoes/retorno", "https://x.test")
	if got, want := c.String(), "nitrous_integ_nonce=; Path=/v1/integracoes/retorno; Max-Age=0; HttpOnly; Secure; SameSite=Lax"; got != want {
		t.Fatalf("apagar: %q != %q", got, want)
	}
}

func TestCookieSessaoAtributos(t *testing.T) {
	c := CookieSessao("nitrous_refresh", "/v1/auth", "tok", 720*time.Hour, true)
	if got, want := c.String(), "nitrous_refresh=tok; Path=/v1/auth; Max-Age=2592000; HttpOnly; Secure; SameSite=Lax"; got != want {
		t.Fatalf("sessão https: %q != %q", got, want)
	}
	c = CookieSessao("nitrous_refresh", "/v1/auth", "tok", time.Hour, false)
	if got, want := c.String(), "nitrous_refresh=tok; Path=/v1/auth; Max-Age=3600; HttpOnly; SameSite=Lax"; got != want {
		t.Fatalf("sessão http: %q != %q", got, want)
	}
	c = ApagarCookieSessao("nitrous_refresh", "/v1/auth", true)
	if c.MaxAge != -1 || c.Value != "" {
		t.Fatalf("apagar: %+v", c)
	}
	if got, want := c.String(), "nitrous_refresh=; Path=/v1/auth; Max-Age=0; HttpOnly; Secure; SameSite=Lax"; got != want {
		t.Fatalf("apagar: %q != %q", got, want)
	}
}

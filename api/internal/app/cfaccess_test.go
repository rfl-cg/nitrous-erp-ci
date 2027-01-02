package app

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/rede"
)

// SEG-08 item 5: com time e AUD configurados, as rotas do console só passam com o JWT do Cloudflare Access válido.
func TestConsoleExigeJWTDoCloudflareAccess(t *testing.T) {
	chave, _ := rsa.GenerateKey(rand.Reader, 2048)
	outra, _ := rsa.GenerateKey(rand.Reader, 2048)
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{"kid": "k1", "kty": "RSA",
			"n": base64.RawURLEncoding.EncodeToString(chave.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(chave.E)).Bytes())}}})
	}))
	defer jwks.Close()
	v := novoCFAccess("time.cloudflareaccess.com", "aud-123")
	v.jwks, v.cliente = jwks.URL, jwks.Client()

	assina := func(k *rsa.PrivateKey, iss, aud string, exp time.Duration) string {
		tk := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": iss, "aud": []string{aud}, "exp": time.Now().Add(exp).Unix()})
		tk.Header["kid"] = "k1"
		s, _ := tk.SignedString(k)
		return s
	}
	h := exigeCFAccess("console.nitrous.test", v)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	chama := func(host, path, tok string) int {
		r := httptest.NewRequest(http.MethodGet, "http://"+host+path, nil)
		if tok != "" {
			r.Header.Set("Cf-Access-Jwt-Assertion", tok)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	const iss = "https://time.cloudflareaccess.com"
	if c := chama("console.nitrous.test", "/v1/plataforma/estado", ""); c != 404 {
		t.Errorf("sem JWT: %d", c)
	}
	if c := chama("console.nitrous.test", "/v1/plataforma/estado", assina(outra, iss, "aud-123", time.Hour)); c != 404 {
		t.Errorf("assinatura de outra chave: %d", c)
	}
	if c := chama("console.nitrous.test", "/v1/plataforma/estado", assina(chave, iss, "aud-de-outra-app", time.Hour)); c != 404 {
		t.Errorf("AUD errado: %d", c)
	}
	if c := chama("console.nitrous.test", "/v1/plataforma/estado", assina(chave, "https://outro.cloudflareaccess.com", "aud-123", time.Hour)); c != 404 {
		t.Errorf("emissor errado: %d", c)
	}
	if c := chama("console.nitrous.test", "/v1/plataforma/estado", assina(chave, iss, "aud-123", -time.Hour)); c != 404 {
		t.Errorf("expirado: %d", c)
	}
	if c := chama("console.nitrous.test", "/v1/plataforma/estado", assina(chave, iss, "aud-123", time.Hour)); c != 200 {
		t.Errorf("JWT válido: %d", c)
	}
	// SEG-43: no host do console só as 3 rotas exatas do WhatsApp da plataforma ficam isentas do JWT; quem apenas começa por «whatsapp» o exige
	for alvo, quer := range map[string]int{
		"/v1/plataforma/whatsapp": 200, "/v1/plataforma/whatsapp/conectar": 200, "/v1/plataforma/whatsapp/desconectar": 200,
		"/v1/plataforma/whatsapp-x": 404, "/v1/plataforma/whatsappx/conectar": 404, "/v1/plataforma/whatsapp/outra": 404,
	} {
		if c := chama("console.nitrous.test", alvo, ""); c != quer {
			t.Errorf("sem JWT, %s: %d, queria %d", alvo, c, quer)
		}
		if c := chama("console.nitrous.test", alvo, assina(chave, iss, "aud-123", time.Hour)); c != 200 {
			t.Errorf("JWT válido, %s: %d", alvo, c)
		}
	}
	// CD-44: o e-mail do JWT conferido segue na requisição, para o console exigir a mesma conta de quem é da equipe
	var visto string
	eco := exigeCFAccess("console.nitrous.test", v)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { visto = authctx.EmailDoAccess(r.Context()) }))
	tk := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": iss, "aud": []string{"aud-123"}, "exp": time.Now().Add(time.Hour).Unix(), "email": "equipe@nitrous.test"})
	tk.Header["kid"] = "k1"
	assinado, _ := tk.SignedString(chave)
	pedido := httptest.NewRequest(http.MethodGet, "http://console.nitrous.test/v1/plataforma/eu", nil)
	pedido.Header.Set("Cf-Access-Jwt-Assertion", assinado)
	pedido.Header.Set("Cf-Access-Authenticated-User-Email", "outra@nitrous.test") // cabeçalho cru não vale
	eco.ServeHTTP(httptest.NewRecorder(), pedido)
	if visto != "equipe@nitrous.test" {
		t.Errorf("e-mail do Access: %q", visto)
	}
	// fora do console nada muda
	if c := chama("app.nitrous.test", "/v1/auth/login", ""); c != 200 {
		t.Errorf("outra rota: %d", c)
	}
	// sem configuração, comportamento antigo
	if novoCFAccess("", "") != nil {
		t.Error("sem time/AUD deveria desligar a verificação")
	}
}

// Busca de chaves que falhou também respeita o intervalo de um minuto (o Cloudflare não vira alvo de carga).
func TestCFAccessNaoRepeteABuscaQueFalhou(t *testing.T) {
	var n int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { n++; w.WriteHeader(500) }))
	defer srv.Close()
	v := novoCFAccess("time.cloudflareaccess.com", "aud")
	v.jwks, v.cliente = srv.URL, srv.Client()
	for i := 0; i < 5; i++ {
		if _, err := v.chave(context.Background(), "k1"); err == nil {
			t.Fatal("deveria falhar")
		}
	}
	if n != 1 {
		t.Errorf("buscas ao Cloudflare: %d, queria 1", n)
	}
}

// ROB-43: lista de chaves acima do teto (1 MiB) é recusada, nunca lida cortada.
func TestCFAccessRecusaChavesAcimaDoTeto(t *testing.T) {
	corpo := `{"keys":[]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(corpo + strings.Repeat(" ", 1<<20+1-len(corpo))))
	}))
	defer srv.Close()
	v := novoCFAccess("time.cloudflareaccess.com", "aud")
	v.jwks, v.cliente = srv.URL, srv.Client()
	if _, err := v.baixar(context.Background()); !errors.Is(err, rede.ErrCorpoGrande) {
		t.Fatalf("corpo de 1 MiB + 1: %v", err)
	}
}

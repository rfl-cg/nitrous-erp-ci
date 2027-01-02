package webpush

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func b64d(t *testing.T, s string) []byte {
	t.Helper()
	b, err := decodifica(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const (
	uaPubRFC = "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"
	authRFC  = "BTBZMqHH6r4Tts7J_aSIgg"
)

// Apêndice A do RFC 8291: mesma mensagem, mesmas chaves e mesmo sal dão exatamente o mesmo corpo.
func TestCifrarRFC8291ApendiceA(t *testing.T) {
	asPriv, err := ecdh.P256().NewPrivateKey(b64d(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	if got := b64.EncodeToString(asPriv.PublicKey().Bytes()); got != "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8" {
		t.Fatalf("chave pública do servidor: %s", got)
	}
	corpo, err := cifrarCom(b64d(t, uaPubRFC), b64d(t, authRFC), asPriv, b64d(t, "DGv6ra1nlYgDCS1FRnbzlw"), []byte("When I grow up, I want to be a watermelon"))
	if err != nil {
		t.Fatal(err)
	}
	const esperado = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if got := b64.EncodeToString(corpo); got != esperado {
		t.Fatalf("corpo diferente do RFC:\n%s\n%s", got, esperado)
	}
}

func TestValidarChaves(t *testing.T) {
	if err := ValidarChaves(uaPubRFC, authRFC); err != nil {
		t.Fatal(err)
	}
	for nome, c := range map[string][2]string{"curta": {"BPxxxx", authRFC}, "fora da curva": {b64.EncodeToString(append([]byte{4}, make([]byte, 64)...)), authRFC}, "auth curta": {uaPubRFC, "abc"}, "lixo": {"!!!", authRFC}} {
		if ValidarChaves(c[0], c[1]) == nil {
			t.Errorf("%s deveria ser recusada", nome)
		}
	}
}

func novoCliente(t *testing.T, assunto string) (*Cliente, string) {
	t.Helper()
	pub, priv, _ := GerarChaves()
	c, err := Novo(pub, priv, assunto)
	if err != nil {
		t.Fatal(err)
	}
	return c, pub
}

func TestEndpointSSRF(t *testing.T) {
	c, pub := novoCliente(t, "")
	ctx := context.Background()
	for _, e := range []string{"https://127.0.0.1/x", "https://169.254.169.254/latest/meta-data", "https://10.0.0.5/x", "https://[::1]/x", "https://localhost/x", "http://push.exemplo.test/x", "https://push.exemplo.test:8443/x", "https://user:senha@push.exemplo.test/x"} {
		if c.ValidarEndpoint(ctx, e) == nil {
			t.Errorf("%s deveria ser recusado", e)
		}
	}
	c.ComHosts(HostsConhecidos)
	if err := c.ValidarEndpoint(ctx, "https://exemplo.com/x"); err == nil || !strings.Contains(err.Error(), "conhecido") {
		t.Errorf("host fora da lista: %v", err)
	}
	for h, ok := range map[string]bool{"fcm.googleapis.com": true, "web.push.apple.com": true, "updates.push.services.mozilla.com": true, "wns2-par02p.notify.windows.com": true, "evil-fcm.googleapis.com": false, "push.apple.com.evil.test": false} {
		if hostPermitido(h, HostsConhecidos) != ok {
			t.Errorf("hostPermitido(%s) deveria ser %v", h, !ok)
		}
	}
	// o cliente de verdade não conecta em endereço interno
	a := Assinatura{Endpoint: "https://127.0.0.1:1/x", P256dh: uaPubRFC, Auth: authRFC}
	if err := c.Enviar(ctx, a, []byte("{}"), "normal"); err == nil {
		t.Fatal("conectar em 127.0.0.1 deveria falhar")
	}
	a.Endpoint = "https://169.254.169.254/x"
	if err := c.Enviar(ctx, a, []byte("{}"), "normal"); err == nil {
		t.Fatal("conectar nos metadados da nuvem deveria falhar")
	}
	if _, err := Novo(pub, "lixo", "suporte@x.com"); err == nil {
		t.Fatal("chave inválida deveria falhar")
	}
	_, priv, _ := GerarChaves()
	if _, err := Novo(pub, priv, "mailto:a@b.c"); err == nil {
		t.Fatal("par que não combina deveria falhar")
	}
	p2, k2, _ := GerarChaves()
	if _, err := Novo(p2, k2, "suporte@x.com"); err == nil {
		t.Fatal("assunto sem mailto: ou https: deveria falhar")
	}
}

func TestRedirecionamentoNaoSeguido(t *testing.T) {
	var chamadas int
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chamadas++
		http.Redirect(w, r, "/alvo", http.StatusFound)
	}))
	defer srv.Close()
	c, _ := novoCliente(t, "")
	// o transporte do teste aceita o certificado de teste; a política de redirecionamento é a do cliente seguro
	c.http = &http.Client{Transport: srv.Client().Transport, CheckRedirect: c.http.CheckRedirect}
	ua, _ := ecdh.P256().GenerateKey(rand.Reader)
	a := Assinatura{Endpoint: srv.URL + "/p", P256dh: b64.EncodeToString(ua.PublicKey().Bytes()), Auth: b64.EncodeToString(make([]byte, 16))}
	if err := c.Enviar(context.Background(), a, []byte("{}"), "normal"); err == nil {
		t.Fatal("302 não é sucesso")
	}
	if chamadas != 1 {
		t.Fatalf("o redirecionamento foi seguido: %d chamadas", chamadas)
	}
}

func TestJWTVapidEUrgencia(t *testing.T) {
	c, pub := novoCliente(t, "mailto:teste@nitrous.test")
	var auth, urgencia string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, urgencia = r.Header.Get("Authorization"), r.Header.Get("Urgency")
		w.WriteHeader(201)
	}))
	defer srv.Close()
	c.http = srv.Client()
	ua, _ := ecdh.P256().GenerateKey(rand.Reader)
	a := Assinatura{Endpoint: srv.URL + "/p", P256dh: b64.EncodeToString(ua.PublicKey().Bytes()), Auth: b64.EncodeToString(make([]byte, 16))}
	if err := c.Enviar(context.Background(), a, []byte("{}"), "low"); err != nil {
		t.Fatal(err)
	}
	if urgencia != "low" {
		t.Fatalf("Urgency: %q", urgencia)
	}
	tok := strings.TrimSuffix(strings.TrimPrefix(auth, "vapid t="), ", k="+pub)
	raw, _ := decodifica(pub)
	chave, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw) // ponto não comprimido do VAPID
	if err != nil {
		t.Fatal(err)
	}
	var cl jwt.MapClaims
	if _, err := jwt.ParseWithClaims(tok, &cl, func(*jwt.Token) (any, error) { return chave, nil }, jwt.WithValidMethods([]string{"ES256"}), jwt.WithExpirationRequired()); err != nil {
		t.Fatalf("assinatura do JWT: %v", err)
	}
	u, _ := url.Parse(srv.URL)
	if cl["aud"] != u.Scheme+"://"+u.Host || cl["sub"] != "mailto:teste@nitrous.test" {
		t.Fatalf("claims: %v", cl)
	}
	exp, _ := cl.GetExpirationTime()
	if d := time.Until(exp.Time); d <= 0 || d > 24*time.Hour {
		t.Fatalf("exp fora de 24 h: %v", d)
	}
	if err := c.Enviar(context.Background(), a, []byte("{}"), "qualquer"); err != nil || urgencia != "normal" {
		t.Fatalf("urgência inválida vira normal: %q %v", urgencia, err)
	}
}

// O erro de envio vai para o log: o endereço do aparelho (caminho com o identificador) nunca pode aparecer nele.
func TestErroDeEnvioNaoTrazOEndereco(t *testing.T) {
	c, _ := novoCliente(t, "")
	ua, _ := ecdh.P256().GenerateKey(rand.Reader)
	a := Assinatura{Endpoint: "https://127.0.0.1:1/segredo-do-aparelho-123", P256dh: b64.EncodeToString(ua.PublicKey().Bytes()), Auth: b64.EncodeToString(make([]byte, 16))}
	err := c.Enviar(context.Background(), a, []byte("{}"), "normal")
	if err == nil {
		t.Fatal("deveria falhar")
	}
	if strings.Contains(err.Error(), "segredo-do-aparelho") {
		t.Fatalf("o erro traz o endereço do aparelho: %v", err)
	}
}

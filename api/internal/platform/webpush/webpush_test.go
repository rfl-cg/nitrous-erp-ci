package webpush

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// decifra faz o papel do navegador (RFC 8291 §3.4) para provar que Cifrar produz uma mensagem legível.
func decifra(t *testing.T, ua *ecdh.PrivateKey, segredoAuth, corpo []byte) []byte {
	t.Helper()
	sal, idLen := corpo[:16], int(corpo[20])
	asPub := corpo[21 : 21+idLen]
	cifrado := corpo[21+idLen:]
	asKey, err := ecdh.P256().NewPublicKey(asPub)
	if err != nil {
		t.Fatal(err)
	}
	seg, _ := ua.ECDH(asKey)
	prkChave, _ := hkdf.Extract(sha256.New, seg, segredoAuth)
	info := append(append([]byte("WebPush: info\x00"), ua.PublicKey().Bytes()...), asPub...)
	ikm, _ := hkdf.Expand(sha256.New, prkChave, string(info), 32)
	prk, _ := hkdf.Extract(sha256.New, ikm, sal)
	cek, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	b, _ := aes.NewCipher(cek)
	g, _ := cipher.NewGCM(b)
	claro, err := g.Open(nil, nonce, cifrado, nil)
	if err != nil {
		t.Fatalf("decifrar: %v", err)
	}
	return claro[:len(claro)-1] // tira o delimitador 0x02
}

func TestCifrarEDecifrar(t *testing.T) {
	ua, _ := ecdh.P256().GenerateKey(rand.Reader)
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	a := Assinatura{Endpoint: "https://push.exemplo.test/x", P256dh: b64.EncodeToString(ua.PublicKey().Bytes()), Auth: b64.EncodeToString(auth)}
	corpo, err := Cifrar(a, []byte(`{"titulo":"Olá"}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(decifra(t, ua, auth, corpo)); got != `{"titulo":"Olá"}` {
		t.Fatalf("decifrado: %q", got)
	}
	if _, err := Cifrar(a, make([]byte, 5000)); err == nil {
		t.Fatal("carga grande demais deveria falhar")
	}
}

func TestClienteEnviaComVapid(t *testing.T) {
	pub, priv, err := GerarChaves()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Novo(pub, "lixo", ""); err == nil {
		t.Fatal("chave privada inválida deveria falhar")
	}
	outra, _, _ := GerarChaves()
	if _, err := Novo(outra, priv, ""); err == nil {
		t.Fatal("par que não combina deveria falhar")
	}
	c, err := Novo(pub, priv, "mailto:teste@nitrous.test")
	if err != nil {
		t.Fatal(err)
	}
	var auth string
	status := http.StatusCreated
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		if r.Header.Get("Content-Encoding") != "aes128gcm" {
			t.Errorf("Content-Encoding: %q", r.Header.Get("Content-Encoding"))
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	c.http = srv.Client()
	ua, _ := ecdh.P256().GenerateKey(rand.Reader)
	a := Assinatura{Endpoint: srv.URL + "/p", P256dh: b64.EncodeToString(ua.PublicKey().Bytes()), Auth: b64.EncodeToString(make([]byte, 16))}
	if err := c.Enviar(context.Background(), a, []byte("{}"), "normal"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(auth, "vapid t=") || !strings.HasSuffix(auth, ", k="+pub) {
		t.Fatalf("Authorization: %q", auth)
	}
	status = http.StatusGone
	if err := c.Enviar(context.Background(), a, []byte("{}"), "normal"); err != ErrExpirada {
		t.Fatalf("410 deveria expirar a assinatura: %v", err)
	}
}

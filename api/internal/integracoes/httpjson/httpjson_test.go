package httpjson

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type erroX struct{ status int }

func (e erroX) Error() string { return "recusou" }

func TestClienteJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			if r.Header.Get("Authorization") != "Bearer tk" || r.Header.Get("User-Agent") != "ua" || r.Header.Get("X-Extra") != "1" || r.Header.Get("Content-Type") != "application/json" || r.URL.Query().Get("q") != "a b" {
				http.Error(w, "cabeçalhos", 400)
				return
			}
			_, _ = w.Write([]byte(`{"a":1}`))
		case "/grande":
			_, _ = w.Write([]byte(strings.Repeat("x", 100)))
		case "/no-limite":
			_, _ = w.Write([]byte(strings.Repeat("x", 10)))
		case "/json-grande": // teto+1 bytes
			_, _ = w.Write([]byte(`{"a":12345}`))
		case "/lixo":
			_, _ = w.Write([]byte("não é json"))
		default:
			w.WriteHeader(422)
			_, _ = w.Write([]byte(`{"message":"ruim"}`))
		}
	}))
	defer srv.Close()
	c := &Cliente{Nome: "Prov", Cabecalhos: map[string]string{"User-Agent": "ua"}, Max: 10, ErroFn: func(s int, b []byte) error { return erroX{s} }}
	ctx := context.Background()
	var out struct{ A int }
	if err := c.JSON(ctx, http.MethodPost, srv.URL+"/ok", "tk", map[string][]string{"q": {"a b"}}, map[string]int{"x": 1}, &out, "X-Extra", "1"); err != nil || out.A != 1 {
		t.Fatalf("ok: %v %+v", err, out)
	}
	if err := c.JSON(ctx, http.MethodGet, srv.URL+"/erro", "", nil, nil, nil); !errors.Is(err, erroX{422}) {
		t.Fatalf("ErroFn: %v", err)
	}
	// ROB-41: resposta acima do teto é recusada com o erro certo, nunca cortada (antes voltava cortada em Max bytes).
	if b, err := c.Bruto(ctx, http.MethodGet, srv.URL+"/grande", "", nil, nil); err == nil || err.Error() != "resposta do Prov grande demais" || b != nil {
		t.Fatalf("resposta acima do limite: %v %d", err, len(b))
	}
	if b, err := c.Bruto(ctx, http.MethodGet, srv.URL+"/no-limite", "", nil, nil); err != nil || len(b) != 10 {
		t.Fatalf("resposta no limite exato: %v %d", err, len(b))
	}
	if err := c.JSON(ctx, http.MethodGet, srv.URL+"/json-grande", "", nil, nil, &out); err == nil || err.Error() != "resposta do Prov grande demais" {
		t.Fatalf("JSON acima do limite vira «grande demais», não «ilegível»: %v", err)
	}
	if err := c.JSON(ctx, http.MethodGet, srv.URL+"/lixo", "", nil, nil, &out); err == nil || !strings.Contains(err.Error(), "Prov") {
		t.Fatalf("json ilegível: %v", err)
	}
	if err := (&Cliente{Nome: "Prov"}).JSON(ctx, http.MethodGet, "http://127.0.0.1:1/x", "", nil, nil, nil); err == nil || !strings.Contains(err.Error(), "não foi possível falar com o Prov") {
		t.Fatalf("rede: %v", err)
	}
}

// A falha de rede mantém a mensagem do produto e deixa o prazo estourado visível para quem chama (o frete diz «demorou»).
func TestErroRedeGuardaACausa(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer srv.Close()
	c := &Cliente{Nome: "Provedor"}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	var out map[string]any
	err := c.JSON(ctx, http.MethodGet, srv.URL, "", nil, nil, &out)
	if err == nil || err.Error() != "não foi possível falar com o Provedor" || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("erro: %v (prazo visível: %v)", err, errors.Is(err, context.DeadlineExceeded))
	}
}

func TestNovoClientePadrao(t *testing.T) {
	var ua string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c := Novo(Opcoes{Nome: "Prov"})
	if err := c.JSON(context.Background(), http.MethodGet, srv.URL, "", nil, nil, nil); err != nil || ua != "Nitrous ERP" {
		t.Fatalf("User-Agent padrão: %q %v", ua, err)
	}
	if c.http().Timeout != 25*time.Second || c.http().CheckRedirect == nil {
		t.Fatalf("o padrão é 25 s sem seguir redirecionamento: %+v", c.http())
	}
	c = Novo(Opcoes{Nome: "Prov", UserAgent: "Minha App (a@nitrous.test)"})
	if err := c.JSON(context.Background(), http.MethodGet, srv.URL, "", nil, nil, nil); err != nil || ua != "Minha App (a@nitrous.test)" {
		t.Fatalf("User-Agent escolhido: %q %v", ua, err)
	}
}

// DUP-221: um 3xx do provedor não é seguido (a chamada, com as credenciais, não vai a outro endereço): vira o erro do provedor.
func TestClienteNaoSegueRedirecionamento(t *testing.T) {
	var acertos int
	destino := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		acertos++
		_, _ = w.Write([]byte(`{}`))
	}))
	defer destino.Close()
	origem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destino.URL, http.StatusFound)
	}))
	defer origem.Close()
	c := Novo(Opcoes{Nome: "Prov", ErroFn: func(s int, _ []byte) error { return erroX{s} }})
	if err := c.JSON(context.Background(), http.MethodGet, origem.URL, "tk", nil, nil, nil); !errors.Is(err, erroX{302}) {
		t.Fatalf("o 302 deveria virar o erro do provedor: %v", err)
	}
	if acertos != 0 {
		t.Fatalf("o destino do redirecionamento foi chamado %d vez(es)", acertos)
	}
	// Sem ErroFn: erro genérico do cliente.
	if err := Novo(Opcoes{Nome: "Prov"}).JSON(context.Background(), http.MethodGet, origem.URL, "", nil, nil, nil); err == nil || err.Error() != "o Prov recusou o pedido" {
		t.Fatalf("erro genérico: %v", err)
	}
}

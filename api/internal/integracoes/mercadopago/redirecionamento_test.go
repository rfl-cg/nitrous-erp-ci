package mercadopago

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"nitrous/api/internal/integracoes"
)

// DUP-221: um 3xx do provedor não é seguido (a chamada, com as credenciais, não vai a outro endereço): vira o erro do conector.
func TestNaoSegueRedirecionamento(t *testing.T) {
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
	c := Novo(Config{APIURL: origem.URL})
	_, err := c.Testar(context.Background(), integracoes.Credenciais{"access_token": "tk"}, "producao")
	if err == nil || err.Error() != "o Mercado Pago recusou o pedido (HTTP 302)" {
		t.Fatalf("o 302 deveria virar o erro do conector: %v", err)
	}
	if acertos != 0 {
		t.Fatalf("o destino do redirecionamento foi chamado %d vez(es)", acertos)
	}
}

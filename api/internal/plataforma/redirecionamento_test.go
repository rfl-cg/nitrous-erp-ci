package plataforma

import (
	"context"
	"net/http"
	"testing"

	"nitrous/api/internal/platform/rede/redetest"
)

// SEG-31: o cliente do coletor da VPS e do proxy do Docker não segue o 302.
func TestClienteHTTPNaoSegueRedirecionamento(t *testing.T) {
	r := redetest.Novo(t)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, r.Origem.URL, nil)
	res, err := clienteHTTP().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("status %d, esperava o 302 devolvido como está", res.StatusCode)
	}
	r.Conferir(t)
}

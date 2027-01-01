package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
)

// Os cabeçalhos de cada rota de arquivo e de imagem ficam os mesmos de antes de existir a resposta compartilhada (DUP-46):
// o Huma não escreve cabeçalho vazio, então o que a rota não preenche continua ausente.
func TestArquivoOutCabecalhos(t *testing.T) {
	casos := map[string]struct {
		saida *ArquivoOut
		quer  map[string]string
		nao   []string
	}{
		"arquivo": {Arquivo("application/pdf", "nota.pdf", []byte("x")),
			map[string]string{"Content-Type": "application/pdf", "Content-Disposition": Disposicao("attachment", "nota.pdf"), "Cache-Control": "private, no-store"},
			[]string{"Referrer-Policy", "Content-Security-Policy", "X-Content-Type-Options", "X-Robots-Tag", "Etag"}},
		"imagem": {Imagem("image/png", []byte("x"), CacheNunca),
			map[string]string{"Content-Type": "image/png", "Cache-Control": "private, no-store"},
			[]string{"Content-Disposition", "Referrer-Policy", "Content-Security-Policy", "X-Content-Type-Options", "Etag"}},
		"completo": {&ArquivoOut{ContentType: "text/calendar", ContentDisposition: "inline", CacheControl: "private, max-age=300", ReferrerPolicy: "no-referrer", CSP: "default-src 'none'", NoSniff: "nosniff", Robots: "noindex", ETag: `"a"`, Body: []byte("x")},
			map[string]string{"Content-Type": "text/calendar", "Content-Disposition": "inline", "Cache-Control": "private, max-age=300", "Referrer-Policy": "no-referrer",
				"Content-Security-Policy": "default-src 'none'", "X-Content-Type-Options": "nosniff", "X-Robots-Tag": "noindex", "Etag": `"a"`}, nil},
	}
	for nome, c := range casos {
		t.Run(nome, func(t *testing.T) {
			_, api := humatest.New(t)
			huma.Register(api, huma.Operation{OperationID: "arquivo", Method: http.MethodGet, Path: "/a"},
				func(context.Context, *struct{}) (*ArquivoOut, error) { return c.saida, nil })
			var w *httptest.ResponseRecorder = api.Get("/a")
			if w.Code != http.StatusOK || w.Body.String() != "x" {
				t.Fatalf("%d %q", w.Code, w.Body.String())
			}
			for k, v := range c.quer {
				if got := w.Header().Get(k); got != v {
					t.Errorf("%s = %q, queria %q", k, got, v)
				}
			}
			for _, k := range c.nao {
				if _, ok := w.Header()[k]; ok {
					t.Errorf("%s não devia existir: %q", k, w.Header().Get(k))
				}
			}
		})
	}
}

package linkpublico

import (
	"net/http"
	"strings"
)

// Pagina troca, só para o navegador (Accept com text/html), o 404 em JSON dos links de arquivo abertos direto (pacote do contador,
// «ver no navegador» da promoção e PDF do DANFE e do DANFSe) por uma página com a mesma mensagem, sem dado de empresa nenhuma. Os demais
// clientes e as demais rotas seguem iguais.
func Pagina(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html") && linkDeArquivo(r.URL.Path) {
			w = &resposta404{ResponseWriter: w}
		}
		next.ServeHTTP(w, r)
	})
}

func linkDeArquivo(caminho string) bool {
	for _, p := range []string{"/publico/pacote-contador/", "/publico/marketing/mensagem/", "/publico/notas/", "/publico/nfse/"} {
		if strings.HasPrefix(strings.TrimPrefix(caminho, "/v1"), p) {
			return true
		}
	}
	return false
}

const paginaIndisponivel = `<!doctype html><html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">` +
	`<meta name="color-scheme" content="light dark"><title>Link indisponível</title>` +
	`<style>body{font-family:system-ui,sans-serif;margin:0;min-height:100vh;display:grid;place-items:center;padding:24px}main{max-width:420px;text-align:center}h1{font-size:20px}</style>` +
	`</head><body><main><h1>Link não encontrado</h1><p>` + MsgIndisponivel + `</p></main></body></html>`

type resposta404 struct {
	http.ResponseWriter
	trocada bool
}

func (w *resposta404) WriteHeader(status int) {
	if status != http.StatusNotFound {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	w.trocada = true
	h := w.Header()
	h.Del("Content-Length")
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	w.ResponseWriter.WriteHeader(status)
	_, _ = w.ResponseWriter.Write([]byte(paginaIndisponivel))
}

// Write engole o corpo em JSON do 404 que a página já substituiu.
func (w *resposta404) Write(b []byte) (int, error) {
	if w.trocada {
		return len(b), nil
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap deixa o http.ResponseController alcançar o escritor de verdade.
func (w *resposta404) Unwrap() http.ResponseWriter { return w.ResponseWriter }

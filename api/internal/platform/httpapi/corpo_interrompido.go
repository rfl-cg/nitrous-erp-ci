package httpapi

import (
	"errors"
	"io"
	"net/http"
	"sync/atomic"
)

// CorpoInterrompido separa a falha de leitura do corpo da requisição de uma falha do servidor.
// Quando o cliente some ou corta o envio no meio (rede móvel, aba fechada, proxy que derruba), o Huma responde 500
// «cannot read request body» sem passar pelo Err, e o Sentry registrava um erro do servidor (NITROUS-API-5, /v1/auth/refresh).
// Aqui o 500 que veio dessa leitura vira 499 (o cliente desistiu) ou 400 (corpo incompleto com o cliente ainda presente).
// Corpo grande demais e prazo de leitura já têm status próprio (413 e 408) e não passam por aqui.
func CorpoInterrompido(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil || r.Body == http.NoBody {
			next.ServeHTTP(w, r)
			return
		}
		corpo := &corpoVigiado{ReadCloser: r.Body}
		r.Body = corpo
		next.ServeHTTP(&escritaCorpo{ResponseWriter: w, r: r, corpo: corpo}, r)
	})
}

type corpoVigiado struct {
	io.ReadCloser
	falhou atomic.Bool
}

func (c *corpoVigiado) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	var limite *http.MaxBytesError
	if err != nil && err != io.EOF && !errors.As(err, &limite) {
		c.falhou.Store(true)
	}
	return n, err
}

type escritaCorpo struct {
	http.ResponseWriter
	r     *http.Request
	corpo *corpoVigiado
}

func (e *escritaCorpo) Unwrap() http.ResponseWriter { return e.ResponseWriter }

func (e *escritaCorpo) Flush() { _ = http.NewResponseController(e.ResponseWriter).Flush() }

func (e *escritaCorpo) WriteHeader(status int) {
	if status == http.StatusInternalServerError && e.corpo.falhou.Load() {
		status = http.StatusBadRequest
		if e.r.Context().Err() != nil {
			status = StatusClienteDesistiu
		}
	}
	e.ResponseWriter.WriteHeader(status)
}

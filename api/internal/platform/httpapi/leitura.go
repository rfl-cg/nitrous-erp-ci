package httpapi

import (
	"context"
	"net/http"
)

type chaveLeitura struct{}

// MarcarLeitura anota no contexto que a requisição só lê (GET ou HEAD), para quem precisa saber disso já na autenticação (SAAS-03).
func MarcarLeitura(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			r = r.WithContext(context.WithValue(r.Context(), chaveLeitura{}, true))
		}
		next.ServeHTTP(w, r)
	})
}

// EhLeitura diz se a requisição do contexto foi marcada por MarcarLeitura.
func EhLeitura(ctx context.Context) bool {
	v, _ := ctx.Value(chaveLeitura{}).(bool)
	return v
}

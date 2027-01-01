// Package reqid é o único lugar que sabe o nome do cabeçalho, o campo do problema e a regra de validação
// do id da requisição (OBS-07). Pacote folha: httpapi, limite e observ o importam sem ciclo.
package reqid

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
)

// Cabecalho é o cabeçalho que leva o id da requisição na ida (opcional) e na volta (sempre).
const Cabecalho = "X-Request-Id"

// Campo é o campo extensível (RFC 9457) com o id nos problemas 5xx e 429.
const Campo = "request_id"

var valido = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// Valido diz se o id do cliente pode ser aceito: até 64 caracteres [A-Za-z0-9._-].
func Valido(id string) bool { return valido.MatchString(id) }

// Middleware dá um id a toda requisição: aceita o do cliente só se for Valido (senão gera um uuid, para
// o cliente não envenenar o log), guarda no contexto no mesmo lugar do middleware.RequestID do chi
// (middleware.GetReqID continua valendo) e devolve o id no cabeçalho da resposta. O cabeçalho da
// requisição não é alterado (o webhook do Mercado Pago confere o valor original na assinatura).
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(Cabecalho)
		if !Valido(id) {
			id = uuid.NewString()
		}
		w.Header().Set(Cabecalho, id)
		next.ServeHTTP(w, r.WithContext(Com(r.Context(), id)))
	})
}

// Com guarda o id no contexto (o middleware, e o trabalho de fundo, que abre o seu a cada rodada).
func Com(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, middleware.RequestIDKey, id)
}

// De devolve o id da requisição ou da operação de fundo do contexto ("" fora das duas).
func De(ctx context.Context) string { return middleware.GetReqID(ctx) }

// Problema escreve um application/problem+json (title, status, detail e, se houver, request_id) para
// quem responde fora do Huma (middleware). Cabeçalhos extras, como Retry-After, entram antes da chamada.
func Problema(w http.ResponseWriter, status int, detalhe string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	corpo := map[string]any{"title": http.StatusText(status), "status": status, "detail": detalhe}
	if id := strings.TrimSpace(w.Header().Get(Cabecalho)); id != "" {
		corpo[Campo] = id
	}
	_ = json.NewEncoder(w).Encode(corpo)
}

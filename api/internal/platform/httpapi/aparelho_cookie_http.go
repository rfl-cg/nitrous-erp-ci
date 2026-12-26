package httpapi

import (
	"net/http"
	"strings"
	"time"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/token"
)

// PERM-20: o identificador do aparelho é um valor aleatório que só o navegador guarda (cookie HttpOnly, no caminho do login). Não é
// impressão digital do navegador e não carrega dado pessoal; no banco fica só o hash (iam).

const (
	cookieAparelho = "nitrous_aparelho"
	vidaAparelho   = 400 * 24 * time.Hour // o teto dos navegadores
	tamAparelho    = 43                   // 32 bytes em base64 sem preenchimento
)

// CookieAparelho lê o identificador nas rotas de entrada (/auth/) e o coloca no contexto. O navegador que entra sem ele (modo cookie) ganha
// um; o cliente de API em modo=token, que não guarda cookie, segue sem aparelho.
func CookieAparelho(seguro bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.Contains(r.URL.Path, "/auth/") {
				next.ServeHTTP(w, r)
				return
			}
			id, novo := "", false
			if c, err := r.Cookie(cookieAparelho); err == nil && len(c.Value) == tamAparelho {
				id = c.Value
			} else if r.Method == http.MethodPost && r.URL.Query().Get("modo") != "token" {
				id, novo = token.URL(32), true
			}
			if id == "" {
				next.ServeHTTP(w, r)
				return
			}
			r = r.WithContext(authctx.WithAparelho(r.Context(), id))
			if novo || strings.HasSuffix(r.URL.Path, "/auth/login") {
				c := CookieSessao(cookieAparelho, "/v1/auth", id, vidaAparelho, seguro)
				w = &comCookie{ResponseWriter: w, cookie: c.String()}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// comCookie acrescenta o cookie na hora de responder: a resposta da sessão define o Set-Cookie dela por cima de um definido antes.
type comCookie struct {
	http.ResponseWriter
	cookie string
	feito  bool
}

func (w *comCookie) acrescentar() {
	if !w.feito {
		w.feito = true
		w.Header().Add("Set-Cookie", w.cookie)
	}
}

func (w *comCookie) WriteHeader(status int) {
	w.acrescentar()
	w.ResponseWriter.WriteHeader(status)
}

func (w *comCookie) Write(b []byte) (int, error) {
	w.acrescentar()
	return w.ResponseWriter.Write(b)
}

// Unwrap deixa o http.ResponseController chegar ao escritor de verdade.
func (w *comCookie) Unwrap() http.ResponseWriter { return w.ResponseWriter }

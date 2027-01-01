package observ

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"

	"github.com/getsentry/sentry-go"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/reqid"
)

type httpKey struct{}
type idsHTTP struct {
	tenant, loja, usuario uuid.UUID
	principal             authctx.Principal
	reportado             atomic.Bool
}

// ComIdentidade abre no contexto o lugar em que IdentificarHTTP anota quem se autenticou, para quem está por fora da
// autenticação (a linha «http» do registro e o Sentry) enxergar. Já existindo, é o mesmo.
func ComIdentidade(ctx context.Context) context.Context {
	if ids, _ := ctx.Value(httpKey{}).(*idsHTTP); ids != nil {
		return ctx
	}
	return context.WithValue(ctx, httpKey{}, &idsHTTP{})
}

// Identidade devolve quem se autenticou na requisição (false se ninguém).
func Identidade(ctx context.Context) (authctx.Principal, bool) {
	if ids, _ := ctx.Value(httpKey{}).(*idsHTTP); ids != nil && ids.tenant != uuid.Nil {
		return ids.principal, true
	}
	return authctx.Principal{}, false
}

// FalhaHTTP captura a causa de um erro interno antes de escrever a resposta.
func FalhaHTTP(ctx context.Context, err error) {
	// sem DSN do Sentry não há quem receba, mesmo com a identidade aberta para o registro
	o, _ := ctx.Value(observKey{}).(*Observ)
	ids, _ := ctx.Value(httpKey{}).(*idsHTTP)
	if o == nil || ids == nil || !ids.reportado.CompareAndSwap(false, true) {
		return
	}
	o.capturar(ctx, fmt.Sprintf("HTTP %d %s", http.StatusInternalServerError, rotaHTTP(ctx)), err, sentry.LevelError)
}

func rotaHTTP(ctx context.Context) string {
	if rotas := chi.RouteContext(ctx); rotas != nil {
		if rota := rotas.RoutePattern(); rota != "" {
			return rota
		}
	}
	return "HTTP"
}

// IdentificarHTTP guarda só os IDs verificados pela autenticação do Huma.
// O contexto do Huma é derivado do HTTP e não volta ao middleware externo.
func IdentificarHTTP(ctx context.Context, p authctx.Principal) {
	if ids, _ := ctx.Value(httpKey{}).(*idsHTTP); ids != nil {
		ids.tenant, ids.loja, ids.usuario, ids.principal = p.TenantID, p.LojaID, p.UserID, p
	}
}

// HTTP fica dentro do Recoverer do chi, que continua responsável pela resposta de pânico.
func (o *Observ) HTTP(next http.Handler) http.Handler {
	if o == nil {
		return next
	}
	tracer := o.traces.Tracer("nitrous/api/http")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz", "/readyz":
			next.ServeHTTP(w, r)
			return
		}
		ctx, span := tracer.Start(o.Contexto(r.Context()), "HTTP", trace.WithSpanKind(trace.SpanKindServer))
		defer span.End()
		if id := reqid.De(ctx); id != "" {
			span.SetAttributes(attribute.String("http.request.id", id))
		}
		ctx = ComIdentidade(ctx)
		ids, _ := ctx.Value(httpKey{}).(*idsHTTP)
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		defer func() {
			p := recover()
			rota := rotaHTTP(ctx)
			if rota != "HTTP" {
				span.SetAttributes(attribute.String("http.route", rota))
			}
			span.SetName(rota)
			status := ww.Status()
			if p != nil {
				if p != http.ErrAbortHandler {
					span.SetAttributes(attribute.Int("http.response.status_code", http.StatusInternalServerError))
					span.SetStatus(codes.Error, "")
					if ids.reportado.CompareAndSwap(false, true) {
						Panico(ctx, "HTTP pânico "+rota, p)
					}
				}
				panic(p)
			}
			if status == 0 {
				status = http.StatusOK
			}
			span.SetAttributes(attribute.Int("http.response.status_code", status))
			if status >= 500 {
				span.SetStatus(codes.Error, "")
				// cliente que fechou a conexão no meio (bot, aba fechada) não é falha do servidor: sem alerta no Sentry
				if ctx.Err() == nil && ids.reportado.CompareAndSwap(false, true) {
					Falha(ctx, fmt.Sprintf("HTTP %d %s", status, rota), falhaHTTP{})
				}
			}
		}()
		next.ServeHTTP(ww, r.WithContext(ctx))
	})
}

type falhaHTTP struct{}

func (falhaHTTP) Error() string { return "falha HTTP" }

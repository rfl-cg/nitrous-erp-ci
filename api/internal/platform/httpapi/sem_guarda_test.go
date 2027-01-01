package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// SEG-10: MetaSemGuarda pula todas as guardas; MetaSemGuardaLoja pula só a da loja (GuardaLoja) e mantém as outras.
func TestMetaSemGuardaELojaIsentamSoOQueDevem(t *testing.T) {
	r := chi.NewRouter()
	verify := func(context.Context, string) (authctx.Principal, error) { return authctx.Principal{}, nil }
	var outra bool
	api := New(r, verify,
		GuardaLoja(func(context.Context) error { return apperr.Conflict("loja inativada") }),
		func(context.Context) error {
			if outra {
				return apperr.Conflict("outra guarda")
			}
			return nil
		})
	reg := func(id, path string, meta map[string]any) {
		huma.Register(api, huma.Operation{OperationID: id, Method: http.MethodPost, Path: path, Security: Bearer, Metadata: meta, DefaultStatus: 204},
			func(ctx context.Context, _ *Empty) (*struct{}, error) { return nil, nil })
	}
	reg("comum", "/comum", nil)
	reg("sem-tudo", "/tudo", map[string]any{MetaSemGuarda: true})
	reg("sem-loja", "/loja", map[string]any{MetaSemGuardaLoja: true})
	reg("meta-falsa", "/falsa", map[string]any{MetaSemGuardaLoja: "true"})

	status := func(path string) int {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.Header.Set("Authorization", "Bearer x")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
	for path, want := range map[string]int{"/comum": 409, "/falsa": 409, "/tudo": 204, "/loja": 204} {
		if got := status(path); got != want {
			t.Errorf("%s: esperava %d, veio %d", path, want, got)
		}
	}
	outra = true
	for path, want := range map[string]int{"/comum": 409, "/tudo": 204, "/loja": 409} {
		if got := status(path); got != want {
			t.Errorf("com a outra guarda ativa, %s: esperava %d, veio %d", path, want, got)
		}
	}
}

// EMP-04: MetaSemGuardaPlano (e o console, /plataforma/) pulam só a guarda do plano; a da loja segue valendo.
func TestMetaSemGuardaPlanoIsentaSoOPlano(t *testing.T) {
	r := chi.NewRouter()
	verify := func(context.Context, string) (authctx.Principal, error) { return authctx.Principal{}, nil }
	var loja bool
	api := New(r, verify,
		GuardaLoja(func(context.Context) error {
			if loja {
				return apperr.Conflict("loja inativada")
			}
			return nil
		}),
		GuardaPlano(func(context.Context) error {
			return &apperr.Error{Kind: apperr.KindConflict, Code: "plano-somente-leitura", Msg: "teste vencido"}
		}))
	reg := func(id, path string, meta map[string]any) {
		huma.Register(api, huma.Operation{OperationID: id, Method: http.MethodPost, Path: path, Security: Bearer, Metadata: meta, DefaultStatus: 204},
			func(ctx context.Context, _ *Empty) (*struct{}, error) { return nil, nil })
	}
	reg("plano-comum", "/comum", nil)
	reg("plano-isento", "/isento", map[string]any{MetaSemGuardaPlano: true})
	reg("plano-console", "/plataforma/x", nil)

	pede := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.Header.Set("Authorization", "Bearer x")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	for path, want := range map[string]int{"/comum": 409, "/isento": 204, "/plataforma/x": 204} {
		if got := pede(path).Code; got != want {
			t.Errorf("%s: esperava %d, veio %d", path, want, got)
		}
	}
	if w := pede("/comum"); !strings.Contains(w.Body.String(), "/problemas/plano-somente-leitura") || w.Header().Get("Content-Type") != "application/problem+json" {
		t.Errorf("problema sem o tipo do plano: %s", w.Body.String())
	}
	loja = true
	if got := pede("/isento").Code; got != 409 {
		t.Errorf("a guarda da loja deve seguir valendo: %d", got)
	}
}

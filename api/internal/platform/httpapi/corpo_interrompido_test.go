package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
)

type corpoQueQuebra struct{ lido bool }

func (c *corpoQueQuebra) Read(p []byte) (int, error) {
	if !c.lido {
		c.lido = true
		return copy(p, `{"refresh_token":"abc`), nil
	}
	return 0, io.ErrUnexpectedEOF
}

func montarRefreshFalso() http.Handler {
	r := chi.NewRouter()
	r.Use(CorpoInterrompido)
	api := New(r, nil)
	huma.Register(api, huma.Operation{OperationID: "renovar-teste", Method: http.MethodPost, Path: "/auth/refresh"},
		func(ctx context.Context, in *struct {
			Body struct {
				RefreshToken string `json:"refresh_token,omitempty" required:"false"`
			} `required:"false"`
		}) (*Empty, error) {
			return &Empty{}, nil
		})
	return r
}

func TestCorpoCortadoNaoViraErroDoServidor(t *testing.T) {
	h := montarRefreshFalso()

	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", &corpoQueQuebra{})
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("corpo cortado com o cliente presente: esperava 400, veio %d", w.Code)
	}

	ctx, cancelar := context.WithCancel(context.Background())
	cancelar()
	req = httptest.NewRequest(http.MethodPost, "/auth/refresh", &corpoQueQuebra{}).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != StatusClienteDesistiu {
		t.Fatalf("cliente que desistiu: esperava %d, veio %d", StatusClienteDesistiu, w.Code)
	}
}

func TestCorpoValidoContinuaIgual(t *testing.T) {
	h := montarRefreshFalso()
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(`{"refresh_token":"abc"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code >= 400 {
		t.Fatalf("corpo válido: veio %d %s", w.Code, w.Body)
	}
}

func TestCorpoQueEstouraOLimiteContinua413(t *testing.T) {
	var e *http.MaxBytesError
	if !errors.As(&http.MaxBytesError{Limit: 1}, &e) {
		t.Fatal("pré-condição")
	}
	c := &corpoVigiado{ReadCloser: io.NopCloser(&erroLeitura{&http.MaxBytesError{Limit: 1}})}
	_, _ = c.Read(make([]byte, 4))
	if c.falhou.Load() {
		t.Fatal("estouro do limite não é leitura interrompida")
	}
}

type erroLeitura struct{ err error }

func (e *erroLeitura) Read([]byte) (int, error) { return 0, e.err }

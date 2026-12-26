package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/limite"
)

// OBS-07: toda resposta leva X-Request-Id; o problema 5xx e o 429 levam o mesmo id no corpo.
func montarRequestID() http.Handler {
	r := chi.NewRouter()
	r.Use(httpapi.RequestID)
	r.Use(limite.IP(1, time.Minute, func(r *http.Request) string {
		if r.URL.Path == "/limitado" {
			return "g"
		}
		return ""
	}))
	api := httpapi.New(r, nil)
	huma.Register(api, huma.Operation{OperationID: "ok", Method: http.MethodGet, Path: "/ok"},
		func(ctx context.Context, _ *struct{}) (*httpapi.Empty, error) { return nil, nil })
	huma.Register(api, huma.Operation{OperationID: "falha", Method: http.MethodGet, Path: "/falha"},
		func(ctx context.Context, _ *struct{}) (*httpapi.Empty, error) {
			return nil, httpapi.Err(ctx, errors.New("segredo-interno"))
		})
	huma.Register(api, huma.Operation{OperationID: "naoachou", Method: http.MethodGet, Path: "/naoachou"},
		func(ctx context.Context, _ *struct{}) (*httpapi.Empty, error) {
			return nil, httpapi.Err(ctx, apperr.NotFound("nada aqui"))
		})
	r.Get("/limitado", func(http.ResponseWriter, *http.Request) {})
	return r
}

func chamar(h http.Handler, caminho, idCliente string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, caminho, nil)
	if idCliente != "" {
		req.Header.Set("X-Request-Id", idCliente)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestRequestIDEmToda(t *testing.T) {
	h := montarRequestID()
	for _, c := range []struct {
		caminho string
		status  int
	}{{"/ok", 204}, {"/naoachou", 404}, {"/falha", 500}, {"/inexistente", 404}} {
		w := chamar(h, c.caminho, "")
		if w.Code != c.status || w.Header().Get("X-Request-Id") == "" {
			t.Fatalf("%s: status %d, id %q", c.caminho, w.Code, w.Header().Get("X-Request-Id"))
		}
	}
}

func TestRequestIDNoCorpoDo5xxENo429(t *testing.T) {
	h := montarRequestID()
	w := chamar(h, "/falha", "cliente-abc.1")
	var corpo map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &corpo)
	if w.Header().Get("X-Request-Id") != "cliente-abc.1" || corpo["request_id"] != "cliente-abc.1" || corpo["status"] != float64(500) {
		t.Fatalf("500 sem o mesmo id: %v %s", w.Header(), w.Body)
	}
	if strings.Contains(w.Body.String(), "segredo-interno") {
		t.Fatal("o corpo vazou a causa")
	}
	// 4xx não ganha o campo
	w = chamar(h, "/naoachou", "")
	if strings.Contains(w.Body.String(), "request_id") {
		t.Fatalf("404 não deveria trazer request_id: %s", w.Body)
	}
	// 429 do limite
	chamar(h, "/limitado", "")
	w = chamar(h, "/limitado", "limite-1")
	corpo = nil
	_ = json.Unmarshal(w.Body.Bytes(), &corpo)
	if w.Code != 429 || w.Header().Get("X-Request-Id") != "limite-1" || corpo["request_id"] != "limite-1" {
		t.Fatalf("429 sem id: %d %v %s", w.Code, w.Header(), w.Body)
	}
}

func TestRequestIDInvalidoDoClienteEDescartado(t *testing.T) {
	h := montarRequestID()
	for _, ruim := range []string{strings.Repeat("a", 65), "tem espaço", "linha\\nnova", "<script>"} {
		w := chamar(h, "/ok", ruim)
		if id := w.Header().Get("X-Request-Id"); id == ruim || id == "" {
			t.Fatalf("id inválido %q não foi trocado: %q", ruim, id)
		}
	}
	if w := chamar(h, "/ok", strings.Repeat("a", 64)); w.Header().Get("X-Request-Id") != strings.Repeat("a", 64) {
		t.Fatal("id válido de 64 caracteres foi descartado")
	}
}

package observ_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/observ/observtest"
)

type falhaBanco struct{}

func (falhaBanco) Error() string { return "segredo-banco" }

// A linha «http» do registro abre a identidade mesmo sem Sentry: o erro 500 não pode derrubar a resposta.
func TestFalhaHTTPSemSentry(t *testing.T) {
	observ.FalhaHTTP(observ.ComIdentidade(context.Background()), falhaBanco{})
}

func TestHTTPCapturaCausa(t *testing.T) {
	o, eventos := observtest.Abrir(t)
	montar := func(o *observ.Observ) http.Handler {
		r := chi.NewRouter()
		r.Use(o.HTTP)
		api := httpapi.New(r, nil)
		huma.Register(api, huma.Operation{OperationID: "teste", Method: http.MethodGet, Path: "/teste/{id}"},
			func(ctx context.Context, _ *struct {
				ID string `path:"id"`
			}) (*httpapi.Empty, error) {
				return nil, httpapi.Err(ctx, fmt.Errorf("segredo-externo: %w", falhaBanco{}))
			})
		return r
	}

	ligado, desligado := httptest.NewRecorder(), httptest.NewRecorder()
	for _, caso := range []struct {
		obs *observ.Observ
		w   *httptest.ResponseRecorder
	}{{o, ligado}, {nil, desligado}} {
		montar(caso.obs).ServeHTTP(caso.w, httptest.NewRequest(http.MethodGet, "/teste/privado", nil))
	}
	if ligado.Code != 500 || desligado.Code != 500 || ligado.Body.String() != desligado.Body.String() ||
		!reflect.DeepEqual(ligado.Header(), desligado.Header()) {
		t.Fatalf("respostas divergentes: %d %s / %d %s", ligado.Code, ligado.Body, desligado.Code, desligado.Body)
	}
	if len(eventos.Eventos()) != 1 {
		t.Fatalf("esperava um evento, recebi %d", len(eventos.Eventos()))
	}
	e := eventos.Eventos()[0]
	if e.Transaction != "HTTP 500 /teste/{id}" || len(e.Exception) != 2 {
		t.Fatalf("evento sem rota ou cadeia de erros: %+v", e)
	}
	causa, erro := e.Exception[0], e.Exception[1]
	if causa.Type != "observ_test.falhaBanco" || erro.Type != "*fmt.wrapError" ||
		causa.Value != e.Transaction || erro.Value != e.Transaction || erro.Stacktrace == nil {
		t.Fatalf("cadeia sem tipos, limpeza ou pilha: %+v", e.Exception)
	}
	for _, frame := range erro.Stacktrace.Frames {
		if strings.HasSuffix(frame.Module, "/httpapi") && frame.Function == "Err" {
			return
		}
	}
	t.Fatal("pilha sem httpapi.Err")
}

func TestHTTPClienteQueSaiuNaoGeraAlerta(t *testing.T) {
	o, eventos := observtest.Abrir(t)
	r := chi.NewRouter()
	r.Use(o.HTTP)
	r.Get("/teste", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	ctx, cancelar := context.WithCancel(context.Background())
	cancelar()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/teste", nil).WithContext(ctx))
	if len(eventos.Eventos()) != 0 {
		t.Fatalf("cliente que saiu não deve gerar evento; recebi %d", len(eventos.Eventos()))
	}
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/teste", nil))
	if len(eventos.Eventos()) != 1 {
		t.Fatalf("500 com o cliente presente deve gerar um evento; recebi %d", len(eventos.Eventos()))
	}
}

// OBS-07: o id da requisição vira tag do evento do Sentry.
func TestHTTPEventoTemRequestID(t *testing.T) {
	o, eventos := observtest.Abrir(t)
	r := chi.NewRouter()
	r.Use(httpapi.RequestID, o.HTTP)
	api := httpapi.New(r, nil)
	huma.Register(api, huma.Operation{OperationID: "teste-id", Method: http.MethodGet, Path: "/teste-id"},
		func(ctx context.Context, _ *struct{}) (*httpapi.Empty, error) {
			return nil, httpapi.Err(ctx, fmt.Errorf("falhou: %w", falhaBanco{}))
		})
	req := httptest.NewRequest(http.MethodGet, "/teste-id", nil)
	req.Header.Set("X-Request-Id", "abc-123")
	r.ServeHTTP(httptest.NewRecorder(), req)
	if len(eventos.Eventos()) != 1 || eventos.Eventos()[0].Tags["request_id"] != "abc-123" {
		t.Fatalf("evento sem a tag request_id: %+v", eventos.Eventos())
	}
}

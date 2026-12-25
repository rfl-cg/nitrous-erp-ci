package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
)

// ROB-144: PUT e PATCH com id zerado no caminho param na porta com 404; o resto chega ao handler como antes.
func TestIDZeradoNaoAltera(t *testing.T) {
	r := chi.NewRouter()
	api := New(r, func(context.Context, string) (authctx.Principal, error) { return authctx.Principal{}, nil })
	chegou := 0
	type sub struct {
		ID    string `path:"id" format:"uuid"`
		SubID string `path:"sub_id" format:"uuid"`
	}
	for _, m := range []string{http.MethodPut, http.MethodPatch, http.MethodGet, http.MethodDelete, http.MethodPost} {
		huma.Register(api, huma.Operation{OperationID: "um-" + m, Method: m, Path: "/x/{id}", Security: Bearer},
			func(context.Context, *IDPath) (*struct{}, error) { chegou++; return nil, nil })
		huma.Register(api, huma.Operation{OperationID: "sub-" + m, Method: m, Path: "/x/{id}/sub/{sub_id}", Security: Bearer},
			func(context.Context, *sub) (*struct{}, error) { chegou++; return nil, nil })
	}
	huma.Register(api, huma.Operation{OperationID: "tipado", Method: http.MethodPut, Path: "/y/{id}", Security: Bearer},
		func(context.Context, *struct {
			ID uuid.UUID `path:"id"`
		}) (*struct{}, error) {
			chegou++
			return nil, nil
		})

	zero, real := uuid.Nil.String(), uuid.NewString()
	chama := func(metodo, caminho, token string) (int, string) {
		req := httptest.NewRequest(metodo, caminho, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	for _, c := range []struct{ metodo, caminho string }{
		{"PUT", "/x/" + zero}, {"PATCH", "/x/" + zero}, {"PUT", "/y/" + zero},
		{"PUT", "/x/" + zero + "/sub/" + real}, {"PUT", "/x/" + real + "/sub/" + zero}, {"PATCH", "/x/" + real + "/sub/" + zero},
	} {
		antes := chegou
		codigo, corpo := chama(c.metodo, c.caminho, "t")
		if codigo != http.StatusNotFound || chegou != antes || !strings.Contains(corpo, `"detail":"Registro não encontrado."`) {
			t.Errorf("%s %s = %d %s (handler: %v), quer 404 sem chegar ao handler", c.metodo, c.caminho, codigo, corpo, chegou != antes)
		}
	}
	for _, c := range []struct{ metodo, caminho string }{
		{"PUT", "/x/" + real}, {"PUT", "/x/" + real + "/sub/" + real}, {"PUT", "/y/" + real},
		{"GET", "/x/" + zero}, {"DELETE", "/x/" + zero}, {"POST", "/x/" + zero},
	} {
		antes := chegou
		if codigo, corpo := chama(c.metodo, c.caminho, "t"); chegou != antes+1 {
			t.Errorf("%s %s = %d %s, quer chegar ao handler", c.metodo, c.caminho, codigo, corpo)
		}
	}
	// sem login, o 401 continua vindo antes
	if codigo, _ := chama("PUT", "/x/"+zero, ""); codigo != http.StatusUnauthorized {
		t.Errorf("PUT sem token = %d, quer 401", codigo)
	}
}

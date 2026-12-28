package audit

import (
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/httpapi"
	"testing"
)

func TestAuditContextoProxy(t *testing.T) {
	for _, tc := range []struct{ proxies, want string }{{"", "192.0.2.1"}, {"192.0.2.0/24", "203.0.113.8"}} {
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr = "192.0.2.1:1234"
		r.Header.Set("X-Forwarded-For", "203.0.113.8")
		loja := uuid.New()
		r = r.WithContext(authctx.With(r.Context(), authctx.Principal{LojaID: loja}))
		httpapi.ClientIP(tc.proxies)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, args := Comando(r.Context(), "cliente", uuid.New(), "criado", nil)
			if args[9] != tc.want || args[10] != loja {
				t.Fatalf("contexto incorreto: %v", args)
			}
		})).ServeHTTP(httptest.NewRecorder(), r)
	}
}

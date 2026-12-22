package consultas

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// ROB-13: a resposta do serviço público tem teto; corpo gordo vira «serviço indisponível», sem encher a memória.
func TestFetchLimitaOCorpo(t *testing.T) {
	casos := []struct {
		nome     string
		corpo    string
		wantKind apperr.Kind
		wantErr  bool
	}{
		{"corpo normal", `{"razao_social":"ACME"}`, 0, false},
		{"abaixo do teto", `{"x":"` + strings.Repeat("a", limiteCorpo-100) + `"}`, 0, false},
		{"acima do teto (5 MB)", `{"x":"` + strings.Repeat("a", 5<<20) + `"}`, apperr.KindConflict, true},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(c.corpo)) }))
			defer srv.Close()
			s := New(false)
			var out map[string]any
			err := s.fetch(context.Background(), srv.URL, &out)
			if !c.wantErr {
				if err != nil || len(out) == 0 {
					t.Fatalf("err = %v, out = %d chaves", err, len(out))
				}
				return
			}
			e, ok := apperr.As(err)
			if !ok || e.Kind != c.wantKind || !strings.Contains(e.Msg, "indisponível") {
				t.Fatalf("erro = %v", err)
			}
		})
	}
}

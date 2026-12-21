package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
)

type entradaSegredos struct {
	Body struct {
		ClientSecret   string `json:"client_secret" maxLength:"10"`
		SenhaPFX       string `json:"senha_pfx,omitempty" maxLength:"10"`
		CertificadoPEM string `json:"certificado_pem,omitempty" maxLength:"10"`
		Nome           string `json:"nome" maxLength:"10"`
	}
}

// Valor inválido de campo de segredo nunca volta na resposta de erro (RFC 9457), em rota que não é a do banco.
func TestErroNaoEcoaValorDeCampoSecreto(t *testing.T) {
	r := chi.NewRouter()
	api := New(r, nil)
	huma.Register(api, huma.Operation{OperationID: "teste-segredos", Method: http.MethodPost, Path: "/segredos"},
		func(context.Context, *entradaSegredos) (*struct{}, error) { return nil, nil })
	longo := "SEGREDO-MUITO-LONGO-123456789"
	corpo := `{"client_secret":"` + longo + `","senha_pfx":"` + longo + `","certificado_pem":"` + longo + `","nome":"` + longo + `"}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/segredos", strings.NewReader(corpo))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("esperava 422, veio %d: %s", w.Code, w.Body)
	}
	if n := strings.Count(w.Body.String(), longo); n != 1 { // só o campo "nome" (não secreto) pode ecoar
		t.Fatalf("segredo ecoado na resposta (%d ocorrências): %s", n, w.Body)
	}
}

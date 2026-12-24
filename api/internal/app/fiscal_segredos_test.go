package app_test

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestFiscalValidacaoNaoExpoeSegredos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fiscal Segredos")
	montarFiscal(t, c)
	for _, tc := range []struct {
		nome, path, segredo string
		body                any
	}{
		{"senha longa", "/v1/fiscal/certificado", strings.Repeat("SENHA-SECRETA", 20), map[string]any{"arquivo": "YWJj", "senha": strings.Repeat("SENHA-SECRETA", 20)}},
		{"senha com tipo inválido", "/v1/fiscal/certificado", "SEGREDO-SENHA", map[string]any{"arquivo": "YWJj", "senha": []string{"SEGREDO-SENHA"}}},
		{"pfx inválido", "/v1/fiscal/certificado", "PFX-SECRETO!", map[string]any{"arquivo": "PFX-SECRETO!", "senha": "x"}},
		{"pfx com tipo inválido", "/v1/fiscal/certificado", "PFX-SECRETO", map[string]any{"arquivo": map[string]any{"dado": "PFX-SECRETO"}, "senha": "x"}},
		{"csc longo", "/v1/fiscal/config", strings.Repeat("CSC-SECRETO", 10), configBody(map[string]any{"csc": strings.Repeat("CSC-SECRETO", 10)})},
		{"csc de produção longo", "/v1/fiscal/config", strings.Repeat("CSC-SECRETO", 10), configBody(map[string]any{"csc_producao": strings.Repeat("CSC-SECRETO", 10)})},
		{"csc com tipo inválido", "/v1/fiscal/config", "CSC-SECRETO", configBody(map[string]any{"csc": []string{"CSC-SECRETO"}})},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			r := c.do("PUT", tc.path, tc.body)
			expect(t, r, 422)
			if strings.Contains(string(r.Body), tc.segredo) {
				t.Fatalf("validação expôs %s", tc.nome)
			}
		})
	}
	// Falha do decodificador A1 também precisa ser genérica.
	r := c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString([]byte("PFX-SECRETO")), "senha": "SENHA-SECRETA"})
	expect(t, r, 422)
	if strings.Contains(string(r.Body), "SECRETO") || strings.Contains(string(r.Body), "SECRETA") {
		t.Fatal("erro A1 expôs segredo")
	}
}

package app_test

import (
	"reflect"
	"strings"
	"testing"
)

// MCP-60: consultar_cep é o GET /consultas/cep/{cep} pelo mesmo service (consultor falso no teste), com a chave só de leitura.
func TestMCPConsultarCEP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Consultas MCP")
	ag, _ := novoAgente(t, h, c, "Agente consultas", "mcp:read")

	got := mapaMCP(t, ag, "consultar_cep", map[string]any{"cep": "44001-000"})
	want := jsonHTTP(t, c, "/v1/consultas/cep/44001000")
	if !reflect.DeepEqual(normalizaJSON(got), normalizaJSON(want)) {
		t.Fatalf("consultar_cep difere do HTTP:\nmcp:  %v\nhttp: %v", got, want)
	}

	res := ag.chama("consultar_cep", map[string]any{"cep": "4400100"})
	if !res.IsError || !strings.Contains(textoMCP(res), "CEP deve ter 8 números.") {
		t.Fatalf("consultar_cep com 7 dígitos: %s", textoMCP(res))
	}
}

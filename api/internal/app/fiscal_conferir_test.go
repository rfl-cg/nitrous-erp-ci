package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// FIS-01: «Conferir antes de emitir» pela API e pelo MCP (mesmo service); a emissão confere sozinha antes de assinar.
func TestConferirNotaAntesDeEmitir(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Mercado Conferir Emissao", nil, true)
	boa := novaNFe(t, c, x, nil)["id"].(string)
	// o rascunho já não nasce com CNPJ de dígito errado (a criação valida o documento): o dígito é estragado direto no banco,
	// como fica um rascunho antigo ou editado por fora, e é isso que a conferência e a emissão precisam acusar.
	ruim := novaNFe(t, c, x, map[string]any{"documento": "11444777000161", "nome": "Comercial Serra Ltda", "ie": "111222333", "cep": "01310100", "logradouro": "Avenida Paulista", "numero": "1000",
		"bairro": "Bela Vista", "cidade": "São Paulo", "codigo_municipio": "3550308", "uf": "SP"})["id"].(string)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET destinatario = jsonb_set(destinatario, '{documento}', '"11444777000162"') WHERE id = $1`, ruim); err != nil {
		t.Fatal(err)
	}

	r := c.do("GET", "/v1/fiscal/nfe/"+boa+"/conferir", nil)
	expect(t, r, 200)
	if r.M()["pode_emitir"] != true || r.M()["erros"].(float64) != 0 {
		t.Fatalf("nota boa: %s", r.Body)
	}

	r = c.do("GET", "/v1/fiscal/nfe/"+ruim+"/conferir", nil)
	expect(t, r, 200)
	if r.M()["pode_emitir"] != false || !strings.Contains(string(r.Body), `"campo":"destinatario.documento"`) || !strings.Contains(string(r.Body), `"cstat":208`) {
		t.Fatalf("nota com CNPJ inválido: %s", r.Body)
	}

	// a emissão barra antes de assinar: 422 com o campo em errors[] e a nota continua rascunho
	r = c.do("POST", "/v1/fiscal/nfe/"+ruim+"/emitir", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "destinatario.documento") {
		t.Fatalf("o erro deve apontar o campo: %s", r.Body)
	}
	var n map[string]any
	c.do("GET", "/v1/fiscal/nfe/"+ruim, nil).JSON(&n)
	if n["status"] != "rascunho" {
		t.Fatalf("a nota deve continuar rascunho: %v", n["status"])
	}
	// a boa continua emitindo, como antes
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+boa+"/emitir", nil), 200)
	// nota já autorizada não se confere
	expect(t, c.do("GET", "/v1/fiscal/nfe/"+boa+"/conferir", nil), 409)
}

func TestMCPConferirNotaAntesDeEmitir(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Mercado MCP Conferir", nil, true)
	id := novaNFe(t, c, x, nil)["id"].(string)
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	leitura := h.sessaoMCP(t, c, "mcp:read")
	res, _ := leitura.CallTool(context.Background(), &mcp.CallToolParams{Name: "conferir_nota_antes_de_emitir", Arguments: map[string]any{"id": id}})
	texto := textoMCP(res)
	if res.IsError || !strings.Contains(texto, `"pode_emitir":true`) {
		t.Fatalf("conferir_nota_antes_de_emitir com mcp:read: %s", texto)
	}
}

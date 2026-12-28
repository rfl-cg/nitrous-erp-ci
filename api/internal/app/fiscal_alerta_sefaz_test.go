package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// X-33: a autorização com alerta (cStat 120, NT 2026.002) continua «autorizada» em tudo, mas a nota, a lista e o MCP trazem o
// selo (com_alerta) e os avisos da SEFAZ (alertas_sefaz, até 5) lidos do protocolo guardado.
func TestFiscalAutorizadaComAlertaSefaz(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Mercado Alerta Sefaz", nil, true)
	alerta := map[string]any{"documento": "11444777000161", "nome": "SIMULAR ALERTA Ltda", "ie": "111222333", "cep": "01310100", "logradouro": "Av Paulista", "numero": "1", "bairro": "Bela Vista", "cidade": "São Paulo", "codigo_municipio": "3550308", "uf": "SP"}
	idAlerta := novaNFe(t, c, x, alerta)["id"].(string)
	idNormal := novaNFe(t, c, x, nil)["id"].(string)

	r := c.do("POST", "/v1/fiscal/nfe/"+idAlerta+"/emitir", nil)
	expect(t, r, 200)
	a := r.M()
	als, _ := a["alertas_sefaz"].([]any)
	if a["status"] != "autorizada" || a["cstat"].(float64) != 120 || a["com_alerta"] != true || len(als) != 2 || !strings.Contains(als[0].(string), "pendência cadastral") {
		t.Fatalf("autorizada com alerta: %s", r.Body)
	}
	if a["cancelavel"] != true || !strings.Contains(a["motivo"].(string), "com alerta") {
		t.Fatalf("a nota com alerta vale como autorizada (cancelável) e o motivo continua com os avisos: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfe/"+idNormal+"/emitir", nil)
	expect(t, r, 200)
	if n := r.M(); n["status"] != "autorizada" || n["com_alerta"] != false || len(n["alertas_sefaz"].([]any)) != 0 {
		t.Fatalf("autorizada sem alerta: %s", r.Body)
	}

	// o detalhe relê os avisos do XML guardado
	r = c.do("GET", "/v1/fiscal/nfe/"+idAlerta, nil)
	expect(t, r, 200)
	if d := r.M(); d["com_alerta"] != true || len(d["alertas_sefaz"].([]any)) != 2 {
		t.Fatalf("detalhe: %s", r.Body)
	}

	// a lista marca o selo; o filtro «autorizada» traz as duas (a situação não muda)
	r = c.do("GET", "/v1/fiscal/nfe?situacao=autorizada", nil)
	expect(t, r, 200)
	itens := r.M()["items"].([]any)
	if len(itens) != 2 {
		t.Fatalf("filtro autorizada: %s", r.Body)
	}
	for _, it := range itens {
		m := it.(map[string]any)
		if m["status"] != "autorizada" || (m["id"] == idAlerta) != (m["com_alerta"] == true) {
			t.Fatalf("lista: %s", r.Body)
		}
	}

	// MCP: ver_nota_fiscal e listar_notas_fiscais trazem o alerta
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	s := h.sessaoMCP(t, c)
	res, _ := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "ver_nota_fiscal", Arguments: map[string]any{"id": idAlerta}})
	if res.IsError || !strings.Contains(textoMCP(res), `"com_alerta":true`) || !strings.Contains(textoMCP(res), "pendência cadastral") || !strings.Contains(textoMCP(res), `"status":"autorizada"`) {
		t.Fatalf("ver_nota_fiscal: %s", textoMCP(res))
	}
	res, _ = s.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_notas_fiscais", Arguments: map[string]any{}})
	if res.IsError || !strings.Contains(textoMCP(res), `"com_alerta":true`) {
		t.Fatalf("listar_notas_fiscais: %s", textoMCP(res))
	}

	// cancelada, a nota deixa de mostrar o selo
	r = c.do("POST", "/v1/fiscal/nfe/"+idAlerta+"/cancelar", map[string]any{"justificativa": "Cancelamento de teste do alerta da SEFAZ"})
	expect(t, r, 200)
	r = c.do("GET", "/v1/fiscal/nfe/"+idAlerta, nil)
	expect(t, r, 200)
	if d := r.M(); d["status"] != "cancelada" || d["com_alerta"] != false || len(d["alertas_sefaz"].([]any)) != 0 {
		t.Fatalf("cancelada: %s", r.Body)
	}
}

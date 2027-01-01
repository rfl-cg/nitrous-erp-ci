package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestFiscalDFeReferenciado(t *testing.T) {
	f := &sefazFalsa{}
	h, c, x := cenarioEmissao(t, "Mercado Referências", comFalsa(f), false)
	const fornecedor = "11444777000161"
	k1, k2 := chaveTeste(fornecedor, 55, 1, 10), chaveTeste(fornecedor, 55, 1, 11)
	body := notaBody(x, "Venda de mercadoria", destCompleto, "1", "20")
	body["finalidade"] = 4
	linha := func(chave string, numero int) map[string]any {
		return map[string]any{"item_id": x.arroz, "quantidade": "1", "valor_unit": "20", "cfop": "5202",
			"dfe_referenciado": map[string]any{"chave_acesso": chave, "n_item": numero}}
	}
	body["itens"] = []map[string]any{linha(k1, 7), linha(k2, 9)}

	s := h.sessaoMCP(t, c)
	calculada, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "calcular_nota_fiscal", Arguments: map[string]any{"nota": body}})
	if err != nil {
		t.Fatal(err)
	}
	if calculada.IsError || !strings.Contains(textoMCP(calculada), k2) {
		t.Fatalf("o cálculo MCP perdeu a referência: %v", calculada.Content)
	}

	body["nfe_referenciadas"] = []string{k1}
	r := c.do("POST", "/v1/fiscal/nfe", body)
	expect(t, r, 201)
	url := "/v1/fiscal/nfe/" + r.M()["id"].(string)
	r = c.do("POST", url+"/emitir", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "rejeição 1010") || f.autorizar.Load() != 0 {
		t.Fatalf("a mistura de referências chegou ao emissor: %s", r.Body)
	}

	delete(body, "nfe_referenciadas")
	// O XML de origem dá a direção que não consta da chave de acesso.
	origem := xmlNFeTeste(fornecedor, "Comercial Serra Ltda", cnpjLoja, "Mercado Referências", 10, true)
	r = c.uploadXMLs("/v1/fiscal/notas-compras/importar-xml", []arquivoXML{{"origem.xml", origem}})
	expect(t, r, 200)
	outroDest := make(map[string]any, len(destCompleto))
	for campo, valor := range destCompleto {
		outroDest[campo] = valor
	}
	outroDest["documento"] = "12345678000195"
	body["destinatario"] = outroDest
	expect(t, c.do("PUT", url, body), 200)
	r = c.do("POST", url+"/emitir", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "rejeição 1194") || f.autorizar.Load() != 0 {
		t.Fatalf("uma devolução para outro destinatário chegou ao emissor: %s", r.Body)
	}
	body["destinatario"] = destCompleto
	expect(t, c.do("PUT", url, body), 200)
	r = c.do("POST", url+"/duplicar", nil)
	expect(t, r, 201)
	if !strings.Contains(string(r.Body), k2) {
		t.Fatalf("a duplicação perdeu a referência: %s", r.Body)
	}
	r = c.do("POST", url+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "autorizada" || f.autorizar.Load() != 1 {
		t.Fatalf("resultado da emissão: %s", r.Body)
	}
	r = c.do("GET", url+"/xml", nil)
	expect(t, r, 200)
	xml := string(r.Body)
	if strings.Contains(xml, "<NFref>") || !strings.Contains(xml, "<chaveAcesso>"+k1+"</chaveAcesso><nItem>7</nItem>") ||
		!strings.Contains(xml, "<chaveAcesso>"+k2+"</chaveAcesso><nItem>9</nItem>") {
		t.Fatalf("XML de devolução de duas origens: %s", xml)
	}
}

package app_test

import (
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestFiscalValorLiquidoConfig(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Valor líquido fiscal")
	outra, _ := h.empresa("Outra empresa fiscal")

	ler := func(cliente *client, ligado bool) {
		t.Helper()
		r := cliente.do("GET", "/v1/fiscal/config", nil)
		expect(t, r, 200)
		if r.M()["valor_liquido"] != ligado {
			t.Fatalf("valor_liquido esperado %t: %s", ligado, r.Body)
		}
	}
	ler(c, false)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"valor_liquido": true})), 200)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	ler(c, true)
	ler(outra, false)

	s := h.sessaoMCP(t, c)
	res, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "opcoes_fiscais", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError || len(res.Content) == 0 {
		t.Fatalf("opcoes_fiscais: %+v", res)
	}
	conteudo, ok := res.Content[0].(*mcp.TextContent)
	if !ok || !strings.Contains(conteudo.Text, `"valor_liquido":true`) {
		t.Fatalf("opcoes_fiscais não devolveu a opção ligada: %+v", res)
	}
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"valor_liquido": false})), 200)
	ler(c, false)
}

func TestFiscalValorLiquidoEmissao(t *testing.T) {
	t.Setenv("NITROUS_FISCAL_VALOR_LIQUIDO", "")
	if time.Now().Before(time.Date(2026, 10, 26, 3, 0, 0, 0, time.UTC)) {
		t.Skip("emissão usa a data real, anterior à vigência em homologação")
	}
	_, c, x := cenarioEmissao(t, "Emissão com valor líquido", comFalsa(&sefazFalsa{}), false)
	regra := map[string]any{
		"ufs":    []string{},
		"icms":   map[string]any{"situacao": "00", "origem": 0, "aliquota": "20.50"},
		"pis":    map[string]any{"situacao": "01", "aliquota": "1.65"},
		"cofins": map[string]any{"situacao": "01", "aliquota": "7.60"},
		"ipi":    map[string]any{"situacao": ""},
		"ibscbs": map[string]any{"situacao": "000", "classificacao": "000001", "cbs": map[string]any{}, "ibs_estadual": map[string]any{}, "ibs_municipal": map[string]any{}},
	}
	g := c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Carga própria", "regras": []map[string]any{regra}})
	expect(t, g, 201)

	for _, ligado := range []bool{false, true} {
		cfg := configBody(map[string]any{"crt": 3, "valor_liquido": ligado})
		nfe := cfg["nfe"].(map[string]any)
		nfe["icms_fora_base_piscofins"] = true
		atual := c.do("GET", "/v1/fiscal/config", nil)
		expect(t, atual, 200)
		nfe["ultimo"] = atual.M()["nfe"].(map[string]any)["ultimo"]
		expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
		in := notaBody(x, "Venda de mercadoria", destCompleto, "3", "40.00")
		it := in["itens"].([]map[string]any)[0]
		it["grupo_id"], it["desconto"], it["frete"] = g.M()["id"], "12.00", "10.00"
		r := c.do("POST", "/v1/fiscal/nfe", in)
		expect(t, r, 201)
		id := r.M()["id"].(string)
		expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
		r = c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil)
		expect(t, r, 200)
		xml := string(r.Body)
		if !strings.Contains(xml, "<vProd>120.00</vProd>") || !strings.Contains(xml, "<vNF>118.00</vNF>") {
			t.Fatalf("valores tradicionais divergiram: %s", xml)
		}
		if !ligado {
			if strings.Contains(xml, "vUnComLiq") || strings.Contains(xml, "vProdLiq") {
				t.Fatalf("campos líquidos com opção desligada: %s", xml)
			}
			continue
		}
		emissao := strings.SplitN(strings.SplitN(xml, "<dhEmi>", 2)[1], "</dhEmi>", 2)[0]
		unitario, total := "28.8585", "86.58"
		if !strings.HasPrefix(emissao, "2026-") {
			unitario, total = "31.8", "95.40"
		}
		for _, trecho := range []string{"<vUnComLiq>" + unitario + "</vUnComLiq>", "<vProdLiq>" + total + "</vProdLiq>", "<vProdLiqTot>" + total + "</vProdLiqTot>"} {
			if !strings.Contains(xml, trecho) {
				t.Errorf("XML sem %s: %s", trecho, xml)
			}
		}
	}
}

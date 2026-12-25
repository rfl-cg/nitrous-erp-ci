package app_test

import (
	"strings"
	"testing"
)

const icms10Compra = `<ICMS><ICMS10><orig>0</orig><CST>10</CST><modBC>3</modBC><vBC>20.00</vBC><pICMS>18.0000</pICMS><vICMS>3.60</vICMS><modBCST>4</modBCST><vBCST>30.00</vBCST><pICMSST>18.0000</pICMSST><vICMSST>1.80</vICMSST></ICMS10></ICMS>`

// X-57 (c): produto comprado por XML com ICMS-ST sai com CST 60 e os valores da compra (unitário × quantidade vendida).
func TestFiscalCST60AutomaticoPelaCompraComST(t *testing.T) {
	_, c, x := cenarioEmissao(t, "CST 60 automático", comRoteiro(novoRoteiro()), false)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	forn := fornecedor(t, c, "04221987000125", "Espumil")
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	xml := string(xmlNFeTeste("04221987000125", "Espumil", cnpjLoja, "Mercado", 9001, true))
	xml = strings.Replace(xml, `<ICMS><ICMSSN102><orig>0</orig><CSOSN>102</CSOSN></ICMSSN102></ICMS>`, icms10Compra, 1)
	r := c.upload("/v1/compras/xml", "compra.xml", []byte(xml))
	expect(t, r, 200)
	previa := r.M()
	expect(t, c.do("POST", "/v1/compras-produtos", map[string]any{
		"fornecedor_id": forn, "situacao_id": sits[2]["id"], "data_emissao": "2026-11-05", "nfe_chave": previa["nfe_chave"], "comprovante_xml": previa["comprovante_xml"],
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2", "custo_unit": "10", "n_item_xml": 1}},
	}), 201)

	icmsDoItem := func(grupo string) (map[string]any, []any, string) {
		b := notaBody(x, "Venda de mercadoria", destCompleto, "3", "100")
		b["itens"].([]map[string]any)[0]["grupo_id"] = grupo
		r := c.do("POST", "/v1/fiscal/nfe", b)
		expect(t, r, 201)
		item := r.M()["itens"].([]any)[0].(map[string]any)
		imp := item["impostos"].(map[string]any)
		return imp["icms"].(map[string]any), imp["avisos"].([]any), item["cfop"].(string)
	}
	g00 := grupoICMS(t, c, "Tributado 00", map[string]any{"situacao": "00", "origem": 0, "aliquota": "18"})
	ic, _, cfop := icmsDoItem(g00)
	// Unitário da compra (2 un.): base 15,00, ICMS-ST 0,90, substituto 1,80; × 3 vendidas.
	if ic["situacao"] != "60" || ic["base_st_retida"] != "45.00" || ic["valor_st_retido"] != "2.70" || ic["valor_substituto"] != "5.40" || ic["aliquota_st"] != "18.0000" || ic["valor"] != "0.00" {
		t.Fatalf("CST 60 com os valores da compra: %v", ic)
	}
	if cfop != "5405" { // 5102 da natureza vira 5405 (substituído) com o CST 60 automático
		t.Fatalf("CFOP do substituído: %s", cfop)
	}
	// Grupo que força o CST 00: mantém a situação e avisa da bitributação.
	gManual := grupoICMS(t, c, "Tributado 00 manual", map[string]any{"situacao": "00", "origem": 0, "aliquota": "18", "st_retida_manual": true})
	ic, avisos, cfopManual := icmsDoItem(gManual)
	achou := false
	for _, a := range avisos {
		achou = achou || strings.Contains(a.(string), "ICMS-ST retido")
	}
	if ic["situacao"] != "00" || !achou || cfopManual != "5102" {
		t.Fatalf("CST 00 forçado deve manter a situação e avisar: %v %v", ic, avisos)
	}

	// A última compra com XML manda: uma compra mais nova, sem ST, desliga o CST 60 (nunca se usa a compra antiga com ST).
	xml2 := string(xmlNFeTeste("04221987000125", "Espumil", cnpjLoja, "Mercado", 9002, true))
	r = c.upload("/v1/compras/xml", "compra2.xml", []byte(xml2))
	expect(t, r, 200)
	previa2 := r.M()
	expect(t, c.do("POST", "/v1/compras-produtos", map[string]any{
		"fornecedor_id": forn, "situacao_id": sits[2]["id"], "data_emissao": "2026-11-20", "nfe_chave": previa2["nfe_chave"], "comprovante_xml": previa2["comprovante_xml"],
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2", "custo_unit": "10", "n_item_xml": 1}},
	}), 201)
	ic, _, cfop = icmsDoItem(g00)
	if ic["situacao"] != "00" || cfop != "5102" {
		t.Fatalf("última compra sem ST: sem CST 60 e CFOP intacto: %v %s", ic, cfop)
	}
}

package app_test

import (
	"context"
	"strings"
	"testing"
)

// vol-55: os volumes que a nota guarda e o DANFE imprime vão no XML (transp/vol); sem nenhum, o XML fica como antes.
func TestVol55VolumesNoXML(t *testing.T) {
	f := &sefazFalsa{}
	h, c, x := cenarioEmissao(t, "Mercado Volumes", comFalsa(f), false)
	corpo := func(transporte map[string]any) map[string]any {
		b := notaBody(x, "Venda de mercadoria", destCompleto, "3", "20,00")
		if transporte != nil {
			b["transporte"] = transporte
		}
		return b
	}
	criar := func(b map[string]any) (string, map[string]any) {
		t.Helper()
		r := c.do("POST", "/v1/fiscal/nfe", b)
		expect(t, r, 201)
		var n struct {
			ID         string
			Transporte struct{ Volume map[string]any }
		}
		r.JSON(&n)
		return n.ID, n.Transporte.Volume
	}
	emitir := func(id string) string {
		t.Helper()
		expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
		return string(c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil).Body)
	}

	// Produto sem peso e nada digitado: sem o grupo.
	id, _ := criar(corpo(nil))
	if xml := emitir(id); !strings.Contains(xml, "<transp><modFrete>0</modFrete></transp>") {
		t.Fatalf("sem volume o XML não muda: %s", xml)
	}

	// A quantidade é inteira.
	r := c.do("POST", "/v1/fiscal/nfe", corpo(map[string]any{"modalidade": 0, "volume": map[string]any{"quantidade": "1,5"}}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "transporte.volume.quantidade") || !strings.Contains(string(r.Body), "número inteiro") {
		t.Fatalf("recusa sem apontar o campo: %s", r.Body)
	}

	// Digitado: guardado no formato do XML, emitido e impresso.
	id, v := criar(corpo(map[string]any{"modalidade": 0, "volume": map[string]any{"quantidade": "1,00", "especie": "Caixa", "marca": "Serra", "numeracao": "1 a 3", "peso_liquido": "12,5", "peso_bruto": "13"}}))
	if v["quantidade"] != "1" || v["peso_liquido"] != "12.500" || v["peso_bruto"] != "13.000" {
		t.Fatalf("volume guardado: %v", v)
	}
	const grupo = "<vol><qVol>1</qVol><esp>Caixa</esp><marca>Serra</marca><nVol>1 a 3</nVol><pesoL>12.500</pesoL><pesoB>13.000</pesoB></vol>"
	if xml := emitir(id); !strings.Contains(xml, grupo) {
		t.Fatalf("falta o grupo vol: %s", xml)
	}
	var danfe struct{ Transporte map[string]any }
	c.do("GET", "/v1/fiscal/nfe/"+id+"/danfe", nil).JSON(&danfe)
	if danfe.Transporte["quantidade"] != "1" || danfe.Transporte["marca"] != "Serra" || danfe.Transporte["numeracao"] != "1 a 3" || danfe.Transporte["peso_bruto"] != "13.000" {
		t.Fatalf("DANFE: %v", danfe.Transporte)
	}
	pdf := c.do("GET", "/v1/fiscal/nfe/"+id+"/danfe/pdf", nil)
	expect(t, pdf, 200)

	// Os pesos que o sistema soma dos itens também vão no XML.
	b := carregarBase(t, c)
	r = c.do("POST", "/v1/produtos", produto(b, "Feijão pesado", map[string]any{"ncm": "07133399", "peso_bruto": "1,2", "peso_liquido": "1"}))
	expect(t, r, 201)
	pesado := corpo(nil)
	pesado["itens"] = []map[string]any{{"item_id": r.M()["id"], "quantidade": "3", "valor_unit": "10"}}
	id, v = criar(pesado)
	if v["peso_bruto"] != "3.600" || v["peso_liquido"] != "3.000" {
		t.Fatalf("pesos dos itens: %v", v)
	}
	if xml := emitir(id); !strings.Contains(xml, "<vol><pesoL>3.000</pesoL><pesoB>3.600</pesoB></vol>") {
		t.Fatalf("faltam os pesos no XML: %s", xml)
	}

	// Sem ocorrência de transporte não há volume.
	id, v = criar(corpo(map[string]any{"modalidade": 9, "volume": map[string]any{"quantidade": "2"}}))
	if len(v) != 0 {
		t.Fatalf("volume com frete 9: %v", v)
	}
	if xml := emitir(id); strings.Contains(xml, "<vol>") {
		t.Fatalf("vol com frete 9: %s", xml)
	}

	// Rascunho antigo com «1,5» gravado: a emissão pede a correção; a cópia sai sem o que não serve.
	id, _ = criar(corpo(map[string]any{"modalidade": 0, "volume": map[string]any{"quantidade": "2", "especie": "Fardo"}}))
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET transporte = jsonb_set(transporte, '{volume,quantidade}', '"1,5"') WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	if r.Status != 422 || !strings.Contains(string(r.Body), "número inteiro") {
		t.Fatalf("emissão com volume antigo: %d %s", r.Status, r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/duplicar", nil)
	expect(t, r, 201)
	var copia struct {
		Transporte struct{ Volume map[string]any }
	}
	r.JSON(&copia)
	if copia.Transporte.Volume["quantidade"] != nil || copia.Transporte.Volume["especie"] != "Fardo" {
		t.Fatalf("cópia: %v", copia.Transporte.Volume)
	}
}

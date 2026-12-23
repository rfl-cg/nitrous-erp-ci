package app_test

import (
	"context"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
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

// Revisão do vol-55: o que o XSD oficial recusa volta antes de reservar o envio, com a nota editável e sem nada ir à SEFAZ.
func TestVol55LeiauteAntesDeReservar(t *testing.T) {
	var lotes atomic.Int32
	var ultimo atomic.Value
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		m := reChaveNoXML.FindStringSubmatch(string(b))
		if !strings.Contains(string(b), "<enviNFe") || m == nil {
			t.Errorf("requisição inesperada: %s", b)
			return
		}
		lotes.Add(1)
		ultimo.Store(string(b))
		w.Header().Set("Content-Type", "application/soap+xml")
		fmt.Fprintf(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><retEnviNFe xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><cStat>104</cStat><xMotivo>Lote processado</xMotivo><protNFe versao="4.00"><infProt><tpAmb>2</tpAmb><cStat>100</cStat><xMotivo>Autorizado</xMotivo><chNFe>%s</chNFe><dhRecbto>%s</dhRecbto><nProt>135260000000001</nProt></infProt></protNFe></retEnviNFe></s:Body></s:Envelope>`, m[1], time.Now().Add(-5*time.Second).Format("2006-01-02T15:04:05-07:00"))
	}))
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	fab := func(sc sefaz.Config) (fiscal.Emissor, error) { // esquemas oficiais (embutidos)
		sc.Raizes = roots
		sc.URLs = map[string]string{"Autorizacao": srv.URL, "Consulta": srv.URL, "Status": srv.URL}
		return sefaz.Novo(sc)
	}
	_, c, x := cenarioEmissao(t, "Mercado Leiaute", fab, false)

	ruas := map[string]any{}
	for k, v := range destCompleto {
		ruas[k] = v
	}
	ruas["logradouro"] = "Rua D’Ouro"
	corpo := notaBody(x, "Venda de mercadoria", ruas, "1", "20,00")
	corpo["info_complementar"] = "Entrega 🚚 combinada"
	r := c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	if r.Status != 422 || !strings.Contains(string(r.Body), "informações complementares") || !strings.Contains(string(r.Body), "endereço do destinatário") {
		t.Fatalf("recusa do leiaute: %d %s", r.Status, r.Body)
	}
	n := c.do("GET", "/v1/fiscal/nfe/"+id, nil).M()
	if n["status"] != "rascunho" || n["emissao_incerta"] == true || n["editavel"] != true || lotes.Load() != 0 {
		t.Fatalf("a nota tem de continuar editável e nada ser enviado: %v lotes=%d", n, lotes.Load())
	}

	// Corrigida, com pontuação tipográfica nos volumes: vai simples no XML e no DANFE.
	corpo = notaBody(x, "Venda de mercadoria", destCompleto, "1", "20,00")
	corpo["info_complementar"] = "Entrega combinada"
	corpo["transporte"] = map[string]any{"modalidade": 0, "volume": map[string]any{"especie": "Caixa 🚚"}}
	r = c.do("PUT", "/v1/fiscal/nfe/"+id, corpo)
	if r.Status != 422 || !strings.Contains(string(r.Body), "transporte.volume.especie") {
		t.Fatalf("recusa no campo do volume: %d %s", r.Status, r.Body)
	}
	corpo["transporte"] = map[string]any{"modalidade": 0, "volume": map[string]any{"especie": "Caixa", "marca": "D’Ouro", "numeracao": "1 – 3"}}
	expect(t, c.do("PUT", "/v1/fiscal/nfe/"+id, corpo), 200)
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "autorizada" || lotes.Load() != 1 {
		t.Fatalf("emissão: %s lotes=%d", r.Body, lotes.Load())
	}
	if xml := ultimo.Load().(string); !strings.Contains(xml, "<vol><esp>Caixa</esp><marca>D&apos;Ouro</marca><nVol>1 - 3</nVol></vol>") && !strings.Contains(xml, "<vol><esp>Caixa</esp><marca>D'Ouro</marca><nVol>1 - 3</nVol></vol>") {
		t.Fatalf("volume no XML: %s", xml)
	}
	var danfe struct{ Transporte map[string]any }
	c.do("GET", "/v1/fiscal/nfe/"+id+"/danfe", nil).JSON(&danfe)
	if danfe.Transporte["marca"] != "D'Ouro" || danfe.Transporte["numeracao"] != "1 - 3" {
		t.Fatalf("DANFE: %v", danfe.Transporte)
	}
}

// Revisão do vol-55: o peso somado dos itens não vira peso digitado; mudar a quantidade recalcula, o digitado fica.
func TestVol55PesosDosItens(t *testing.T) {
	f := &sefazFalsa{}
	_, c, x := cenarioEmissao(t, "Mercado Pesos", comFalsa(f), false)
	r := c.do("POST", "/v1/produtos", produto(carregarBase(t, c), "Feijão pesado", map[string]any{"ncm": "07133399", "peso_bruto": "1,2", "peso_liquido": "1"}))
	expect(t, r, 201)
	item := r.M()["id"]
	corpo := func(qtd string, volume map[string]any) map[string]any {
		b := notaBody(x, "Venda de mercadoria", destCompleto, qtd, "20,00")
		b["itens"] = []map[string]any{{"item_id": item, "quantidade": qtd, "valor_unit": "10"}}
		if volume != nil {
			b["transporte"] = map[string]any{"modalidade": 0, "volume": volume}
		}
		return b
	}
	var id string
	gravar := func(metodo, caminho string, status int, b map[string]any) map[string]any {
		t.Helper()
		r := c.do(metodo, caminho, b)
		expect(t, r, status)
		var n struct {
			ID         string
			Transporte struct{ Volume map[string]any }
		}
		r.JSON(&n)
		id = n.ID
		return n.Transporte.Volume
	}
	quer := func(v map[string]any, liquido, bruto string, dosItens bool) {
		t.Helper()
		marca := func(s string) any {
			if dosItens {
				return s
			}
			return nil
		}
		if v["peso_liquido"] != liquido || v["peso_bruto"] != bruto || v["peso_liquido_itens"] != marca(liquido) || v["peso_bruto_itens"] != marca(bruto) {
			t.Fatalf("volume: %v (queria %s e %s, dos itens=%v)", v, liquido, bruto, dosItens)
		}
	}
	v := gravar("POST", "/v1/fiscal/nfe", 201, corpo("3", nil))
	quer(v, "3.000", "3.600", true)
	// A tela devolve o volume como recebeu (com a vírgula) e outra quantidade.
	v["peso_liquido"], v["peso_bruto"] = "3,000", "3,600"
	v = gravar("PUT", "/v1/fiscal/nfe/"+id, 200, corpo("30", v))
	quer(v, "30.000", "36.000", true)
	// Peso digitado fica, mesmo mudando a quantidade.
	v["peso_bruto"] = "50"
	v = gravar("PUT", "/v1/fiscal/nfe/"+id, 200, corpo("30", v))
	if v["peso_bruto"] != "50.000" || v["peso_bruto_itens"] != nil || v["peso_liquido_itens"] != "30.000" {
		t.Fatalf("digitado: %v", v)
	}
	v = gravar("PUT", "/v1/fiscal/nfe/"+id, 200, corpo("2", v))
	if v["peso_bruto"] != "50.000" || v["peso_liquido"] != "2.000" {
		t.Fatalf("digitado tem de ficar e o somado recalcular: %v", v)
	}
	// Apagado, volta a ser o dos itens; a cópia continua recalculando.
	delete(v, "peso_bruto")
	v = gravar("PUT", "/v1/fiscal/nfe/"+id, 200, corpo("2", v))
	quer(v, "2.000", "2.400", true)
	v = gravar("POST", "/v1/fiscal/nfe/"+id+"/duplicar", 201, nil)
	quer(v, "2.000", "2.400", true)
}

// Contingência feita antes dos volumes irem no XML: corrigir o conteúdo não acrescenta o grupo nem esbarra na trava de valores.
func TestVol55CorrecaoOfflineDeAntes(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Contingencia De Antes", nil, true)
	cfg, in := preparaNFCeBahia(t, c, x, "SIMULAR INDISPONIBILIDADE")
	sql := func(q string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	sql(`UPDATE itens SET ncm='00000000' WHERE id=$1`, x.arroz)
	expect(t, vendaNFCe(t, h, c, x, in), 201)
	var fila struct{ Items []map[string]any }
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	id := fila.Items[0]["id"].(string)
	cfg["razao_social"] = "Loja Bahia"
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil), 200)
	nota := c.do("GET", "/v1/fiscal/nfce/"+id, nil).M()

	// Como ficava gravado antes: a nota com frete e volume, o documento offline sem o grupo vol.
	sql(`UPDATE notas_fiscais SET transporte='{"modalidade":0,"volume":{"especie":"Caixa"}}', contingencia_nota=jsonb_set(contingencia_nota::jsonb,'{Transporte,ModalidadeFrete}','0') WHERE id=$1`, id)
	it := nota["itens"].([]any)[0].(map[string]any)
	ok := c.do("PUT", "/v1/fiscal/nfce/"+id, map[string]any{"natureza_id": nota["natureza_id"], "pagamentos": nota["pagamentos"], "info_complementar": nota["info_complementar"],
		"transporte": map[string]any{"modalidade": 0, "volume": map[string]any{"especie": "Caixa"}},
		"itens":      []map[string]any{{"item_id": it["item_id"], "quantidade": "1", "valor_unit": it["valor_unit"], "ncm": "10063021"}}})
	expect(t, ok, 200)
	var xml string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT xml FROM notas_fiscais WHERE id=$1`, id).Scan(&xml); err != nil || !strings.Contains(xml, "<NCM>10063021</NCM>") || strings.Contains(xml, "<vol>") {
		t.Fatalf("XML corrigido: %v\n%s", err, xml)
	}
}

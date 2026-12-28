package app_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/pdfkit/pdfkittest"
)

func TestFiscalDanfePDF(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Mercado PDF", nil, true)
	id := novaNFe(t, c, x, nil)["id"].(string)
	base := "/v1/fiscal/nfe/" + id
	emitida := c.do("POST", base+"/emitir", nil)
	expect(t, emitida, 200)
	n := emitida.M()
	nome := n["chave"].(string) + "-danfe.pdf"
	pub := "/v1/publico/notas/" + n["token"].(string) + "/danfe/pdf"

	pdf := c.do("GET", base+"/danfe/pdf", nil)
	for _, r := range []resp{pdf, h.anon().do("GET", pub, nil)} {
		expect(t, r, 200)
		if !bytes.HasPrefix(r.Body, []byte("%PDF-")) ||
			r.Header.Get("Content-Type") != "application/pdf" ||
			!strings.Contains(r.Header.Get("Content-Disposition"), nome) ||
			r.Header.Get("Cache-Control") != "private, no-store" {
			t.Fatalf("resposta PDF inválida: %v", r.Header)
		}
	}
	expect(t, h.anon().do("GET", base+"/danfe/pdf", nil), 401)
	expect(t, h.anon().do("GET", "/v1/publico/notas/token-invalido/danfe/pdf", nil), 404)
	outra, _ := h.empresa("Outra empresa PDF")
	expect(t, outra.do("GET", base+"/danfe/pdf", nil), 404)

	lote := c.do("POST", "/v1/fiscal/nfe/danfes/pdf", map[string]any{"ids": []string{id}})
	expect(t, lote, 200)
	z, err := zip.NewReader(bytes.NewReader(lote.Body), int64(len(lote.Body)))
	if err != nil {
		t.Fatal(err)
	}
	if len(z.File) != 1 || z.File[0].Name != nome {
		t.Fatalf("o ZIP deve conter o PDF selecionado: %v", z.File)
	}

	sem := c.do("POST", base+"/email", map[string]any{"para": "sem-anexos@nitrous.test", "anexar_pdf": false, "anexar_xml": false})
	expect(t, sem, 200)
	if len(sem.M()["anexos"].([]any)) != 0 {
		t.Fatal("o e-mail deveria ter saído sem anexos")
	}

	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	s := h.sessaoMCP(t, c)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "baixar_danfe_pdf", Arguments: map[string]any{"id": id, "modelo": 55}})
	if err != nil || res.IsError {
		t.Fatalf("MCP: %+v %v", res, err)
	}
	var saida struct {
		Nome string `json:"nome"`
		PDF  string `json:"pdf_base64"`
	}
	if err := json.Unmarshal([]byte(textoMCP(res)), &saida); err != nil {
		t.Fatal(err)
	}
	dados, err := base64.StdEncoding.DecodeString(saida.PDF)
	if err != nil || saida.Nome != nome || !bytes.HasPrefix(dados, []byte("%PDF-")) {
		t.Fatal("MCP deveria devolver o PDF em base64 e com o mesmo nome")
	}
}

// UX-20: sem configuração de casas decimais na empresa, o DANFE em PDF (autenticado e público) mantém o valor da NF-e
// como veio (sem arredondar para 2/3). Quando a empresa configura em Configurações › Gerais, o PDF aplica as casas
// escolhidas, enquanto o XML da NF-e mantém integralmente o formato da SEFAZ.
func TestFiscalDanfePDFCasasDecimais(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Mercado PDF Casas", nil, true)

	r := c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", destCompleto, "1.2345", "10.1234"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	base := "/v1/fiscal/nfe/" + id
	emitida := c.do("POST", base+"/emitir", nil)
	expect(t, emitida, 200)
	token := emitida.M()["token"].(string)

	xmlAntes := c.do("GET", base+"/xml", nil)
	expect(t, xmlAntes, 200)
	xmlStr := string(xmlAntes.Body)
	if !strings.Contains(xmlStr, "<qCom>1.2345</qCom>") || !strings.Contains(xmlStr, "<vUnCom>10.123400</vUnCom>") || !strings.Contains(xmlStr, "<vProd>12.50</vProd>") {
		t.Fatalf("XML deveria manter o formato SEFAZ (ponto decimal): %s", xmlStr)
	}

	lerStream := func(b []byte) string {
		t.Helper()
		pags, err := pdfkittest.Paginas(b)
		if err != nil {
			t.Fatalf("ler páginas do PDF: %v", err)
		}
		return strings.Join(pags, "")
	}

	// Sem configuração de casas decimais: DANFE autenticado e público preservam qCom/vUnCom como vieram da NF-e.
	pdfSemAuth := c.do("GET", base+"/danfe/pdf", nil)
	pdfSemPub := h.anon().do("GET", "/v1/publico/notas/"+token+"/danfe/pdf", nil)
	expect(t, pdfSemAuth, 200)
	expect(t, pdfSemPub, 200)
	if pdfkittest.Hash(pdfSemAuth.Body) != pdfkittest.Hash(pdfSemPub.Body) { // o Hash ignora só a hora da geração
		t.Fatal("DANFE PDF autenticado e público deveriam ser idênticos byte a byte")
	}
	sSem := lerStream(pdfSemAuth.Body)
	if !strings.Contains(sSem, "1,2345") || !strings.Contains(sSem, "10,1234") || !strings.Contains(sSem, "12,50") || strings.Contains(sSem, "1,235") {
		t.Fatalf("sem configuração de casas, o DANFE PDF deveria manter 1,2345 e 10,1234 (sem arredondar para 2/3)")
	}

	// Ao configurar 2 casas nas configurações gerais, o DANFE (autenticado e público) arredonda; o XML segue idêntico.
	expect(t, c.do("PUT", "/v1/configuracoes/gerais", map[string]any{
		"registros_por_pagina": 20, "bloquear_documento_repetido": true, "casas_quantidades": 2, "casas_valores": 2,
	}), 200)
	for _, respPDF := range []resp{
		c.do("GET", base+"/danfe/pdf", nil),
		h.anon().do("GET", "/v1/publico/notas/"+token+"/danfe/pdf", nil),
	} {
		expect(t, respPDF, 200)
		s2 := lerStream(respPDF.Body)
		if !strings.Contains(s2, "1,23") || !strings.Contains(s2, "10,12") || strings.Contains(s2, "1,2345") || strings.Contains(s2, "10,1234") {
			t.Fatalf("DANFE PDF com 2 casas deveria trazer 1,23 e 10,12 (sem 4 casas)")
		}
	}

	// Ao configurar 4 casas, o DANFE volta a mostrar as 4 casas configuradas.
	expect(t, c.do("PUT", "/v1/configuracoes/gerais", map[string]any{
		"registros_por_pagina": 20, "bloquear_documento_repetido": true, "casas_quantidades": 4, "casas_valores": 4,
	}), 200)
	for _, respPDF := range []resp{
		c.do("GET", base+"/danfe/pdf", nil),
		h.anon().do("GET", "/v1/publico/notas/"+token+"/danfe/pdf", nil),
	} {
		expect(t, respPDF, 200)
		s4 := lerStream(respPDF.Body)
		if !strings.Contains(s4, "1,2345") || !strings.Contains(s4, "10,1234") || !strings.Contains(s4, "12,50") {
			t.Fatalf("DANFE PDF com 4 casas deveria trazer 1,2345, 10,1234 e 12,50")
		}
	}

	xmlDepois := c.do("GET", base+"/xml", nil)
	expect(t, xmlDepois, 200)
	if !bytes.Equal(xmlAntes.Body, xmlDepois.Body) {
		t.Fatal("alterar casas decimais nas configurações não pode alterar o XML da NF-e")
	}
}

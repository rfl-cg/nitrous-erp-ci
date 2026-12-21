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

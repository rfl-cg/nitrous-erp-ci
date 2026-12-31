package app_test

import (
	"context"
	"strings"
	"testing"

	"nitrous/api/internal/platform/pdfkit/pdfkittest"
)

// GAR-01: a garantia da venda sai junto do DANFE (tela e PDF), num bloco que se declara fora do DANFE, e o XML não muda.
func TestGarantiaNoDanfeForaDoXML(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Garantia no DANFE", comFalsa(&sefazFalsa{}), false)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE itens SET garantia_meses = 12 WHERE id = $1`, x.arroz); err != nil {
		t.Fatal(err)
	}
	venda := vendaX39b(t, c, x, x.cliente, nil, false)
	r := c.do("GET", "/v1/vendas/"+venda, nil)
	expect(t, r, 200)
	ate, _ := r.M()["itens"].([]any)[0].(map[string]any)["garantia_ate"].(string)
	if ate == "" {
		t.Fatalf("a venda devia gravar a garantia: %s", r.Body)
	}

	garantias := func(caminho string) []any {
		t.Helper()
		r := c.do("GET", caminho, nil)
		expect(t, r, 200)
		g, _ := r.M()["garantia"].([]any)
		return g
	}
	impresso := func(caminho string) string {
		t.Helper()
		r := c.do("GET", caminho, nil)
		expect(t, r, 200)
		paginas, err := pdfkittest.Paginas(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(paginas, "\n")
	}

	for _, modelo := range []string{"nfe", "nfce"} {
		if modelo == "nfce" {
			venda = vendaX39b(t, c, x, x.cliente, nil, false)
		}
		r = c.do("POST", "/v1/fiscal/"+modelo+"/de-venda", map[string]any{"pedido_id": venda})
		expect(t, r, 201)
		nota := "/v1/fiscal/" + modelo + "/" + r.M()["id"].(string)
		g := garantias(nota + "/danfe")
		if len(g) != 1 || g[0].(map[string]any)["ate"] != ate || g[0].(map[string]any)["descricao"] == "" {
			t.Fatalf("garantia no DANFE da %s: %v", modelo, g)
		}
		if !strings.Contains(impresso(nota+"/danfe/pdf"), "Garantia da loja") {
			t.Fatalf("o PDF da %s devia trazer a garantia", modelo)
		}
		if modelo == "nfe" {
			if s := strings.ToLower(xmlDaNota(t, c, strings.TrimPrefix(nota, "/v1/fiscal/nfe/"))); strings.Contains(s, "garantia") {
				t.Fatalf("a garantia não pode ir ao XML: %s", s)
			}
		}
	}

	// nota sem venda não tem garantia, mesmo com o mesmo produto
	avulsa := "/v1/fiscal/nfe/" + novaNFe(t, c, x, nil)["id"].(string)
	if g := garantias(avulsa + "/danfe"); len(g) != 0 || strings.Contains(impresso(avulsa+"/danfe/pdf"), "Garantia da loja") {
		t.Fatalf("nota avulsa sem garantia: %v", g)
	}
}

package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro/cnab"
)

// FIN-03: ler a linha digitável / código de barras, guardar o código na conta a pagar.
func TestLancamentoCodigoBarras(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Barras")
	b := montarFin(t, c)

	venc := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	barras, err := cnab.CodigoBarras("341", venc, decimal.RequireFromString("1234.56"), "0000123456789012345678901")
	if err != nil {
		t.Fatal(err)
	}
	linha, _ := cnab.LinhaDigitavel(barras)

	// leitura da linha digitável (bancária)
	r := c.do("POST", "/v1/financeiro/contas-a-pagar/ler-codigo", map[string]any{"codigo": linha})
	expect(t, r, 200)
	m := r.M()
	if m["tipo"] != "banco" || m["banco"] != "341" || m["vencimento"] != "2026-12-20" || m["valor"] != "1234.56" || m["codigo_barras"] != barras {
		t.Fatalf("leitura da linha: %v", m)
	}
	// código errado: dígito alterado e tamanho errado dão 422 com o campo
	ruim := []byte(linha)
	ruim[1] = '9'
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/ler-codigo", map[string]any{"codigo": string(ruim)}), 422)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/ler-codigo", map[string]any{"codigo": "123"}), 422)

	// guarda o código (aceita a linha digitável e grava os 44 dígitos)
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"codigo_barras": linha, "vencimento": "2026-12-20", "valor": "1.234,56"}))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if r.M()["codigo_barras"] != barras {
		t.Fatalf("código guardado: %v", r.M()["codigo_barras"])
	}
	var det map[string]any
	c.do("GET", "/v1/financeiro/contas-a-pagar/"+id, nil).JSON(&det)
	if det["codigo_barras"] != barras {
		t.Fatalf("ver conta: %v", det["codigo_barras"])
	}
	// já existe conta em aberto com o mesmo código: aviso (e nada quando é a própria conta)
	r = c.do("POST", "/v1/financeiro/contas-a-pagar/ler-codigo", map[string]any{"codigo": barras})
	expect(t, r, 200)
	if ja, _ := r.M()["ja_cadastrado"].(string); !strings.Contains(ja, "Aluguel") {
		t.Fatalf("aviso de repetido: %v", r.M()["ja_cadastrado"])
	}
	r = c.do("POST", "/v1/financeiro/contas-a-pagar/ler-codigo", map[string]any{"codigo": barras, "lancamento_id": id})
	expect(t, r, 200)
	if r.M()["ja_cadastrado"] != "" {
		t.Fatalf("a própria conta não é repetida: %v", r.M()["ja_cadastrado"])
	}
	// parcelado: o código fica só na primeira parcela
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"codigo_barras": barras, "parcelamento": map[string]any{"quantidade": 2}}))
	expect(t, r, 201)
	comCodigo := 0
	grupo, _ := r.M()["parcelas_grupo"].([]any)
	if len(grupo) != 2 {
		t.Fatalf("parcelas: %v", grupo)
	}
	for _, g := range grupo {
		var p map[string]any
		c.do("GET", "/v1/financeiro/contas-a-pagar/"+g.(map[string]any)["id"].(string), nil).JSON(&p)
		if p["codigo_barras"] == barras {
			comCodigo++
		}
	}
	if comCodigo != 1 {
		t.Fatalf("o código deve ficar em uma parcela só, ficou em %d", comCodigo)
	}
	// editar sem o código limpa; com código inválido recusa
	expect(t, c.do("PUT", "/v1/financeiro/contas-a-pagar/"+id, b.pagar(map[string]any{"codigo_barras": string(ruim), "valor": "1.234,56"})), 422)
	expect(t, c.do("PUT", "/v1/financeiro/contas-a-pagar/"+id, b.pagar(map[string]any{"codigo_barras": barras, "valor": "1.234,56"})), 200)
	expect(t, c.do("PUT", "/v1/financeiro/contas-a-pagar/"+id, b.pagar(map[string]any{"valor": "1.234,56"})), 200)
	c.do("GET", "/v1/financeiro/contas-a-pagar/"+id, nil).JSON(&det)
	if det["codigo_barras"] != "" {
		t.Fatalf("editar sem o código limpa: %v", det["codigo_barras"])
	}
	// conta a receber não guarda código de barras
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"codigo_barras": barras})), 422)
	// sem código: segue como antes
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(nil))
	expect(t, r, 201)
	if r.M()["codigo_barras"] != "" {
		t.Fatalf("sem código: %v", r.M()["codigo_barras"])
	}

	// MCP (só leitura)
	s := h.sessaoMCP(t, c)
	res, _ := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "ler_codigo_barras_boleto", Arguments: map[string]any{"codigo": barras}})
	txt := textoMCP(res)
	if res.IsError || !strings.Contains(txt, `"vencimento":"2026-12-20"`) {
		t.Fatalf("ler_codigo_barras_boleto: %s", txt)
	}
}

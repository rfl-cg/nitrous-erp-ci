package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// FIN-01: recibo (pagar e receber, só lançamento quitado) e fatura (só receber) com o texto padrão das configurações.
func TestDocumentoReciboFatura(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Recibo Fatura")
	b := montarFin(t, c)
	loja := c.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	doc := func(cl *client, tipo, id, modelo string) resp {
		return cl.do("GET", "/v1/financeiro/contas-a-"+tipo+"/"+id+"/documento?modelo="+modelo, nil)
	}
	receber := novoLanc(t, c, "receber", b.receber(map[string]any{"competencia": "2026-11-05", "valor": "1.234,56"}))
	pagar := novoLanc(t, c, "pagar", b.pagar(map[string]any{"competencia": "2026-11-05"}))

	// em aberto: recibo recusado; fatura sai
	expect(t, doc(c, "receber", receber, "recibo"), 409)
	expect(t, doc(c, "pagar", pagar, "recibo"), 409)
	expect(t, doc(c, "pagar", pagar, "fatura"), 422)
	expect(t, doc(c, "receber", receber, "orcamento"), 422)
	expect(t, c.do("PUT", "/v1/financeiro/configuracoes", map[string]any{"texto_fatura": "Pague em dia."}), 200)
	r := doc(c, "receber", receber, "fatura")
	expect(t, r, 200)
	m := r.M()
	if m["modelo"] != "fatura" || m["valor_recibo"] != "1234.56" || m["texto_padrao"] != "Pague em dia." || !strings.Contains(m["valor_extenso"].(string), "mil, duzentos e trinta e quatro reais e cinquenta e seis centavos") {
		t.Fatalf("fatura: %v", m)
	}

	// baixa parcial: ainda sem recibo
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+receber+"/baixas", map[string]any{"data": "2026-12-01", "valor": "200,00"}), 200)
	expect(t, doc(c, "receber", receber, "recibo"), 409)

	// quitado: recibo com valor, forma, conta, data e quem deu a baixa
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+receber+"/baixas", map[string]any{"data": "2026-12-02"}), 200)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+pagar+"/baixas", map[string]any{"data": "2026-12-03"}), 200)
	r = doc(c, "receber", receber, "recibo")
	expect(t, r, 200)
	m = r.M()
	baixas := m["baixas"].([]any)
	if m["valor_recibo"] != "1234.56" || m["data_quitacao"] != "2026-12-02" || len(baixas) != 2 || m["texto_padrao"] != "" || m["empresa"] == "" {
		t.Fatalf("recibo: %v", m)
	}
	if b0 := baixas[0].(map[string]any); b0["forma_nome"] == "" || b0["conta_nome"] == "" || b0["ator_nome"] == "" {
		t.Fatalf("baixa sem forma, conta ou ator: %v", b0)
	}
	r = doc(c, "pagar", pagar, "recibo")
	expect(t, r, 200)
	if r.M()["valor_recibo"] != "1000.00" || r.M()["valor_extenso"] != "mil reais" {
		t.Fatalf("recibo a pagar: %v", r.M())
	}

	// estorno tira a baixa do recibo
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+pagar+"/cancelar-confirmacao", map[string]any{}), 200)
	expect(t, doc(c, "pagar", pagar, "recibo"), 409)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+pagar+"/baixas", map[string]any{"data": "2026-12-03"}), 200)

	// lados do financeiro: quem só vê "pagar" não imprime conta a receber, e vice-versa
	soPagar := usuarioComLojas(t, h, c, "Recibo Pagar", []string{"financeiro.pagar.ver"}, []string{loja})
	expect(t, doc(soPagar, "pagar", pagar, "recibo"), 200)
	expect(t, doc(soPagar, "receber", receber, "recibo"), 403)
	expect(t, h.anon().do("GET", "/v1/financeiro/contas-a-receber/"+receber+"/documento", nil), 401)

	// período fechado não bloqueia a impressão
	fecharArea(t, c, "financeiro", "2026-12-03") // cobre as baixas acima; o fechamento não aceita data futura
	expect(t, doc(c, "receber", receber, "recibo"), 200)
	expect(t, doc(c, "receber", receber, "fatura"), 200)
	fecharArea(t, c, "financeiro", "")

	// cancelado: nada para imprimir
	aberto := novoLanc(t, c, "receber", b.receber(nil))
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+aberto+"/cancelar", nil), 200)
	expect(t, doc(c, "receber", aberto, "fatura"), 409)

	// parcela cancelada não entra na fatura do parcelamento
	r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"valor": "300,00", "parcelamento": map[string]any{"quantidade": 3}}))
	expect(t, r, 201)
	grupo := r.M()["parcelas_grupo"].([]any)
	p1, p2 := r.M()["id"].(string), grupo[1].(map[string]any)["id"].(string)
	var fat map[string]any
	doc(c, "receber", p1, "fatura").JSON(&fat)
	if len(fat["parcelas_grupo"].([]any)) != 3 {
		t.Fatalf("fatura deveria trazer as 3 parcelas: %v", fat["parcelas_grupo"])
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+p2+"/cancelar", nil), 200)
	doc(c, "receber", p1, "fatura").JSON(&fat)
	for _, p := range fat["parcelas_grupo"].([]any) {
		if p.(map[string]any)["id"] == p2 {
			t.Fatalf("parcela cancelada na fatura: %v", fat["parcelas_grupo"])
		}
	}
	if len(fat["parcelas_grupo"].([]any)) != 2 {
		t.Fatalf("esperava 2 parcelas: %v", fat["parcelas_grupo"])
	}

	// outra empresa não enxerga
	outra, _ := h.empresa("Recibo Fatura B")
	expect(t, doc(outra, "receber", receber, "recibo"), 404)

	// MCP: só leitura, mesmo service
	s := h.sessaoMCP(t, c)
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "documento_recibo", Arguments: map[string]any{"tipo": "receber", "id": receber}})
	txt := textoMCP(res)
	if res.IsError || !strings.Contains(txt, "1234.56") || !strings.Contains(txt, "valor_extenso") {
		t.Fatalf("documento_recibo: %s", txt)
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "documento_recibo", Arguments: map[string]any{"tipo": "receber", "id": aberto, "modelo": "recibo"}})
	if !res.IsError {
		t.Fatal("recibo de lançamento cancelado deveria falhar")
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "documento_recibo", Arguments: map[string]any{"tipo": "receber", "id": "nao-e-uuid"}})
	if !res.IsError {
		t.Fatal("id inválido deveria falhar")
	}
}

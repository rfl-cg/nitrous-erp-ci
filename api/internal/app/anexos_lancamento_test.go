package app_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var (
	pdfAnexoLanc = []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF\n")
	pngAnexoLanc = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")
)

// GAP-01: anexos do lançamento (PDF e imagens), com lado pagar/receber, fechamento, limites, download seguro e MCP.
func TestAnexosDoLancamento(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Anexos Lancamento")
	b := montarFin(t, c)
	loja := c.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	pagar := novoLanc(t, c, "pagar", b.pagar(map[string]any{"competencia": "2026-11-05"}))
	receber := novoLanc(t, c, "receber", b.receber(map[string]any{"competencia": "2026-11-05"}))
	alvo := func(id string) string { return "/v1/anexos?entidade=lancamento&entidade_id=" + id }

	// tipos: só PDF e imagem pelos bytes, não pelo nome
	expect(t, c.upload(alvo(pagar), "comprovante.pdf", []byte("<html><script>alert(1)</script></html>")), 422)
	expect(t, c.upload(alvo(pagar), "foto.png", []byte("texto puro")), 422)
	expect(t, c.upload(alvo(pagar), "vazio.pdf", nil), 422)
	r := c.upload(alvo(pagar), "comprovante.pdf", pdfAnexoLanc)
	expect(t, r, 201)
	pdf := r.M()["id"].(string)
	r = c.upload(alvo(pagar), "foto.png", pngAnexoLanc)
	expect(t, r, 201)
	img := r.M()["id"].(string)
	// tamanho
	grande := append(append([]byte{}, pdfAnexoLanc...), bytes.Repeat([]byte("a"), 5<<20)...)
	expect(t, c.upload(alvo(pagar), "grande.pdf", grande), 422)

	var lista []map[string]any
	c.do("GET", alvo(pagar), nil).JSON(&lista)
	if len(lista) != 2 {
		t.Fatalf("lista: %v", lista)
	}
	var outra []map[string]any
	c.do("GET", alvo(receber), nil).JSON(&outra)
	if len(outra) != 0 {
		t.Fatalf("anexo vazou para outro lançamento: %v", outra)
	}

	// download autenticado: PDF e imagem abrem no navegador (como na main desde o lote 27), sempre com nosniff e CSP sandbox
	r = c.do("GET", "/v1/anexos/"+pdf, nil)
	expect(t, r, 200)
	if !strings.HasPrefix(r.Header.Get("Content-Disposition"), "inline") || r.Header.Get("X-Content-Type-Options") != "nosniff" || r.Header.Get("Content-Type") != "application/pdf" ||
		!strings.HasPrefix(r.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("pdf: %v", r.Header)
	}
	r = c.do("GET", "/v1/anexos/"+img, nil)
	expect(t, r, 200)
	if !strings.HasPrefix(r.Header.Get("Content-Disposition"), "inline") || r.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("imagem: %v", r.Header)
	}
	expect(t, h.anon().do("GET", "/v1/anexos/"+pdf, nil), 401)

	// auditoria
	var n int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entidade = 'lancamento' AND entidade_id = $1 AND acao = 'anexo_adicionado'`, pagar).Scan(&n); err != nil || n != 2 {
		t.Fatalf("auditoria de anexo: %d %v", n, err)
	}

	// limite de quantidade
	for i := 0; i < 18; i++ {
		expect(t, c.upload(alvo(pagar), "x.png", pngAnexoLanc), 201)
	}
	expect(t, c.upload(alvo(pagar), "x.png", pngAnexoLanc), 422)

	// lados: quem só tem "receber" não vê nem mexe em conta a pagar, e vice-versa
	soReceber := usuarioComLojas(t, h, c, "Anexos Receber", []string{"financeiro.receber.ver", "financeiro.receber.editar"}, []string{loja})
	soPagarVer := usuarioComLojas(t, h, c, "Anexos Pagar Ver", []string{"financeiro.pagar.ver"}, []string{loja})
	expect(t, soReceber.do("GET", alvo(pagar), nil), 403)
	expect(t, soReceber.do("GET", "/v1/anexos/"+pdf, nil), 403)
	expect(t, soReceber.upload(alvo(pagar), "a.pdf", pdfAnexoLanc), 403)
	expect(t, soReceber.do("DELETE", "/v1/anexos/"+pdf, nil), 403)
	expect(t, soReceber.do("GET", alvo(receber), nil), 200)
	r = soReceber.upload(alvo(receber), "boleto.pdf", pdfAnexoLanc)
	expect(t, r, 201)
	expect(t, soReceber.do("DELETE", "/v1/anexos/"+r.M()["id"].(string), nil), 204)
	expect(t, soPagarVer.do("GET", alvo(pagar), nil), 200)
	expect(t, soPagarVer.do("GET", "/v1/anexos/"+pdf, nil), 200)
	expect(t, soPagarVer.upload(alvo(pagar), "a.pdf", pdfAnexoLanc), 403)
	expect(t, soPagarVer.do("DELETE", "/v1/anexos/"+pdf, nil), 403)
	expect(t, soPagarVer.do("GET", alvo(receber), nil), 403)

	// período fechado: não anexa nem exclui, mas lê; a exceção libera
	fecharArea(t, c, "financeiro", "2026-11-30")
	r = c.upload(alvo(pagar), "tarde.pdf", pdfAnexoLanc)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Período fechado") {
		t.Fatalf("fechado: %s", r.Body)
	}
	expect(t, c.do("DELETE", "/v1/anexos/"+img, nil), 409)
	expect(t, c.do("GET", "/v1/anexos/"+img, nil), 200)
	expect(t, c.do("GET", alvo(pagar), nil), 200)
	expect(t, c.do("POST", "/v1/config/fechamento/excecoes", map[string]any{"area": "financeiro", "minutos": 30, "motivo": "Comprovante tardio"}), 201)
	// a primeira exclusão com exceção libera; o limite de 20 já foi atingido, então exclui antes de anexar
	expect(t, c.do("DELETE", "/v1/anexos/"+img, nil), 204)
	expect(t, c.upload(alvo(pagar), "tarde.pdf", pdfAnexoLanc), 201)
	fecharArea(t, c, "financeiro", "")

	// MCP: lista sem o conteúdo; respeita o lado
	s := h.sessaoMCP(t, c)
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_anexos_lancamento", Arguments: map[string]any{"lancamento_id": pagar}})
	txt := textoMCP(res)
	if res.IsError || !strings.Contains(txt, "comprovante.pdf") || !strings.Contains(txt, "application/pdf") {
		t.Fatalf("listar_anexos_lancamento: %s", txt)
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_anexos_lancamento", Arguments: map[string]any{"lancamento_id": "nao-e-uuid"}})
	if !res.IsError {
		t.Fatal("id inválido deveria falhar")
	}
}

func TestIsolamentoAnexosLancamento(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Anexos Lanc A")
	bc, _ := h.empresa("Anexos Lanc B")
	fa := montarFin(t, a)
	id := novoLanc(t, a, "pagar", fa.pagar(nil))
	r := a.upload("/v1/anexos?entidade=lancamento&entidade_id="+id, "nota.pdf", pdfAnexoLanc)
	expect(t, r, 201)
	aid := r.M()["id"].(string)

	expect(t, bc.do("GET", "/v1/anexos?entidade=lancamento&entidade_id="+id, nil), 404)
	expect(t, bc.upload("/v1/anexos?entidade=lancamento&entidade_id="+id, "x.pdf", pdfAnexoLanc), 404)
	expect(t, bc.do("GET", "/v1/anexos/"+aid, nil), 404)
	expect(t, bc.do("DELETE", "/v1/anexos/"+aid, nil), 404)
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM anexos`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS: sem tenant viu %d anexos (%v)", n, err)
	}
	expect(t, a.do("GET", "/v1/anexos/"+aid, nil), 200)
}

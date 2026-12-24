package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP-47: as ferramentas novas do portal do contador chamam o mesmo service das rotas /contador e valem só com os escopos que a empresa liberou.
func TestContadorMCPPacoteRegrasEValidacao(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	cen := semearPacote(t, h, "Contab MCP47")
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, cen.x.admin, "Contador MCP47", emailContador("mcp47"), todosEscopos), senhaContador, true)
	ce := abrirEmpresa(t, ct, cen.tenant)
	s, err := mcpSession(t, h, ce.token) // mcp-sessao:ok token do contador (nct_), não chave de API
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	chamar := func(nome string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		return res
	}

	// contar o pacote: o mesmo número da rota
	rota := ce.do("GET", "/v1/contador/pacotes/contagem?mes="+mesPacote, nil)
	expect(t, rota, 200)
	res := chamar("contador_contar_pacotes", map[string]any{"mes": mesPacote})
	if res.IsError {
		t.Fatalf("contador_contar_pacotes: %s", textoMCP(res))
	}
	var viaRota, viaMCP map[string]any
	_ = json.Unmarshal(rota.Body, &viaRota)
	_ = json.Unmarshal([]byte(textoMCP(res)), &viaMCP)
	delete(viaRota, "$schema")
	if len(viaMCP) == 0 || len(viaRota) != len(viaMCP) {
		t.Errorf("contagem pelo MCP %v difere da rota %v", viaMCP, viaRota)
	}

	// ver o pacote gerado
	g := ce.do("POST", "/v1/contador/pacotes", map[string]any{"mes": mesPacote})
	expect(t, g, 200)
	id := g.M()["id"].(string)
	if res = chamar("contador_ver_pacote", map[string]any{"id": id}); res.IsError || !strings.Contains(textoMCP(res), id) {
		t.Fatalf("contador_ver_pacote: %s", textoMCP(res))
	}
	if res = chamar("contador_ver_pacote", map[string]any{"id": "nao-e-uuid"}); !res.IsError {
		t.Error("id inválido devia dar erro")
	}

	// categorias e regras do bloco F (leituras)
	if res = chamar("contador_categorias_contribuicoes", map[string]any{}); res.IsError || !strings.Contains(textoMCP(res), "categorias") {
		t.Fatalf("contador_categorias_contribuicoes: %s", textoMCP(res))
	}
	if res = chamar("contador_regras_contribuicoes", map[string]any{}); res.IsError || !strings.Contains(textoMCP(res), "regras") {
		t.Fatalf("contador_regras_contribuicoes: %s", textoMCP(res))
	}

	// marcar como validado vale só para SPED: a exportação genérica responde «não encontrado», como a rota (404)
	exp := ce.do("POST", "/v1/contador/exportacoes", map[string]any{"competencia": mesPacote})
	expect(t, exp, 200)
	expID := exp.M()["id"].(string)
	expect(t, ce.do("PATCH", "/v1/contador/arquivos/"+expID+"/validacao", map[string]any{"validado": true}), 404)
	if res = chamar("contador_marcar_sped_validado", map[string]any{"id": expID, "validado": true}); !res.IsError {
		t.Error("a exportação genérica não é SPED: devia recusar, como a rota")
	}

	// o contador sem os escopos não vê o pacote nem as categorias
	outra, _ := h.empresa("Contab MCP47 B")
	ctB, _, _ := aceitarConvite(t, h, ctConvite(t, h, outra, "Contador MCP47 B", emailContador("mcp47b"), map[string]any{"escopos": []string{"contab.pendencias"}}), senhaContador, true)
	cb := abrirEmpresa(t, ctB, ctTenant(t, h, "Contab MCP47 B"))
	sb, err := mcpSession(t, h, cb.token) // mcp-sessao:ok token do contador (nct_), não chave de API
	if err != nil {
		t.Fatal(err)
	}
	defer sb.Close()
	for nome, args := range map[string]map[string]any{
		"contador_contar_pacotes":           {"mes": mesPacote},
		"contador_categorias_contribuicoes": {},
		"contador_regras_contribuicoes":     {},
	} {
		if r, err := sb.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: args}); err == nil && !r.IsError {
			t.Errorf("%s sem escopo devia recusar: %s", nome, textoMCP(r))
		}
	}
}

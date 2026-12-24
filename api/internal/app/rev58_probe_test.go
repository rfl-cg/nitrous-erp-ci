package app_test

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Sonda de revisão (não vai para o pacote): valor ilegível em cada parâmetro de texto; se a resposta é igual à sem filtro, o
// filtro foi descartado.
var rev58Ruido = regexp.MustCompile(`"(gerado_em|atualizado_em|agora|calculado_em|consultado_em|em|servidor_em|cursor|token|request_id)":"[^"]*",?`)

func rev58Norm(b []byte) string { return rev58Ruido.ReplaceAllString(string(b), "") }

var rev58Ignorar = map[string]bool{"q": true, "busca": true, "sort": true, "order": true, "ordem": true, "page": true, "per_page": true, "formato": true}

func rev58SondaHTTPAntiga(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Sonda HTTP")
	semearMassa(t, h, tenantUnico(t, h), 30, 40, 80, 120)
	spec := h.anon().do("GET", "/v1/openapi.json", nil)
	var doc struct {
		Paths map[string]map[string]struct {
			Parameters []struct {
				Name, In string
				Required bool
				Schema   map[string]any
			}
		}
	}
	if err := json.Unmarshal(spec.Body, &doc); err != nil {
		t.Fatal(err)
	}
	var caminhos []string
	for p := range doc.Paths {
		caminhos = append(caminhos, p)
	}
	sort.Strings(caminhos)
	var semBase []string
	for _, p := range caminhos {
		op, ok := doc.Paths[p]["get"]
		if !ok || strings.Contains(p, "{") || strings.HasPrefix(p, "/auth") {
			continue
		}
		path := "/v1" + strings.TrimPrefix(p, "/v1")
		if len(op.Parameters) == 0 {
			continue
		}
		base := c.do("GET", path, nil)
		for _, pr := range op.Parameters {
			if pr.In != "query" || rev58Ignorar[pr.Name] {
				continue
			}
			if tp, _ := pr.Schema["type"].(string); tp != "string" && tp != "" {
				continue
			}
			for _, ruim := range []string{"zzz-invalido"} {
				r := c.do("GET", path+"?"+pr.Name+"="+ruim, nil)
				if base.Status != 200 {
					semBase = append(semBase, p+" "+pr.Name+" base="+itoaRev(base.Status)+" ruim="+itoaRev(r.Status))
					continue
				}
				if r.Status == 200 && rev58Norm(r.Body) == rev58Norm(base.Body) {
					vazio := ""
					if len(base.Body) < 260 {
						vazio = " [base pequena]"
					}
					t.Errorf("HTTPDROP %s %s len=%d%s enum=%v format=%v", p, pr.Name, len(base.Body), vazio, pr.Schema["enum"] != nil, pr.Schema["format"])
				} else if r.Status >= 500 {
					t.Errorf("HTTP500 %s %s %d", p, pr.Name, r.Status)
				}
			}
		}
	}
	for _, s := range semBase {
		t.Log("SEMBASE " + s)
	}
}

func itoaRev(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestRev58SondaMCP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Sonda MCP")
	semearMassa(t, h, tenantUnico(t, h), 30, 40, 80, 120)
	s := h.sessaoMCP(t, c)
	var tools []*mcp.Tool
	for tool, err := range s.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		tools = append(tools, tool)
	}
	chamar := func(nome string, args map[string]any) (bool, string) {
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil {
			return false, err.Error()
		}
		if res.IsError {
			return false, textoMCP(res)
		}
		b, _ := json.Marshal(res.StructuredContent)
		return true, rev58Norm(b)
	}
	for _, tool := range tools {
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			continue
		}
		raw, _ := json.Marshal(tool.InputSchema)
		var sc struct {
			Properties map[string]map[string]any
			Required   []string
		}
		_ = json.Unmarshal(raw, &sc)
		okBase, base := chamar(tool.Name, map[string]any{})
		var nomes []string
		for n := range sc.Properties {
			nomes = append(nomes, n)
		}
		sort.Strings(nomes)
		for _, n := range nomes {
			if rev58Ignorar[n] {
				continue
			}
			tp, _ := json.Marshal(sc.Properties[n]["type"])
			if !strings.Contains(string(tp), "string") {
				continue
			}
			if !okBase {
				t.Logf("SEMBASE %s %s: %.120s", tool.Name, n, base)
				continue
			}
			ok, out := chamar(tool.Name, map[string]any{n: "zzz-invalido"})
			if ok && out == base {
				t.Errorf("MCPDROP %s %s len=%d", tool.Name, n, len(base))
			}
		}
	}
}

func TestRev58SondaOrdem(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Sonda Ordem")
	u := usuarioCom(t, h, c, "Sem Permissao", "semperm58@nitrous.test", []string{"cadastros.clientes.ver"})
	for _, p := range []string{
		"/v1/etiquetas/itens",
		"/v1/etiquetas/itens?tabela_id=abc",
		"/v1/fiscal/pacote-contador/contagem?mes=2026-01",
		"/v1/fiscal/pacote-contador/contagem?mes=2026-01&loja_ids=abc",
		"/v1/produtos?grupo_id=abc",
		"/v1/financeiro/contas-a-receber?pessoa_id=abc",
		"/v1/custos?grupo_id=abc",
		"/v1/transferencias?codigo=abc",
	} {
		r := u.do("GET", p, nil)
		t.Errorf("ORDEM %s -> %d %.160s", p, r.Status, r.Body)
	}
}

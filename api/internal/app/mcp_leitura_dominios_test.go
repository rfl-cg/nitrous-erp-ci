package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP-36: as leituras de canais de mensagem, consentimento, catálogo de eventos e gestão do grupo econômico. Cada uma devolve o que o
// HTTP devolve (é o mesmo service), recusa a chave sem a permissão e não deixa uma empresa ver a outra.

// chamarMCP chama a ferramenta e devolve a saída estruturada; erro do MCP vira error com o texto que o agente recebe.
func chamarMCP(s *mcp.ClientSession, nome string, args map[string]any) (any, error) {
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: args})
	if err != nil {
		return nil, err
	}
	if res.IsError {
		return nil, fmt.Errorf("%s: %s", nome, textoMCP(res))
	}
	return res.StructuredContent, nil
}

// normalizaJSON passa o valor por JSON para que a saída do MCP e a do HTTP tenham os mesmos tipos de Go.
func normalizaJSON(v any) any {
	b, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}

// jsonHTTP lê o GET (200) como o JSON puro, sem o $schema da Huma.
func jsonHTTP(t *testing.T, c *client, path string) any {
	t.Helper()
	r := c.do("GET", path, nil)
	expect(t, r, 200)
	var v any
	r.JSON(&v)
	if m, ok := v.(map[string]any); ok {
		delete(m, "$schema")
	}
	return v
}

// itensMCP tira a lista de {itens: [...]}, o formato das listas do HTTP na saída do MCP.
func itensMCP(t *testing.T, v any) any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("saída sem objeto: %#v", v)
	}
	return m["itens"]
}

func exigeErroDePermissao(t *testing.T, s *mcp.ClientSession, nome string, args map[string]any) {
	t.Helper()
	if got, err := chamarMCP(s, nome, args); err == nil {
		t.Fatalf("%s sem a permissão devia ser recusada, veio %v", nome, got)
	} else if !strings.Contains(err.Error(), "permissão") {
		t.Fatalf("%s: esperava erro de permissão, veio %q", nome, err)
	}
}

// Canais e consentimentos: igual ao HTTP, sem credencial na resposta, só com config.canais.ver, isolados por empresa.
func TestMensageriaMCPLeitura(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Msg MCP Leitura A")
	const segredo = "segredo-do-bot-mcp-36"
	expect(t, a.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": true, "remetente": "Loja A", "credenciais": map[string]string{"token": segredo}}), 200)
	expect(t, a.do("POST", "/v1/canais-mensagem/consentimentos", map[string]any{"canal": "whatsapp", "contato": "75999990036", "situacao": "concedido", "origem": "manual"}), 201)
	expect(t, a.do("POST", "/v1/canais-mensagem/consentimentos", map[string]any{"canal": "whatsapp", "contato": "75999990036", "situacao": "revogado", "origem": "manual"}), 201)

	leitor := h.sessaoMCPNome(t, a, "Leitura canais", "mcp:read")
	canais, err := chamarMCP(leitor, "listar_canais_mensagem", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if want := jsonHTTP(t, a, "/v1/canais-mensagem"); !reflect.DeepEqual(normalizaJSON(itensMCP(t, canais)), normalizaJSON(want)) {
		t.Fatalf("listar_canais_mensagem difere do HTTP:\nmcp:  %v\nhttp: %v", canais, want)
	}
	lista := itensMCP(t, canais).([]any)
	if len(lista) != 2 || lista[0].(map[string]any)["tem_credenciais"] != true || lista[0].(map[string]any)["ativo"] != true {
		t.Fatalf("o canal configurado devia vir ativo e com credenciais guardadas: %v", lista)
	}
	if b, _ := json.Marshal(canais); strings.Contains(string(b), segredo) {
		t.Fatalf("a credencial do provedor não pode voltar pelo MCP: %s", b)
	}
	for _, it := range lista {
		for _, k := range []string{"credenciais", "credenciais_cifradas"} {
			if _, tem := it.(map[string]any)[k]; tem {
				t.Fatalf("o campo %q não pode voltar pelo MCP: %v", k, it)
			}
		}
	}

	args := map[string]any{"canal": "whatsapp", "contato": "75999990036"}
	cons, err := chamarMCP(leitor, "listar_consentimentos_mensagem", args)
	if err != nil {
		t.Fatal(err)
	}
	if want := jsonHTTP(t, a, "/v1/canais-mensagem/consentimentos?canal=whatsapp&contato=75999990036"); !reflect.DeepEqual(normalizaJSON(itensMCP(t, cons)), normalizaJSON(want)) {
		t.Fatalf("listar_consentimentos_mensagem difere do HTTP:\nmcp:  %v\nhttp: %v", cons, want)
	}
	if h := itensMCP(t, cons).([]any); len(h) != 2 || h[0].(map[string]any)["situacao"] != "revogado" {
		t.Fatalf("o histórico devia trazer as duas linhas, a revogação primeiro: %v", h)
	}
	if _, err := chamarMCP(leitor, "listar_consentimentos_mensagem", map[string]any{"canal": "sms", "contato": "75999990036"}); err == nil {
		t.Fatal("canal inválido devia ser recusado")
	}

	// sem config.canais.ver (o escopo só de escrita não o inclui) o service recusa as duas
	escritor := h.sessaoMCPNome(t, a, "Só escrita canais", "mcp:write")
	exigeErroDePermissao(t, escritor, "listar_canais_mensagem", map[string]any{})
	exigeErroDePermissao(t, escritor, "listar_consentimentos_mensagem", args)

	// isolamento: a empresa B vê os dois canais desligados e sem credencial, e nenhum consentimento da A
	b, _ := h.empresa("Msg MCP Leitura B")
	outra := h.sessaoMCPNome(t, b, "Leitura canais B", "mcp:read")
	r, err := chamarMCP(outra, "listar_canais_mensagem", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range itensMCP(t, r).([]any) {
		if m := c.(map[string]any); m["ativo"] != false || m["tem_credenciais"] != false || m["id"] != nil {
			t.Fatalf("a empresa B enxerga o canal da A: %v", m)
		}
	}
	if r, err := chamarMCP(outra, "listar_consentimentos_mensagem", args); err != nil || len(itensMCP(t, r).([]any)) != 0 {
		t.Fatalf("a empresa B enxerga o consentimento da A: %v %v", r, err)
	}
}

// Catálogo de eventos: igual ao HTTP e só com config.eventos. O catálogo é o mesmo para toda empresa (não há dado de tenant), então o
// isolamento aqui é o de listar_eventos, já coberto em eventos_test.go.
func TestEventosMCPCatalogo(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Eventos MCP Catalogo")
	leitor := h.sessaoMCPNome(t, a, "Leitura eventos", "mcp:read")
	got, err := chamarMCP(leitor, "catalogo_eventos", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	want := jsonHTTP(t, a, "/v1/eventos/catalogo")
	if !reflect.DeepEqual(normalizaJSON(itensMCP(t, got)), normalizaJSON(want)) {
		t.Fatalf("catalogo_eventos difere do HTTP:\nmcp:  %v\nhttp: %v", got, want)
	}
	if l := itensMCP(t, got).([]any); len(l) == 0 || l[0].(map[string]any)["tipo"] == "" {
		t.Fatalf("o catálogo veio vazio: %v", l)
	}
	exigeErroDePermissao(t, h.sessaoMCPNome(t, a, "Só escrita eventos", "mcp:write"), "catalogo_eventos", map[string]any{})
}

// Gestão do grupo: o service só atende a sessão de uma pessoa administradora (principal «usuario», como o assistente do ERP), então a chave de API é recusada pelo MCP, e o HTTP do
// administrador segue funcionando. O caminho feliz fica no teste de HTTP (emp02_grupo_test.go): nem a chave nem o OAuth têm principal de pessoa.
func TestGrupoMCPGestaoRecusaChaveDeAPI(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Grupo MCP Gestao A")
	expect(t, a.do("GET", "/v1/grupo-economico", nil), 200)
	for _, escopos := range [][]string{{"mcp:read"}, {"mcp:read", "mcp:write"}} {
		s := h.sessaoMCPNome(t, a, "Chave grupo "+strings.Join(escopos, "+"), escopos...)
		if got, err := chamarMCP(s, "gestao_grupo_economico", map[string]any{}); err == nil {
			t.Fatalf("gestao_grupo_economico pela chave %v devia ser recusada, veio %v", escopos, got)
		} else if !strings.Contains(err.Error(), "chave de API") {
			t.Fatalf("esperava a recusa da chave de API, veio %q", err)
		}
	}
}

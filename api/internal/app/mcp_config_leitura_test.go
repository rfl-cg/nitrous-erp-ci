package app_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/mail/mailtest"
)

// MCP-31: consultar_fechamento_periodo e obter_config_emails, as duas leituras de configuração do agente. Chamam o mesmo service da
// rota; só a escrita (definir/abrir/revogar fechamento e salvar e-mails) fica fora do MCP.

// jsonDaFerramenta lê o texto que a ferramenta devolveu como objeto JSON.
func jsonDaFerramenta(t *testing.T, res *mcp.CallToolResult) map[string]any {
	t.Helper()
	if res.IsError {
		t.Fatalf("a ferramenta recusou: %s", textoMCP(res))
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(textoMCP(res)), &m); err != nil {
		t.Fatalf("a resposta não é JSON: %v: %s", err, textoMCP(res))
	}
	return m
}

// semPermissao confere que a chamada foi recusada por falta de permissão (erro da ferramenta ou do protocolo).
func semPermissao(t *testing.T, s *mcp.ClientSession, nome string) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: map[string]any{}})
	texto := ""
	if err != nil {
		texto = err.Error()
	} else if res.IsError {
		texto = textoMCP(res)
	} else {
		t.Fatalf("%s: a chave sem a permissão de ver deveria ser recusada, e devolveu %s", nome, textoMCP(res))
	}
	if !strings.Contains(texto, "permissão") {
		t.Fatalf("%s: esperava erro de permissão, veio %q", nome, texto)
	}
}

func chamaFerramenta(t *testing.T, s *mcp.ClientSession, nome string) *mcp.CallToolResult {
	t.Helper()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("%s: %v", nome, err)
	}
	return res
}

func TestMCPFechamentoPeriodoLeitura(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Fechamento Leitura")
	fecharArea(t, c, "financeiro", "2026-10-31")
	expect(t, c.do("POST", "/v1/config/fechamento/excecoes", map[string]any{"area": "financeiro", "minutos": 30, "motivo": "Lançar a conta de outubro"}), 201)

	// com a chave de leitura (mcp:read leva config.fechamento.ver): o mesmo corpo da rota
	leitor, _ := novoAgente(t, h, c, "Agente fechamento", "mcp:read")
	rota := c.do("GET", "/v1/config/fechamento", nil)
	expect(t, rota, 200)
	via := jsonDaFerramenta(t, chamaFerramenta(t, leitor.s, "consultar_fechamento_periodo"))
	if !reflect.DeepEqual(via, rota.M()) {
		t.Fatalf("a ferramenta deve devolver o corpo da rota\nferramenta: %v\nrota: %v", via, rota.M())
	}
	achou := false
	for _, b := range via["bloqueios"].([]any) {
		if m := b.(map[string]any); m["area"] == "financeiro" {
			achou = m["bloqueado_ate"] == "2026-10-31"
		}
	}
	exc, _ := via["excecoes"].([]any)
	if !achou || len(exc) != 1 || exc[0].(map[string]any)["ativa"] != true {
		t.Fatalf("esperava o bloqueio do financeiro e a exceção ativa: %v", via)
	}

	// a chave só de escrita (mcp:write não leva config.fechamento.ver) é recusada pelo service
	escritor, _ := novoAgente(t, h, c, "Agente só escrita", "mcp:write")
	semPermissao(t, escritor.s, "consultar_fechamento_periodo")
}

func TestMCPConfigEmailsLeituraSemSenha(t *testing.T) {
	h := setup(t)
	srv := servidorFalso(t, mailtest.Opcoes{STARTTLS: true, ExigeAuth: "loja:" + senhaSMTP})
	h.app.EmailConfig.Raizes = srv.Raizes
	c, _ := h.empresa("MCP Config Emails")

	// sem configuração: o padrão do sistema, igual ao da rota
	leitor, _ := novoAgente(t, h, c, "Agente e-mails", "mcp:read")
	padrao := c.do("GET", "/v1/config/emails", nil)
	expect(t, padrao, 200)
	if via := jsonDaFerramenta(t, chamaFerramenta(t, leitor.s, "obter_config_emails")); !reflect.DeepEqual(via, padrao.M()) {
		t.Fatalf("padrão: ferramenta %v, rota %v", via, padrao.M())
	}

	// CON-09: por onde os e-mails saem, o mesmo corpo da rota
	transporte := c.do("GET", "/v1/config/emails/transporte", nil)
	expect(t, transporte, 200)
	if via := jsonDaFerramenta(t, chamaFerramenta(t, leitor.s, "obter_transporte_emails")); !reflect.DeepEqual(via, transporte.M()) {
		t.Fatalf("transporte: ferramenta %v, rota %v", via, transporte.M())
	}

	// com SMTP próprio e senha guardada: o mesmo corpo da rota, sem a senha
	expect(t, c.do("PUT", "/v1/config/emails", formularioSMTP(srv, nil)), 200)
	rota := c.do("GET", "/v1/config/emails", nil)
	expect(t, rota, 200)
	res := chamaFerramenta(t, leitor.s, "obter_config_emails")
	via := jsonDaFerramenta(t, res)
	if !reflect.DeepEqual(via, rota.M()) {
		t.Fatalf("a ferramenta deve devolver o corpo da rota\nferramenta: %v\nrota: %v", via, rota.M())
	}
	if via["modo"] != "proprio" || via["tem_senha"] != true || via["host"] != srv.Host {
		t.Fatalf("configuração: %v", via)
	}
	if _, tem := via["senha"]; tem {
		t.Fatalf("a resposta não pode ter o campo senha: %v", via)
	}
	tudo := textoMCP(res)
	if b, err := json.Marshal(res.StructuredContent); err == nil {
		tudo += string(b)
	}
	if strings.Contains(tudo, senhaSMTP) || strings.Contains(tudo, `"senha"`) {
		t.Fatalf("a resposta da ferramenta vazou a senha: %s", tudo)
	}

	// só escrita (sem config.email.ver) é recusada
	escritor, _ := novoAgente(t, h, c, "Agente só escrita", "mcp:write")
	semPermissao(t, escritor.s, "obter_config_emails")
	semPermissao(t, escritor.s, "obter_transporte_emails")
}

// As escritas não têm ferramenta (ficam com a pessoa logada) e a chave de leitura não ganha as permissões de gravar por HTTP.
func TestMCPConfigLeituraNaoGrava(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Config Sem Escrita")
	leitor, _ := novoAgente(t, h, c, "Agente leitura", "mcp:read", "mcp:write")
	tools, err := leitor.s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools.Tools {
		switch tl.Name {
		case "definir_fechamento_periodo", "abrir_excecao_fechamento", "revogar_excecao_fechamento", "salvar_config_emails", "testar_config_emails":
			t.Fatalf("%s não deveria ser ferramenta MCP", tl.Name)
		}
	}
	r := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Chave HTTP", "escopos": []string{"mcp:read", "mcp:write"}})
	expect(t, r, 201)
	chave := &client{h: h, token: r.M()["chave"].(string)}
	// /v1 só aceita sessão de pessoa (a chave de API vale no MCP): 401; se um dia aceitar a chave, a permissão de gravar falta: 403
	for _, rq := range []resp{
		chave.do("PUT", "/v1/config/fechamento", map[string]any{"area": "vendas", "bloqueado_ate": "2026-10-31"}),
		chave.do("PUT", "/v1/config/emails", map[string]any{"modo": "sistema"}),
	} {
		if rq.Status != 401 && rq.Status != 403 {
			t.Fatalf("a chave de leitura não pode gravar a configuração: %d %s", rq.Status, rq.Body)
		}
	}
}

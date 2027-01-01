package app_test

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// REG-06A: cada gravação que passou a ir para o histórico, com quem fez, o canal e o código da operação; recusa não grava linha.

type linhaReg06 struct{ ator, canal, operacao, dados string }

func linhasReg06(t *testing.T, h *harness, tenant uuid.UUID, entidade, acao string) []linhaReg06 {
	t.Helper()
	rows, err := h.db.Sys.Query(context.Background(), `SELECT ator_tipo, canal, coalesce(operacao_id,''), coalesce(dados::text,'') FROM audit_log
		WHERE tenant_id = $1 AND entidade = $2 AND acao = $3 ORDER BY created_at, id`, tenant, entidade, acao)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []linhaReg06
	for rows.Next() {
		var l linhaReg06
		if err := rows.Scan(&l.ator, &l.canal, &l.operacao, &l.dados); err != nil {
			t.Fatal(err)
		}
		out = append(out, l)
	}
	return out
}

// umaReg06 confere que há exatamente `n` linhas e que a última é a de quem e por onde se esperava, com código de operação.
func umaReg06(t *testing.T, h *harness, tenant uuid.UUID, entidade, acao string, n int, ator, canal string) linhaReg06 {
	t.Helper()
	l := linhasReg06(t, h, tenant, entidade, acao)
	if len(l) != n {
		t.Fatalf("%s/%s: %d linhas, queria %d: %+v", entidade, acao, len(l), n, l)
	}
	u := l[n-1]
	if u.ator != ator || u.canal != canal || u.operacao == "" {
		t.Fatalf("%s/%s: %+v, queria ator %q, canal %q e código da operação", entidade, acao, u, ator, canal)
	}
	return u
}

func TestReg06aLojaEChave(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Registro Lojas")
	tenant := tenantDe(t, h, email)
	loja := lojaDe(t, c)

	atual := map[string]any{}
	for _, l := range c.do("GET", "/v1/lojas/gestao", nil).M()["items"].([]any) {
		if m := l.(map[string]any); m["id"] == loja {
			atual = m
		}
	}
	corpo := map[string]any{"nome": "Loja do centro", "versao": atual["atualizado_em"]}
	expect(t, c.do("PUT", "/v1/lojas/"+loja, corpo), 200)
	if l := umaReg06(t, h, tenant, "loja", "atualizada", 1, "usuario", "api"); !strings.Contains(l.dados, `"nome"`) || strings.Contains(l.dados, "centro") {
		t.Fatalf("o histórico leva os nomes dos campos, não os valores: %s", l.dados)
	}
	expect(t, c.do("PUT", "/v1/lojas/"+loja, corpo), 409) // versão antiga
	umaReg06(t, h, tenant, "loja", "atualizada", 1, "usuario", "api")

	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	umaReg06(t, h, tenant, "chave", "criada", 1, "usuario", "api")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "atualizar_loja", Arguments: map[string]any{"id": loja, "nome": "Loja do bairro"}})
	if err != nil || res.IsError {
		t.Fatalf("atualizar_loja: %v %s", err, textoMCP(res))
	}
	umaReg06(t, h, tenant, "loja", "atualizada", 2, "chave_api", "mcp")

	_, id := h.chaveMCP(t, c, "Chave a revogar", "mcp:read")
	expect(t, c.do("DELETE", "/v1/chaves-api/"+id, nil), 204)
	umaReg06(t, h, tenant, "chave", "revogada", 1, "usuario", "api")
	expect(t, c.do("DELETE", "/v1/chaves-api/"+id, nil), 404)
	umaReg06(t, h, tenant, "chave", "revogada", 1, "usuario", "api")
}

func TestReg06aAplicativoConectado(t *testing.T) {
	h := setup(t)
	c, email := oauthEmpresa(h, "Registro OAuth")
	tenant := tenantDe(t, h, email)
	p := oauthPedido(t, c)
	revogar := func(refresh string) {
		expect(t, oauthForm(c, "/oauth/revoke", url.Values{"client_id": {p["client_id"].(string)}, "token": {refresh}}), 200)
	}

	tk := oauthAccess(t, c, p)
	revogar(tk["refresh_token"].(string))
	umaReg06(t, h, tenant, "oauth_conexao", "revogada", 1, "oauth", "mcp")
	revogar(tk["refresh_token"].(string)) // já revogada: nada muda e nada é registrado
	umaReg06(t, h, tenant, "oauth_conexao", "revogada", 1, "oauth", "mcp")

	tk = oauthAccess(t, c, p)
	v := oauthRefresh(p, tk["refresh_token"].(string), "")
	expect(t, oauthForm(c, "/oauth/token", v), 200)
	expect(t, oauthForm(c, "/oauth/token", v), 400)
	umaReg06(t, h, tenant, "oauth_conexao", "revogada_por_reuso", 1, "oauth", "mcp")
}

func TestReg06aTrocaDeEmail(t *testing.T) {
	h := setup(t)
	admin, email := empresaE11(h, "Registro E-mail")
	h.app.IAM.ConfigurarConfirmacao(h.app.Mail, h.srv.URL)
	tenant := tenantDe(t, h, email)

	codigo, _ := mensagemE11(t, h, email)
	expect(t, confirmarE11(admin, codigo), 200)
	umaReg06(t, h, tenant, "usuario", "email_confirmado", 1, "usuario", "api")

	lista := admin.do("GET", "/v1/funcionarios", nil)
	expect(t, lista, 200)
	caminho := "/v1/funcionarios/" + lista.M()["items"].([]any)[0].(map[string]any)["id"].(string)
	ficha := admin.do("GET", caminho, nil).M()
	for _, campo := range []string{"id", "codigo", "foto_id", "codigo_gerente_definido", "criado_em", "atualizado_em", "proprio"} {
		delete(ficha, campo)
	}
	const novo = "registro.novo@nitrous.test"
	ficha["email"], ficha["senha_atual"] = novo, senhaE11
	expect(t, admin.do("PUT", caminho, ficha), 200)
	umaReg06(t, h, tenant, "usuario", "email_troca_solicitada", 1, "usuario", "api")
	expect(t, admin.do("POST", caminho+"/email/cancelar", nil), 204)
	umaReg06(t, h, tenant, "usuario", "email_troca_cancelada", 1, "usuario", "api")
	var comEmail int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade = 'usuario' AND dados::text LIKE '%@%'`, tenant).Scan(&comEmail); err != nil || comEmail != 0 {
		t.Fatalf("o histórico não leva endereços: %d %v", comEmail, err)
	}
}

func TestReg06aRascunhoTrilhaEChamado(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Registro Seguranca")
	tenant := tenantDe(t, h, email)

	g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Conferência", "permissoes": []string{}})
	expect(t, g, 201)
	expect(t, c.do("PUT", "/v1/acesso/politica/rascunho", rascunho24(g.M()["id"].(string), "Conferência de caixa", []string{})), 200)
	umaReg06(t, h, tenant, "politica", "rascunho_salvo", 1, "usuario", "api")
	expect(t, c.do("DELETE", "/v1/acesso/politica/rascunho", nil), 204)
	expect(t, c.do("DELETE", "/v1/acesso/politica/rascunho", nil), 204) // sem rascunho: nada a registrar
	umaReg06(t, h, tenant, "politica", "rascunho_descartado", 1, "usuario", "api")

	expect(t, c.do("PUT", "/v1/acesso/auditoria/config", map[string]any{"retencao_meses": 3}), 422)
	if n := len(linhasReg06(t, h, tenant, "trilha_acesso", "retencao_alterada")); n != 0 {
		t.Fatalf("recusa gravou %d linhas", n)
	}
	expect(t, c.do("PUT", "/v1/acesso/auditoria/config", map[string]any{"retencao_meses": 24}), 200)
	umaReg06(t, h, tenant, "trilha_acesso", "retencao_alterada", 1, "usuario", "api")

	const texto = "Preciso de ajuda com o caixa do dia"
	expect(t, c.do("POST", "/v1/suporte/chamados", map[string]any{"mensagem": texto}), 201)
	if l := umaReg06(t, h, tenant, "chamado_suporte", "aberto", 1, "usuario", "api"); strings.Contains(l.dados, "ajuda") {
		t.Fatalf("o texto do relato não vai para o histórico: %s", l.dados)
	}
}

package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/config"
)

// PERM-30b: a chave usada de um IP fora da lista deixa chave.ip_negado, uma vez por chave e rede por hora, sem o segredo e com a rede mascarada.
func TestAcessoPERM30bAuditoriaDoIPNegado(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.TrustedProxies = "127.0.0.1/32" }) // a segunda rede vem do X-Forwarded-For
	ctx := context.Background()
	c, _ := h.empresa("Perm30b IP")
	r := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Fora", "escopos": []string{"mcp:read"}, "ips": []string{"10.9.9.9"}})
	expect(t, r, 201)
	chave, id := r.M()["chave"].(string), r.M()["id"].(string)

	linhas := func() (n int, texto string) {
		t.Helper()
		if err := h.db.Sys.QueryRow(ctx, `SELECT count(*), coalesce(string_agg(coalesce(dados::text,'') || ' ' || coalesce(ip::text,'') || ' ' || ator_nome || ' ' || ator_tipo, ' | '), '')
			FROM audit_log WHERE entidade = 'chave' AND acao = 'ip_negado' AND entidade_id = $1`, uuid.MustParse(id)).Scan(&n, &texto); err != nil {
			t.Fatal(err)
		}
		return
	}
	for range 4 {
		if _, err := mcpSession(t, h, chave); err == nil { // mcp-sessao:ok chave presa a outro IP: a conexão tem de ser recusada
			t.Fatal("a chave restrita a outro IP deveria ser recusada")
		}
	}
	n, texto := linhas()
	if n != 1 {
		t.Fatalf("uma linha por chave e rede por hora, veio %d: %s", n, texto)
	}
	if !strings.Contains(texto, `"rede": "127.0.*.*"`) || strings.Contains(texto, "127.0.0.1") || strings.Contains(texto, chave) ||
		strings.Contains(texto, chave[strings.LastIndex(chave, "_")+1:]) || !strings.Contains(texto, "Chave de API: Fora chave_api") ||
		!strings.Contains(texto, `"motivo": "lista de IPs da chave"`) {
		t.Fatalf("linha com rede mascarada, sem IP nem segredo: %s", texto)
	}

	// outra rede é outra linha; a chave com o segredo errado não é «ip negado»
	requisicaoJSON(t, h, "POST", "/mcp", `{}`, map[string]string{"Authorization": "Bearer " + chave, "X-Forwarded-For": "203.0.113.7", "Accept": "application/json, text/event-stream"})
	requisicaoJSON(t, h, "POST", "/mcp", `{}`, map[string]string{"Authorization": "Bearer " + chave[:len(chave)-4] + "zzzz", "X-Forwarded-For": "198.51.100.7", "Accept": "application/json, text/event-stream"})
	if n, texto = linhas(); n != 2 || !strings.Contains(texto, "203.0.*.*") || strings.Contains(texto, "198.51.*") {
		t.Fatalf("esperava a segunda rede e nada do segredo errado: %d %s", n, texto)
	}

	// a lista da chave permite, mas a da pessoa que a criou não: o motivo diz qual das duas recusou
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	loja := c.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"]
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Restrito", "email": "perm30b.restrito@nitrous.test", "ips": []string{"192.0.2.0/24"},
		"lojas": []any{loja}, "acesso": map[string]any{"permitir": true, "grupo_id": grupos[0]["id"], "senha": "senha-forte-123"}}), 201)
	r = c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Da pessoa", "escopos": []string{"mcp:read"}})
	expect(t, r, 201)
	chave, id = r.M()["chave"].(string), r.M()["id"].(string)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE api_keys SET created_by = (SELECT id FROM users WHERE email = 'perm30b.restrito@nitrous.test') WHERE id = $1`, uuid.MustParse(id)); err != nil {
		t.Fatal(err)
	}
	expect(t, requisicaoJSON(t, h, "POST", "/mcp", `{}`, map[string]string{"Authorization": "Bearer " + chave, "X-Forwarded-For": "203.0.113.7", "Accept": "application/json, text/event-stream"}), 403)
	if n, texto = linhas(); n != 1 || !strings.Contains(texto, `"motivo": "lista de IPs da pessoa que criou a chave"`) || !strings.Contains(texto, "203.0.*.*") {
		t.Fatalf("esperava a recusa pela lista da pessoa: %d %s", n, texto)
	}
}

// PERM-30b: o pedido do MCP que falha porque o documento precisa de aprovação aponta o pedido de aprovação aberto dele; sem pedido aberto,
// não aponta nada.
func TestAcessoPERM30bPedidoFalhouApontaAAprovacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Perm30b Alcada")
	fin := montarFin(t, c)
	definirAlcada(t, c, "pagamento", "100,00", true, nil)
	aprov, _ := usuarioNoGrupo(t, h, c, "Aprovador30b", []string{"mcp.aprovar", "mcp.aprovacoes.ver", "financeiro.baixar", "financeiro.pagar.ver"})
	regrasMCP(t, c, true, map[string]string{"financeiro": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente30b")
	conta := func(desc string) string {
		r := c.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(map[string]any{"descricao": desc, "valor": "500,00"}))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	falhar := func(lid string) map[string]any {
		t.Helper()
		id := pendenteDe(t, ag.chama("baixar_lancamento", map[string]any{"tipo": "pagar", "id": lid, "campos": map[string]any{}}))
		r := aprov.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{})
		expect(t, r, 200)
		if r.M()["estado"] != "falhou" || !strings.Contains(r.M()["erro_execucao"].(string), "alçada") {
			t.Fatalf("a baixa acima da alçada deveria falhar: %s", r.Body)
		}
		return r.M()
	}

	sem := falhar(conta("Sem pedido"))
	if sem["aprovacao_id"] != nil || sem["aprovacao_caminho"] != nil {
		t.Fatalf("sem aprovação aberta não há o que apontar: %v", sem)
	}
	lid := conta("Com pedido")
	aberta := solicitar(t, c, "pagamento", lid)
	com := falhar(lid)
	if com["aprovacao_id"] != aberta || com["aprovacao_caminho"] != "/financeiro/contas-a-pagar/"+lid {
		t.Fatalf("o pedido falhou deveria apontar a aprovação %s: %v", aberta, com)
	}
	// o agente lê o mesmo pelo MCP
	m, ok := ag.chama("consultar_pedido_aprovacao", map[string]any{"id": com["id"]}).StructuredContent.(map[string]any)
	if !ok || m["aprovacao_id"] != aberta {
		t.Fatalf("consultar_pedido_aprovacao deveria trazer aprovacao_id: %v", m)
	}
}

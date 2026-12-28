package app_test

import (
	"fmt"
	"strings"
	"testing"
)

// SEG-30: a chave de API (MCP) vale o grupo de quem a criou também ao trocar a situação de um lançamento e de uma compra, como
// já valia na venda (SEG-20). A sessão de uma pessoa do grupo bloqueado segue recebendo o mesmo 403 e a mesma frase.
// (A venda segue coberta por TestChaveAPIValeGrupoBloqueadoDoCriador.)

func TestChaveAPIGrupoBloqueadoNoLancamento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Seg30 Lancamento")
	b := montarFin(t, c)
	perms := []string{"financeiro.pagar.ver", "financeiro.pagar.editar", "config.chaves_api"}
	bloqueado, _ := usuarioNoGrupo(t, h, c, "Financeiro bloqueado", perms)
	liberado, _ := usuarioNoGrupo(t, h, c, "Financeiro liberado", perms)
	grupo := grupoID(t, c, "Financeiro bloqueado")
	regrasMCP(t, c, false, map[string]string{"financeiro": "liberar"})

	var pendente string
	for _, s := range lista(t, c, "/v1/financeiro/situacoes") {
		if s["quitado"] != true {
			pendente = s["id"].(string)
		}
	}
	r := c.do("POST", "/v1/financeiro/situacoes", map[string]any{"nome": "Conferência", "cor": "azul", "grupos_bloqueados": []any{grupo}})
	expect(t, r, 201)
	conferencia := r.M()["id"].(string)
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"situacao_id": conferencia}))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	const frase = "Seu grupo não pode alterar lançamentos em Conferência."
	situacaoAtual := func() string {
		return c.do("GET", "/v1/financeiro/contas-a-pagar/"+id, nil).M()["situacao_id"].(string)
	}

	// ajustar devolve o resultado estruturado: a recusa vem por linha, com IsError falso
	ajustar := func(a *agenteMCP) map[string]any {
		t.Helper()
		res := a.chama("ajustar_lancamentos_em_massa", map[string]any{"tipo": "pagar", "campos": map[string]any{"ids": []string{id}, "situacao_id": pendente}})
		m, ok := res.StructuredContent.(map[string]any)
		if res.IsError || !ok {
			t.Fatalf("ajustar_lancamentos_em_massa: %+v %s", res, textoMCP(res))
		}
		return m
	}
	linha := func(m map[string]any) map[string]any {
		t.Helper()
		itens, _ := m["itens"].([]any)
		if len(itens) != 1 {
			t.Fatalf("esperava 1 linha: %v", m)
		}
		return itens[0].(map[string]any)
	}
	// a chave de quem é do grupo bloqueado não tira o lançamento da situação (antes passava: UserID vazio)
	kb, _ := novoAgente(t, h, bloqueado, "Agente fin bloqueado", "mcp:write")
	m := ajustar(kb)
	if l := linha(m); m["recusados"] != float64(1) || m["atualizados"] != float64(0) || l["ok"] != false || !strings.Contains(fmt.Sprint(l["erro"]), frase) || situacaoAtual() != conferencia {
		t.Fatalf("a chave do grupo bloqueado não troca a situação do lançamento: %v", m)
	}
	// a sessão da mesma pessoa: o mesmo 403 e a mesma frase de sempre
	r = bloqueado.do("PUT", "/v1/financeiro/contas-a-pagar/"+id, b.pagar(map[string]any{"situacao_id": pendente}))
	expect(t, r, 403)
	if !strings.Contains(string(r.Body), frase) || situacaoAtual() != conferencia {
		t.Fatalf("sessão do grupo bloqueado: %s", r.Body)
	}
	// a chave de quem é de outro grupo troca
	kl, _ := novoAgente(t, h, liberado, "Agente fin liberado", "mcp:write")
	m = ajustar(kl)
	if l := linha(m); m["atualizados"] != float64(1) || m["recusados"] != float64(0) || l["ok"] != true || situacaoAtual() != pendente {
		t.Fatalf("a chave do grupo liberado troca a situação: %v", m)
	}
}

func TestChaveAPIGrupoBloqueadoNaCompra(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Seg30 Compra")
	c := x.c
	perms := []string{"estoque.compras.ver", "estoque.compras.editar", "config.chaves_api"}
	bloqueado, _ := usuarioNoGrupo(t, h, c, "Compras bloqueado", perms)
	liberado, _ := usuarioNoGrupo(t, h, c, "Compras liberado", perms)
	grupo := grupoID(t, c, "Compras bloqueado")
	regrasMCP(t, c, false, map[string]string{"vendas_compras": "liberar"})

	r := c.do("POST", "/v1/situacoes-compra", map[string]any{"nome": "Conferida", "cor": "azul", "lancamento": "nao", "permite_edicao": true, "grupos_bloqueados": []any{grupo}})
	expect(t, r, 201)
	conferida := r.M()["id"].(string)
	id := x.comprar(t, conferida)
	const frase = "Seu grupo não pode alterar a situação de compras em Conferida."
	situacaoAtual := func() string {
		return c.do("GET", "/v1/compras-produtos/"+id, nil).M()["situacao"].(map[string]any)["id"].(string)
	}

	trocar := func(a *agenteMCP) (string, bool) {
		t.Helper()
		res := a.chama("trocar_situacao_compra", map[string]any{"id": id, "situacao_id": x.emAberto})
		return textoMCP(res), res.IsError
	}
	kb, _ := novoAgente(t, h, bloqueado, "Agente compra bloqueado", "mcp:write")
	if txt, erro := trocar(kb); !erro || !strings.Contains(txt, frase) || situacaoAtual() != conferida {
		t.Fatalf("a chave do grupo bloqueado não troca a situação da compra: %s", txt)
	}
	r = bloqueado.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": x.emAberto})
	expect(t, r, 403)
	if !strings.Contains(string(r.Body), frase) || situacaoAtual() != conferida {
		t.Fatalf("sessão do grupo bloqueado: %s", r.Body)
	}
	kl, _ := novoAgente(t, h, liberado, "Agente compra liberado", "mcp:write")
	if txt, erro := trocar(kl); erro || situacaoAtual() != x.emAberto {
		t.Fatalf("a chave do grupo liberado troca a situação da compra: %s", txt)
	}
}

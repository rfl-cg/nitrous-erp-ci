package app_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// FIN-08: orçamento de despesas. Fixture: Aluguel (1.1.1) com orçado de R$ 1.500,00 em novembro de 2026; os lançamentos do
// finBase têm competência 2026-11-01 e valor de R$ 1.000,00.
func meses12(nov int64) []int64 {
	m := make([]int64, 12)
	m[10] = nov
	return m
}

func salvarOrcamento(t *testing.T, c *client, corpo map[string]any, status int) map[string]any {
	t.Helper()
	r := c.do("PUT", "/v1/financeiro/orcamento-despesas", corpo)
	expect(t, r, status)
	return r.M()
}

func orcamentoGeral(b finBase, acao string, nov int64) map[string]any {
	return map[string]any{"ano": 2026, "categoria_id": b.despesa, "acao": acao, "meses_centavos": meses12(nov)}
}

func verificar(t *testing.T, c *client, categoria, valor string) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/financeiro/orcamento-despesas/verificar?categoria_id="+categoria+"&competencia=2026-11-15&valor="+valor, nil)
	expect(t, r, 200)
	return r.M()
}

func codigoErro(r resp) string {
	s, _ := r.M()["type"].(string)
	return strings.TrimPrefix(s, "/problemas/")
}

func TestOrcamentoDespesasAvisaEParaComExcecao(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Fin Orcamento")
	b := montarFin(t, c)

	// sem orçamento cadastrado, lançar continua igual (regra 11)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(nil)), 201)
	if v := verificar(t, c, b.despesa, "5.000,00"); len(v["avisos"].([]any)) != 0 || v["bloqueia"] != false {
		t.Fatalf("sem orçamento não há aviso: %v", v)
	}

	// orçado de R$ 1.500,00 em novembro, avisando; já gasto R$ 1.000,00
	o := salvarOrcamento(t, c, orcamentoGeral(b, "avisar", 150000), 200)
	if o["realizado_centavos"].([]any)[10].(float64) != 100000 || o["meses_centavos"].([]any)[10].(float64) != 150000 {
		t.Fatalf("orçado e realizado de novembro: %v", o)
	}
	if v := verificar(t, c, b.despesa, "400,00"); len(v["avisos"].([]any)) != 0 {
		t.Fatalf("1.400 de 1.500 não estoura: %v", v)
	}
	v := verificar(t, c, b.despesa, "600,00")
	avisos := v["avisos"].([]any)
	if len(avisos) != 1 || v["bloqueia"] != false || !strings.Contains(avisos[0].(map[string]any)["mensagem"].(string), "já gasto R$ 1.000,00 de R$ 1.500,00") {
		t.Fatalf("faixa «já gasto X de Y»: %v", v)
	}
	// avisar deixa salvar
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"valor": "600,00"})), 201)

	// categoria sem orçamento não bloqueia
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"plano_conta_id": b.despesa2, "valor": "99.000,00"})), 201)

	// edição concorrente: a versão antiga é recusada
	velha := o["atualizado_em"].(string)
	o2 := salvarOrcamento(t, c, map[string]any{"ano": 2026, "categoria_id": b.despesa, "acao": "parar", "meses_centavos": meses12(150000), "versao": velha}, 200)
	r := c.do("PUT", "/v1/financeiro/orcamento-despesas", map[string]any{"ano": 2026, "categoria_id": b.despesa, "acao": "avisar", "meses_centavos": meses12(150000), "versao": velha})
	expect(t, r, 409)
	if o2["id"] != o["id"] {
		t.Fatalf("o mesmo orçamento (ano, loja e categoria) é substituído: %v %v", o["id"], o2["id"])
	}

	// parar impede: o administrador tem a exceção, mas precisa do motivo
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"valor": "100,00"}))
	expect(t, r, 409)
	if codigoErro(r) != "orcamento_motivo_obrigatorio" {
		t.Fatalf("com a permissão, pede o motivo: %s", r.Body)
	}
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"valor": "100,00", "orcamento_motivo": "Conserto urgente do telhado"}))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE entidade = 'lancamento' AND acao = 'orcamento_excecao' AND entidade_id = $1 AND dados->>'motivo' = 'Conserto urgente do telhado'`, id); n != 1 {
		t.Fatalf("a exceção com o motivo fica na auditoria do lançamento: %d", n)
	}

	// quem não tem a permissão de exceção não passa, nem com motivo
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	matriz := me["loja_atual"].(map[string]any)["id"].(string)
	comprador := usuarioComLojas(t, h, c, "Compras Orcamento", []string{"financeiro.pagar.ver", "financeiro.pagar.criar", "financeiro.pagar.editar", "financeiro.auxiliares.ver"}, []string{matriz})
	r = comprador.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"valor": "100,00", "orcamento_motivo": "Tentativa"}))
	expect(t, r, 409)
	if codigoErro(r) != "orcamento_estourado" {
		t.Fatalf("sem a permissão, o orçamento em «parar» impede: %s", r.Body)
	}
	_ = email

	// editar para baixo, sem piorar, não é barrado mesmo com o mês estourado
	r = c.do("PUT", "/v1/financeiro/contas-a-pagar/"+id, b.pagar(map[string]any{"valor": "50,00", "descricao": "Telhado menor"}))
	expect(t, r, 200)
	// editar para cima volta a conferir
	r = c.do("PUT", "/v1/financeiro/contas-a-pagar/"+id, b.pagar(map[string]any{"valor": "400,00"}))
	expect(t, r, 409)
}

func TestOrcamentoDespesasNaoContaCanceladoNemOutraLoja(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Fin Orcamento Loja")
	b := montarFin(t, c)
	tid := tenantDe(t, h, email)
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Orçamento"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)

	a := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"descricao": "Na matriz", "valor": "300,00"}))
	expect(t, a, 201)
	f := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"descricao": "Na filial", "valor": "200,00"}))
	expect(t, f, 201)
	x := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"descricao": "Cancelada", "valor": "900,00"}))
	expect(t, x, 201)
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `UPDATE lancamentos SET loja_id = $1 WHERE id = $2`, filial, f.M()["id"]); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE lancamentos SET cancelado_em = now() WHERE id = $1`, x.M()["id"]); err != nil {
		t.Fatal(err)
	}
	_ = tid

	salvarOrcamento(t, c, orcamentoGeral(b, "avisar", 100000), 200)
	lojaOrc := orcamentoGeral(b, "avisar", 100000)
	lojaOrc["loja_id"] = filial
	salvarOrcamento(t, c, lojaOrc, 200)

	var lista struct {
		Itens []struct {
			LojaID    *string `json:"loja_id"`
			Realizado []int64 `json:"realizado_centavos"`
		} `json:"itens"`
	}
	g := c.do("GET", "/v1/financeiro/orcamento-despesas?ano=2026", nil)
	expect(t, g, 200)
	g.JSON(&lista)
	if len(lista.Itens) != 2 {
		t.Fatalf("dois orçamentos (geral e filial): %s", g.Body)
	}
	for _, it := range lista.Itens {
		if it.LojaID == nil && it.Realizado[10] != 50000 { // geral: matriz 300 + filial 200; a cancelada não conta
			t.Fatalf("realizado geral de novembro: %v", it.Realizado)
		}
		if it.LojaID != nil && it.Realizado[10] != 20000 { // a da filial só soma a filial
			t.Fatalf("realizado da filial: %v", it.Realizado)
		}
	}
	// filtros da lista
	g = c.do("GET", "/v1/financeiro/orcamento-despesas?ano=2026&loja_id=geral", nil)
	if n := strings.Count(string(g.Body), `"categoria_id"`); n != 1 {
		t.Fatalf("só o geral: %s", g.Body)
	}

	// o relatório usa as mesmas contas: novembro e acumulado
	rel := gerarRel(t, c, "/v1/relatorios/orcado-realizado?ano=2026&mes=11&loja=geral")
	if rel.Total != 1 {
		t.Fatalf("relatório: %+v", rel)
	}
	var orcM, realM string
	for _, ct := range rel.Cartoes {
		switch ct["rotulo"] {
		case "Orçado no mês":
			orcM = ct["valor"].(string)
		case "Realizado no mês":
			realM = ct["valor"].(string)
		}
	}
	if orcM != "1000.00" || realM != "500.00" {
		t.Fatalf("cartões do relatório: orçado %s realizado %s", orcM, realM)
	}
	exp := c.do("GET", "/v1/relatorios/orcado-realizado/exportar?ano=2026&mes=11&formato=csv", nil)
	expect(t, exp, 200)
	if !strings.Contains(string(exp.Body), "Aluguel") {
		t.Fatalf("exportação: %s", exp.Body)
	}
}

func TestOrcamentoDespesasRateioEMCP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Orcamento Rateio")
	b := montarFin(t, c)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"plano_conta_id": nil, "valor": "1.000,00",
		"rateio": []map[string]any{{"plano_conta_id": b.despesa, "percentual": "30"}, {"plano_conta_id": b.despesa2, "percentual": "70"}}})), 201)
	o := salvarOrcamento(t, c, orcamentoGeral(b, "mostrar", 10000), 200)
	if o["realizado_centavos"].([]any)[10].(float64) != 30000 {
		t.Fatalf("o rateio reparte o realizado por conta: %v", o)
	}
	// «só mostrar» nunca avisa nem impede
	if v := verificar(t, c, b.despesa, "9.000,00"); len(v["avisos"].([]any)) != 0 {
		t.Fatalf("mostrar não avisa: %v", v)
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"valor": "9.000,00"})), 201)

	// validações
	salvarOrcamento(t, c, map[string]any{"ano": 2026, "categoria_id": b.receita, "acao": "avisar", "meses_centavos": meses12(1)}, 422) // conta de recebimento
	salvarOrcamento(t, c, map[string]any{"ano": 2026, "categoria_id": b.despesa, "acao": "avisar", "meses_centavos": meses12(-1)}, 422)
	salvarOrcamento(t, c, map[string]any{"ano": 2026, "categoria_id": b.despesa, "acao": "talvez", "meses_centavos": meses12(1)}, 422)

	// MCP: a leitura vem do mesmo service
	s := h.sessaoMCP(t, c)
	res, _ := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "consultar_orcamento_despesas", Arguments: map[string]any{"ano": 2026}})
	if res.IsError || !strings.Contains(textoMCP(res), "Aluguel") {
		t.Fatalf("consultar_orcamento_despesas: %+v", res)
	}
	// excluir
	expect(t, c.do("DELETE", "/v1/financeiro/orcamento-despesas/"+o["id"].(string), nil), 204)
	expect(t, c.do("DELETE", "/v1/financeiro/orcamento-despesas/"+o["id"].(string), nil), 404)
}

func TestIsolamentoOrcamentoDespesas(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Orc A")
	bc, emailB := h.empresa("Orc B")
	fa := montarFin(t, a)
	fb := montarFin(t, bc)
	o := salvarOrcamento(t, a, orcamentoGeral(fa, "parar", 1000), 200)

	r := bc.do("GET", "/v1/financeiro/orcamento-despesas?ano=2026", nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), o["id"].(string)) {
		t.Fatalf("B viu o orçamento da A: %s", r.Body)
	}
	expect(t, bc.do("DELETE", "/v1/financeiro/orcamento-despesas/"+o["id"].(string), nil), 404)
	salvarOrcamento(t, bc, orcamentoGeral(fa, "avisar", 1000), 422) // categoria da A
	salvarOrcamento(t, bc, orcamentoGeral(fb, "avisar", 1000), 200)
	// a regra da A não pega os lançamentos da B
	expect(t, bc.do("POST", "/v1/financeiro/contas-a-pagar", fb.pagar(map[string]any{"valor": "5.000,00"})), 201)

	ctx := context.Background()
	for _, tabela := range []string{"orcamentos_despesa", "orcamentos_despesa_meses"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
	// FK composta: nem direto no banco o orçamento da B aponta para a categoria da A
	tb := tenantDe(t, h, emailB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO orcamentos_despesa (id, tenant_id, ano, categoria_id) VALUES (gen_random_uuid(), $1, 2027, $2)`, tb, fa.despesa)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
}

// Editar só a descrição de um lançamento rateado que já estourou o orçamento não é barrado; aumentar o valor volta a conferir.
func TestOrcamentoDespesasEdicaoComRateio(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Orcamento Edicao")
	b := montarFin(t, c)
	rateio := []map[string]any{{"plano_conta_id": b.despesa, "percentual": "50"}, {"plano_conta_id": b.despesa2, "percentual": "50"}}
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"plano_conta_id": nil, "valor": "1.000,00", "rateio": rateio}))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	salvarOrcamento(t, c, orcamentoGeral(b, "parar", 10000), 200) // R$ 100,00 para Aluguel; já gastou R$ 500,00
	corpo := func(valor, desc string) map[string]any {
		return b.pagar(map[string]any{"plano_conta_id": nil, "valor": valor, "descricao": desc, "rateio": rateio})
	}
	expect(t, c.do("PUT", "/v1/financeiro/contas-a-pagar/"+id, corpo("1.000,00", "Só a descrição")), 200)
	expect(t, c.do("PUT", "/v1/financeiro/contas-a-pagar/"+id, corpo("800,00", "Menor")), 200)
	expect(t, c.do("PUT", "/v1/financeiro/contas-a-pagar/"+id, corpo("1.200,00", "Maior")), 409)
}

// Dois lançamentos ao mesmo tempo na mesma categoria e mês não furam o «parar»: só um passa.
func TestOrcamentoDespesasParaSemCorrida(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Orcamento Corrida")
	b := montarFin(t, c)
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	matriz := me["loja_atual"].(map[string]any)["id"].(string)
	comprador := usuarioComLojas(t, h, c, "Compras Corrida", []string{"financeiro.pagar.ver", "financeiro.pagar.criar", "financeiro.auxiliares.ver"}, []string{matriz})
	salvarOrcamento(t, c, orcamentoGeral(b, "parar", 100000), 200)
	var wg sync.WaitGroup
	status := make([]int, 4)
	for i := range status {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status[i] = comprador.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"valor": "600,00"})).Status
		}()
	}
	wg.Wait()
	ok := 0
	for _, s := range status {
		if s == 201 {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("com orçamento de R$ 1.000,00 em «parar», só um lançamento de R$ 600,00 passa: %v", status)
	}
}

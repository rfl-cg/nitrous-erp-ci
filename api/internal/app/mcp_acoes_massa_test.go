package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// MCP-30: ações em massa pelo MCP, pelo mesmo service da API HTTP e pela fila de aprovação.
func TestMCPAcoesEmMassa(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Acoes Massa")
	x := montarVendas(t, c)
	regrasMCP(t, c, true, map[string]string{"cadastros": "pedir", "vendas_compras": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente em massa")
	aprovar := func(id string) {
		t.Helper()
		expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 200)
	}
	risco := func(id string) string {
		var det map[string]any
		c.do("GET", "/v1/aprovacoes-mcp/"+id, nil).JSON(&det)
		return det["risco"].(string)
	}
	ativo := func(path, id string) bool { return c.do("GET", path+"/"+id, nil).M()["ativo"] == true }
	pendentes := func() int {
		var l struct{ Pendentes int }
		c.do("GET", "/v1/aprovacoes-mcp?estado=pendente", nil).JSON(&l)
		return l.Pendentes
	}

	// produtos: nada muda antes de aprovar; depois o efeito é o da rota HTTP
	prod := func(nome string) string {
		r := c.do("POST", "/v1/produtos", produto(x.b, nome, nil))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	p1, p2 := prod("Massa MCP 1"), prod("Massa MCP 2")
	fantasma := uuid.NewString()
	id := pendenteDe(t, ag.chama("acao_em_massa_produtos", map[string]any{"ids": []string{p1, p2, fantasma}, "acao": "inativar"}))
	if !ativo("/v1/produtos", p1) || !ativo("/v1/produtos", p2) {
		t.Fatal("nada pode mudar antes da aprovação")
	}
	if risco(id) != "medio" {
		t.Fatalf("inativar deveria ser risco médio: %s", risco(id))
	}
	aprovar(id)
	if ativo("/v1/produtos", p1) || ativo("/v1/produtos", p2) {
		t.Fatal("depois de aprovar os produtos deveriam estar inativos")
	}
	res := textoMCP(ag.chama("consultar_pedido_aprovacao", map[string]any{"id": id}))
	if !strings.Contains(res, `"afetados":2`) || !strings.Contains(res, `"solicitados":3`) || !strings.Contains(res, fantasma) {
		t.Fatalf("resultado com a contagem e o recusado: %s", res)
	}
	// o mesmo efeito da rota HTTP
	p3 := prod("Massa MCP 3")
	r := c.do("POST", "/v1/produtos/acoes-em-massa", map[string]any{"ids": []string{p3, fantasma}, "acao": "inativar"})
	expect(t, r, 200)
	if r.M()["afetados"] != float64(1) || ativo("/v1/produtos", p3) {
		t.Fatalf("HTTP: %s", r.Body)
	}

	// ajustar (ITM-21) pelo agente
	id = pendenteDe(t, ag.chama("acao_em_massa_produtos", map[string]any{"ids": []string{p1}, "acao": "ajustar", "ncm": "2202.10.00"}))
	aprovar(id)
	if c.do("GET", "/v1/produtos/"+p1, nil).M()["ncm"] != "22021000" {
		t.Fatal("ajustar não gravou o NCM")
	}

	// excluir sai com risco alto
	id = pendenteDe(t, ag.chama("acao_em_massa_produtos", map[string]any{"ids": []string{p2}, "acao": "excluir"}))
	if risco(id) != "alto" {
		t.Fatalf("excluir deveria ser risco alto: %s", risco(id))
	}
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+id+"/rejeitar", map[string]any{"motivo": "não"}), 200)
	expect(t, c.do("GET", "/v1/produtos/"+p2, nil), 200)

	// mais de 200 ids: erro claro e nenhum pedido aberto
	antes := pendentes()
	muitos := make([]string, 201)
	for i := range muitos {
		muitos[i] = uuid.NewString()
	}
	for _, f := range []struct {
		nome string
		args map[string]any
	}{{"acao_em_massa_produtos", map[string]any{"ids": muitos, "acao": "inativar"}},
		{"acao_em_massa_cadastros", map[string]any{"papel": "cliente", "ids": muitos, "acao": "inativar"}}} {
		rr := ag.chama(f.nome, f.args)
		if !rr.IsError || !strings.Contains(textoMCP(rr), "200") {
			t.Fatalf("%s: esperava erro claro sobre o limite de 200: %+v %s", f.nome, rr, textoMCP(rr))
		}
	}
	// MCP-71: o mesmo para agrupar_orcamentos, que só roda pela fila: o porteiro responde o limite, não «exige aprovação humana».
	if rr := ag.chama("agrupar_orcamentos", map[string]any{"ids": muitos}); !rr.IsError || !strings.Contains(textoMCP(rr), "200") {
		t.Fatalf("agrupar_orcamentos com 201 ids: esperava erro claro sobre o limite de 200: %s", textoMCP(rr))
	}
	if pendentes() != antes {
		t.Fatal("pedido com mais de 200 ids não pode abrir aprovação")
	}

	// cadastros
	id = pendenteDe(t, ag.chama("acao_em_massa_cadastros", map[string]any{"papel": "cliente", "ids": []string{x.cliente}, "acao": "inativar"}))
	if !ativo("/v1/clientes", x.cliente) {
		t.Fatal("o cliente não pode mudar antes de aprovar")
	}
	aprovar(id)
	if ativo("/v1/clientes", x.cliente) {
		t.Fatal("o cliente deveria estar inativo")
	}
	id = pendenteDe(t, ag.chama("acao_em_massa_cadastros", map[string]any{"papel": "cliente", "ids": []string{x.cliente}, "acao": "excluir"}))
	if risco(id) != "alto" {
		t.Fatalf("excluir cadastro deveria ser risco alto: %s", risco(id))
	}
	// argumento inválido: erro e nenhum pedido aberto
	antes = pendentes()
	for _, f := range []struct {
		nome string
		args map[string]any
	}{{"acao_em_massa_cadastros", map[string]any{"papel": "outro", "ids": []string{x.cliente}, "acao": "ativar"}},
		{"acao_em_massa_cadastros", map[string]any{"papel": "cliente", "ids": []string{x.cliente}, "acao": "apagar"}},
		{"acao_em_massa_cadastros", map[string]any{"papel": "transportadora", "ids": []string{x.cliente}, "acao": "trocar_vendedor"}},
		{"acao_em_massa_cadastros", map[string]any{"papel": "cliente", "ids": []string{"não-é-uuid"}, "acao": "ativar"}},
		{"acao_em_massa_cadastros", map[string]any{"papel": "cliente", "ids": []string{x.cliente}, "acao": "trocar_vendedor", "vendedor_id": "xx"}},
		{"acao_em_massa_produtos", map[string]any{"ids": []string{p1}, "acao": "apagar"}},
		{"acao_em_massa_produtos", map[string]any{"ids": []string{p1}, "acao": "trocar_grupo", "grupo_id": "xx"}},
		{"acao_em_massa_produtos", map[string]any{"ids": []string{p1}, "acao": "ajustar", "unidade_id": "xx"}}} {
		if rr := ag.chama(f.nome, f.args); !rr.IsError {
			t.Fatalf("%s %v deveria dar erro: %s", f.nome, f.args, textoMCP(rr))
		}
	}
	if pendentes() != antes {
		t.Fatal("argumento inválido não pode abrir aprovação")
	}

	// agrupar orçamentos: devolve o documento novo; os originais saem
	expect(t, c.do("POST", "/v1/clientes/acoes-em-massa", map[string]any{"ids": []string{x.cliente}, "acao": "ativar"}), 200)
	o1 := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	o2 := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.coco, "quantidade": "2"}}})
	expect(t, o1, 201)
	expect(t, o2, 201)
	i1, i2 := o1.M()["id"].(string), o2.M()["id"].(string)
	if rr := ag.chama("agrupar_orcamentos", map[string]any{"ids": []string{i1}}); !rr.IsError {
		t.Fatalf("um orçamento só deveria ser recusado: %s", textoMCP(rr))
	}
	// MCP-71: o que o agrupamento recusaria é recusado na hora, com o motivo, e não abre pedido.
	outro := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente do Outro Orçamento"})
	expect(t, outro, 201)
	o3 := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": outro.M()["id"], "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, o3, 201)
	antes = pendentes()
	for motivo, ids := range map[string][]string{"id inválido": {i1, "não-é-uuid"}, "não encontrad": {i1, uuid.NewString()}, "mesmo cliente": {i1, o3.M()["id"].(string)}} {
		if rr := ag.chama("agrupar_orcamentos", map[string]any{"ids": ids}); !rr.IsError || !strings.Contains(textoMCP(rr), motivo) {
			t.Fatalf("agrupar_orcamentos %v: esperava «%s»: %s", ids, motivo, textoMCP(rr))
		}
	}
	if rr := ag.chama("agrupar_vendas", map[string]any{"ids": []string{i1, i2}}); !rr.IsError || !strings.Contains(textoMCP(rr), "não é") {
		t.Fatalf("agrupar_vendas com orçamentos deveria dar o motivo: %s", textoMCP(rr))
	}
	if pendentes() != antes {
		t.Fatal("agrupamento que seria recusado não pode abrir aprovação")
	}

	id = pendenteDe(t, ag.chama("agrupar_orcamentos", map[string]any{"ids": []string{i1, i2}}))
	if risco(id) != "medio" {
		t.Fatalf("agrupar deveria ser risco médio: %s", risco(id))
	}
	expect(t, c.do("GET", "/v1/orcamentos/"+i1, nil), 200)
	aprovar(id)
	expect(t, c.do("GET", "/v1/orcamentos/"+i1, nil), 404)
	res = textoMCP(ag.chama("consultar_pedido_aprovacao", map[string]any{"id": id}))
	if !strings.Contains(res, "Agrupado de") {
		t.Fatalf("o agente deveria receber o orçamento novo: %s", res)
	}
}

// Ids de outra empresa não são afetados: ficam em «recusados», igual à rota HTTP.
func TestMCPAcoesEmMassaOutraEmpresa(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Massa Dona")
	outra, _ := h.empresa("MCP Massa Outra")
	xo := montarVendas(t, outra)
	rp := outra.do("POST", "/v1/produtos", produto(xo.b, "Produto da outra", nil))
	expect(t, rp, 201)
	pOutra := rp.M()["id"].(string)
	regrasMCP(t, c, true, map[string]string{"cadastros": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente massa tenant")
	aprovar := func(id string) {
		t.Helper()
		expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 200)
	}

	id := pendenteDe(t, ag.chama("acao_em_massa_produtos", map[string]any{"ids": []string{pOutra}, "acao": "inativar"}))
	aprovar(id)
	res := textoMCP(ag.chama("consultar_pedido_aprovacao", map[string]any{"id": id}))
	if !strings.Contains(res, `"afetados":0`) || !strings.Contains(res, pOutra) {
		t.Fatalf("produto de outra empresa deveria ficar recusado: %s", res)
	}
	if outra.do("GET", "/v1/produtos/"+pOutra, nil).M()["ativo"] != true {
		t.Fatal("o produto da outra empresa não pode mudar")
	}
	r := c.do("POST", "/v1/produtos/acoes-em-massa", map[string]any{"ids": []string{pOutra}, "acao": "inativar"})
	if r.Status != 200 || r.M()["afetados"] != float64(0) {
		t.Fatalf("HTTP deveria dar o mesmo: %d %s", r.Status, r.Body)
	}

	id = pendenteDe(t, ag.chama("acao_em_massa_cadastros", map[string]any{"papel": "cliente", "ids": []string{xo.cliente}, "acao": "inativar"}))
	aprovar(id)
	res = textoMCP(ag.chama("consultar_pedido_aprovacao", map[string]any{"id": id}))
	if !strings.Contains(res, `"afetados":0`) || !strings.Contains(res, xo.cliente) {
		t.Fatalf("cliente de outra empresa deveria ficar recusado: %s", res)
	}
	if outra.do("GET", "/v1/clientes/"+xo.cliente, nil).M()["ativo"] != true {
		t.Fatal("o cliente da outra empresa não pode mudar")
	}
	r = c.do("POST", "/v1/clientes/acoes-em-massa", map[string]any{"ids": []string{xo.cliente}, "acao": "inativar"})
	if r.Status != 200 || r.M()["afetados"] != float64(0) {
		t.Fatalf("HTTP deveria dar o mesmo: %d %s", r.Status, r.Body)
	}
}

// MCP-30b: id de variação pedido sozinho não muda e fica em «recusados», sem evento; o id do pai leva as variações.
func TestMCPAcoesEmMassaVariacao(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("MCP Massa Variacao")
	x := montarVendas(t, c)
	regrasMCP(t, c, true, map[string]string{"cadastros": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente massa variação")
	rp := c.do("POST", "/v1/produtos", produto(x.b, "Grade MCP", map[string]any{"possui_variacoes": true,
		"variacoes": []map[string]any{{"variacao": "P"}, {"variacao": "M"}}, "lojas": []map[string]any{{"loja_id": x.b.loja, "atual": "0"}}}))
	expect(t, rp, 201)
	pai := rp.M()["id"].(string)
	var vars []string
	rows, err := h.db.Sys.Query(ctx, `SELECT id::text FROM itens WHERE pai_id = $1 AND deleted_at IS NULL ORDER BY nome`, pai)
	if err != nil {
		t.Fatal(err)
	}
	vars, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(vars) != 2 {
		t.Fatalf("variações: %v %v", vars, err)
	}
	ativo := func(id string) (a bool) {
		t.Helper()
		if err := h.db.Sys.QueryRow(ctx, `SELECT ativo FROM itens WHERE id = $1`, id).Scan(&a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	eventos := func(ids ...string) (n int) {
		t.Helper()
		if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entidade_id::text = ANY($1) AND acao LIKE 'em_massa:%'`, ids).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	aprovar := func(id string) {
		t.Helper()
		expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 200)
	}
	todos := append([]string{pai}, vars...)

	// o id de uma variação: nada muda, o id vem em «recusados» e não há evento
	id := pendenteDe(t, ag.chama("acao_em_massa_produtos", map[string]any{"ids": []string{vars[0]}, "acao": "inativar"}))
	aprovar(id)
	if !ativo(vars[0]) || !ativo(pai) {
		t.Fatal("a variação pedida sozinha não pode mudar")
	}
	res := textoMCP(ag.chama("consultar_pedido_aprovacao", map[string]any{"id": id}))
	if !strings.Contains(res, `"afetados":0`) || !strings.Contains(res, vars[0]) {
		t.Fatalf("a variação deveria ficar recusada: %s", res)
	}
	if n := eventos(todos...); n != 0 {
		t.Fatalf("nenhum evento esperado, veio %d", n)
	}
	// a rota HTTP pelo mesmo service: igual
	r := c.do("POST", "/v1/produtos/acoes-em-massa", map[string]any{"ids": []string{vars[1]}, "acao": "inativar"})
	if r.Status != 200 || r.M()["afetados"] != float64(0) || !ativo(vars[1]) {
		t.Fatalf("HTTP com id de variação: %d %s", r.Status, r.Body)
	}
	// ajustar é tudo ou nada: id de variação conta como produto não encontrado
	expect(t, c.do("POST", "/v1/produtos/acoes-em-massa", map[string]any{"ids": []string{pai, vars[0]}, "acao": "ajustar", "ncm": "22021000"}), 404)

	// o id do pai: pai e variações inativos, um evento só (do pai)
	id = pendenteDe(t, ag.chama("acao_em_massa_produtos", map[string]any{"ids": []string{pai}, "acao": "inativar"}))
	aprovar(id)
	for _, v := range todos {
		if ativo(v) {
			t.Fatalf("%s deveria estar inativo", v)
		}
	}
	res = textoMCP(ag.chama("consultar_pedido_aprovacao", map[string]any{"id": id}))
	if !strings.Contains(res, `"afetados":1`) || !strings.Contains(res, `"recusados":[]`) {
		t.Fatalf("resultado do pai: %s", res)
	}
	if n, np := eventos(todos...), eventos(pai); n != 1 || np != 1 {
		t.Fatalf("eventos: %d no grupo, %d no pai; esperava 1 do pai", n, np)
	}
}

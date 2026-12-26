package app_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/perms"
)

// MOD-01: modelos de orçamento e de venda. O modelo guarda itens (sem preço) e observações; montar devolve as linhas com o
// preço de agora e o pedido é criado pelo serviço de sempre.
func TestModelosDePedido(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Modelos Pedido")
	x := montarVendas(t, c)
	ctx := context.Background()

	corpo := func(nome, etapa string, itens ...map[string]any) map[string]any {
		return map[string]any{"etapa": etapa, "nome": nome, "observacoes": "Entrega às terças", "observacoes_internas": "Cliente fiel", "itens": itens}
	}
	linha := func(item, qtd, desc string) map[string]any {
		return map[string]any{"item_id": item, "quantidade": qtd, "desconto": desc, "desconto_tipo": "percentual"}
	}

	// CRUD
	r := c.do("POST", "/v1/modelos-pedido", corpo("Kit semanal", "orcamento", linha(x.arroz, "2", "10"), linha(x.servico, "1", "")))
	expect(t, r, 201)
	m := r.M()
	id := m["id"].(string)
	if len(m["itens"].([]any)) != 2 || m["observacoes"] != "Entrega às terças" || m["etapa"] != "orcamento" {
		t.Fatalf("modelo criado: %v", m)
	}
	expect(t, c.do("POST", "/v1/modelos-pedido", corpo("kit SEMANAL", "orcamento", linha(x.arroz, "1", ""))), 422) // nome único por etapa
	expect(t, c.do("POST", "/v1/modelos-pedido", corpo("Kit semanal", "venda", linha(x.arroz, "1", ""))), 201)     // outra etapa pode repetir
	expect(t, c.do("POST", "/v1/modelos-pedido", corpo("Sem quantidade", "venda", linha(x.arroz, "0", ""))), 422)
	expect(t, c.do("POST", "/v1/modelos-pedido", corpo("Desconto alto", "venda", linha(x.arroz, "1", "150"))), 422)
	expect(t, c.do("POST", "/v1/modelos-pedido", map[string]any{"etapa": "venda", "nome": "Vazio", "itens": []any{}}), 422)

	var lista []map[string]any
	c.do("GET", "/v1/modelos-pedido?etapa=orcamento", nil).JSON(&lista)
	if len(lista) != 1 || lista[0]["nome"] != "Kit semanal" {
		t.Fatalf("lista por etapa: %v", lista)
	}
	upd := corpo("Kit semanal 2", "orcamento", linha(x.arroz, "3", "0"))
	upd["versao"] = m["atualizado_em"]
	r = c.do("PUT", "/v1/modelos-pedido/"+id, upd)
	expect(t, r, 200)
	if r.M()["nome"] != "Kit semanal 2" || len(r.M()["itens"].([]any)) != 1 {
		t.Fatalf("atualizado: %v", r.M())
	}
	expect(t, c.do("PUT", "/v1/modelos-pedido/"+id, upd), 409) // versão antiga

	// montar: o preço é o de agora (nunca o de quando o modelo foi salvo)
	montar := func(modelo string) map[string]any {
		r := c.do("GET", "/v1/modelos-pedido/"+modelo+"/montar", nil)
		expect(t, r, 200)
		return r.M()
	}
	p := montar(id)
	l0 := p["linhas"].([]any)[0].(map[string]any)
	if l0["valor_unit"] != "15.60" || l0["quantidade"] != "3.000" || l0["estoque"] == "" {
		t.Fatalf("linha montada: %v", l0)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE item_precos SET valor = 20 WHERE item_id = $1`, x.arroz); err != nil {
		t.Fatal(err)
	}
	p = montar(id)
	l0 = p["linhas"].([]any)[0].(map[string]any)
	if v := l0["valor_unit"]; v != "20.00" {
		t.Fatalf("o preço tem de ser o atual: %v", v)
	}

	// o pedido sai do modelo pelo serviço de sempre: itens, observações e preço de agora
	r = c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-12-03", "observacoes": p["observacoes"],
		"itens": []any{l0["item_pedido"]}}) // a linha pronta, como o MCP a copia
	expect(t, r, 201)
	// montar = o que Criar cobra: o preço da linha montada (de depois da mudança de preço) é o do pedido gravado
	cobrado, _ := strconv.ParseFloat(r.M()["itens"].([]any)[0].(map[string]any)["valor_unit"].(string), 64)
	montado, _ := strconv.ParseFloat(l0["valor_unit"].(string), 64)
	if cobrado != 20 || montado != 20 {
		t.Fatalf("montar (%v) e Criar (%v) precisam cobrar o preço atual", montado, cobrado)
	}
	if r.M()["observacoes"] != "Entrega às terças" {
		t.Fatalf("observações do pedido: %v", r.M()["observacoes"])
	}

	// item inativo ou removido vira aviso e não quebra
	r = c.do("POST", "/v1/modelos-pedido", corpo("Misto", "venda", linha(x.arroz, "1", ""), linha(x.servico, "1", ""), linha(x.copo, "1", "")))
	expect(t, r, 201)
	misto := r.M()["id"].(string)
	h.db.Sys.Exec(ctx, `UPDATE itens SET ativo = false WHERE id = $1`, x.servico)
	h.db.Sys.Exec(ctx, `UPDATE itens SET deleted_at = now() WHERE id = $1`, x.copo)
	pm := montar(misto)
	if len(pm["linhas"].([]any)) != 1 || len(pm["avisos"].([]any)) != 2 {
		t.Fatalf("avisos de item inativo/removido: %v", pm)
	}
	var ver map[string]any
	c.do("GET", "/v1/modelos-pedido/"+misto, nil).JSON(&ver)
	sit := ""
	for _, it := range ver["itens"].([]any) {
		sit += it.(map[string]any)["situacao"].(string) + ","
	}
	if sit != "ok,inativo,removido," {
		t.Fatalf("situação dos itens: %s", sit)
	}
	expect(t, c.do("POST", "/v1/modelos-pedido", corpo("Item removido", "venda", linha(x.copo, "1", ""))), 422) // não salva com item removido

	// modelo de outra loja: some da lista e não monta, mas o cadastro (todas=true) vê
	r = c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Modelos"})
	expect(t, r, 201)
	outraLoja := r.M()["id"].(string)
	corpoLoja := corpo("So da filial", "orcamento", linha(x.arroz, "1", ""))
	corpoLoja["loja_id"] = outraLoja
	r = c.do("POST", "/v1/modelos-pedido", corpoLoja)
	expect(t, r, 201)
	daFilial := r.M()["id"].(string)
	c.do("GET", "/v1/modelos-pedido?etapa=orcamento", nil).JSON(&lista)
	if len(lista) != 1 {
		t.Fatalf("a loja atual não vê o modelo da filial: %v", lista)
	}
	c.do("GET", "/v1/modelos-pedido?etapa=orcamento&todas=true", nil).JSON(&lista)
	if len(lista) != 2 {
		t.Fatalf("o cadastro vê todos: %v", lista)
	}
	expect(t, c.do("GET", "/v1/modelos-pedido/"+daFilial+"/montar", nil), 404)
	bad := corpo("Loja falsa", "orcamento", linha(x.arroz, "1", ""))
	bad["loja_id"] = "00000000-0000-0000-0000-000000000001"
	expect(t, c.do("POST", "/v1/modelos-pedido", bad), 422)

	// exclusão
	expect(t, c.do("DELETE", "/v1/modelos-pedido/"+id, nil), 204)
	expect(t, c.do("GET", "/v1/modelos-pedido/"+id, nil), 404)
	expect(t, c.do("DELETE", "/v1/modelos-pedido/"+id, nil), 404)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE itens SET ativo = true, deleted_at = NULL WHERE id = ANY($1)`, []string{x.servico, x.copo}); err != nil {
		t.Fatal(err)
	}
}

// A chave de API (mcp:write) tem as permissões próprias dos modelos. A checagem antiga de que ela não tinha as opções auxiliares
// de Vendas e do Financeiro caiu: o MCP-04 e o MCP-05 deram essas permissões ao escopo de propósito (escopos_*_aux.go).
func TestEscopoMCPModelosNaoAlargaAuxiliares(t *testing.T) {
	w := perms.Escopos["mcp:write"]
	tem := func(p string) bool {
		for _, x := range w {
			if x == p {
				return true
			}
		}
		return false
	}
	if !tem("vendas.modelos.criar") || !tem("vendas.modelos.editar") || !tem("vendas.modelos.excluir") {
		t.Fatal("mcp:write precisa das permissões dos modelos")
	}
}

func TestMCPModelosDePedido(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Modelos MCP")
	x := montarVendas(t, c)
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "salvar_modelo_pedido", Arguments: map[string]any{"etapa": "orcamento", "nome": "Kit do agente",
		"observacoes": "Do MCP", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "4", "desconto": "5", "desconto_tipo": "percentual"}}}})
	if res.IsError || !strings.Contains(textoMCP(res), "Kit do agente") {
		t.Fatalf("salvar_modelo_pedido: %s", textoMCP(res))
	}
	id := strings.Split(strings.Split(textoMCP(res), `"id":"`)[1], `"`)[0]
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_modelos_pedido", Arguments: map[string]any{"etapa": "orcamento"}})
	if res.IsError || !strings.Contains(textoMCP(res), "Kit do agente") {
		t.Fatalf("listar_modelos_pedido: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "montar_pedido_de_modelo", Arguments: map[string]any{"modelo_id": id}})
	if res.IsError || !strings.Contains(textoMCP(res), `"valor_unit":"15.60"`) || !strings.Contains(textoMCP(res), `"quantidade":"4.000"`) {
		t.Fatalf("montar_pedido_de_modelo: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "excluir_modelo_pedido", Arguments: map[string]any{"modelo_id": id}})
	if res.IsError || !strings.Contains(textoMCP(res), `"excluido":true`) {
		t.Fatalf("excluir_modelo_pedido: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "montar_pedido_de_modelo", Arguments: map[string]any{"modelo_id": id}})
	if !res.IsError {
		t.Fatal("modelo excluído não monta")
	}
}

func TestIsolamentoModelosDePedido(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Modelos A")
	b, _ := h.empresa("Modelos B")
	xa := montarVendas(t, a)
	r := a.do("POST", "/v1/modelos-pedido", map[string]any{"etapa": "venda", "nome": "Da A", "itens": []map[string]any{{"item_id": xa.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	var l []map[string]any
	b.do("GET", "/v1/modelos-pedido?todas=true", nil).JSON(&l)
	if len(l) != 0 {
		t.Fatal("B viu modelos da A")
	}
	expect(t, b.do("GET", "/v1/modelos-pedido/"+id, nil), 404)
	expect(t, b.do("GET", "/v1/modelos-pedido/"+id+"/montar", nil), 404)
	expect(t, b.do("DELETE", "/v1/modelos-pedido/"+id, nil), 404)
	expect(t, b.do("POST", "/v1/modelos-pedido", map[string]any{"etapa": "venda", "nome": "Item alheio", "itens": []map[string]any{{"item_id": xa.arroz, "quantidade": "1"}}}), 422)

	ctx := context.Background()
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Modelos B'`).Scan(&tenantB)
	// a FK composta barra o item de uma empresa num modelo de outra
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO modelo_pedido_itens (tenant_id, modelo_id, ordem, item_id, quantidade) VALUES ($1, $2, 9, $3, 1)`, tenantB, id, xa.arroz)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	for _, tabela := range []string{"modelos_pedido", "modelo_pedido_itens"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}

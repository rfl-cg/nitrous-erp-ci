package app_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/relatorios"
)

// vendasPassadas grava uma venda de 100 para o cliente em cada «dias atrás» e devolve o próximo número de venda livre.
func vendasPassadas(t *testing.T, h *harness, lojaID, clienteID string, situacaoID any, numero int, dias ...int) int {
	t.Helper()
	for _, d := range dias {
		_, err := h.db.Sys.Exec(context.Background(), `
			INSERT INTO pedidos(id,tenant_id,loja_id,cliente_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,token)
			SELECT gen_random_uuid(),tenant_id,id,$2,'venda',$3,$4,$5::date-$6::int,100,100,gen_random_uuid()::text
			FROM lojas WHERE id=$1`, lojaID, clienteID, numero, situacaoID, br.Hoje(), d)
		if err != nil {
			t.Fatal(err)
		}
		numero++
	}
	return numero
}

func TestCarteiraEmRiscoRelatorioPainelMCP(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Carteira em risco")
	v := montarVendas(t, x.admin)
	ctx := context.Background()
	casos := []struct {
		nome  string
		dias  []int // dias atrás de cada compra
		nivel string
	}{
		{"Regular em atenção", []int{200, 170, 140, 110, 80, 50}, relatorios.NivelAtencao}, // ciclo 30, 50 dias = 1,67×
		{"Parou de vez", []int{260, 230, 200, 170, 140, 110}, relatorios.NivelPerdido},     // ciclo 30, 110 dias = 3,67×
		{"Em risco", []int{200, 160, 120, 80}, relatorios.NivelRisco},                      // ciclo 40, 80 dias = 2×
		{"No ritmo", []int{90, 60, 30, 5}, ""},                                             // ciclo 30, 5 dias
		{"Duas compras só", []int{100, 60}, ""},                                            // um intervalo não é ciclo
		{"Uma compra só", []int{300}, ""},                                                  // sem ciclo
		{"Sem compra há 380 dias", []int{440, 410, 380}, relatorios.NivelPerdido},          // ciclo 30, 380 dias: passa dos 12 ciclos
		{"Irregular", []int{200, 170, 140, 110, 20}, ""},                                   // ciclo 30 pela mediana, 20 dias
	}
	ids := map[string]string{}
	numero := 700
	for _, caso := range casos {
		r := x.admin.do("POST", "/v1/clientes", map[string]any{"nome": caso.nome, "tipo_pessoa": "PF"})
		expect(t, r, 201)
		id := r.M()["id"].(string)
		ids[caso.nome] = id
		numero = vendasPassadas(t, h, x.lojaA, id, v.sitVen["Concretizada"], numero, caso.dias...)
	}

	var out relatorios.CarteiraResultado
	r := x.admin.do("GET", "/v1/clientes/carteira-em-risco?per_page=100", nil)
	expect(t, r, 200)
	r.JSON(&out)
	esperados := map[string]string{}
	for _, c := range casos {
		if c.nivel != "" {
			esperados[ids[c.nome]] = c.nivel
		}
	}
	if out.Total != len(esperados) || len(out.Itens) != len(esperados) {
		t.Fatalf("lista: %d itens, esperado %d: %s", out.Total, len(esperados), r.Body)
	}
	for _, it := range out.Itens {
		if esperados[it.ClienteID.String()] != it.Nivel {
			t.Errorf("%s: nível %s, esperado %s", it.Cliente, it.Nivel, esperados[it.ClienteID.String()])
		}
	}
	// ordenada pelo valor em risco: o sumido há 380 dias bate no teto de 12 compras (1.200); "Parou de vez" (3 ciclos = 300) é o segundo
	if out.Itens[0].Cliente != "Sem compra há 380 dias" || out.Itens[0].ValorEmRisco != "1200.00" || out.Itens[0].CicloDias != "30" || out.Itens[0].Dias != 380 || out.Itens[0].Ticket != "100.00" ||
		out.Itens[1].Cliente != "Parou de vez" || out.Itens[1].ValorEmRisco != "300.00" || out.Itens[1].Dias != 110 {
		t.Fatalf("primeiro da lista: %+v", out.Itens[0])
	}
	if out.Resumo.Atencao != 1 || out.Resumo.Risco != 1 || out.Resumo.Perdido != 2 {
		t.Fatalf("resumo: %+v", out.Resumo)
	}
	// filtro de nível: a lista encolhe, o resumo não
	r = x.admin.do("GET", "/v1/clientes/carteira-em-risco?nivel=perdido", nil)
	expect(t, r, 200)
	r.JSON(&out)
	if out.Total != 2 || out.Resumo.Atencao != 1 {
		t.Fatalf("nível perdido: %+v", out)
	}
	expect(t, x.admin.do("GET", "/v1/clientes/carteira-em-risco?nivel=xis", nil), 422)
	// ordenação e paginação
	r = x.admin.do("GET", "/v1/clientes/carteira-em-risco?sort=cliente&order=asc&per_page=2&page=2", nil)
	expect(t, r, 200)
	r.JSON(&out)
	if out.Total != 4 || len(out.Itens) != 2 || out.Itens[0].Cliente != "Regular em atenção" {
		t.Fatalf("página 2 por nome: %s", r.Body)
	}
	// loja: a da última venda (todas vendem na A); o ciclo olha as vendas de todas as lojas
	r = x.admin.do("GET", "/v1/clientes/carteira-em-risco?loja_id="+x.lojaA, nil)
	expect(t, r, 200)
	r.JSON(&out)
	if out.Total != 4 {
		t.Fatalf("loja A: %d", out.Total)
	}
	if r := x.admin.do("GET", "/v1/clientes/carteira-em-risco?loja_id="+x.lojaB, nil); true {
		expect(t, r, 200)
		r.JSON(&out)
		if out.Total != 0 {
			t.Fatalf("loja B: %d", out.Total)
		}
	}
	// vendedor sem clientes na carteira
	var fun map[string]any
	x.admin.do("GET", "/v1/funcionarios?per_page=1", nil).JSON(&fun)
	vend := fun["items"].([]any)[0].(map[string]any)["id"].(string)
	r = x.admin.do("GET", "/v1/clientes/carteira-em-risco?vendedor_id="+vend, nil)
	expect(t, r, 200)
	r.JSON(&out)
	if out.Total != 0 {
		t.Fatalf("vendedor sem carteira: %d", out.Total)
	}
	expect(t, x.admin.do("GET", "/v1/clientes/carteira-em-risco?vendedor_id=nao-e-id", nil), 422)

	// selo da ficha
	var it relatorios.CarteiraItem
	r = x.admin.do("GET", "/v1/clientes/"+ids["Em risco"]+"/carteira-risco", nil)
	expect(t, r, 200)
	r.JSON(&it)
	if it.Nivel != relatorios.NivelRisco || it.Dias != 80 {
		t.Fatalf("selo: %+v", it)
	}
	r = x.admin.do("GET", "/v1/clientes/"+ids["No ritmo"]+"/carteira-risco", nil)
	expect(t, r, 200)
	r.JSON(&it)
	if it.Nivel != "" {
		t.Fatalf("no ritmo: %+v", it)
	}

	// relatório genérico (exportação e filtro por nível) usa a mesma conta
	rel := gerarRel(t, x.admin, "/v1/relatorios/carteira-em-risco?situacao=risco")
	if rel.Total != 1 {
		t.Fatalf("relatório por nível: %d", rel.Total)
	}
	expect(t, x.admin.do("GET", "/v1/relatorios/carteira-em-risco/exportar?formato=csv", nil), 200)
	expect(t, x.admin.do("GET", "/v1/relatorios/carteira-em-risco?situacao=xis", nil), 422)

	// permissão e isolamento
	semPerm := usuarioComLojas(t, h, x.admin, "Sem vendas carteira", []string{"cadastros.clientes.ver"}, []string{x.lojaA})
	expect(t, semPerm.do("GET", "/v1/clientes/carteira-em-risco", nil), 403)
	expect(t, semPerm.do("GET", "/v1/clientes/"+ids["Em risco"]+"/carteira-risco", nil), 403)
	comPerm := usuarioComLojas(t, h, x.admin, "Vendas carteira loja A", relatorios.PermsCarteira, []string{x.lojaA})
	expect(t, comPerm.do("GET", "/v1/clientes/carteira-em-risco?loja_id="+x.lojaB, nil), 403)
	outra, _ := h.empresa("Outra empresa da carteira")
	r = outra.do("GET", "/v1/clientes/carteira-em-risco", nil)
	expect(t, r, 200)
	r.JSON(&out)
	if out.Total != 0 || out.Resumo.ValorEmRisco != "0.00" {
		t.Fatalf("outra empresa: %+v", out)
	}
	expect(t, outra.do("GET", "/v1/clientes/"+ids["Em risco"]+"/carteira-risco", nil), 404) // cliente de outra empresa não existe

	// painel e MCP
	painel := painelDados(t, x.admin, map[string]any{"widgets": []any{widget("carteira", "kpi_carteira_risco")}})
	if p := painel["carteira"]; valorDe(t, p, "valor") != "4" || valorDe(t, p, "detalhe") != "R$ 1.800,00 em risco" {
		t.Fatalf("widget: %+v", p)
	}
	s := h.sessaoMCPNome(t, x.admin, "Carteira em risco", "mcp:read")
	m, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "clientes_em_risco", Arguments: map[string]any{"nivel": "risco"}})
	if err != nil {
		t.Fatal(err)
	}
	var mcpOut relatorios.CarteiraResultado
	if m.IsError || json.Unmarshal([]byte(textoMCP(m)), &mcpOut) != nil || mcpOut.Total != 1 || mcpOut.Itens[0].ClienteID.String() != ids["Em risco"] {
		t.Fatalf("MCP: %s", textoMCP(m))
	}
}

func TestRecompraUsaPrecoAtualEAvisaEstoque(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Recompra")
	x := montarVendas(t, c)
	ctx := context.Background()
	r := c.do("POST", "/v1/produtos", produto(x.b, "Descontinuado", nil))
	expect(t, r, 201)
	velho := r.M()["id"].(string)

	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{
		{"item_id": x.arroz, "quantidade": "10"}, {"item_id": x.arroz, "quantidade": "1"}, {"item_id": x.limao, "quantidade": "1"}, {"item_id": velho, "quantidade": "2"}}})
	expect(t, r, 201)
	orig := r.M()
	if orig["itens"].([]any)[0].(map[string]any)["valor_unit"] != "15.60" {
		t.Fatalf("preço original: %s", r.Body)
	}
	// o preço sobe depois da venda e um item sai de linha
	if _, err := h.db.Sys.Exec(ctx, `UPDATE item_precos SET valor = 18.00 WHERE item_id = $1`, x.arroz); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE itens SET ativo = false WHERE id = $1`, velho); err != nil {
		t.Fatal(err)
	}

	var out struct {
		Pedido            map[string]any `json:"pedido"`
		PrecosAtualizados int            `json:"precos_atualizados"`
		Removidos         []string       `json:"removidos"`
		Avisos            []struct {
			Nome       string `json:"nome"`
			Necessario string `json:"necessario"`
			Saldo      string `json:"saldo"`
		} `json:"avisos"`
	}
	// a venda original já baixou o estoque (8 − 11 = −3); a recompra avisa com esse saldo e não mexe nele
	antes := saldo(t, c, x.b.loja, x.arroz)
	r = c.do("POST", "/v1/vendas/"+orig["id"].(string)+"/recompra", nil)
	expect(t, r, 201)
	r.JSON(&out)
	itens := out.Pedido["itens"].([]any)
	if out.Pedido["id"] == orig["id"] || len(itens) != 3 || out.PrecosAtualizados != 2 ||
		itens[0].(map[string]any)["valor_unit"] != "18.00" || itens[1].(map[string]any)["valor_unit"] != "18.00" || itens[2].(map[string]any)["nome"] != "Sabonete - Limão" {
		t.Fatalf("recompra: %s", r.Body)
	}
	if len(out.Removidos) != 1 || out.Removidos[0] != "Descontinuado" {
		t.Fatalf("removidos: %v", out.Removidos)
	}
	// 11 de arroz pedidos (duas linhas, sem fundir) contra o saldo de −3
	if out.Pedido["etapa"] != "orcamento" || out.Pedido["numero_venda"] != nil {
		t.Fatalf("a recompra é um orçamento: %v", out.Pedido["etapa"])
	}
	if len(out.Avisos) != 1 || out.Avisos[0].Nome != "Arroz 5 kg" || out.Avisos[0].Necessario != "11" || out.Avisos[0].Saldo != "-3" {
		t.Fatalf("avisos: %+v", out.Avisos)
	}
	if saldo(t, c, x.b.loja, x.arroz) != antes {
		t.Fatal("o rascunho não mexe no estoque")
	}
	// quem não pode criar orçamento não refaz; orçamento não é refeito; outra empresa não enxerga
	sem := usuarioComLojas(t, h, c, "So le vendas", []string{"vendas.vendas.ver"}, []string{x.b.loja})
	expect(t, sem.do("POST", "/v1/vendas/"+orig["id"].(string)+"/recompra", nil), 403)
	r = c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/vendas/"+r.M()["id"].(string)+"/recompra", nil), 409)
	outra, _ := h.empresa("Outra empresa recompra")
	expect(t, outra.do("POST", "/v1/vendas/"+orig["id"].(string)+"/recompra", nil), 404)
}

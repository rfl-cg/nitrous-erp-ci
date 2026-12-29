package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ALC-02: orçamento de n × Arroz (R$ 15,60 na tabela Varejo) com desconto percentual na linha e a parcela do total.
func orcamentoAlcadaVenda(t *testing.T, c *client, x cenarioVenda, qtd, descPct, total string) string {
	t.Helper()
	item := map[string]any{"item_id": x.arroz, "quantidade": qtd}
	if descPct != "" {
		item["desconto"], item["desconto_tipo"] = descPct, "percentual"
	}
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{item},
		"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": total, "forma_id": x.formaDinheiro}}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func gerarVendaAlcada(c *client, x cenarioVenda, id string) resp {
	return c.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{"situacao_id": x.sitVen["Concretizada"]})
}

// Desligada por padrão: nenhuma regra (ou regra desligada) muda o comportamento de hoje.
func TestAlcadaVendaDesligadaPorPadrao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Alcada Venda Desligada")
	x := montarVendas(t, c)
	expect(t, gerarVendaAlcada(c, x, orcamentoAlcadaVenda(t, c, x, "2", "50", "15,60")), 200)
	body := map[string]any{"tipo": "venda", "limite": "10,00", "limite_desconto": "5", "ativo": false}
	expect(t, c.do("PUT", "/v1/config/alcada", body), 200)
	expect(t, gerarVendaAlcada(c, x, orcamentoAlcadaVenda(t, c, x, "2", "50", "15,60")), 200)
}

func TestAlcadaVendaValidaRegra(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Alcada Venda Valida")
	for nome, body := range map[string]map[string]any{
		"venda sem régua nenhuma":        {"tipo": "venda", "limite": "", "ativo": true},
		"desconto acima de 100":          {"tipo": "venda", "limite_desconto": "101", "ativo": true},
		"desconto só vale para venda":    {"tipo": "compra", "limite": "10,00", "limite_desconto": "5", "ativo": true},
		"compra continua exigindo valor": {"tipo": "compra", "limite": "", "ativo": true},
		"pagamento sem valor":            {"tipo": "pagamento", "limite_desconto": "5", "ativo": true},
	} {
		if r := c.do("PUT", "/v1/config/alcada", body); r.Status != 422 {
			t.Fatalf("%s: esperava 422, veio %d %s", nome, r.Status, r.Body)
		}
	}
	// só a régua de desconto basta; a lista devolve as duas réguas
	expect(t, c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite_desconto": "12,5", "ativo": true}), 200)
	var regras []map[string]any
	c.do("GET", "/v1/config/alcada", nil).JSON(&regras)
	if len(regras) != 1 || regras[0]["tipo"] != "venda" || regras[0]["limite"] != "" || regras[0]["limite_desconto"] != "12.50" {
		t.Fatalf("regras: %v", regras)
	}
}

func TestAlcadaVendaPorValor(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Alcada Venda Valor")
	x := montarVendas(t, c)
	aprovador, _ := usuarioNoGrupo(t, h, c, "Aprovador", []string{"alcada.aprovar", "alcada.ver"})
	expect(t, c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "70,00", "ativo": true}), 200)

	// abaixo do limite concretiza; acima, não, e o orçamento segue como estava
	expect(t, gerarVendaAlcada(c, x, orcamentoAlcadaVenda(t, c, x, "2", "", "31,20")), 200)
	id := orcamentoAlcadaVenda(t, c, x, "5", "", "78,00")
	r := gerarVendaAlcada(c, x, id)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "aprovacao_necessaria") || !strings.Contains(string(r.Body), "alçada") {
		t.Fatalf("a recusa deveria ser a da alçada: %s", r.Body)
	}
	var p map[string]any
	c.do("GET", "/v1/orcamentos/"+id, nil).JSON(&p)
	if p["etapa"] != "orcamento" || p["estoque_lancado"] == true {
		t.Fatalf("a recusa desfaz tudo: %v", p)
	}

	var st map[string]any
	c.do("GET", "/v1/aprovacoes/situacao?tipo=venda&alvo_id="+id, nil).JSON(&st)
	if st["exigida"] != true || st["liberada"] != false || st["limite"] != "70.00" || st["valor"] != "78.00" {
		t.Fatalf("situação: %v", st)
	}
	ap := solicitar(t, c, "venda", id)
	expect(t, c.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 403) // quem pediu não aprova
	expect(t, gerarVendaAlcada(c, x, id), 409)                                      // pendente ainda bloqueia
	// quem não tem a permissão de aprovar é recusado; quem tem, aprova
	semPerm, _ := usuarioNoGrupo(t, h, c, "Vendedor Sem Alcada", []string{"vendas.vendas.ver"})
	expect(t, semPerm.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 403)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{"motivo": "Cliente antigo"}), 200)
	r = gerarVendaAlcada(c, x, id)
	expect(t, r, 200)
	vid := r.M()["id"].(string)

	// a aprovação vale uma vez: cancelar passa sem alçada, reativar volta a exigir
	expect(t, c.do("PUT", "/v1/vendas/"+vid+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 200)
	expect(t, c.do("PUT", "/v1/vendas/"+vid+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 409)

	// outra empresa não enxerga o pedido
	outra, _ := h.empresa("Alcada Venda Outra")
	expect(t, outra.do("POST", "/v1/aprovacoes", map[string]any{"tipo": "venda", "alvo_id": id}), 404)
	var n int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entidade = 'pedido' AND acao = 'aprovacao_aprovada'`).Scan(&n)
	if n != 1 {
		t.Fatalf("a aprovação deveria constar no histórico do pedido (%d)", n)
	}
}

func TestAlcadaVendaPorDescontoMedio(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Alcada Venda Desconto")
	x := montarVendas(t, c)
	expect(t, c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite_desconto": "10", "ativo": true}), 200)

	// valor alto, desconto baixo: passa (só a régua de desconto está ligada)
	expect(t, gerarVendaAlcada(c, x, orcamentoAlcadaVenda(t, c, x, "5", "5", "74,10")), 200)
	// desconto de 20%: 2 × 15,60 = 31,20 → 24,96
	id := orcamentoAlcadaVenda(t, c, x, "2", "20", "24,96")
	r := gerarVendaAlcada(c, x, id)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "20.00%") {
		t.Fatalf("a mensagem deveria trazer o desconto médio: %s", r.Body)
	}
	var st map[string]any
	c.do("GET", "/v1/aprovacoes/situacao?tipo=venda&alvo_id="+id, nil).JSON(&st)
	if st["exigida"] != true || st["desconto"] != "20.00" || st["limite_desconto"] != "10.00" {
		t.Fatalf("situação: %v", st)
	}
	// a regra da loja vale mais que a da empresa: loja com 30% libera os 20%
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	expect(t, c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite_desconto": "30", "ativo": true, "loja_id": loja}), 200)
	expect(t, gerarVendaAlcada(c, x, id), 200)
}

// A aprovação cobre também o desconto: aprovada a 0%, subir o desconto para 40% com o mesmo total volta a exigir aprovação.
func TestAlcadaVendaAprovacaoCobreODesconto(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Alcada Venda Cobre Desconto")
	x := montarVendas(t, c)
	aprovador, _ := usuarioNoGrupo(t, h, c, "Aprovador", []string{"alcada.aprovar", "alcada.ver"})
	expect(t, c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "70,00", "limite_desconto": "10", "ativo": true}), 200)
	id := orcamentoAlcadaVenda(t, c, x, "5", "", "78,00") // 78,00 sem desconto
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+solicitar(t, c, "venda", id)+"/aprovar", map[string]any{}), 200)

	// mesmo total (5 × 26,00 com 40% = 78,00), mas com desconto médio de 40%
	r := c.do("PUT", "/v1/orcamentos/"+id, map[string]any{"cliente_id": x.cliente, "data": "2026-11-08",
		"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "5", "valor_unit": "26,00", "desconto": "40", "desconto_tipo": "percentual"}},
		"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "78,00", "forma_id": x.formaDinheiro}}})
	expect(t, r, 200)
	if r.M()["total"] != "78.00" {
		t.Fatalf("o total deveria seguir 78,00: %s", r.Body)
	}
	expect(t, gerarVendaAlcada(c, x, id), 409)
	var st map[string]any
	c.do("GET", "/v1/aprovacoes/situacao?tipo=venda&alvo_id="+id, nil).JSON(&st)
	if st["liberada"] != false || st["desconto"] != "40.00" {
		t.Fatalf("a aprovação a 0%% não cobre 40%%: %v", st)
	}
	ap := solicitar(t, c, "venda", id) // pede de novo, agora com o desconto visto
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 200)
	expect(t, gerarVendaAlcada(c, x, id), 200)
}

// Pedido pago no marketplace e importado passa ao largo da alçada de venda (ela vale para vendedores).
func TestAlcadaVendaNaoBarraImportacaoDeCanal(t *testing.T) {
	x := novoCenarioPedidos(t, "Alcada Venda Canal", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "10", "60", "MLB1")
	expect(t, x.c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "50,00", "limite_desconto": "1", "ativo": true}), 200)
	x.mundo.AdicionarPedido(pedidoML("2000001", "pago", "MLB1", "CAM-01", 2, "60", "15", cpfComprador)) // R$ 135, bem acima do limite
	x.importarPedidos(t, conta)
	p := x.pedido(t, "2000001")
	if p["pedido_id"] == nil || p["situacao"] != "Concretizada" || p["pendencia"] != nil && p["pendencia"] != "" {
		t.Fatalf("a venda do canal acima da alçada deveria ser concretizada: %v", p)
	}
}

// O MCP usa o mesmo service: o agente pede a aprovação da venda e a recusa da alçada é a mesma do HTTP.
func TestAlcadaVendaMCP(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Alcada Venda MCP")
	x := montarVendas(t, c)
	expect(t, c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "70,00", "ativo": true}), 200)
	id := orcamentoAlcadaVenda(t, c, x, "5", "", "78,00")
	expect(t, gerarVendaAlcada(c, x, id), 409)

	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "solicitar_aprovacao", Arguments: map[string]any{"tipo": "venda", "alvo_id": id, "motivo": "Venda grande"}})
	if err != nil || res.IsError {
		t.Fatalf("o agente deveria poder pedir a aprovação da venda: %v %v", err, res)
	}
	var st map[string]any
	c.do("GET", "/v1/aprovacoes/situacao?tipo=venda&alvo_id="+id, nil).JSON(&st)
	if ap, _ := st["aprovacao"].(map[string]any); ap == nil || ap["estado"] != "pendente" {
		t.Fatalf("o pedido do agente deveria estar pendente: %v", st)
	}
}

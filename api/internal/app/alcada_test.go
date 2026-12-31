package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type cenarioAlcada struct {
	c        *client
	forn     string
	prod     string
	emAberto string
	confirm  string
	fin      finBase
}

func montarAlcada(t *testing.T, c *client) cenarioAlcada {
	t.Helper()
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Arroz Alçada", nil))
	expect(t, r, 201)
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	return cenarioAlcada{c: c, forn: fornecedor(t, c, "04221987000125", "Espumil"), prod: r.M()["id"].(string),
		emAberto: sits[0]["id"].(string), confirm: sits[2]["id"].(string), fin: montarFin(t, c)}
}

// compra de qtd × R$ 10,00 (sem frete): total = 10 × qtd.
func (x cenarioAlcada) compra(situacao, qtd string) map[string]any {
	return map[string]any{"fornecedor_id": x.forn, "data_emissao": "2026-11-12", "situacao_id": situacao,
		"itens": []map[string]any{{"item_id": x.prod, "quantidade": qtd, "custo_unit": "10,00"}}}
}

func definirAlcada(t *testing.T, c *client, tipo, limite string, ativo bool, loja any) {
	t.Helper()
	body := map[string]any{"tipo": tipo, "limite": limite, "ativo": ativo}
	if loja != nil {
		body["loja_id"] = loja
	}
	expect(t, c.do("PUT", "/v1/config/alcada", body), 200)
}

func solicitar(t *testing.T, c *client, tipo, alvo string) string {
	t.Helper()
	r := c.do("POST", "/v1/aprovacoes", map[string]any{"tipo": tipo, "alvo_id": alvo, "motivo": "Reposição urgente"})
	expect(t, r, 201)
	if r.M()["estado"] != "pendente" {
		t.Fatalf("o pedido deveria nascer pendente: %s", r.Body)
	}
	return r.M()["id"].(string)
}

// OE-19: sem regra, ou com a regra desligada, nada muda.
func TestAlcadaDesligadaPorPadrao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Alcada Desligada")
	x := montarAlcada(t, c)

	var regras []map[string]any
	c.do("GET", "/v1/config/alcada", nil).JSON(&regras)
	if len(regras) != 0 {
		t.Fatalf("o padrão é sem regra: %v", regras)
	}
	expect(t, c.do("POST", "/v1/compras-produtos", x.compra(x.confirm, "500")), 201) // R$ 5.000 lança normalmente
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(map[string]any{"valor": "50.000,00"}))
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+r.M()["id"].(string)+"/baixas", map[string]any{}), 200)

	// regra desligada também não muda nada
	definirAlcada(t, c, "compra", "100,00", false, nil)
	definirAlcada(t, c, "pagamento", "100,00", false, nil)
	expect(t, c.do("POST", "/v1/compras-produtos", x.compra(x.confirm, "500")), 201)
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(nil))
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+r.M()["id"].(string)+"/baixas", map[string]any{}), 200)

	// a regra tem de ter limite positivo e tipo válido
	expect(t, c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "compra", "limite": "0,00", "ativo": true}), 422)
	expect(t, c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "outro", "limite": "10,00", "ativo": true}), 422)
}

func TestAlcadaCompra(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Alcada Compra")
	x := montarAlcada(t, c)
	aprovador, _ := usuarioNoGrupo(t, h, c, "Aprovador", []string{"alcada.aprovar", "alcada.ver"})
	definirAlcada(t, c, "compra", "100,00", true, nil)

	// abaixo do limite lança; no limite (inclusive) ou acima, não
	expect(t, c.do("POST", "/v1/compras-produtos", x.compra(x.confirm, "9")), 201)
	r := c.do("POST", "/v1/compras-produtos", x.compra(x.confirm, "12"))
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "alçada") {
		t.Fatalf("a mensagem deveria falar da alçada: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/compras-produtos", x.compra(x.confirm, "10")), 409)

	// em uma situação que não lança, a compra de qualquer valor é salva; lançar é que exige a aprovação
	r = c.do("POST", "/v1/compras-produtos", x.compra(x.emAberto, "12"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	var st map[string]any
	c.do("GET", "/v1/aprovacoes/situacao?tipo=compra&alvo_id="+id, nil).JSON(&st)
	if st["exigida"] != true || st["liberada"] != false || st["limite"] != "100.00" || st["valor"] != "120.00" {
		t.Fatalf("situação: %v", st)
	}
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": x.confirm}), 409)

	// pedir, e não poder aprovar o próprio pedido
	ap := solicitar(t, c, "compra", id)
	if solicitar(t, c, "compra", id) != ap {
		t.Fatal("pedir de novo com o mesmo valor devolve o mesmo pedido pendente")
	}
	expect(t, c.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 403)
	expect(t, c.do("POST", "/v1/aprovacoes/"+ap+"/rejeitar", map[string]any{"motivo": "x"}), 403)
	var pend struct {
		Items []map[string]any
		Total int
	}
	aprovador.do("GET", "/v1/aprovacoes?estado=pendente", nil).JSON(&pend)
	if pend.Total != 1 || pend.Items[0]["pode_decidir"] != true || pend.Items[0]["valor"] != "120.00" {
		t.Fatalf("o aprovador deveria ver o pedido: %v", pend)
	}
	c.do("GET", "/v1/aprovacoes?estado=pendente", nil).JSON(&pend)
	if pend.Items[0]["pode_decidir"] != false {
		t.Fatalf("quem pediu não decide: %v", pend.Items[0])
	}
	// o aprovador não pode mexer na regra
	expect(t, aprovador.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "compra", "limite": "999,00", "ativo": true}), 403)

	// aprovado: lança
	r = aprovador.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{"motivo": "ok"})
	expect(t, r, 200)
	if r.M()["estado"] != "aprovada" || r.M()["decisor"] == "" {
		t.Fatalf("aprovação: %s", r.Body)
	}
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 409) // já decidida
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": x.confirm}), 200)

	// editar a compra lançada para um valor maior volta a exigir aprovação; baixar o valor sem mudar os itens, não. Mudar a
	// quantidade passou a pedir mesmo com o valor menor (edicao-58, decisão do Rafael de 24/12/2026).
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id, x.compra(x.confirm, "20")), 409)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id, x.compra(x.confirm, "11")), 409)
	comDesconto := x.compra(x.confirm, "12")
	comDesconto["desconto"] = "10,00"
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id, comDesconto), 200)

	// rejeitar exige motivo e mantém tudo bloqueado
	r = c.do("POST", "/v1/compras-produtos", x.compra(x.emAberto, "30"))
	expect(t, r, 201)
	id2 := r.M()["id"].(string)
	ap2 := solicitar(t, c, "compra", id2)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+ap2+"/rejeitar", map[string]any{}), 422)
	r = aprovador.do("POST", "/v1/aprovacoes/"+ap2+"/rejeitar", map[string]any{"motivo": "Preço acima do combinado"})
	expect(t, r, 200)
	if r.M()["estado"] != "rejeitada" || r.M()["decisao_motivo"] != "Preço acima do combinado" {
		t.Fatalf("rejeição: %s", r.Body)
	}
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id2+"/situacao", map[string]any{"situacao_id": x.confirm}), 409)

	// mudou o valor depois de pedir: o pedido pendente antigo é cancelado e abre-se outro
	r = c.do("POST", "/v1/compras-produtos", x.compra(x.emAberto, "15"))
	expect(t, r, 201)
	id3 := r.M()["id"].(string)
	ap3 := solicitar(t, c, "compra", id3)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id3, x.compra(x.emAberto, "16")), 200)
	if ap3b := solicitar(t, c, "compra", id3); ap3b == ap3 {
		t.Fatal("com o valor novo deveria abrir outro pedido")
	}
	var estado string
	h.db.Sys.QueryRow(ctx, `SELECT estado FROM aprovacoes WHERE id = $1`, ap3).Scan(&estado)
	if estado != "cancelada" {
		t.Fatalf("o pedido de R$ 150 deveria estar cancelado: %s", estado)
	}

	// período fechado continua valendo mesmo com a compra aprovada
	r = c.do("POST", "/v1/compras-produtos", x.compra(x.emAberto, "40"))
	expect(t, r, 201)
	id4 := r.M()["id"].(string)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+solicitar(t, c, "compra", id4)+"/aprovar", map[string]any{}), 200)
	fecharArea(t, c, "compras", "2026-11-13")
	r = c.do("PUT", "/v1/compras-produtos/"+id4+"/situacao", map[string]any{"situacao_id": x.confirm})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Período fechado") {
		t.Fatalf("o fechamento deveria barrar: %s", r.Body)
	}
	fecharArea(t, c, "compras", "")

	// auditoria e evento do sistema
	var n int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entidade = 'aprovacao' AND acao IN ('solicitada', 'aprovada', 'rejeitada')`).Scan(&n)
	if n < 4 {
		t.Fatalf("a auditoria deveria ter os pedidos e as decisões (%d)", n)
	}
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM eventos WHERE tipo IN ('aprovacao.solicitada', 'aprovacao.aprovada', 'aprovacao.rejeitada')`).Scan(&n)
	if n < 4 {
		t.Fatalf("os eventos W-01 deveriam ter sido publicados (%d)", n)
	}

	// a regra da loja vale mais que a da empresa
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	definirAlcada(t, c, "compra", "1.000,00", true, loja)
	expect(t, c.do("POST", "/v1/compras-produtos", x.compra(x.confirm, "50")), 201) // R$ 500 < R$ 1.000 da loja
	expect(t, c.do("POST", "/v1/compras-produtos", x.compra(x.confirm, "150")), 409)
}

func TestAlcadaPagamento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Alcada Pagamento")
	x := montarAlcada(t, c)
	aprovador, _ := usuarioNoGrupo(t, h, c, "Aprovador", []string{"alcada.aprovar"})
	definirAlcada(t, c, "pagamento", "500,00", true, nil)

	pequeno := c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(map[string]any{"valor": "300,00"}))
	expect(t, pequeno, 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+pequeno.M()["id"].(string)+"/baixas", map[string]any{}), 200)

	r := c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(nil)) // R$ 1.000
	expect(t, r, 201)
	lid := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/baixas", map[string]any{}), 409)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/baixas", map[string]any{"valor": "100,00"}), 409) // baixa parcial também
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/baixar-lote", map[string]any{"ids": []string{lid}}), 409)

	ap := solicitar(t, c, "pagamento", lid)
	expect(t, c.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 403)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 200)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/baixas", map[string]any{}), 200)

	// conta a receber não passa pela alçada
	r = c.do("POST", "/v1/financeiro/contas-a-receber", x.fin.receber(map[string]any{"valor": "900,00"}))
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+r.M()["id"].(string)+"/baixas", map[string]any{}), 200)

	// rejeitado fica bloqueado
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(map[string]any{"descricao": "Reforma"}))
	expect(t, r, 201)
	lid2 := r.M()["id"].(string)
	ap2 := solicitar(t, c, "pagamento", lid2)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+ap2+"/rejeitar", map[string]any{"motivo": "Sem orçamento"}), 200)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid2+"/baixas", map[string]any{}), 409)

	// período fechado continua valendo
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(map[string]any{"descricao": "Energia"}))
	expect(t, r, 201)
	lid3 := r.M()["id"].(string)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+solicitar(t, c, "pagamento", lid3)+"/aprovar", map[string]any{}), 200)
	fecharArea(t, c, "financeiro", "2026-11-18")
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid3+"/baixas", map[string]any{"data": "2026-11-10"}), 409)
	fecharArea(t, c, "financeiro", "")
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid3+"/baixas", map[string]any{}), 200)

	// não dá para pedir aprovação do que não precisa
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(map[string]any{"valor": "50,00"}))
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/aprovacoes", map[string]any{"tipo": "pagamento", "alvo_id": r.M()["id"]}), 409)
}

// Chave de API e MCP leem e pedem, nunca aprovam.
func TestAlcadaMCPEChaveNaoAprovam(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Alcada MCP")
	x := montarAlcada(t, c)
	definirAlcada(t, c, "pagamento", "500,00", true, nil)
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(nil))
	expect(t, r, 201)
	lid := r.M()["id"].(string)

	r = c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente", "escopos": []string{"mcp:read", "mcp:write"}})
	expect(t, r, 201)
	chave := r.M()["chave"].(string)
	s, err := mcpSession(t, h, chave)
	if err != nil {
		t.Fatalf("sessão: %v", err)
	}
	defer s.Close()
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "solicitar_aprovacao", Arguments: map[string]any{"tipo": "pagamento", "alvo_id": lid, "motivo": "Pedido pelo agente"}})
	if err != nil || res.IsError {
		t.Fatalf("o agente deveria poder pedir: %v %v", err, res)
	}
	res, err = s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_aprovacoes", Arguments: map[string]any{"estado": "pendente"}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), "Pedido pelo agente") {
		t.Fatalf("o agente deveria ler os pendentes: %v %v", err, res)
	}
	tools, _ := s.ListTools(ctx, nil)
	for _, tl := range tools.Tools {
		if (strings.Contains(tl.Name, "aprovar") && tl.Name != "solicitar_aprovacao") || strings.Contains(tl.Name, "rejeitar") {
			t.Fatalf("o MCP não pode ter ferramenta de decisão: %s", tl.Name)
		}
	}

	var pend struct{ Items []map[string]any }
	c.do("GET", "/v1/aprovacoes?estado=pendente", nil).JSON(&pend)
	ap := pend.Items[0]["id"].(string)
	// a chave de API nem entra nas rotas /v1 (401); no MCP não existe ferramenta de decisão (conferido acima)
	porChave := &client{h: h, token: chave}
	for _, r := range []resp{
		porChave.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}),
		porChave.do("POST", "/v1/aprovacoes/"+ap+"/rejeitar", map[string]any{"motivo": "x"}),
		porChave.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "pagamento", "limite": "99999,00", "ativo": true}),
	} {
		if r.Status != 401 && r.Status != 403 {
			t.Fatalf("a chave não pode decidir nem mudar a regra: %d %s", r.Status, r.Body)
		}
	}
	var estado string
	h.db.Sys.QueryRow(ctx, `SELECT estado FROM aprovacoes WHERE id = $1`, ap).Scan(&estado)
	if estado != "pendente" {
		t.Fatalf("estado: %s", estado)
	}
}

func TestIsolamentoAlcada(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, _ := h.empresa("Alcada Isolamento A")
	bc, _ := h.empresa("Alcada Isolamento B")
	xa := montarAlcada(t, a)
	definirAlcada(t, a, "pagamento", "500,00", true, nil)
	r := a.do("POST", "/v1/financeiro/contas-a-pagar", xa.fin.pagar(nil))
	expect(t, r, 201)
	lid := r.M()["id"].(string)
	solicitar(t, a, "pagamento", lid)

	var regras []map[string]any
	bc.do("GET", "/v1/config/alcada", nil).JSON(&regras)
	var pend struct{ Items []map[string]any }
	bc.do("GET", "/v1/aprovacoes", nil).JSON(&pend)
	if len(regras) != 0 || len(pend.Items) != 0 {
		t.Fatalf("B viu a alçada da A: %v %v", regras, pend.Items)
	}
	// B não vê nem pede aprovação de uma conta da A
	expect(t, bc.do("POST", "/v1/aprovacoes", map[string]any{"tipo": "pagamento", "alvo_id": lid}), 404)
	expect(t, bc.do("GET", "/v1/aprovacoes/situacao?tipo=pagamento&alvo_id="+lid, nil), 404)

	// RLS e FK composta: uma regra de B não aponta para loja de A
	var tenantB, lojaA string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Alcada Isolamento B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT l.id::text FROM lojas l JOIN tenants t ON t.id = l.tenant_id WHERE t.nome = 'Alcada Isolamento A' LIMIT 1`).Scan(&lojaA)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO alcada_regras (id, tenant_id, tipo, loja_id, limite) VALUES (gen_random_uuid(), $1, 'compra', $2, 10)`, tenantB, lojaA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar loja de outra empresa: %v", err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO aprovacoes (id, tenant_id, loja_id, tipo, alvo_id, valor) VALUES (gen_random_uuid(), $1, $2, 'compra', gen_random_uuid(), 10)`, tenantB, lojaA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar loja de outra empresa: %v", err)
	}
}

// OE-19 + OE-13: o recebimento de mercadoria dá entrada no estoque, então vale a alçada de compra: acima do limite, só com a
// compra aprovada; a aprovação serve a todos os recebimentos e ainda vale para mudar a situação.
func TestAlcadaRecebimentoDeCompra(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Alcada Recebimento")
	aprovador, _ := usuarioNoGrupo(t, h, x.c, "Aprovador", []string{"alcada.aprovar", "alcada.ver"})
	definirAlcada(t, x.c, "compra", "20,00", true, nil)
	compra := x.comprar(t, x.emAberto) // 10 × 5,00 = 50,00, acima do limite

	r := receber(x, compra, qtdRec(1, "4"))
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "alçada") {
		t.Fatalf("a mensagem deveria falar da alçada: %s", r.Body)
	}

	ap := solicitar(t, x.c, "compra", compra)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 200)
	expect(t, receber(x, compra, qtdRec(1, "4")), 201)
	expect(t, receber(x, compra, qtdRec(1, "6")), 201) // a mesma aprovação vale para os outros recebimentos
	expect(t, x.c.do("PUT", "/v1/compras-produtos/"+compra+"/situacao", map[string]any{"situacao_id": x.confirm}), 200)

	// abaixo do limite, ou com a regra desligada, nada muda
	definirAlcada(t, x.c, "compra", "20,00", false, nil)
	outra := x.comprar(t, x.emAberto)
	expect(t, receber(x, outra, qtdRec(1, "3")), 201)
}

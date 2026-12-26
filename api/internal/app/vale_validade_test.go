package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/eventos"
)

// VALE-03: validade opcional do vale-compra.

// prazoVale liga (dias > 0) ou desliga (0) o prazo padrão do vale em Configurações de vendas, pela API.
func prazoVale(t *testing.T, c *client, dias int) {
	t.Helper()
	r := c.do("GET", "/v1/vendas-config", nil)
	expect(t, r, 200)
	cfg := r.M()
	versao := cfg["atualizado_em"]
	delete(cfg, "atualizado_em")
	delete(cfg, "$schema")
	cfg["vale_validade_dias"] = dias
	cfg["versao"] = versao
	r = c.do("PUT", "/v1/vendas-config", cfg)
	expect(t, r, 200)
	if got, _ := r.M()["vale_validade_dias"].(float64); int(got) != dias {
		t.Fatalf("prazo do vale não gravou: %s", r.Body)
	}
}

// venceVale leva a validade do vale para n dias atrás (a API não aceita data passada).
func venceVale(t *testing.T, h *harness, id string, n int) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE vales_compra SET validade = $2::date WHERE id = $1`, id, diaRelogio(-n)); err != nil {
		t.Fatal(err)
	}
}

func valeAvulso(t *testing.T, c *client, body map[string]any) map[string]any {
	t.Helper()
	r := c.do("POST", "/v1/vales-compra", body)
	expect(t, r, 201)
	return r.M()
}

func TestValeValidadePrazoPadraoEUsoNaVenda(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Vale Validade")
	x := montarVendas(t, c)
	forma := formasPorTipo(t, c)

	// desligado (padrão): o vale nasce sem validade, como sempre foi (regra 11)
	antigo := valeAvulso(t, c, map[string]any{"valor": "40,00"})
	if antigo["validade"] != nil || antigo["situacao"] != "ativo" {
		t.Fatalf("vale sem prazo padrão: %v", antigo)
	}

	// prazo fora da faixa é recusado; 30 dias vale para o avulso e para o da devolução
	r := c.do("GET", "/v1/vendas-config", nil)
	cfg := r.M()
	cfg["versao"], cfg["vale_validade_dias"] = cfg["atualizado_em"], 4000
	delete(cfg, "atualizado_em")
	delete(cfg, "$schema")
	expect(t, c.do("PUT", "/v1/vendas-config", cfg), 422)
	prazoVale(t, c, 30)
	avulso := valeAvulso(t, c, map[string]any{"valor": "50,00", "cliente_id": x.cliente})
	if avulso["validade"] != diaRelogio(30) {
		t.Fatalf("avulso com prazo padrão: %v", avulso["validade"])
	}
	v := vendaArroz(t, c, x, "1", nil)
	r = c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": v["id"], "tipo": "troca", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}})
	expect(t, r, 201)
	var dev map[string]any
	expect(t, c.do("GET", "/v1/vales-compra/"+r.M()["vale_id"].(string), nil), 200)
	c.do("GET", "/v1/vales-compra/"+r.M()["vale_id"].(string), nil).JSON(&dev)
	if dev["validade"] != diaRelogio(30) || dev["origem"] != "devolucao" {
		t.Fatalf("vale da devolução com prazo padrão: %v", dev)
	}
	// o operador escolhe outra data no avulso; data passada é recusada
	escolhida := valeAvulso(t, c, map[string]any{"valor": "10,00", "validade": diaRelogio(5)})
	if escolhida["validade"] != diaRelogio(5) {
		t.Fatalf("validade escolhida: %v", escolhida["validade"])
	}
	expect(t, c.do("POST", "/v1/vales-compra", map[string]any{"valor": "10,00", "validade": diaRelogio(-1)}), 422)
	expect(t, c.do("POST", "/v1/vales-compra", map[string]any{"valor": "10,00", "validade": "31/12/2026"}), 422)

	corpo := func(codigo, valor string) map[string]any {
		return map[string]any{"cliente_id": x.cliente, "data": diaRelogio(0), "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}},
			"condicao": "parcelado", "parcelas": []map[string]any{
				{"vencimento": diaRelogio(0), "valor": valor, "forma_id": forma["vale"], "vale_codigo": codigo},
				{"vencimento": diaRelogio(0), "valor": "5,60", "forma_id": forma["dinheiro"]}}}
	}
	venda := func(codigo, valor string) resp { return c.do("POST", "/v1/vendas", corpo(codigo, valor)) }

	// o vale antigo, sem data, continua pagando
	expect(t, venda(antigo["codigo"].(string), "10,00"), 201)

	// vencido: a venda é recusada com a data, e o saldo fica
	venceVale(t, h, avulso["id"].(string), 1)
	r = venda(avulso["codigo"].(string), "10,00")
	expect(t, r, 422)
	if msg := "O vale " + avulso["codigo"].(string) + " venceu em "; !strings.Contains(string(r.Body), msg) {
		t.Fatalf("mensagem do vale vencido: %s", r.Body)
	}
	var vl map[string]any
	c.do("GET", "/v1/vales-compra/"+avulso["id"].(string), nil).JSON(&vl)
	if vl["situacao"] != "vencido" || vl["saldo"] != "50.00" {
		t.Fatalf("vencido mantém o saldo: %v", vl)
	}
	// o filtro «vencido» acha só ele; «ativo» não o mostra
	var l struct {
		Total int
		Items []map[string]any
	}
	c.do("GET", "/v1/vales-compra?situacao=vencido", nil).JSON(&l)
	if l.Total != 1 || l.Items[0]["id"] != avulso["id"] {
		t.Fatalf("filtro vencido: %+v", l)
	}
	c.do("GET", "/v1/vales-compra?situacao=ativo", nil).JSON(&l)
	for _, it := range l.Items {
		if it["id"] == avulso["id"] {
			t.Fatal("o vencido não é ativo")
		}
	}

	// a venda que usou o vale antes de ele vencer continua editável sem mexer no uso
	usou := venda(escolhida["codigo"].(string), "10,00")
	expect(t, usou, 201)
	venceVale(t, h, escolhida["id"].(string), 1)
	pid := usou.M()["id"].(string)
	edicao := corpo(escolhida["codigo"].(string), "10,00")
	edicao["observacoes"], edicao["versao"] = "editada depois do vencimento do vale", usou.M()["atualizado_em"]
	if r := c.do("PUT", "/v1/vendas/"+pid, edicao); r.Status != 200 {
		t.Fatalf("editar a venda sem aumentar o uso do vale vencido: %d %s", r.Status, r.Body)
	}
	// a venda concretizada fica travada (itens e pagamento não mudam), então o uso do vale nela não aumenta.
	// Numa venda em aberto (o vale ainda não foi gasto), o vale que venceu é recusado ao editar e ao concretizar.
	pendente := valeAvulso(t, c, map[string]any{"valor": "20,00", "validade": diaRelogio(3)})
	aberta := corpo(pendente["codigo"].(string), "10,00")
	aberta["situacao_id"] = x.sitVen["Em aberto"]
	r = c.do("POST", "/v1/vendas", aberta)
	expect(t, r, 201)
	aid := r.M()["id"].(string)
	venceVale(t, h, pendente["id"].(string), 1)
	aberta["observacoes"], aberta["versao"] = "editada depois do vencimento", r.M()["atualizado_em"]
	if r := c.do("PUT", "/v1/vendas/"+aid, aberta); r.Status != 422 || !strings.Contains(string(r.Body), "venceu em") {
		t.Fatalf("editar a venda em aberto com o vale vencido: %d %s", r.Status, r.Body)
	}
	if r := c.do("PUT", "/v1/vendas/"+aid+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}); r.Status < 400 || !strings.Contains(string(r.Body), "venceu em") {
		t.Fatalf("concretizar a venda com o vale vencido: %d %s", r.Status, r.Body)
	}
	c.do("GET", "/v1/vales-compra/"+pendente["id"].(string), nil).JSON(&vl)
	if vl["saldo"] != "20.00" || vl["situacao"] != "vencido" {
		t.Fatalf("o vale vencido não pode ser gasto: %v", vl)
	}
}

func TestValeProrrogarPermissaoEAuditoria(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Vale Prorrogar")
	x := montarVendas(t, c)
	forma := formasPorTipo(t, c)
	vale := valeAvulso(t, c, map[string]any{"valor": "30,00", "validade": diaRelogio(3)})
	id := vale["id"].(string)
	venceVale(t, h, id, 2)

	// sem vendas.vales.editar não prorroga
	vendedor, _ := usuarioComPerms(t, h, c, "Vendedor Vale", "vendedor.vale@nitrous.test", []string{"vendas.vales.ver", "vendas.vendas.criar"})
	expect(t, vendedor.do("POST", "/v1/vales-compra/"+id+"/prorrogar", map[string]any{"validade": diaRelogio(10)}), 403)
	// a nova data precisa ser depois de hoje
	expect(t, c.do("POST", "/v1/vales-compra/"+id+"/prorrogar", map[string]any{"validade": diaRelogio(0)}), 422)
	expect(t, c.do("POST", "/v1/vales-compra/"+id+"/prorrogar", map[string]any{"validade": ""}), 422)

	r := c.do("POST", "/v1/vales-compra/"+id+"/prorrogar", map[string]any{"validade": diaRelogio(10)})
	expect(t, r, 200)
	if r.M()["situacao"] != "ativo" || r.M()["validade"] != diaRelogio(10) || r.M()["saldo"] != "30.00" {
		t.Fatalf("prorrogado: %s", r.Body)
	}
	var antiga, nova string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT dados->>'validade_antiga', dados->>'validade_nova' FROM audit_log
		WHERE entidade = 'vale_compra' AND entidade_id = $1 AND acao = 'prorrogado'`, id).Scan(&antiga, &nova); err != nil {
		t.Fatalf("auditoria da prorrogação: %v", err)
	}
	if antiga != diaRelogio(-2) || nova != diaRelogio(10) {
		t.Fatalf("auditoria: %s → %s", antiga, nova)
	}

	// prorrogado, volta a pagar a venda
	expect(t, c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": diaRelogio(0), "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}},
		"parcelas": []map[string]any{{"vencimento": diaRelogio(0), "valor": "15,60", "forma_id": forma["vale"], "vale_codigo": vale["codigo"]}}}), 201)

	// prorrogar não encurta: com o vale em dia, a data nova precisa ser posterior à atual
	r = c.do("POST", "/v1/vales-compra/"+id+"/prorrogar", map[string]any{"validade": diaRelogio(5)})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "posterior à atual") {
		t.Fatalf("encurtar: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/vales-compra/"+id+"/prorrogar", map[string]any{"validade": diaRelogio(10)}), 422)
	expect(t, c.do("POST", "/v1/vales-compra/"+id+"/prorrogar", map[string]any{"validade": diaRelogio(12)}), 200)

	// vale sem validade não vence: não há o que prorrogar (e não ganha data por aqui)
	semData := valeAvulso(t, c, map[string]any{"valor": "8,00"})
	r = c.do("POST", "/v1/vales-compra/"+semData["id"].(string)+"/prorrogar", map[string]any{"validade": diaRelogio(30)})
	expect(t, r, 409)
	var sd map[string]any
	c.do("GET", "/v1/vales-compra/"+semData["id"].(string), nil).JSON(&sd)
	if sd["validade"] != nil {
		t.Fatalf("o vale sem validade ganhou data: %v", sd["validade"])
	}

	// vale cancelado não prorroga
	expect(t, c.do("POST", "/v1/vales-compra/"+id+"/cancelar", nil), 200)
	expect(t, c.do("POST", "/v1/vales-compra/"+id+"/prorrogar", map[string]any{"validade": diaRelogio(20)}), 409)

	// outra empresa não acha o vale
	b, _ := h.empresa("Loja Vale Prorrogar B")
	expect(t, b.do("POST", "/v1/vales-compra/"+id+"/prorrogar", map[string]any{"validade": diaRelogio(20)}), 404)

	// vale de cliente continua só do cliente, mesmo prorrogado
	dono := valeAvulso(t, c, map[string]any{"valor": "20,00", "cliente_id": x.cliente, "validade": diaRelogio(2)})
	venceVale(t, h, dono["id"].(string), 1)
	expect(t, c.do("POST", "/v1/vales-compra/"+dono["id"].(string)+"/prorrogar", map[string]any{"validade": diaRelogio(15)}), 200)
	r = c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Outra Pessoa Vale", "documento": "52998224725"})
	expect(t, r, 201)
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": r.M()["id"], "data": diaRelogio(0), "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}},
		"parcelas": []map[string]any{{"vencimento": diaRelogio(0), "valor": "15,60", "forma_id": forma["vale"], "vale_codigo": dono["codigo"]}}})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "é de outro cliente") {
		t.Fatalf("vale de cliente: %s", r.Body)
	}

	// pelo MCP: prorrogar_vale chama o mesmo service, e consultar_vale_compra traz a validade
	s := h.sessaoMCPNome(t, c, "Agente vale", "mcp:read", "mcp:write")
	ctx := context.Background()
	texto := textoMCP
	outro := valeAvulso(t, c, map[string]any{"valor": "12,00", "validade": diaRelogio(1)})
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "prorrogar_vale", Arguments: map[string]any{"codigo": outro["codigo"], "validade": diaRelogio(0)}})
	if err != nil || !res.IsError {
		t.Fatalf("prorrogar_vale para hoje deveria falhar: %v %s", err, texto(res))
	}
	res, err = s.CallTool(ctx, &mcp.CallToolParams{Name: "prorrogar_vale", Arguments: map[string]any{"codigo": outro["codigo"], "validade": diaRelogio(40)}})
	if err != nil || res.IsError || !strings.Contains(texto(res), `"validade":"`+diaRelogio(40)+`"`) {
		t.Fatalf("prorrogar_vale: %v %s", err, texto(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_vale_compra", Arguments: map[string]any{"codigo": outro["codigo"]}})
	if res.IsError || !strings.Contains(texto(res), `"validade":"`+diaRelogio(40)+`"`) {
		t.Fatalf("consultar_vale_compra com validade: %s", texto(res))
	}
}

// O sino avisa quem pode prorrogar, uma vez por vale: repetir a rodada ou rodar no dia seguinte não avisa de novo.
func TestValeVencendoAvisoNoSino(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Vale Sino")
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM tenants WHERE nome = 'Loja Vale Sino'`).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	vendedor, _ := usuarioComPerms(t, h, c, "Vendedor Sino Vale", "vendedor.sino.vale@nitrous.test", []string{"vendas.vales.ver", "vendas.vendas.criar"})
	gestor, _ := usuarioComPerms(t, h, c, "Gestor Sino Vale", "gestor.sino.vale@nitrous.test", []string{"vendas.vales.ver", "vendas.vales.editar"})

	a := valeAvulso(t, c, map[string]any{"valor": "30,00", "validade": diaRelogio(2)})
	b := valeAvulso(t, c, map[string]any{"valor": "20,00", "validade": diaRelogio(7)})
	valeAvulso(t, c, map[string]any{"valor": "99,00", "validade": diaRelogio(20)}) // longe: fora do aviso
	valeAvulso(t, c, map[string]any{"valor": "99,00"})                             // sem validade: nunca avisa
	usado := valeAvulso(t, c, map[string]any{"valor": "5,00", "validade": diaRelogio(3)})
	expect(t, c.do("POST", "/v1/vales-compra/"+usado["id"].(string)+"/cancelar", nil), 200) // sem saldo: não avisa

	preparaTempo(t, h)
	agora := relogioFixo(t)
	rodaTempo(t, h, agora)
	novaRodada(t, h)
	rodaTempo(t, h, agora)
	ev := eventosDe(t, h, tenant, eventos.ValeVencendo)
	if len(ev) != 1 || ev[0].Loja != nil {
		t.Fatalf("um evento com os vales do dia, sem loja: %+v", ev)
	}
	if q, _ := ev[0].Carga["quantidade"].(float64); q != 2 || ev[0].Carga["saldo"] != "50.00" || ev[0].Carga["primeira_validade"] != diaRelogio(2) {
		t.Fatalf("carga do aviso: %+v", ev[0].Carga)
	}
	if ev[0].Agregado.String() != a["id"] {
		t.Fatalf("o agregado é o primeiro vale a vencer: %v", ev[0].Agregado)
	}
	entregaTudo(t, h)
	p := notifs(t, gestor, "")
	if p.Total != 1 || p.Items[0].Titulo != "2 vales-compra vencem em até 7 dias" || p.Items[0].Link != "/vendas/vale-compras" || p.Items[0].Aviso != "vale_vencendo" {
		t.Fatalf("aviso do gestor: %+v", p.Items)
	}
	if n := notifs(t, vendedor, "").Total; n != 0 {
		t.Fatalf("quem não prorroga não recebe: %d", n)
	}

	// no dia seguinte, os mesmos vales não entram de novo; um vale novo que entra na janela gera outro aviso só com ele
	valeAvulso(t, c, map[string]any{"valor": "15,00", "validade": diaRelogio(8)})
	rodaTempo(t, h, agora.Add(24*time.Hour))
	ev = eventosDe(t, h, tenant, eventos.ValeVencendo)
	if len(ev) != 2 {
		t.Fatalf("dia seguinte: %+v", ev)
	}
	if q, _ := ev[1].Carga["quantidade"].(float64); q != 1 || ev[1].Carga["saldo"] != "15.00" {
		t.Fatalf("só o vale novo no segundo aviso: %+v", ev[1].Carga)
	}
	_ = b
}

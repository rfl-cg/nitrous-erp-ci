package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/eventos"
)

// COM-04: previsão de entrega, «confirmado pelo fornecedor», compras atrasadas (lista, Agenda e aviso por tempo).
// A compra de 10 esponjas fica «Em aberto» (não lança estoque), então o recebimento parcial funciona.

func previsao(c *client, compra, dia string, confirmado bool) resp {
	return c.do("PUT", "/v1/compras-produtos/"+compra+"/previsao", map[string]any{"prevista_em": dia, "confirmado": confirmado, "observacao": "Falou com o vendedor"})
}

func atrasadasDe(t *testing.T, c *client) map[string]map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/compras-produtos?atrasadas=true&per_page=50", nil)
	expect(t, r, 200)
	var lista struct {
		Items []map[string]any `json:"items"`
	}
	r.JSON(&lista)
	out := map[string]map[string]any{}
	for _, it := range lista.Items {
		out[it["id"].(string)] = it
	}
	return out
}

func contagemAtrasadas(t *testing.T, c *client) int {
	t.Helper()
	r := c.do("GET", "/v1/compras-produtos/atrasadas/contagem", nil)
	expect(t, r, 200)
	return int(r.M()["total"].(float64))
}

func TestCompraPrazoAtrasada(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Compra Prazo")
	c := x.c
	id := x.comprar(t, x.emAberto)

	// sem previsão: nada atrasado e sem sugestão
	r := c.do("GET", "/v1/compras-produtos/"+id+"/previsao", nil)
	expect(t, r, 200)
	if r.M()["prevista_em"] != "" || r.M()["atrasada"] != false || r.M()["com_saldo"] != true {
		t.Fatalf("compra sem previsão: %s", r.Body)
	}
	if len(atrasadasDe(t, c)) != 0 || contagemAtrasadas(t, c) != 0 {
		t.Fatal("sem previsão não há atraso")
	}

	// hoje = no prazo; data inválida e confirmação sem data recusadas
	expect(t, previsao(c, id, diaRelogio(0), false), 200)
	if len(atrasadasDe(t, c)) != 0 {
		t.Fatal("previsão para hoje ainda está no prazo")
	}
	expect(t, previsao(c, id, "31/12/2026", false), 422)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/previsao", map[string]any{"prevista_em": "", "confirmado": true}), 422)

	// ontem com saldo = atrasada; confirmar grava quem e quando
	r = previsao(c, id, diaRelogio(-1), true)
	expect(t, r, 200)
	p := r.M()
	if p["atrasada"] != true || p["dias_atraso"].(float64) != 1 || p["confirmado_em"] != diaRelogio(0) || p["confirmado_por"] == "" {
		t.Fatalf("previsão de ontem: %s", r.Body)
	}
	lista := atrasadasDe(t, c)
	if len(lista) != 1 || lista[id]["atrasada"] != true || lista[id]["confirmado_em"] != diaRelogio(0) || contagemAtrasadas(t, c) != 1 {
		t.Fatalf("lista de atrasadas: %v", lista)
	}
	// reenviar a mesma data mantém a confirmação original; trocar a data pede nova confirmação
	expect(t, previsao(c, id, diaRelogio(-1), true), 200)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE compra_acompanhamento SET confirmado_em = $2::date - 5 WHERE compra_id = $1`, id, diaRelogio(0)); err != nil {
		t.Fatal(err)
	}
	r = previsao(c, id, diaRelogio(-1), true)
	if r.M()["confirmado_em"] != diaRelogio(-5) {
		t.Fatalf("a mesma data mantém a confirmação: %s", r.Body)
	}
	r = previsao(c, id, diaRelogio(-2), false)
	if r.M()["confirmado_em"] != "" || r.M()["dias_atraso"].(float64) != 2 {
		t.Fatalf("sem confirmar: %s", r.Body)
	}

	// recebimento parcial continua atrasada; o total sai
	expect(t, receber(x, id, qtdRec(1, "4")), 201)
	if len(atrasadasDe(t, c)) != 1 || contagemAtrasadas(t, c) != 1 {
		t.Fatal("recebimento parcial continua atrasada")
	}
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true}), 201)
	if len(atrasadasDe(t, c)) != 0 || contagemAtrasadas(t, c) != 0 {
		t.Fatal("recebida por inteiro sai das atrasadas")
	}
	r = c.do("GET", "/v1/compras-produtos/"+id+"/previsao", nil)
	if r.M()["atrasada"] != false || r.M()["com_saldo"] != false {
		t.Fatalf("recebida: %s", r.Body)
	}

	// cancelada (situação fora da lista) sai de todas
	id2 := x.comprar(t, x.emAberto)
	expect(t, previsao(c, id2, diaRelogio(-3), false), 200)
	if len(atrasadasDe(t, c)) != 1 {
		t.Fatal("a segunda compra está atrasada")
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE compras SET situacao_id = (SELECT id FROM situacoes_compra WHERE tenant_id = compras.tenant_id AND NOT exibir_listagem LIMIT 1) WHERE id = $1`, id2); err != nil {
		t.Fatal(err)
	}
	if contagemAtrasadas(t, c) != 0 {
		t.Fatal("cancelada não conta como atrasada")
	}

	// apagar a previsão remove a linha
	// sem data, sem confirmação e sem anotação (anotar sem data é recusado)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id2+"/previsao", map[string]any{"prevista_em": "", "confirmado": false, "observacao": ""}), 200)
	if n := contar(t, h, `SELECT count(*) FROM compra_acompanhamento WHERE compra_id = $1`, id2); n != 0 {
		t.Fatalf("previsão apagada: %d", n)
	}
}

// A sugestão vem do prazo do fornecedor no produto (a mesma fonte da sugestão de compra); com cotação de origem, vale o prazo dela.
func TestCompraPrazoSugestao(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Compra Prazo Sugestao")
	c := x.c
	id := x.comprar(t, x.emAberto)
	prazoDoProduto(t, h, x.esponja, x.forn, 7) // a compra já ligou o fornecedor ao produto: atualiza o prazo
	r := c.do("GET", "/v1/compras-produtos/"+id+"/previsao", nil)
	expect(t, r, 200)
	if r.M()["sugerida_em"] != "2026-11-12" || r.M()["sugerida_origem"] != "fornecedor" { // emissão 05/11 + 7 dias
		t.Fatalf("sugestão do fornecedor: %s", r.Body)
	}
	// a compra nasceu de uma cotação em que o fornecedor prometeu outra data: vale a da cotação
	ctx := context.Background()
	cot := uuid.New()
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO cotacoes (id, tenant_id, loja_id, numero, data, prazo)
		SELECT $2, tenant_id, loja_id, 1, '2026-11-01', '2026-11-30' FROM compras WHERE id = $1`, id, cot); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO cotacao_fornecedores (id, tenant_id, cotacao_id, fornecedor_id, email, token, prazo_entrega, compra_id)
		SELECT gen_random_uuid(), tenant_id, $2, fornecedor_id, 'forn@nitrous.test', gen_random_uuid()::text, '2026-11-20', id FROM compras WHERE id = $1`, id, cot); err != nil {
		t.Fatal(err)
	}
	r = c.do("GET", "/v1/compras-produtos/"+id+"/previsao", nil)
	if r.M()["sugerida_em"] != "2026-11-20" || r.M()["sugerida_origem"] != "cotacao" {
		t.Fatalf("sugestão da cotação: %s", r.Body)
	}
}

// O aviso por tempo: um por compra atrasada, não repete na mesma passagem e volta depois de 7 dias; compra no prazo não avisa.
func TestCompraAtrasadaAvisoPorTempo(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Compra Atrasada Tempo")
	c := x.c
	var tid uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM tenants WHERE nome = 'Compra Atrasada Tempo'`).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	preparaTempo(t, h)
	id := x.comprar(t, x.emAberto)
	noPrazo := x.comprar(t, x.emAberto)
	expect(t, previsao(c, id, diaRelogio(-3), true), 200)
	// no prazo durante todo o teste (as varreduras vão até 14 dias adiante)
	expect(t, previsao(c, noPrazo, diaRelogio(20), false), 200)

	if r := rodaTempo(t, h, relogioFixo(t)); r.CompraAtrasada != 1 {
		t.Fatalf("a varredura deveria avisar só a atrasada: %+v", r)
	}
	got := eventosDe(t, h, tid, eventos.CompraAtrasada)
	if len(got) != 1 || got[0].Agregado.String() != id || got[0].Canal != "agendador" || got[0].Carga["dias"].(float64) != 3 ||
		got[0].Carga["confirmado"] != true || got[0].Carga["fornecedor_nome"] == "" || got[0].Carga["prevista_em"] != diaRelogio(-3) {
		t.Fatalf("evento da compra atrasada: %+v", got)
	}
	novaRodada(t, h)
	if r := rodaTempo(t, h, relogioFixo(t)); r.CompraAtrasada != 0 {
		t.Fatalf("repetiu o aviso no mesmo dia: %+v", r)
	}
	// uma semana depois, ainda atrasada e sem receber: lembrete novo
	novaRodada(t, h)
	if r := rodaTempo(t, h, relogioFixo(t).AddDate(0, 0, 7)); r.CompraAtrasada != 1 {
		t.Fatalf("lembrete semanal: %+v", r)
	}
	// recebida por inteiro: não avisa mais
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true}), 201)
	novaRodada(t, h)
	if r := rodaTempo(t, h, relogioFixo(t).AddDate(0, 0, 14)); r.CompraAtrasada != 0 {
		t.Fatalf("compra recebida não avisa: %+v", r)
	}
}

// A Agenda mostra a entrega prevista (camada «compras»), marca a atrasada e não mostra a recebida.
func TestCompraPrazoAgenda(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Compra Prazo Agenda")
	c := x.c
	id := x.comprar(t, x.emAberto)
	expect(t, previsao(c, id, diaRelogio(2), false), 200)
	v := agendaDe(t, c, fmt.Sprintf("de=%s&ate=%s&camadas=compras", diaRelogio(0), diaRelogio(6)))
	n, titulo, dia := v.tipo("compra_entrega")
	if n != 1 || !strings.Contains(titulo, "Entrega da compra nº") || dia != diaRelogio(2) || v.estado("compras") == "?" {
		t.Fatalf("agenda: %d %q %q %+v", n, titulo, dia, v.Camadas)
	}
	link := func(c *client) string {
		t.Helper()
		for _, it := range agendaDe(t, c, fmt.Sprintf("de=%s&ate=%s&camadas=compras", diaRelogio(0), diaRelogio(6))).Itens {
			if it.Tipo == "compra_entrega" {
				return it.Link
			}
		}
		t.Fatal("sem a entrega na agenda")
		return ""
	}
	if got := link(c); got != "/estoque/compras-produtos/"+id+"/editar" {
		t.Fatalf("quem edita abre o documento: %q", got)
	}
	// quem só vê (o botão «Editar» não aparece na tela) segue na lista, como antes
	var loja string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT loja_id::text FROM compras WHERE id = $1`, id).Scan(&loja); err != nil {
		t.Fatal(err)
	}
	so := usuarioComLojas(t, h, c, "So Ve Compras", []string{"agenda.ver", "estoque.compras.ver"}, []string{loja})
	if got := link(so); got != "/estoque/compras-produtos" {
		t.Fatalf("sem estoque.compras.editar: %q", got)
	}
	// situação que não permite edição: também a lista
	execSys(t, h, `UPDATE situacoes_compra SET permite_edicao = false WHERE id = (SELECT situacao_id FROM compras WHERE id = $1)`, id)
	if got := link(c); got != "/estoque/compras-produtos" {
		t.Fatalf("situação sem edição: %q", got)
	}
	execSys(t, h, `UPDATE situacoes_compra SET permite_edicao = true WHERE id = (SELECT situacao_id FROM compras WHERE id = $1)`, id)
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true}), 201)
	v = agendaDe(t, c, fmt.Sprintf("de=%s&ate=%s&camadas=compras", diaRelogio(0), diaRelogio(6)))
	if n, _, _ := v.tipo("compra_entrega"); n != 0 {
		t.Fatalf("recebida sai da agenda: %d", n)
	}
}

// AG-09b: o prazo da cotação entra na mesma camada, só para quem vê cotações, e sai quando vira compra.
func TestCotacaoPrazoAgenda(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Cotacao Prazo Agenda")
	c := x.c
	cotar := func(prazo string) string {
		t.Helper()
		r := c.do("POST", "/v1/cotacoes", map[string]any{"data": diaRelogio(0), "prazo": prazo, "fornecedores": []map[string]any{{"fornecedor_id": x.forn, "email": "cotacao@nitrous.test"}},
			"itens": []map[string]any{{"item_id": x.esponja, "quantidade": "5"}}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	consulta := fmt.Sprintf("de=%s&ate=%s&camadas=compras", diaRelogio(0), diaRelogio(6))
	cot := cotar(diaRelogio(3))
	v := agendaDe(t, c, consulta)
	n, titulo, dia := v.tipo("cotacao_prazo")
	if n != 1 || !strings.Contains(titulo, "Prazo da cotação nº") || dia != diaRelogio(3) {
		t.Fatalf("prazo na agenda: %d %q %q", n, titulo, dia)
	}
	for _, it := range v.Itens {
		if it.Tipo == "cotacao_prazo" && it.Link != "/estoque/cotacoes/"+cot {
			t.Fatalf("abre a cotação: %q", it.Link)
		}
	}
	var loja string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT loja_id::text FROM cotacoes WHERE id = $1`, cot).Scan(&loja); err != nil {
		t.Fatal(err)
	}
	soCompras := usuarioComLojas(t, h, c, "Sem Cotacoes", []string{"agenda.ver", "estoque.compras.ver"}, []string{loja})
	if n, _, _ := agendaDe(t, soCompras, consulta).tipo("cotacao_prazo"); n != 0 {
		t.Fatalf("sem estoque.cotacoes.ver: %d", n)
	}
	soCotacoes := usuarioComLojas(t, h, c, "So Cotacoes", []string{"agenda.ver", "estoque.cotacoes.ver"}, []string{loja})
	id := x.comprar(t, x.emAberto)
	expect(t, previsao(c, id, diaRelogio(2), false), 200)
	v = agendaDe(t, soCotacoes, consulta)
	compras, _, _ := v.tipo("compra_entrega")
	if n, _, _ := v.tipo("cotacao_prazo"); n != 1 || compras != 0 || v.estado("compras") == "trancada" {
		t.Fatalf("só cotações: %d prazos, %d entregas, camada %q", n, compras, v.estado("compras"))
	}
	// duas no mesmo dia viram um item só, que abre a lista
	cotar(diaRelogio(3))
	v = agendaDe(t, c, consulta)
	if n, titulo, _ := v.tipo("cotacao_prazo"); n != 1 || titulo != "2 prazos de cotação" {
		t.Fatalf("agrupadas: %d %q", n, titulo)
	}
	// AG-09c: o item agrupado abre a lista daquele dia e daquela loja; a cotação de outra loja no mesmo dia é outro item
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial das cotações", "cnpj": "11222333000181"})
	expect(t, r, 201)
	outra := cotar(diaRelogio(3))
	execSys(t, h, `UPDATE cotacoes SET loja_id = $1 WHERE id = $2`, r.M()["id"], outra)
	// a que já virou compra não conta no item nem aparece na lista que ele abre
	execSys(t, h, `UPDATE cotacao_fornecedores SET compra_id = $1 WHERE cotacao_id = $2`, id, cotar(diaRelogio(3)))
	lista := "/estoque/cotacoes?loja_id=" + loja + "&prazo=" + diaRelogio(3) + "&sem_compra=true"
	links := map[string]string{}
	for _, it := range agendaDe(t, c, consulta).Itens {
		if it.Tipo == "cotacao_prazo" {
			links[it.Link] = it.Titulo
		}
	}
	if len(links) != 2 || links[lista] != "2 prazos de cotação" || !strings.Contains(links["/estoque/cotacoes/"+outra], "Prazo da cotação nº") {
		t.Fatalf("um item por dia e loja: %v", links)
	}
	for q, quer := range map[string]float64{"&sem_compra=true": 2, "": 3} {
		if got := c.do("GET", "/v1/cotacoes?prazo="+diaRelogio(3)+"&loja_id="+loja+q, nil); got.M()["total"] != quer {
			t.Fatalf("lista filtrada%s: %s", q, got.Body)
		}
	}
	// virou compra: o prazo sai
	execSys(t, h, `UPDATE cotacao_fornecedores f SET compra_id = c.id FROM compras c WHERE c.id = $1 AND f.tenant_id = c.tenant_id`, id)
	if n, _, _ := agendaDe(t, c, consulta).tipo("cotacao_prazo"); n != 0 {
		t.Fatalf("com compra gerada: %d", n)
	}
}

// MCP: listar_compras_atrasadas (leitura) e registrar_previsao_compra (escrita), pelo mesmo service do HTTP.
func TestMCPCompraPrazo(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Compra Prazo MCP")
	c := x.c
	id := x.comprar(t, x.emAberto)
	ctx := context.Background()
	sl := h.sessaoMCP(t, c)
	if res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "registrar_previsao_compra", Arguments: map[string]any{"compra_id": id, "prevista_em": diaRelogio(-2)}}); err == nil && !res.IsError {
		t.Fatalf("a chave só de leitura não grava: %s", textoMCP(res))
	}
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "registrar_previsao_compra", Arguments: map[string]any{"compra_id": id, "prevista_em": diaRelogio(-2), "confirmado": true}})
	if res.IsError || !strings.Contains(textoMCP(res), `"atrasada":true`) {
		t.Fatalf("registrar_previsao_compra: %s", textoMCP(res))
	}
	res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "listar_compras_atrasadas", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), id) || !strings.Contains(textoMCP(res), `"dias_atraso":2`) {
		t.Fatalf("listar_compras_atrasadas: %v %v", err, res)
	}
}

// Outra empresa não enxerga nem grava a previsão; a tabela tem RLS e FK composta.
func TestIsolamentoCompraPrazo(t *testing.T) {
	h := setup(t)
	a := montarDevCompra(t, h, "Prazo Iso A")
	b := montarDevCompra(t, h, "Prazo Iso B")
	id := a.comprar(t, a.emAberto)
	expect(t, previsao(a.c, id, diaRelogio(-1), false), 200)

	expect(t, b.c.do("GET", "/v1/compras-produtos/"+id+"/previsao", nil), 404)
	expect(t, previsao(b.c, id, diaRelogio(-1), false), 404)
	if contagemAtrasadas(t, b.c) != 0 || len(atrasadasDe(t, b.c)) != 0 {
		t.Fatal("a lista de B não enxerga a compra de A")
	}

	ctx := context.Background()
	var tenantB uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM tenants WHERE nome = 'Prazo Iso B'`).Scan(&tenantB); err != nil {
		t.Fatal(err)
	}
	// outra compra de A, ainda sem previsão: com a mesma compra, a chave primária (compra_id) barraria antes da FK composta
	semPrevisao := a.comprar(t, a.emAberto)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO compra_acompanhamento (compra_id, tenant_id, prevista_em) VALUES ($1, $2, now())`, uuid.MustParse(semPrevisao), tenantB)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM compra_acompanhamento`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS em compra_acompanhamento: %d %v", n, err)
	}
}

// app_compra_com_saldo é verdadeira exatamente para as compras que a lista «a chegar» devolve.
func TestCompraComSaldoIgualAChegar(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Compra Saldo Igual")
	c := x.c
	ctx := context.Background()
	parcial, total, oculta, aberta := x.comprar(t, x.emAberto), x.comprar(t, x.emAberto), x.comprar(t, x.emAberto), x.comprar(t, x.emAberto)
	expect(t, receber(x, parcial, qtdRec(1, "4")), 201)
	expect(t, c.do("POST", "/v1/compras-produtos/"+total+"/recebimentos", map[string]any{"restante": true}), 201)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE compras SET situacao_id = (SELECT id FROM situacoes_compra WHERE tenant_id = compras.tenant_id AND NOT exibir_listagem LIMIT 1) WHERE id = $1`, oculta); err != nil {
		t.Fatal(err)
	}
	var l struct {
		Items []struct {
			CompraID string `json:"compra_id"`
		} `json:"items"`
	}
	c.do("GET", "/v1/compras-produtos/a-chegar?per_page=100", nil).JSON(&l)
	achegar := map[string]bool{}
	for _, i := range l.Items {
		achegar[i.CompraID] = true
	}
	for nome, id := range map[string]string{"parcial": parcial, "total": total, "oculta": oculta, "aberta": aberta} {
		var com bool
		if err := h.db.Sys.QueryRow(ctx, `SELECT app_compra_com_saldo($1)`, id).Scan(&com); err != nil {
			t.Fatal(err)
		}
		if com != achegar[id] {
			t.Fatalf("%s: função %v, a chegar %v", nome, com, achegar[id])
		}
	}
	if !achegar[parcial] || !achegar[aberta] || achegar[total] || achegar[oculta] {
		t.Fatalf("a chegar: %v", achegar)
	}
}

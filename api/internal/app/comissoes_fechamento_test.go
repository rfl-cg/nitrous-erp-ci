package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
)

// COMIS-01: fechamento de comissões. Usa a fixture de V-06 (montarComissoes): março de 2020 tem Ana (integral, 1,64) e Bruno (ao receber, 10,00).

func fechar(t *testing.T, c *client, de, ate string, vendedores ...string) resp {
	t.Helper()
	body := map[string]any{"de": de, "ate": ate}
	if len(vendedores) > 0 {
		body["vendedor_ids"] = vendedores
	}
	return c.do("POST", "/v1/vendas/comissoes/fechamento", body)
}

func contaAPagar(t *testing.T, c *client, id string) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/financeiro/contas-a-pagar/"+id, nil)
	expect(t, r, 200)
	return r.M()
}

func TestComissoesFechamento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Comissao Fechar")
	f := montarComissoes(t, h, c)
	ctx := context.Background()

	// prévia: não grava nada
	r := c.do("GET", "/v1/vendas/comissoes/fechamento/previa?de=2020-03-01&ate=2020-03-31", nil)
	expect(t, r, 200)
	pr := r.M()
	if pr["total"] != "11.64" || pr["qtd_fechar"].(float64) != 2 {
		t.Fatalf("prévia: %v", pr)
	}
	var n int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM comissao_fechamentos`).Scan(&n)
	if n != 0 {
		t.Fatalf("a prévia gravou: %d", n)
	}
	expect(t, c.do("GET", "/v1/vendas/comissoes/fechamento/previa?de=2020-03-01&ate=2999-01-01", nil), 422) // futuro
	expect(t, c.do("GET", "/v1/vendas/comissoes/fechamento/previa?de=2020-04-01&ate=2020-03-01", nil), 422)

	// fechar Ana: uma conta a pagar com o total certo (a mesma conta do relatório)
	r = fechar(t, c, "2020-03-01", "2020-03-31", f.ana)
	expect(t, r, 201)
	res := r.M()
	fcs := res["fechamentos"].([]any)
	if len(fcs) != 1 || res["total"] != "1.64" {
		t.Fatalf("fechamento: %v", res)
	}
	ana := fcs[0].(map[string]any)
	if ana["total"] != "1.64" || ana["estornos"] != "0.00" || ana["qtd_vendas"].(float64) != 2 || ana["pagamento"] != "em_aberto" || ana["pode_desfazer"] != true {
		t.Fatalf("fechamento da Ana: %v", ana)
	}
	conta := contaAPagar(t, c, ana["lancamento_id"].(string))
	if conta["valor"] != "1.64" || conta["funcionario_id"] != f.ana {
		t.Fatalf("conta a pagar: %v", conta)
	}

	// fechar de novo o mesmo período não duplica
	expect(t, fechar(t, c, "2020-03-01", "2020-03-31", f.ana), 409)
	pr = c.do("GET", "/v1/vendas/comissoes/fechamento/previa?de=2020-03-01&ate=2020-03-31&vendedor_id="+f.ana, nil).M()
	if v := pr["vendedores"].([]any)[0].(map[string]any); v["situacao"] != "vazio" || v["ja_fechadas"].(float64) != 2 {
		t.Fatalf("prévia depois de fechar: %v", v)
	}
	// «todos»: a Ana fica de fora (já fechada) e só o Bruno vira conta
	r = fechar(t, c, "2020-03-01", "2020-03-31")
	expect(t, r, 201)
	res = r.M()
	if len(res["fechamentos"].([]any)) != 1 || len(res["ignorados"].([]any)) != 1 || res["total"] != "10.00" {
		t.Fatalf("fechar todos: %v", res)
	}
	bruno := res["fechamentos"].([]any)[0].(map[string]any)
	var contas, itens int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM lancamentos WHERE descricao LIKE 'Comissões de %' AND cancelado_em IS NULL`).Scan(&contas)
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM comissao_fechamento_itens WHERE desfeito_em IS NULL`).Scan(&itens)
	if contas != 2 || itens != 3 {
		t.Fatalf("contas=%d itens=%d", contas, itens)
	}
	// integral: não há trava de período. Uma venda lançada tarde num período já fechado entra no próximo fechamento (e as já fechadas não)
	rt := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": f.cliente, "vendedor_id": f.ana, "data": "2020-03-28", "situacao_id": f.sitVen["Concretizada"],
		"itens": []map[string]any{{"item_id": f.arroz, "quantidade": "1"}}})
	expect(t, rt, 201)
	r = fechar(t, c, "2020-03-15", "2020-04-15", f.ana)
	expect(t, r, 201)
	if m := r.M()["fechamentos"].([]any)[0].(map[string]any); m["total"] != "1.10" || m["qtd_vendas"].(float64) != 2 { // V3 (04/05) + a venda lançada tarde (03/28); a V2 já estava fechada
		t.Fatalf("fechamento sem trava de período: %v", m)
	}

	// a coluna «Fechado em» do relatório (fora das padrão) traz a data do fechamento
	rel := gerarRel(t, c, "/v1/relatorios/comissoes-produtos?de=2020-03-01&ate=2020-03-31&vendedor_id="+f.ana+"&colunas=vendedor,numero,fechado_em")
	if rel.Total == 0 || len(rel.Blocos) == 0 {
		t.Fatal("relatório vazio")
	}
	col := -1
	for i, cl := range rel.Blocos[0].Colunas {
		if cl.ID == "fechado_em" {
			col = i
		}
	}
	if col < 0 {
		t.Fatalf("sem a coluna Fechado em: %v", rel.Blocos[0].Colunas)
	}
	hojeISO := br.Hoje()
	hojeBR := hojeISO[8:10] + "/" + hojeISO[5:7] + "/" + hojeISO[:4]
	for _, l := range rel.Blocos[0].Linhas {
		if l[col] != hojeISO && l[col] != hojeBR {
			t.Fatalf("«Fechado em» devia ser hoje (%s): %v", hojeISO, l)
		}
	}

	// venda de hoje devolvida em parte + devolução tardia da V1 (de março, já fechada): as duas entram como desconto neste fechamento
	hoje := br.Hoje()
	rv := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": f.cliente, "vendedor_id": f.ana, "data": hoje, "situacao_id": f.sitVen["Concretizada"],
		"itens": []map[string]any{{"item_id": f.arroz, "quantidade": "4"}}})
	expect(t, rv, 201)
	venda := rv.M()["id"].(string)
	dev := func(pedido string) {
		expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": pedido, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 201)
	}
	dev(venda)
	dev(f.v1)
	pr = c.do("GET", "/v1/vendas/comissoes/fechamento/previa?de="+hoje+"&ate="+hoje+"&vendedor_id="+f.ana, nil).M()
	pa := pr["vendedores"].([]any)[0].(map[string]any)
	if pa["situacao"] != "fechar" || pa["estornos"] != "1.09" || pa["bruto"] != "2.18" || pa["total"] != "1.09" || len(pa["devolucoes"].([]any)) != 2 {
		t.Fatalf("prévia com devolução: %v", pa)
	}
	r = fechar(t, c, hoje, hoje, f.ana)
	expect(t, r, 201)
	hojeFech := r.M()["fechamentos"].([]any)[0].(map[string]any)
	if hojeFech["total"] != "1.09" || hojeFech["qtd_estornos"].(float64) != 2 {
		t.Fatalf("fechamento com desconto: %v", hojeFech)
	}
	// a devolução já descontada não desconta de novo, e a venda de março não reaparece
	expect(t, fechar(t, c, hoje, hoje, f.ana), 409)

	// desfazer: só sem baixa
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+bruno["lancamento_id"].(string)+"/baixas", map[string]any{"data": hoje, "valor": "10,00"}), 200)
	r = c.do("POST", "/v1/vendas/comissoes/fechamentos/"+bruno["id"].(string)+"/desfazer", nil)
	expect(t, r, 409)
	var desfeitos int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM comissao_fechamentos WHERE desfeito_em IS NOT NULL`).Scan(&desfeitos)
	if desfeitos != 0 {
		t.Fatal("desfez com baixa")
	}
	r = c.do("POST", "/v1/vendas/comissoes/fechamentos/"+ana["id"].(string)+"/desfazer", nil)
	expect(t, r, 200)
	if r.M()["desfeito_em"] == nil || r.M()["pagamento"] != "cancelado" {
		t.Fatalf("desfazer: %v", r.M())
	}
	if contaAPagar(t, c, ana["lancamento_id"].(string))["cancelado_em"] == nil {
		t.Fatal("a conta cancelada sumiu (nada pode ser apagado)")
	}
	expect(t, c.do("POST", "/v1/vendas/comissoes/fechamentos/"+ana["id"].(string)+"/desfazer", nil), 409)
	// as vendas de março voltam a poder ser fechadas
	expect(t, fechar(t, c, "2020-03-01", "2020-03-31", f.ana), 201)
	var ativos []any
	c.do("GET", "/v1/vendas/comissoes/fechamentos", nil).JSON(&ativos)
	if len(ativos) != 4 {
		t.Fatalf("fechamentos ativos: %d", len(ativos))
	}

	// permissões: vendedor vê só os seus; gerente vê a prévia mas não fecha
	expect(t, fechar(t, f.anaC, "2020-03-01", "2020-03-31"), 403)
	// SEG-25: a prévia é só leitura; quem só tem a própria comissão (sem «todos») vê a prévia só dela, nunca a de outro vendedor
	// (antes era 403 para o vendedor: a leitura da própria comissão já valia na lista e nos fechamentos)
	pAna := f.anaC.do("GET", "/v1/vendas/comissoes/fechamento/previa?de=2020-03-01&ate=2020-03-31", nil)
	expect(t, pAna, 200)
	if vs := pAna.M()["vendedores"].([]any); len(vs) != 1 || vs[0].(map[string]any)["vendedor_id"] != f.ana {
		t.Fatalf("a Ana devia ver só a prévia dela: %s", pAna.Body)
	}
	expect(t, f.anaC.do("GET", "/v1/vendas/comissoes/fechamento/previa?de=2020-03-01&ate=2020-03-31&vendedor_id="+f.bruno, nil), 403)
	expect(t, f.anaC.do("POST", "/v1/vendas/comissoes/fechamentos/"+bruno["id"].(string)+"/desfazer", nil), 403)
	var proprios []map[string]any
	f.anaC.do("GET", "/v1/vendas/comissoes/fechamentos", nil).JSON(&proprios)
	if len(proprios) != 3 {
		t.Fatalf("a Ana devia ver 3 fechamentos ativos (os dela): %v", proprios)
	}
	for _, x := range proprios {
		if x["vendedor_id"] != f.ana {
			t.Fatalf("a Ana viu fechamento de outro: %v", x)
		}
	}
	expect(t, f.anaC.do("GET", "/v1/vendas/comissoes/fechamentos?vendedor_id="+f.bruno, nil), 403)
	expect(t, f.gerente.do("GET", "/v1/vendas/comissoes/fechamento/previa?de=2020-03-01&ate=2020-03-31", nil), 200)
	expect(t, fechar(t, f.gerente, "2020-03-01", "2020-03-31"), 403)
}

func TestIsolamentoComissoesFechamento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Comissao Iso A")
	f := montarComissoes(t, h, c)
	r := fechar(t, c, "2020-03-01", "2020-03-31", f.ana)
	expect(t, r, 201)
	fech := r.M()["fechamentos"].([]any)[0].(map[string]any)

	// um saldo a descontar na empresa A (devolução total da V2 em abril: 0,55 − 1,09)
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": f.v2, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "2"}}}), 201)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE devolucoes SET created_at = '2020-04-20 12:00-03' WHERE pedido_id = $1`, f.v2); err != nil {
		t.Fatal(err)
	}
	expect(t, fechar(t, c, "2020-04-01", "2020-04-30", f.ana), 201)
	var saldosA int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM comissao_saldos`).Scan(&saldosA)
	if saldosA != 1 {
		t.Fatalf("saldo da A: %d", saldosA)
	}

	outra, _ := h.empresa("Loja Comissao Iso B")
	// vendedor de outra empresa é recusado; fechamento alheio não aparece nem se desfaz
	expect(t, fechar(t, outra, "2020-03-01", "2020-03-31", f.ana), 422)
	expect(t, outra.do("POST", "/v1/vendas/comissoes/fechamentos/"+fech["id"].(string)+"/desfazer", nil), 404)
	var lista []any
	outra.do("GET", "/v1/vendas/comissoes/fechamentos?situacao=todos", nil).JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("a outra empresa viu fechamentos: %v", lista)
	}
	expect(t, outra.do("GET", "/v1/vendas/comissoes/fechamentos?vendedor_id="+f.ana, nil), 422)
	pr := outra.do("GET", "/v1/vendas/comissoes/fechamento/previa?de=2020-03-01&ate=2020-04-30", nil).M()
	if pr["qtd_fechar"].(float64) != 0 || len(pr["vendedores"].([]any)) != 0 {
		t.Fatalf("a outra empresa viu comissões: %v", pr)
	}
	// RLS no banco: as duas tabelas têm a política de isolamento
	// sem empresa na sessão (o papel da API), nenhuma linha da A é lida: nem fechamentos, nem itens, nem saldos
	for _, tabela := range []string{"comissao_fechamentos", "comissao_fechamento_itens", "comissao_saldos"} {
		var n int
		if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM `+tabela).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s lida sem empresa: %d %v", tabela, n, err)
		}
	}
	for _, tabela := range []string{"comissao_fechamentos", "comissao_fechamento_itens", "comissao_saldos"} {
		var forcada bool
		var politicas int
		h.db.Sys.QueryRow(context.Background(), `SELECT relforcerowsecurity FROM pg_class WHERE relname = $1`, tabela).Scan(&forcada)
		h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM pg_policies WHERE tablename = $1 AND policyname = 'tenant_isolation'`, tabela).Scan(&politicas)
		if !forcada || politicas != 1 {
			t.Fatalf("%s sem RLS: forcada=%v politicas=%d", tabela, forcada, politicas)
		}
	}
}

// «Ao receber»: o mesmo período não fecha duas vezes, mas cada recebimento em períodos diferentes é pago uma vez; desfazer libera de novo.
func TestComissoesFechamentoAoReceber(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Comissao Receber")
	f := montarComissoes(t, h, c)
	ctx := context.Background()
	// Bruno: 100 recebidos em março (10,00) e 150 em abril (15,00), cada um pago uma vez
	r := fechar(t, c, "2020-03-01", "2020-03-31", f.bruno)
	expect(t, r, 201)
	marco := r.M()["fechamentos"].([]any)[0].(map[string]any)
	if marco["total"] != "10.00" {
		t.Fatalf("março: %v", marco)
	}
	expect(t, fechar(t, c, "2020-03-01", "2020-03-31", f.bruno), 409)
	expect(t, fechar(t, c, "2020-03-20", "2020-04-30", f.bruno), 409) // sobreposto: só vale no «ao receber»
	pr := c.do("GET", "/v1/vendas/comissoes/fechamento/previa?de=2020-03-01&ate=2020-03-31&vendedor_id="+f.bruno, nil).M()
	if v := pr["vendedores"].([]any)[0].(map[string]any); v["situacao"] != "ja_fechado" {
		t.Fatalf("prévia sobreposta: %v", v)
	}
	r = fechar(t, c, "2020-04-01", "2020-04-30", f.bruno)
	expect(t, r, 201)
	abril := r.M()["fechamentos"].([]any)[0].(map[string]any)
	if abril["total"] != "15.00" || abril["lancamento_id"] == marco["lancamento_id"] {
		t.Fatalf("abril: %v", abril)
	}
	var contas int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM lancamentos WHERE descricao LIKE 'Comissões de Bruno%' AND cancelado_em IS NULL`).Scan(&contas)
	if contas != 2 {
		t.Fatalf("contas do Bruno: %d", contas)
	}
	// desfazer março e fechar de novo: volta a valer, uma conta só
	expect(t, c.do("POST", "/v1/vendas/comissoes/fechamentos/"+marco["id"].(string)+"/desfazer", nil), 200)
	r = fechar(t, c, "2020-03-01", "2020-03-31", f.bruno)
	expect(t, r, 201)
	if r.M()["fechamentos"].([]any)[0].(map[string]any)["total"] != "10.00" {
		t.Fatalf("refechar: %v", r.M())
	}
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM lancamentos WHERE descricao LIKE 'Comissões de Bruno%' AND cancelado_em IS NULL`).Scan(&contas)
	if contas != 2 {
		t.Fatalf("contas do Bruno depois de refechar: %d", contas)
	}
	// avisos: baixa estornada depois do fechamento (ao receber) e intervalo sem fechar (Ana, integral, fechou março)
	h.db.Sys.Exec(ctx, `UPDATE lancamento_baixas SET estornada_em = now() WHERE data = '2020-03-15'`)
	pr = c.do("GET", "/v1/vendas/comissoes/fechamento/previa?de=2020-04-01&ate=2020-04-30&vendedor_id="+f.bruno, nil).M()
	avisos := pr["vendedores"].([]any)[0].(map[string]any)["avisos"].([]any)
	if len(avisos) == 0 || !strings.Contains(avisos[0].(string), "estornad") || !strings.Contains(avisos[0].(string), "Bruno Reis") {
		t.Fatalf("aviso de baixa estornada: %v", avisos)
	}
	expect(t, fechar(t, c, "2020-03-01", "2020-03-31", f.ana), 201)
	pr = c.do("GET", "/v1/vendas/comissoes/fechamento/previa?de=2020-04-05&ate=2020-04-30&vendedor_id="+f.ana, nil).M()
	avisos = pr["vendedores"].([]any)[0].(map[string]any)["avisos"].([]any)
	if len(avisos) == 0 || !strings.Contains(avisos[0].(string), "intervalo") {
		t.Fatalf("aviso de intervalo: %v", avisos)
	}
}

// Saldo negativo: nada é pago, o valor fica como saldo a descontar e sai no próximo fechamento, mesmo sem movimento no período.
func TestComissoesFechamentoSaldoADescontar(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Comissao Saldo")
	f := montarComissoes(t, h, c)
	ctx := context.Background()
	// devolução total da V2 (1,09) feita em abril: abril da Ana = V3 (0,55) − 1,09 = −0,54
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": f.v2, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "2"}}}), 201)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE devolucoes SET created_at = '2020-04-20 12:00-03' WHERE pedido_id = $1`, f.v2); err != nil {
		t.Fatal(err)
	}
	pr := c.do("GET", "/v1/vendas/comissoes/fechamento/previa?de=2020-04-01&ate=2020-04-30&vendedor_id="+f.ana, nil).M()
	v := pr["vendedores"].([]any)[0].(map[string]any)
	if v["situacao"] != "sem_saldo" || v["total"] != "-0.54" || pr["qtd_fechar"].(float64) != 0 {
		t.Fatalf("abril sem saldo: %v", v)
	}
	r := fechar(t, c, "2020-04-01", "2020-04-30", f.ana)
	expect(t, r, 201)
	if r.M()["saldos_gerados"].(float64) != 1 || len(r.M()["fechamentos"].([]any)) != 0 {
		t.Fatalf("saldo: %v", r.M())
	}
	var pagar int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM lancamentos WHERE descricao LIKE 'Comissões de Ana%'`).Scan(&pagar)
	if pagar != 0 {
		t.Fatal("sem saldo não gera conta a pagar")
	}
	// repetir abril não duplica o saldo
	expect(t, fechar(t, c, "2020-04-01", "2020-04-30", f.ana), 409)
	// maio sem nenhum movimento: a Ana ainda aparece, com o saldo a descontar
	pr = c.do("GET", "/v1/vendas/comissoes/fechamento/previa?de=2020-05-01&ate=2020-05-31", nil).M()
	v = pr["vendedores"].([]any)[0].(map[string]any)
	if v["nome"] != "Ana Lima" || v["saldo_anterior"] != "0.54" || v["situacao"] != "sem_saldo" || v["total"] != "-0.54" {
		t.Fatalf("maio sem movimento: %v", v)
	}
	// venda lançada tarde no período de abril (que virou saldo) e devolvida nele: a venda é paga e o estorno não se perde
	rl := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": f.cliente, "vendedor_id": f.ana, "data": "2020-04-25", "situacao_id": f.sitVen["Concretizada"],
		"itens": []map[string]any{{"item_id": f.arroz, "quantidade": "1"}}})
	expect(t, rl, 201)
	tarde := rl.M()["id"].(string)
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": tarde, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 201)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE devolucoes SET created_at = '2020-04-28 12:00-03' WHERE pedido_id = $1`, tarde); err != nil {
		t.Fatal(err)
	}
	// abril foi fechado (virou saldo) na manhã do mesmo dia 28: a devolução veio depois do fechamento, como no uso real
	if _, err := h.db.Sys.Exec(ctx, `UPDATE comissao_saldos SET gerado_em = '2020-04-28 09:00-03' WHERE vendedor_id = $1`, f.ana); err != nil {
		t.Fatal(err)
	}
	// maio com uma venda de 1,09: desconta os 0,54 do mês anterior
	expect(t, c.do("POST", "/v1/vendas", map[string]any{"cliente_id": f.cliente, "vendedor_id": f.ana, "data": "2020-05-10", "situacao_id": f.sitVen["Concretizada"],
		"itens": []map[string]any{{"item_id": f.arroz, "quantidade": "2"}}}), 201)
	r = fechar(t, c, "2020-05-01", "2020-05-31", f.ana)
	expect(t, r, 201)
	fc := r.M()["fechamentos"].([]any)[0].(map[string]any)
	// bruto 1,09 (venda de maio) + 0,55 (venda tardia de abril); estorno 0,55 (devolução tardia de abril); saldo anterior 0,54
	if fc["total"] != "0.55" || fc["saldo_anterior"] != "0.54" || fc["bruto"] != "1.64" || fc["estornos"] != "0.55" {
		t.Fatalf("maio descontado: %v", fc)
	}
	// desfazer maio devolve o saldo
	expect(t, c.do("POST", "/v1/vendas/comissoes/fechamentos/"+fc["id"].(string)+"/desfazer", nil), 200)
	pr = c.do("GET", "/v1/vendas/comissoes/fechamento/previa?de=2020-05-01&ate=2020-05-31&vendedor_id="+f.ana, nil).M()
	if v = pr["vendedores"].([]any)[0].(map[string]any); v["saldo_anterior"] != "0.54" || v["situacao"] != "fechar" {
		t.Fatalf("saldo devolvido: %v", v)
	}
}

// Dois fechamentos ao mesmo tempo: um vence, o outro é recusado, e só nasce uma conta a pagar.
func TestComissoesFechamentoConcorrente(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Comissao Concorrente")
	f := montarComissoes(t, h, c)
	codigos := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() { codigos <- fechar(t, c, "2020-03-01", "2020-03-31", f.ana).Status }()
	}
	a, b := <-codigos, <-codigos
	if !((a == 201 && b == 409) || (a == 409 && b == 201)) {
		t.Fatalf("esperava um 201 e um 409, veio %d e %d", a, b)
	}
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lancamentos WHERE descricao LIKE 'Comissões de Ana%' AND cancelado_em IS NULL`).Scan(&n)
	if n != 1 {
		t.Fatalf("contas geradas: %d", n)
	}
}

// Fechamento de comissões lê tudo num snapshot só: o que outra transação grava no meio não aparece na mesma transação (db.TxSnapshot),
// ao contrário da Tx comum (read committed), e a prévia vê os mesmos valores antes e depois.
func TestComissoesFechamentoLeNumSnapshotSo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Comissao Snapshot")
	_ = montarComissoes(t, h, c)
	ctx := context.Background()
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM tenants WHERE nome = $1`, "Loja Comissao Snapshot").Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	pctx := authctx.With(ctx, authctx.Principal{TenantID: tenant, Perms: []string{"*"}})
	nome := func(tx pgx.Tx) string {
		var n string
		if err := tx.QueryRow(ctx, `SELECT nome FROM lojas ORDER BY created_at LIMIT 1`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	mudar := func(novo string) {
		if _, err := h.db.Sys.Exec(ctx, `UPDATE lojas SET nome = $2 WHERE tenant_id = $1`, tenant, novo); err != nil {
			t.Fatal(err)
		}
	}
	err := h.db.TxSnapshot(pctx, func(tx pgx.Tx) error {
		antes := nome(tx)
		mudar("Mudou no meio do snapshot")
		if depois := nome(tx); depois != antes {
			t.Errorf("TxSnapshot viu a mudança no meio: %q -> %q", antes, depois)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = h.db.Tx(pctx, func(tx pgx.Tx) error {
		antes := nome(tx)
		mudar("Mudou de novo")
		if depois := nome(tx); depois == antes {
			t.Error("a Tx comum devia ver a mudança (read committed): o teste não distingue os dois níveis")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// a prévia (leitura consistente) devolve os mesmos valores de sempre
	r := c.do("GET", "/v1/vendas/comissoes/fechamento/previa?de=2020-03-01&ate=2020-03-31", nil)
	expect(t, r, 200)
	if r.M()["total"] != "11.64" {
		t.Fatalf("prévia: %v", r.M())
	}
}

// Fechamentos «sem saldo» de períodos que se sobrepõem, ao mesmo tempo, para um vendedor «ao receber»: o fechamento sem saldo nunca
// toca a numeração nem a conta a pagar, então só a trava de FecharComissoes impede que o segundo confira a sobreposição num snapshot
// velho e grave as mesmas vendas duas vezes. Vale um 201 e o resto 409, e uma linha de saldo só.
func TestComissoesFechamentoSemSaldoSobrepostoConcorrente(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Comissao Trava")
	f := montarComissoes(t, h, c)
	ctx := context.Background()
	// saldo anterior de 500 do Bruno (ao receber): qualquer período dele termina «sem saldo» e vira saldo a descontar
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO comissao_saldos (tenant_id, vendedor_id, periodo_de, periodo_ate, valor, gerado_por)
		SELECT f.tenant_id, f.id, '2020-02-01', '2020-02-29', 500, 'semente' FROM funcionarios f WHERE f.id = $1`, f.bruno); err != nil {
		t.Fatal(err)
	}
	// os três cobrem a baixa de 15/03 e se sobrepõem entre si
	periodos := [][2]string{{"2020-03-01", "2020-03-31"}, {"2020-03-10", "2020-04-30"}, {"2020-03-15", "2020-03-20"}}
	codigos := make(chan int, len(periodos))
	for _, p := range periodos {
		go func() { codigos <- fechar(t, c, p[0], p[1], f.bruno).Status }()
	}
	var criados, recusados int
	for range periodos {
		switch st := <-codigos; st {
		case 201:
			criados++
		case 409:
			recusados++
		default:
			t.Errorf("status inesperado no fechamento concorrente: %d", st)
		}
	}
	if criados != 1 || recusados != len(periodos)-1 {
		t.Fatalf("esperava 1 fechamento e %d recusas, veio %d e %d", len(periodos)-1, criados, recusados)
	}
	var saldos, fechamentos int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM comissao_saldos WHERE vendedor_id = $1 AND gerado_por <> 'semente'`, f.bruno).Scan(&saldos)
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM comissao_fechamentos WHERE vendedor_id = $1 AND desfeito_em IS NULL`, f.bruno).Scan(&fechamentos)
	if saldos != 1 || fechamentos != 0 {
		t.Fatalf("saldos novos do Bruno: %d (esperava 1), fechamentos: %d (esperava 0)", saldos, fechamentos)
	}
}

// TxSnapshotRepetindo (usada por FecharComissoes) refaz só quando o Postgres pede (serialização ou deadlock), com a transação
// inteira de novo; esgotadas as tentativas devolve 409 «tente de novo», nunca o erro cru do banco (500); outro erro sai na hora.
func TestTxSnapshotRepetindo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja TxSnapshot Repete")
	_ = montarComissoes(t, h, c)
	ctx := context.Background()
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM tenants WHERE nome = $1`, "Loja TxSnapshot Repete").Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	pctx := authctx.With(ctx, authctx.Principal{TenantID: tenant, Perms: []string{"*"}})
	serializacao := &pgconn.PgError{Code: "40001"}
	deadlock := &pgconn.PgError{Code: "40P01"}

	n := 0
	if err := h.db.TxSnapshotRepetindo(pctx, 5, func(pgx.Tx) error {
		n++
		switch n {
		case 1:
			return serializacao
		case 2:
			return deadlock
		}
		return nil
	}); err != nil || n != 3 {
		t.Fatalf("devia refazer duas vezes e passar na terceira: err=%v tentativas=%d", err, n)
	}

	n = 0
	err := h.db.TxSnapshotRepetindo(pctx, 4, func(pgx.Tx) error { n++; return serializacao })
	if ae, ok := apperr.As(err); !ok || ae.Kind != apperr.KindConflict || !strings.Contains(ae.Msg, "Tente novamente") || n != 4 {
		t.Fatalf("sem tentativas sobrando devia ser 409 «tente de novo» depois de 4 tentativas: err=%v tentativas=%d", err, n)
	}

	n = 0
	outro := apperr.Conflict("regra de negócio")
	if err := h.db.TxSnapshotRepetindo(pctx, 5, func(pgx.Tx) error { n++; return outro }); err != outro || n != 1 {
		t.Fatalf("erro que não é de serialização não se repete: err=%v tentativas=%d", err, n)
	}
}

// O fechamento pago em parte informa quanto já foi pago, pela API e pelo MCP: os totais «a pagar» e «pagas» saem daí.
func TestComissoesFechamentoValorPago(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Comissao Parcial")
	f := montarComissoes(t, h, c)
	r := fechar(t, c, "2020-03-01", "2020-03-31", f.bruno)
	expect(t, r, 201)
	fech := r.M()["fechamentos"].([]any)[0].(map[string]any)
	if fech["total"] != "10.00" || fech["valor_pago"] != "0.00" || fech["pagamento"] != "em_aberto" {
		t.Fatalf("fechamento sem baixa: %v", fech)
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+fech["lancamento_id"].(string)+"/baixas", map[string]any{"data": br.Hoje(), "valor": "4,00"}), 200)
	var lista []map[string]any
	c.do("GET", "/v1/vendas/comissoes/fechamentos", nil).JSON(&lista)
	if len(lista) != 1 || lista[0]["total"] != "10.00" || lista[0]["valor_pago"] != "4.00" || lista[0]["pagamento"] != "parcial" {
		t.Fatalf("fechamento pago em parte: %v", lista)
	}
	// a chave só de leitura vê a comissão do funcionário ligado a quem a criou (SEG-20): aqui, o vendedor do fechamento
	semVinculoFuncionario(t, h, c)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE funcionarios SET user_id = $1 WHERE id = $2`, c.do("GET", "/v1/auth/me", nil).M()["user_id"], f.bruno); err != nil {
		t.Fatal(err)
	}
	res, err := h.sessaoMCP(t, c).CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_fechamentos_comissoes", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"valor_pago":"4.00"`) {
		t.Fatalf("listar_fechamentos_comissoes: %v %s", err, textoMCP(res))
	}
}

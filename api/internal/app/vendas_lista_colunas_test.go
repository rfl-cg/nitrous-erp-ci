package app_test

import (
	"context"
	"testing"
)

// Lista rica (02/12/2026): colunas opcionais pedidas em `colunas`, margem só com relatorios.custos.ver e prévia rápida.
func TestListaColunasOpcionais(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Lista Rica")
	x := montarVendas(t, c)
	b := x.b
	ctx := context.Background()

	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08",
		"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "2", "valor_unit": "15,60"}},
		"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "31,20", "forma_id": x.formaDinheiro}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)

	linha := func(cli *client, cols string) map[string]any {
		var l struct{ Items []map[string]any }
		rr := cli.do("GET", "/v1/vendas?colunas="+cols, nil)
		expect(t, rr, 200)
		rr.JSON(&l)
		if len(l.Items) != 1 {
			t.Fatalf("itens: %v", l.Items)
		}
		return l.Items[0]
	}
	// sem `colunas`, nada extra (o conjunto padrão da lista não muda)
	l := linha(c, "")
	for _, k := range []string{"notas", "pagamento", "entrega", "itens_qtd", "margem_pct", "atividade", "canal_nome"} {
		if _, ok := l[k]; ok {
			t.Fatalf("campo %s veio sem ser pedido: %v", k, l)
		}
	}

	// uma nota e uma carga de entrega ligadas à venda (inserção direta: o ciclo fiscal tem testes próprios)
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, numero, status, pedido_id, token)
		SELECT gen_random_uuid(), tenant_id, loja_id, 55, 321, 'autorizada', id, 'tok-lista-rica' FROM pedidos WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	l = linha(c, "nfe,pagamento,origem,itens,margem,atividade")
	notas := l["notas"].([]any)
	if len(notas) != 1 || notas[0].(map[string]any)["numero"].(float64) != 321 || notas[0].(map[string]any)["status"] != "autorizada" || notas[0].(map[string]any)["modelo"].(float64) != 55 {
		t.Fatalf("notas: %v", l["notas"])
	}
	pg := l["pagamento"].(map[string]any)
	if pg["situacao"] != "aberto" || pg["total"] != "31.20" || pg["restante"] != "31.20" || len(pg["formas"].([]any)) != 1 {
		t.Fatalf("pagamento em aberto: %v", pg)
	}
	if l["canal_nome"] != "Presencial" || l["itens_qtd"].(float64) != 1 || l["margem_pct"] != "23.08" {
		t.Fatalf("origem/itens/margem: %v", l)
	}
	if a := l["atividade"].(map[string]any); a["verbo"] == "" || a["tipo"] == "" {
		t.Fatalf("atividade: %v", a)
	}

	// baixa parcial e total nos lançamentos do financeiro (quando a situação lançou)
	var nl int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM lancamentos WHERE origem = 'venda' AND origem_id = $1`, id).Scan(&nl)
	if nl > 0 {
		h.db.Sys.Exec(ctx, `UPDATE lancamentos SET valor_pago = 10 WHERE origem = 'venda' AND origem_id = $1`, id)
		if p := linha(c, "pagamento")["pagamento"].(map[string]any); p["situacao"] != "parcial" || p["pago"] != "10.00" || p["restante"] != "21.20" {
			t.Fatalf("parcial: %v", p)
		}
		h.db.Sys.Exec(ctx, `UPDATE lancamentos SET valor_pago = valor WHERE origem = 'venda' AND origem_id = $1`, id)
		if p := linha(c, "pagamento")["pagamento"].(map[string]any); p["situacao"] != "pago" || p["restante"] != "0.00" {
			t.Fatalf("pago: %v", p)
		}
	}

	// entrega: uma carga em separação e depois em rota
	var ent string
	if err := h.db.Sys.QueryRow(ctx, `INSERT INTO entregas (tenant_id, loja_id, numero, entregador_id, status)
		SELECT p.tenant_id, p.loja_id, 1, f.id, 'separando' FROM pedidos p, funcionarios f WHERE p.id = $1 AND f.tenant_id = p.tenant_id LIMIT 1 RETURNING id::text`, id).Scan(&ent); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO entrega_paradas (tenant_id, entrega_id, pedido_id, ordem) SELECT tenant_id, id, $2, 1 FROM entregas WHERE id = $1`, ent, id); err != nil {
		t.Fatal(err)
	}
	for _, c2 := range [][2]string{{"separando", "a_separar"}, {"pronta", "separado"}, {"em_rota", "em_rota"}} {
		h.db.Sys.Exec(ctx, `UPDATE entregas SET status = $2 WHERE id = $1`, ent, c2[0])
		if e := linha(c, "separacao")["entrega"].(map[string]any); e["status"] != c2[1] {
			t.Fatalf("entrega %s: %v", c2[0], e)
		}
	}
	h.db.Sys.Exec(ctx, `UPDATE entrega_paradas SET status = 'entregue' WHERE entrega_id = $1`, ent)
	if e := linha(c, "separacao")["entrega"].(map[string]any); e["status"] != "entregue" {
		t.Fatalf("entregue: %v", e)
	}

	// quem não vê custo pede a margem e não recebe (a regra é do service)
	g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Vendedor Lista", "permissoes": []string{"vendas.vendas.ver", "vendas.auxiliares.ver"}})
	expect(t, g, 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vendedor", "email": "lista.vendedor@nitrous.test", "lojas": []string{b.loja}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
	u := login(t, h, "lista.vendedor@nitrous.test", "senha-forte-123")
	w := linha(u, "margem,itens")
	if _, ok := w["margem_pct"]; ok || w["itens_qtd"].(float64) != 1 {
		t.Fatalf("margem vazou ou itens sumiram: %v", w)
	}

	// prévia rápida
	var pv map[string]any
	rr := c.do("GET", "/v1/vendas/"+id+"/previa", nil)
	expect(t, rr, 200)
	rr.JSON(&pv)
	if len(pv["itens"].([]any)) != 1 || pv["itens_mais"].(float64) != 0 || pv["total"] != "31.20" || pv["pagamento"] == nil || len(pv["notas"].([]any)) != 1 || pv["entrega"] == nil {
		t.Fatalf("prévia: %v", pv)
	}
	expect(t, c.do("GET", "/v1/orcamentos/"+id+"/previa", nil), 404) // é uma venda, não um orçamento

	// quem só vê orçamentos não lê a prévia da venda, e a loja que a pessoa não acessa fica fechada
	go2 := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Só Orçamentos", "permissoes": []string{"vendas.orcamentos.ver"}})
	expect(t, go2, 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Orçamentista", "email": "lista.orcamentos@nitrous.test", "lojas": []string{b.loja}, "acesso": map[string]any{"permitir": true, "grupo_id": go2.M()["id"], "senha": "senha-forte-123"}}), 201)
	so := login(t, h, "lista.orcamentos@nitrous.test", "senha-forte-123")
	expect(t, so.do("GET", "/v1/vendas/"+id+"/previa", nil), 403)
	expect(t, so.do("GET", "/v1/vendas?colunas=pagamento", nil), 403)
	filial := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Lista"})
	expect(t, filial, 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Da Filial", "email": "lista.filial@nitrous.test", "lojas": []any{filial.M()["id"]}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
	fu := login(t, h, "lista.filial@nitrous.test", "senha-forte-123")
	expect(t, fu.do("GET", "/v1/vendas/"+id+"/previa", nil), 403)

	// venda cancelada: sem lançamento ativo, não sobra «Em aberto» (a nota e a carga postas à mão saem antes, para não travar)
	h.db.Sys.Exec(ctx, `UPDATE notas_fiscais SET status = 'cancelada' WHERE pedido_id = $1`, id)
	h.db.Sys.Exec(ctx, `UPDATE entregas SET status = 'cancelada' WHERE id = $1`, ent)
	expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 200)
	// (a cancelada só aparece na lista filtrando pela situação)
	if p, ok := linha(c, "pagamento&situacao_id="+x.sitVen["Cancelada"])["pagamento"]; ok {
		t.Fatalf("venda cancelada não tem pagamento: %v", p)
	}

	// isolamento: outra empresa não vê a prévia nem as colunas
	o, _ := h.empresa("Lista Rica B")
	expect(t, o.do("GET", "/v1/vendas/"+id+"/previa", nil), 404)
	var vz struct{ Total int }
	o.do("GET", "/v1/vendas?colunas=nfe,pagamento,atividade", nil).JSON(&vz)
	if vz.Total != 0 {
		t.Fatal("B viu vendas da A")
	}
}

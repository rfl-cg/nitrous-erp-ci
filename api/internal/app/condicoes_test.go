package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// OE-11: condições de pagamento configuráveis e desconto por antecipação.

func pcEmissao(dias int, pct string) map[string]any {
	return map[string]any{"base": "emissao", "dias": dias, "percentual": pct}
}

func condBody(nome string, over map[string]any, parcelas ...map[string]any) map[string]any {
	m := map[string]any{"nome": nome, "parcelas": parcelas}
	for k, v := range over {
		m[k] = v
	}
	return m
}

func cond30_60_90(nome string, over map[string]any) map[string]any {
	return condBody(nome, over, pcEmissao(30, "33.33"), pcEmissao(30+30, "33.33"), pcEmissao(90, "33.34"))
}

func criarCond(t *testing.T, c *client, body map[string]any) string {
	t.Helper()
	r := c.do("POST", "/v1/financeiro/condicoes-pagamento", body)
	expect(t, r, 200)
	return r.M()["id"].(string)
}

func diaDe(base string, n int) string {
	d, _ := time.Parse(time.DateOnly, base)
	return d.AddDate(0, 0, n).Format(time.DateOnly)
}

func TestCondicoesCadastroESimulacao(t *testing.T) {
	h := setup(t)
	l := novoCenarioLojas(t, h, "Condicoes Cadastro")
	c := l.admin
	vendedor := usuarioComLojas(t, h, c, "Vendedor Cond", []string{"vendas.vendas.criar"}, []string{l.lojaA})
	semNada := usuarioComLojas(t, h, c, "Sem Nada Cond", []string{"cadastros.clientes.ver"}, []string{l.lojaA})

	expect(t, h.anon().do("GET", "/v1/financeiro/condicoes-pagamento", nil), 401)
	expect(t, semNada.do("GET", "/v1/financeiro/condicoes-pagamento", nil), 403)
	expect(t, vendedor.do("POST", "/v1/financeiro/condicoes-pagamento", cond30_60_90("X", nil)), 403) // quem vende só escolhe

	// estado vazio: só "parcelas iguais" como hoje
	if l := lista(t, c, "/v1/financeiro/condicoes-pagamento"); len(l) != 0 {
		t.Fatalf("empresa nova sem condições: %v", l)
	}

	// percentuais precisam fechar 100
	r := c.do("POST", "/v1/financeiro/condicoes-pagamento", condBody("Fecha 95", nil, pcEmissao(0, "30"), pcEmissao(30, "35"), pcEmissao(60, "30")))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Faltam 5.00 %") {
		t.Fatalf("mensagem de 95 %%: %s", r.Body)
	}
	r = c.do("POST", "/v1/financeiro/condicoes-pagamento", condBody("Passa 105", nil, pcEmissao(0, "55"), pcEmissao(30, "50")))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Passam 5.00 %") {
		t.Fatalf("mensagem de 105 %%: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/financeiro/condicoes-pagamento", condBody("Sem parcelas", nil)), 422)
	expect(t, c.do("POST", "/v1/financeiro/condicoes-pagamento", condBody("Dia zero", nil, map[string]any{"base": "dia_fixo", "dias": 0, "percentual": "100"})), 422)
	expect(t, c.do("POST", "/v1/financeiro/condicoes-pagamento", cond30_60_90("Desc 100", map[string]any{"desconto_pct": "100"})), 422)
	expect(t, c.do("POST", "/v1/financeiro/condicoes-pagamento", cond30_60_90("Marcadas sem marca", map[string]any{"desconto_pct": "5", "desconto_parcelas": "marcadas"})), 422)
	expect(t, c.do("POST", "/v1/financeiro/condicoes-pagamento", condBody("Fim mes com meses", nil, map[string]any{"base": "fim_mes", "dias": 1, "meses": 2, "percentual": "100"})), 422)

	avista := criarCond(t, c, condBody("À vista", map[string]any{"padrao": true}, pcEmissao(0, "100")))
	id := criarCond(t, c, cond30_60_90("30/60/90", nil))
	expect(t, c.do("POST", "/v1/financeiro/condicoes-pagamento", cond30_60_90("30/60/90", nil)), 422) // nome repetido
	expect(t, c.do("POST", "/v1/financeiro/condicoes-pagamento", cond30_60_90("30/60/90 ", nil)), 422)

	// só uma padrão: a nova tira a anterior
	r = c.do("PUT", "/v1/financeiro/condicoes-pagamento/"+id, cond30_60_90("30/60/90", map[string]any{"padrao": true}))
	expect(t, r, 200)
	ls := lista(t, c, "/v1/financeiro/condicoes-pagamento")
	if len(ls) != 2 || ls[0]["id"] != id || ls[0]["padrao"] != true || ls[1]["padrao"] != false {
		t.Fatalf("a padrão vem primeiro e é uma só: %v", ls)
	}
	// inativa não pode ser a padrão; ao inativar, deixa de ser
	expect(t, c.do("PUT", "/v1/financeiro/condicoes-pagamento/"+id, cond30_60_90("30/60/90", map[string]any{"padrao": true, "ativa": false})), 422)
	expect(t, c.do("PUT", "/v1/financeiro/condicoes-pagamento/"+id, cond30_60_90("30/60/90", map[string]any{"ativa": false})), 200)
	if n := len(lista(t, c, "/v1/financeiro/condicoes-pagamento?ativas=true")); n != 1 {
		t.Fatalf("só as ativas: %d", n)
	}
	if n := len(lista(t, c, "/v1/financeiro/condicoes-pagamento?busca=VISTA")); n != 1 {
		t.Fatalf("busca por parte do nome: %d", n)
	}
	expect(t, c.do("PUT", "/v1/financeiro/condicoes-pagamento/"+id, cond30_60_90("30/60/90", map[string]any{"ativa": true})), 200)
	expect(t, c.do("PUT", "/v1/financeiro/condicoes-pagamento/"+uuid.NewString(), cond30_60_90("Fantasma", nil)), 404)

	// quem vende enxerga (para escolher)
	if n := len(lista(t, vendedor, "/v1/financeiro/condicoes-pagamento?ativas=true")); n != 2 {
		t.Fatalf("o vendedor vê as condições: %d", n)
	}

	// duplicar
	r = c.do("POST", "/v1/financeiro/condicoes-pagamento/"+id+"/duplicar", nil)
	expect(t, r, 200)
	if r.M()["nome"] != "30/60/90 (cópia)" || r.M()["padrao"] != false || len(r.M()["parcelas"].([]any)) != 3 {
		t.Fatalf("cópia: %s", r.Body)
	}
	r = c.do("POST", "/v1/financeiro/condicoes-pagamento/"+id+"/duplicar", nil)
	expect(t, r, 200)
	if r.M()["nome"] != "30/60/90 (cópia 2)" {
		t.Fatalf("segunda cópia: %s", r.Body)
	}
	_ = avista

	// simulação da salva: 100,01 não divide em centavos exatos; o resto vai na última
	r = c.do("POST", "/v1/financeiro/condicoes-pagamento/simulacao", map[string]any{"condicao_id": id, "valor": "100,01", "emissao": "2026-11-18"})
	expect(t, r, 200)
	var sim struct {
		Valida    bool
		Conferido bool
		Total     string
		Parcelas  []map[string]any
	}
	r.JSON(&sim)
	if !sim.Valida || !sim.Conferido || sim.Total != "100.01" || len(sim.Parcelas) != 3 || sim.Parcelas[0]["valor"] != "33.33" || sim.Parcelas[1]["valor"] != "33.33" || sim.Parcelas[2]["valor"] != "33.35" ||
		sim.Parcelas[0]["vencimento"] != "2026-12-18" || sim.Parcelas[2]["vencimento"] != "2027-02-16" {
		t.Fatalf("simulação: %s", r.Body)
	}
	// rascunho que não fecha: devolve a explicação, não erro
	r = c.do("POST", "/v1/financeiro/condicoes-pagamento/simulacao", map[string]any{"valor": "1000", "emissao": "2026-11-18",
		"condicao": condBody("Rascunho", nil, pcEmissao(0, "30"), pcEmissao(30, "35"), pcEmissao(60, "30"))})
	expect(t, r, 200)
	if r.M()["valida"] != false || r.M()["soma_pct"] != "95.00" || !strings.Contains(r.M()["mensagem"].(string), "100 %") {
		t.Fatalf("rascunho: %s", r.Body)
	}
	// rascunho com fim do mês e dia fixo
	r = c.do("POST", "/v1/financeiro/condicoes-pagamento/simulacao", map[string]any{"valor": "1000", "emissao": "2026-11-18",
		"condicao": condBody("Misto", map[string]any{"desconto_pct": "5"}, map[string]any{"base": "fim_mes", "dias": 28, "percentual": "50"},
			map[string]any{"base": "dia_fixo", "dias": 10, "meses": 2, "percentual": "50"})})
	expect(t, r, 200)
	r.JSON(&sim)
	if !sim.Valida || sim.Parcelas[0]["vencimento"] != "2026-12-28" || sim.Parcelas[1]["vencimento"] != "2027-01-10" || sim.Parcelas[0]["desconto_pct"] != "5.00" || sim.Parcelas[0]["desconto_ate"] != "2026-12-28" {
		t.Fatalf("misto: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/financeiro/condicoes-pagamento/simulacao", map[string]any{"valor": "0", "condicao_id": id}), 422)
	expect(t, c.do("POST", "/v1/financeiro/condicoes-pagamento/simulacao", map[string]any{"valor": "10"}), 422)

}

func TestCondicoesVendaECompraGeramParcelas(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Condicoes Docs")
	x := montarVendas(t, c)
	cond := criarCond(t, c, cond30_60_90("30/60/90 com 5 %", map[string]any{"desconto_pct": "5"}))
	inativa := criarCond(t, c, cond30_60_90("Antiga", map[string]any{"ativa": false}))

	venda := map[string]any{"cliente_id": x.cliente, "data": "2026-11-18", "situacao_id": x.sitVen["Em aberto"], "condicao_pagamento_id": cond,
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "100,01"}}}
	r := c.do("POST", "/v1/vendas", venda)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	var p struct {
		CondicaoPagamentoID string `json:"condicao_pagamento_id"`
		Condicao            string
		Parcelas            []map[string]any
	}
	r.JSON(&p)
	if p.CondicaoPagamentoID != cond || p.Condicao != "parcelado" || len(p.Parcelas) != 3 {
		t.Fatalf("venda por condição: %s", r.Body)
	}
	quer := [][3]string{{"2026-12-18", "33.33", "2026-12-18"}, {"2027-01-17", "33.33", "2027-01-17"}, {"2027-02-16", "33.35", "2027-02-16"}}
	for i, q := range quer {
		pc := p.Parcelas[i]
		if pc["vencimento"] != q[0] || pc["valor"] != q[1] || pc["desconto_pct"] != "5.00" || pc["desconto_ate"] != q[2] {
			t.Fatalf("parcela %d: %v", i+1, pc)
		}
	}

	// o desconto segue para o lançamento
	expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
	cs := contasDaOrigem(t, c, "receber", "venda", id)
	if len(cs) != 3 || cs[2]["valor"] != "33.35" {
		t.Fatalf("contas: %v", cs)
	}
	if n := contar(t, h, `SELECT count(*) FROM lancamentos WHERE origem_id = $1 AND desconto_antecip_pct = 5 AND desconto_antecip_ate = vencimento`, id); n != 3 {
		t.Fatalf("lançamentos com desconto por antecipação: %d", n)
	}

	// parcelas informadas valem como vierem (edição parcela a parcela), mantendo o desconto
	r = c.do("POST", "/v1/vendas", venda)
	expect(t, r, 201)
	id = r.M()["id"].(string) // a primeira já está concretizada (parcelas travadas): a edição vale numa venda em aberto
	edit := map[string]any{"cliente_id": x.cliente, "data": "2026-11-18", "condicao_pagamento_id": cond, "condicao": "parcelado",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "100,01"}}, "parcelas": []map[string]any{
			{"vencimento": "2026-12-20", "valor": "50,00", "desconto_pct": "5", "desconto_ate": "2026-12-20"},
			{"vencimento": "2027-01-20", "valor": "50,01"}}}
	r = c.do("PUT", "/v1/vendas/"+id, edit)
	expect(t, r, 200)
	// desconto com data depois do vencimento, ou só um dos dois: recusa
	edit["parcelas"] = []map[string]any{{"vencimento": "2026-12-20", "valor": "50,00", "desconto_pct": "5", "desconto_ate": "2026-12-21"}, {"vencimento": "2027-01-20", "valor": "50,01"}}
	expect(t, c.do("PUT", "/v1/vendas/"+id, edit), 422)
	edit["parcelas"] = []map[string]any{{"vencimento": "2026-12-20", "valor": "50,00", "desconto_pct": "5"}, {"vencimento": "2027-01-20", "valor": "50,01"}}
	expect(t, c.do("PUT", "/v1/vendas/"+id, edit), 422)

	// condição inativa ou de outra empresa não vale; sem condição, parcelas como sempre (sem desconto)
	expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
	if n := contar(t, h, `SELECT count(*) FROM lancamentos WHERE origem_id = $1 AND deleted_at IS NULL AND desconto_antecip_pct IS NOT NULL`, id); n != 1 {
		t.Fatalf("só a parcela editada com desconto: %d", n)
	}

	venda["condicao_pagamento_id"] = inativa
	expect(t, c.do("POST", "/v1/vendas", venda), 422)
	venda["condicao_pagamento_id"] = uuid.NewString()
	expect(t, c.do("POST", "/v1/vendas", venda), 422)
	delete(venda, "condicao_pagamento_id")
	venda["condicao"], venda["parcelas"] = "parcelado", []map[string]any{{"vencimento": "2026-12-10", "valor": "50,00"}, {"vencimento": "2027-01-10", "valor": "50,01"}}
	r = c.do("POST", "/v1/vendas", venda)
	expect(t, r, 201)
	if r.M()["condicao_pagamento_id"] != nil || r.M()["parcelas"].([]any)[0].(map[string]any)["desconto_pct"] != nil {
		t.Fatalf("sem condição não há desconto nem id: %s", r.Body)
	}

	// à vista por condição de uma parcela só
	avista := criarCond(t, c, condBody("À vista", nil, pcEmissao(0, "100")))
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-18", "condicao_pagamento_id": avista,
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "10,00"}}})
	expect(t, r, 201)
	if r.M()["condicao"] != "avista" || len(r.M()["parcelas"].([]any)) != 1 {
		t.Fatalf("à vista: %s", r.Body)
	}

	// limite de crédito (OE-06): a venda por condição soma o total a receber do mesmo jeito
	mp := clientePJ("42407426000104", "Cliente Limite Cond")
	mp["limite_credito"] = "50.00"
	r = c.do("POST", "/v1/clientes", mp)
	expect(t, r, 201)
	limitado := r.M()["id"].(string)
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": limitado, "data": "2026-11-18", "situacao_id": x.sitVen["Concretizada"], "condicao_pagamento_id": cond,
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "100,01"}}})
	expect(t, r, 409)

	// fechamento de período (OE-01)
	fecharArea(t, c, "vendas", "2026-11-10")
	expect(t, c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "condicao_pagamento_id": cond,
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "100,01"}}}), 409)

	// compra: sem parcelas, gera pela condição; a forma vira parcelado
	forn := fornecedor(t, c, "04221987000125", "Espumil Cond")
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	emAberto, confirmada := sits[0]["id"].(string), sits[2]["id"].(string)
	compra := map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-18", "situacao_id": emAberto, "condicao_pagamento_id": cond,
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "custo_unit": "100,01"}}}
	r = c.do("POST", "/v1/compras-produtos", compra)
	expect(t, r, 201)
	cid := r.M()["id"].(string)
	var cp struct {
		CondicaoPagamentoID string `json:"condicao_pagamento_id"`
		FormaPagamento      string `json:"forma_pagamento"`
		Parcelas            []map[string]any
	}
	r.JSON(&cp)
	if cp.CondicaoPagamentoID != cond || cp.FormaPagamento != "parcelado" || len(cp.Parcelas) != 3 || cp.Parcelas[2]["valor"] != "33.35" || cp.Parcelas[0]["desconto_pct"] != "5.00" || cp.Parcelas[0]["vencimento"] != "2026-12-18" {
		t.Fatalf("compra por condição: %s", r.Body)
	}
	expect(t, c.do("PUT", "/v1/compras-produtos/"+cid+"/situacao", map[string]any{"situacao_id": confirmada}), 200)
	if cs := contasDaOrigem(t, c, "pagar", "compra", cid); len(cs) != 3 {
		t.Fatalf("contas a pagar: %v", cs)
	}
	if n := contar(t, h, `SELECT count(*) FROM lancamentos WHERE origem_id = $1 AND desconto_antecip_pct = 5`, cid); n != 3 {
		t.Fatalf("contas a pagar com desconto: %d", n)
	}
	compra["condicao_pagamento_id"] = inativa
	expect(t, c.do("POST", "/v1/compras-produtos", compra), 422)

	// alçada de compra (OE-19): o total da compra, não o das parcelas, decide
	definirAlcada(t, c, "compra", "50,00", true, nil)
	compra["condicao_pagamento_id"], compra["situacao_id"] = cond, confirmada
	expect(t, c.do("POST", "/v1/compras-produtos", compra), 409)
	_ = ctx
}

func TestCondicoesAlcadaDePagamentoVeOTotalDoParcelamento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Condicoes Alcada")
	x := montarAlcada(t, c)
	cond := criarCond(t, c, cond30_60_90("30/60/90", nil))
	definirAlcada(t, c, "pagamento", "500,00", true, nil)
	body := x.compra(x.emAberto, "100") // 1000,00
	body["condicao_pagamento_id"] = cond
	r := c.do("POST", "/v1/compras-produtos", body)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": x.confirm}), 200)
	cs := contasDaOrigem(t, c, "pagar", "compra", id)
	if len(cs) != 3 || cs[0]["valor"] != "333.30" {
		t.Fatalf("contas: %v", cs)
	}
	// cada parcela (333,30) está abaixo da alçada, mas o parcelamento (1.000,00) não escapa dela
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+cs[0]["id"].(string)+"/baixas", map[string]any{}), 409)
}

func TestCondicoesPadraoDoClienteEDoFornecedor(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Condicoes Pessoas")
	outra, _ := h.empresa("Condicoes Pessoas Outra")
	cond := criarCond(t, c, cond30_60_90("30/60/90", nil))
	inativa := criarCond(t, c, cond30_60_90("Antiga", map[string]any{"ativa": false}))
	alheia := criarCond(t, outra, cond30_60_90("Da outra", nil))

	m := clientePJ("11222333000181", "Cliente Padrao")
	m["condicao_pagamento_id"] = cond
	r := c.do("POST", "/v1/clientes", m)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if r.M()["condicao_pagamento_id"] != cond {
		t.Fatalf("cliente criado: %s", r.Body)
	}
	// omitido mantém, vazio remove, inativa ou de outra empresa recusa
	delete(m, "condicao_pagamento_id")
	m["nome"] = "Cliente Padrao 2"
	expect(t, c.do("PUT", "/v1/clientes/"+id, m), 200)
	r = c.do("GET", "/v1/clientes/"+id, nil)
	if r.M()["condicao_pagamento_id"] != cond {
		t.Fatalf("omitido mantém: %s", r.Body)
	}
	m["condicao_pagamento_id"] = alheia
	expect(t, c.do("PUT", "/v1/clientes/"+id, m), 422)
	m["condicao_pagamento_id"] = "lixo"
	expect(t, c.do("PUT", "/v1/clientes/"+id, m), 422)
	m["condicao_pagamento_id"] = inativa // inativar a condição depois não trava o cadastro: a venda e a compra é que conferem a ativa
	expect(t, c.do("PUT", "/v1/clientes/"+id, m), 200)
	m["condicao_pagamento_id"] = ""
	expect(t, c.do("PUT", "/v1/clientes/"+id, m), 200)
	if r = c.do("GET", "/v1/clientes/"+id, nil); r.M()["condicao_pagamento_id"] != "" {
		t.Fatalf("vazio remove: %s", r.Body)
	}

	f := clientePJ("04221987000125", "Fornecedor Padrao")
	f["condicao_pagamento_id"] = cond
	r = c.do("POST", "/v1/fornecedores", f)
	expect(t, r, 201)
	if r.M()["condicao_pagamento_id"] != cond {
		t.Fatalf("fornecedor: %s", r.Body)
	}
	tr := clientePJ("42407426000104", "Transportadora Sem")
	tr["condicao_pagamento_id"] = cond
	r = c.do("POST", "/v1/transportadoras", tr)
	expect(t, r, 201)
	if n := contar(t, h, `SELECT count(*) FROM pessoas WHERE condicao_pagamento_id IS NOT NULL AND papel = 'transportadora'`); n != 0 {
		t.Fatalf("transportadora não tem condição padrão: %d", n)
	}
}

func TestCondicoesParcelamentoDoFinanceiro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Condicoes Financeiro")
	fin := montarFin(t, c)
	cond := criarCond(t, c, cond30_60_90("30/60/90 com 5 %", map[string]any{"desconto_pct": "5"}))
	body := fin.pagar(map[string]any{"competencia": "2026-11-18", "vencimento": "2026-11-18", "valor": "1.000,00",
		"parcelamento": map[string]any{"condicao_pagamento_id": cond}})
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", body)
	expect(t, r, 201)
	var l struct {
		ParcelasGrupo []map[string]any `json:"parcelas_grupo"`
	}
	r.JSON(&l)
	if len(l.ParcelasGrupo) != 3 || l.ParcelasGrupo[0]["valor"] != "333.30" || l.ParcelasGrupo[2]["valor"] != "333.40" || l.ParcelasGrupo[0]["vencimento"] != "2026-12-18" {
		t.Fatalf("parcelamento por condição: %s", r.Body)
	}
	if n := contar(t, h, `SELECT count(*) FROM lancamentos WHERE desconto_antecip_pct = 5 AND desconto_antecip_ate = vencimento`); n != 3 {
		t.Fatalf("desconto por antecipação nas parcelas: %d", n)
	}
	body["parcelamento"] = map[string]any{"condicao_pagamento_id": cond, "quantidade": 3}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", body), 422)
	body["parcelamento"] = map[string]any{"condicao_pagamento_id": uuid.NewString()}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", body), 422)
	// o parcelamento comum segue igual
	body["parcelamento"] = map[string]any{"quantidade": 2, "intervalo_dias": 30}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", body), 201)
}

func TestDescontoPorAntecipacaoNaBaixa(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novaCobranca(t, h, "Desconto Antecip")
	c := x.c
	x.politica(t, "2", "1", 0, true, false, "")
	cond := criarCond(t, c, condBody("2x com 5 % até o vencimento", map[string]any{"desconto_pct": "5"}, pcEmissao(30, "50"), pcEmissao(60, "50")))

	r := c.do("POST", "/v1/financeiro/contas-a-receber", x.fin.receber(map[string]any{"pessoa_id": x.cliente, "valor": "700,00", "competencia": dia(0),
		"vencimento": dia(0), "parcelamento": map[string]any{"condicao_pagamento_id": cond}}))
	expect(t, r, 201)
	var l struct {
		ParcelasGrupo []map[string]any `json:"parcelas_grupo"`
	}
	r.JSON(&l)
	p2 := l.ParcelasGrupo[1]["id"].(string)
	venc := l.ParcelasGrupo[1]["vencimento"].(string)
	desc := func(id, query string) map[string]any {
		r := c.do("GET", "/v1/financeiro/condicoes-pagamento/contas/"+id+"/desconto"+query, nil)
		expect(t, r, 200)
		return r.M()
	}
	// antes do vencimento: 5 % de 350, e o valor a pagar já sem o desconto
	d := desc(p2, "")
	if d["aplicavel"] != true || d["desconto"] != "17.50" || d["valor_a_pagar"] != "332.50" || d["ate"] != venc || d["percentual"] != "5.00" {
		t.Fatalf("hoje: %v", d)
	}
	// no último dia ainda vale; no dia seguinte não, e aí valem os encargos (nunca os dois)
	d = desc(p2, "?data="+venc)
	if d["aplicavel"] != true || d["desconto"] != "17.50" {
		t.Fatalf("no vencimento: %v", d)
	}
	if e := x.encargos(t, p2, "?data="+venc); e["total"] != "0.00" {
		t.Fatalf("encargos no vencimento: %v", e)
	}
	depois := diaDe(venc, 1)
	d = desc(p2, "?data="+depois)
	if d["aplicavel"] != false || d["desconto"] != "0.00" || d["motivo"] == "" {
		t.Fatalf("depois do vencimento: %v", d)
	}
	if e := x.encargos(t, p2, "?data="+depois); e["total"] == "0.00" {
		t.Fatalf("encargos depois do vencimento deveriam existir: %v", e)
	}
	// baixa parcial: desconto proporcional ao valor
	if d = desc(p2, "?valor=100,00"); d["desconto"] != "5.00" || d["valor_a_pagar"] != "95.00" {
		t.Fatalf("parcial: %v", d)
	}
	// o que a pessoa confirma vira o desconto concedido da baixa
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+p2+"/baixas", map[string]any{"valor": "350,00", "desconto": "17,50"}), 200)
	var concedido string
	if err := h.db.Sys.QueryRow(ctx, `SELECT desconto::text FROM lancamento_baixas WHERE lancamento_id = $1`, p2).Scan(&concedido); err != nil || concedido != "17.50" {
		t.Fatalf("desconto da baixa: %q %v", concedido, err)
	}
	if d = desc(p2, ""); d["aplicavel"] != false { // quitada
		t.Fatalf("conta quitada: %v", d)
	}
	// conta sem desconto por antecipação
	r = c.do("POST", "/v1/financeiro/contas-a-receber", x.fin.receber(map[string]any{"pessoa_id": x.cliente, "valor": "10,00", "vencimento": dia(10)}))
	expect(t, r, 201)
	if d = desc(r.M()["id"].(string), ""); d["aplicavel"] != false || d["motivo"] == "" {
		t.Fatalf("manual sem desconto: %v", d)
	}
	// vencimento antecipado depois de gerada: a janela nunca passa do vencimento atual
	p1 := l.ParcelasGrupo[0]["id"].(string)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE lancamentos SET vencimento = $2::date WHERE id = $1`, p1, dia(5)); err != nil {
		t.Fatal(err)
	}
	if d = desc(p1, "?data="+dia(6)); d["aplicavel"] != false || d["ate"] != dia(5) {
		t.Fatalf("janela presa ao vencimento: %v", d)
	}
	// data inválida
	expect(t, c.do("GET", "/v1/financeiro/condicoes-pagamento/contas/"+p1+"/desconto?data=ontem", nil), 422)
	expect(t, c.do("GET", "/v1/financeiro/condicoes-pagamento/contas/"+uuid.NewString()+"/desconto", nil), 404)

	// período fechado do financeiro (OE-01): a baixa com desconto segue recusada
	fecharArea(t, c, "financeiro", dia(-3))
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+p1+"/baixas", map[string]any{"data": dia(-5), "valor": "100,00", "desconto": "5,00"}), 409)

	// MCP: as três ferramentas chamam o mesmo service
	s := h.sessaoMCP(t, c)
	for nome, args := range map[string]map[string]any{
		"listar_condicoes_pagamento":    {"ativas": true},
		"simular_condicao_pagamento":    {"condicao_id": cond, "valor": "700,00", "emissao": dia(0)},
		"calcular_desconto_antecipacao": {"lancamento_id": p1, "data": dia(-2)},
	} {
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %+v", nome, err, res)
		}
		txt := textoMCP(res)
		if nome == "calcular_desconto_antecipacao" && !strings.Contains(txt, `"aplicavel":true`) {
			t.Fatalf("%s: %s", nome, txt)
		}
		if nome == "simular_condicao_pagamento" && !strings.Contains(txt, `"conferido":true`) {
			t.Fatalf("%s: %s", nome, txt)
		}
	}
}

func TestDescontoNaContaAPagarDaCompra(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Desconto Pagar")
	x := montarAlcada(t, c)
	cond := criarCond(t, c, condBody("1x 5 %", map[string]any{"desconto_pct": "5", "desconto_dias": 2}, pcEmissao(30, "100")))
	body := x.compra(x.emAberto, "10") // 100,00
	body["condicao_pagamento_id"] = cond
	body["data_emissao"] = dia(0)
	r := c.do("POST", "/v1/compras-produtos", body)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": x.confirm}), 200)
	conta := contasDaOrigem(t, c, "pagar", "compra", id)[0]
	lid, venc := conta["id"].(string), conta["vencimento"].(string)
	r = c.do("GET", "/v1/financeiro/condicoes-pagamento/contas/"+lid+"/desconto?data="+diaDe(venc, -2), nil)
	expect(t, r, 200)
	if r.M()["aplicavel"] != true || r.M()["desconto"] != "5.00" || r.M()["ate"] != diaDe(venc, -2) {
		t.Fatalf("até 2 dias antes: %s", r.Body)
	}
	r = c.do("GET", "/v1/financeiro/condicoes-pagamento/contas/"+lid+"/desconto?data="+diaDe(venc, -1), nil)
	if r.M()["aplicavel"] != false { // entre o fim da janela e o vencimento: sem desconto e sem encargos
		t.Fatalf("1 dia antes do vencimento: %s", r.Body)
	}
	// quem não vê contas a pagar nem a receber não vê a sugestão
	l := novoCenarioLojas(t, h, "Desconto Pagar Perm")
	sem := usuarioComLojas(t, h, l.admin, "Sem Fin", []string{"cadastros.clientes.ver"}, []string{l.lojaA})
	expect(t, sem.do("GET", "/v1/financeiro/condicoes-pagamento/contas/"+lid+"/desconto", nil), 403)
}

func TestIsolamentoCondicoes(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, adminA := h.empresa("Condicoes Iso A")
	b, adminB := h.empresa("Condicoes Iso B")
	tenA, tenB := tenantDe(t, h, adminA), tenantDe(t, h, adminB)
	cond := criarCond(t, a, cond30_60_90("30/60/90", map[string]any{"desconto_pct": "5"}))
	m := clientePJ("11222333000181", "Cliente Iso Cond")
	m["condicao_pagamento_id"] = cond
	r := a.do("POST", "/v1/clientes", m)
	expect(t, r, 201)
	pessoaA := r.M()["id"].(string)

	if n := len(lista(t, b, "/v1/financeiro/condicoes-pagamento")); n != 0 {
		t.Fatalf("B viu %d condição(ões) da A", n)
	}
	expect(t, b.do("GET", "/v1/financeiro/condicoes-pagamento/"+cond, nil), 404)
	expect(t, b.do("PUT", "/v1/financeiro/condicoes-pagamento/"+cond, cond30_60_90("Roubada", nil)), 404)
	expect(t, b.do("POST", "/v1/financeiro/condicoes-pagamento/"+cond+"/duplicar", nil), 404)
	expect(t, b.do("POST", "/v1/financeiro/condicoes-pagamento/simulacao", map[string]any{"condicao_id": cond, "valor": "10"}), 404)

	for _, tabela := range []string{"condicoes_pagamento", "condicao_parcelas"} {
		txEmpresa(t, h, tenB, false, func(ctx context.Context, tx pgx.Tx) error {
			var outras int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
				return err
			}
			if outras != 0 {
				return fmt.Errorf("a empresa B enxerga %d linha(s) de %s da A", outras, tabela)
			}
			return nil
		})
	}
	if n := contar(t, h, `SELECT count(*) FROM condicao_parcelas WHERE tenant_id = $1`, tenA); n != 3 {
		t.Fatalf("as parcelas da A sumiram: %d", n)
	}
	// FK composta: nada de apontar para a condição da outra empresa
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO condicao_parcelas (tenant_id, condicao_id, numero, percentual) VALUES ($1, $2, 9, 10)`, tenB, cond); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar a parcela: %v", err)
	}
	for _, sql := range []string{`UPDATE pessoas SET condicao_pagamento_id = $2 WHERE tenant_id = $1`, `UPDATE pedidos SET condicao_pagamento_id = $2 WHERE tenant_id = $1`, `UPDATE compras SET condicao_pagamento_id = $2 WHERE tenant_id = $1`} {
		_, err := h.db.Sys.Exec(ctx, sql, tenB, cond)
		if err != nil && !strings.Contains(err.Error(), "tenant_fk") {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	// a pessoa da A segue com a condição da A
	if n := contar(t, h, `SELECT count(*) FROM pessoas WHERE id = $1 AND condicao_pagamento_id = $2`, pessoaA, cond); n != 1 {
		t.Fatalf("pessoa da A: %d", n)
	}
	txEmpresa(t, h, tenB, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO condicoes_pagamento (id, tenant_id, nome) VALUES ($1, $2, 'Invasora')`, uuid.New(), tenA); err == nil {
			return fmt.Errorf("B gravou condição em nome da A")
		}
		return nil
	})
}

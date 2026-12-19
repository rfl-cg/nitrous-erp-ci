package app_test

import (
	"strings"
	"testing"
)

// OE-04: validade do orçamento em data, selo e filtro de vencidos, motivo de perda e o relatório de orçamentos por motivo.
func TestOrcamentoValidadeEMotivoDePerda(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Orcamento Validade")
	x := montarVendas(t, c)
	orc := func(data string, extra map[string]any) map[string]any {
		body := map[string]any{"cliente_id": x.cliente, "data": data, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}
		for k, v := range extra {
			body[k] = v
		}
		r := c.do("POST", "/v1/orcamentos", body)
		expect(t, r, 201)
		return r.M()
	}

	// padrão: sem validade em data, nada muda (o texto livre continua)
	o := orc("2026-11-08", map[string]any{"validade": "10 dias"})
	if o["validade"] != "10 dias" || o["validade_ate"] != "" || o["vencido"] != false || o["vence_em_dias"] != nil {
		t.Fatalf("orçamento sem data: %v", o)
	}
	// validade antes da data do orçamento é recusada
	expect(t, c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "validade_ate": "2026-11-01", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}), 422)

	// vencido: data antiga e validade passada
	velho := orc("2020-01-01", map[string]any{"validade_ate": "2020-01-10"})
	if velho["vencido"] != true || velho["validade_ate"] != "2020-01-10" || velho["vence_em_dias"].(float64) >= 0 {
		t.Fatalf("orçamento vencido: %v", velho)
	}
	futuro := orc("2026-11-08", map[string]any{"validade_ate": "2999-12-31"})
	if futuro["vencido"] != false || futuro["vence_em_dias"].(float64) <= 0 {
		t.Fatalf("orçamento válido: %v", futuro)
	}
	// a situação não muda sozinha
	if velho["situacao"].(map[string]any)["nome"] != "Em aberto" {
		t.Fatalf("situação: %v", velho["situacao"])
	}

	// lista: selo e filtro "vencidos"
	var l struct{ Items []map[string]any }
	c.do("GET", "/v1/orcamentos?vencidos=true", nil).JSON(&l)
	if len(l.Items) != 1 || l.Items[0]["id"] != velho["id"] || l.Items[0]["vencido"] != true {
		t.Fatalf("filtro vencidos: %v", l.Items)
	}
	c.do("GET", "/v1/orcamentos", nil).JSON(&l)
	if len(l.Items) != 3 {
		t.Fatalf("lista completa: %d", len(l.Items))
	}

	// validade padrão em dias (configuração): vale só para orçamento novo sem nenhuma validade
	var cfg map[string]any
	c.do("GET", "/v1/vendas-config", nil).JSON(&cfg)
	cfg["validade_dias"] = 7
	expect(t, c.do("PUT", "/v1/vendas-config", cfg), 200)
	p := orc("2026-11-08", nil)
	if p["validade_ate"] != "2026-11-15" {
		t.Fatalf("validade padrão: %v", p["validade_ate"])
	}
	rotaValidade := "/v1/orcamentos/" + p["id"].(string)
	atualizado := c.do("PUT", rotaValidade, map[string]any{
		"cliente_id": x.cliente, "data": "2026-11-08", "validade_ate": "2026-11-20", "versao": p["atualizado_em"],
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}},
	})
	expect(t, atualizado, 200)
	if atualizado.M()["validade_ate"] != "2026-11-20" {
		t.Fatalf("validade editada: %v", atualizado.M()["validade_ate"])
	}
	expect(t, c.do("PUT", rotaValidade+"/situacao", map[string]any{
		"situacao_id": x.sitOrc["Concretizado"], "versao": atualizado.M()["atualizado_em"],
	}), 200)
	if q := orc("2026-11-08", map[string]any{"validade": "texto livre"}); q["validade_ate"] != "" {
		t.Fatalf("com texto livre não preenche: %v", q["validade_ate"])
	}

	// motivos de perda: lista da empresa
	expect(t, c.do("POST", "/v1/motivos-perda", map[string]any{"nome": "Preço"}), 201)
	r := c.do("POST", "/v1/motivos-perda", map[string]any{"nome": "Concorrente"})
	expect(t, r, 201)
	conc := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/motivos-perda", map[string]any{"nome": "Preço"}), 422)
	var ms []map[string]any
	c.do("GET", "/v1/motivos-perda", nil).JSON(&ms)
	if len(ms) != 2 {
		t.Fatalf("motivos: %v", ms)
	}
	id := velho["id"].(string)
	r = c.do("PUT", "/v1/orcamentos/"+id+"/motivo-perda", map[string]any{"motivo_id": conc})
	expect(t, r, 200)
	if r.M()["motivo_perda"] != "Concorrente" {
		t.Fatalf("motivo registrado: %v", r.M()["motivo_perda"])
	}
	expect(t, c.do("DELETE", "/v1/motivos-perda/"+conc, nil), 409) // em uso
	c.do("GET", "/v1/orcamentos?motivo_perda_id="+conc, nil).JSON(&l)
	if len(l.Items) != 1 || l.Items[0]["motivo_perda"] != "Concorrente" {
		t.Fatalf("filtro por motivo: %v", l.Items)
	}

	// relatório R-12 por motivo
	rel := gerarRel(t, c, "/v1/relatorios/orcamentos?loja_id=todas&de=2019-01-01&ate=2030-12-31&colunas=cliente,data,motivo&motivo_perda_id="+conc)
	m := rel.mapas()
	if len(m) != 1 || m[0]["motivo"] != "Concorrente" {
		t.Fatalf("relatório por motivo: %v", m)
	}
	all := gerarRel(t, c, "/v1/relatorios/orcamentos?loja_id=todas&de=2019-01-01&ate=2030-12-31").mapas()
	if len(all) < 4 {
		t.Fatalf("relatório sem filtro: %d", len(all))
	}

	// remover o motivo libera a exclusão; venda gerada deixa de ser orçamento vencido
	expect(t, c.do("PUT", "/v1/orcamentos/"+id+"/motivo-perda", map[string]any{}), 200)
	expect(t, c.do("DELETE", "/v1/motivos-perda/"+conc, nil), 204)
	r = c.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{})
	if r.Status == 200 || r.Status == 201 {
		if r.M()["vencido"] != false {
			t.Fatalf("depois de virar venda não vence mais: %s", r.Body)
		}
	}
	// outro orçamento não aceita o motivo de outra empresa
	b, _ := h.empresa("Orcamento Validade B")
	r = b.do("POST", "/v1/motivos-perda", map[string]any{"nome": "Prazo"})
	expect(t, r, 201)
	expect(t, c.do("PUT", "/v1/orcamentos/"+futuro["id"].(string)+"/motivo-perda", map[string]any{"motivo_id": r.M()["id"]}), 422)
	if strings.Contains(string(c.do("GET", "/v1/motivos-perda", nil).Body), "Prazo") {
		t.Fatal("a empresa A viu o motivo da B")
	}
}

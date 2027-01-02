package app_test

import (
	"encoding/json"
	"strings"
	"testing"
)

// regraGrupoTrib é uma regra geral de um grupo de tributação com o ICMS informado (CSOSN no Simples, CST no regime normal).
func regraGrupoTrib(situacao string) []map[string]any {
	return []map[string]any{{"ufs": []string{}, "icms": map[string]any{"situacao": situacao, "origem": 0}, "ipi": map[string]any{"situacao": ""},
		"pis": map[string]any{"situacao": "01", "aliquota": "0.65"}, "cofins": map[string]any{"situacao": "01", "aliquota": "3"},
		"ibscbs": map[string]any{"situacao": "000", "cbs": map[string]any{}, "ibs_estadual": map[string]any{}, "ibs_municipal": map[string]any{}}}}
}

func criarGrupoTrib(t *testing.T, c *client, nome, situacao string) string {
	t.Helper()
	r := c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": nome, "regras": regraGrupoTrib(situacao)})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

// fiscal-54: a regra fiscal do grupo de produtos vale na nota para o produto sem regra própria (produto > grupo > natureza). Produto
// com regra própria, sem grupo ou em grupo sem regras sai exatamente como antes.
func TestFiscalRegraDoGrupoDeProdutos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Regra de Grupo")
	x := montarFiscal(t, c)
	idPropria := criarGrupoTrib(t, c, "Regra Propria", "103")
	criarGrupoTrib(t, c, "Regra Categoria", "300")
	idBalcao := criarGrupoTrib(t, c, "Regra Balcao", "400")

	criarGrupoProdutos := func(nome string, pai any) string {
		r := c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": nome, "pai_id": pai})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	mercearia := criarGrupoProdutos("Mercearia", nil)
	sub := criarGrupoProdutos("Grãos", mercearia)
	vazio := criarGrupoProdutos("Sem regras", nil)
	novo := func(nome, grupo string, regras []map[string]any) string {
		extra := map[string]any{"ncm": "10063021", "origem": 0, "valor_venda": "20.00", "grupo_id": grupo}
		if regras != nil {
			extra["regras_fiscais"] = regras
		}
		r := c.do("POST", "/v1/produtos", produto(x.b, nome, extra))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	herdado := novo("Herdado", mercearia, nil)
	proprio := novo("Proprio", mercearia, []map[string]any{{"grupo_tributacao": "Regra Propria", "cfop_interno": "5403"}})
	outraNatureza := novo("Só balcão", mercearia, []map[string]any{{"grupo_tributacao": "Regra Propria", "cfop_interno": "5403", "natureza": "Venda balcão"}})
	semRegra := novo("Em grupo vazio", vazio, nil)
	neto := novo("Em subgrupo", sub, nil)

	calcular := func(modelo, natureza, item string) (string, map[string]any) {
		t.Helper()
		var dest map[string]any
		if modelo == "nfe" {
			dest = destCompleto
		}
		corpo := notaBody(x, natureza, dest, "1", "100")
		corpo["emissao"] = "2026-11-20T10:00"
		corpo["itens"] = []map[string]any{{"item_id": item, "quantidade": "1", "valor_unit": "100"}}
		r := c.do("POST", "/v1/fiscal/"+modelo+"/calcular", corpo)
		expect(t, r, 200)
		it := r.M()["itens"].([]any)[0].(map[string]any)
		b, _ := json.Marshal(it)
		return string(b), it
	}
	const venda, balcao = "Venda de mercadoria", "Venda balcão"
	casos := []struct{ modelo, natureza, item string }{}
	for _, m := range []string{"nfe", "nfce"} {
		for _, n := range []string{venda, balcao} {
			for _, item := range []string{x.arroz, herdado, proprio, outraNatureza, semRegra, neto} {
				casos = append(casos, struct{ modelo, natureza, item string }{m, n, item})
			}
		}
	}
	antes := make([]string, len(casos))
	for i, k := range casos {
		antes[i], _ = calcular(k.modelo, k.natureza, k.item)
	}

	// A regra entra no grupo de produtos; a segunda, segmentada, vale só na natureza «Venda balcão».
	expect(t, c.do("PUT", "/v1/grupos-produtos/"+mercearia, map[string]any{"nome": "Mercearia", "regras_fiscais": []map[string]any{
		{"grupo_tributacao": "Regra Categoria", "cfop_interno": "5405", "cfop_interestadual": "6404"},
		{"grupo_tributacao": "regra balcao", "cfop_interno": "5401", "natureza": balcao},
	}}), 200)

	for i, k := range casos {
		depois, it := calcular(k.modelo, k.natureza, k.item)
		if k.item != herdado {
			if depois != antes[i] {
				t.Fatalf("%s %s item %d mudou sem regra de grupo aplicável:\n%s\n%s", k.modelo, k.natureza, i, antes[i], depois)
			}
			continue
		}
		nome, cfop := "Regra Categoria", "5405"
		if k.natureza == balcao {
			nome, cfop = "Regra Balcao", "5401"
		}
		if it["grupo_nome"] != nome || it["cfop"] != cfop {
			t.Fatalf("%s %s: esperava %s/%s, veio %v/%v", k.modelo, k.natureza, nome, cfop, it["grupo_nome"], it["cfop"])
		}
	}
	// A nota gravada usa o mesmo motor da pré-visualização.
	corpo := notaBody(x, venda, destCompleto, "1", "100")
	corpo["itens"] = []map[string]any{{"item_id": herdado, "quantidade": "1", "valor_unit": "100"}}
	r := c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, r, 201)
	if it := r.M()["itens"].([]any)[0].(map[string]any); it["grupo_nome"] != "Regra Categoria" || it["cfop"] != "5405" {
		t.Fatalf("nota gravada: %v", it)
	}

	// O grupo de tributação usado só pela regra do grupo de produtos não pode ser renomeado nem excluído (o vínculo é pelo nome, sem
	// diferenciar maiúsculas). O «Balcao» não está em nenhuma nota gravada, então só esse vínculo o segura.
	r = c.do("PUT", "/v1/fiscal/tributacoes/"+idBalcao, map[string]any{"nome": "Outro nome", "regras": regraGrupoTrib("400")})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "grupo de produtos") {
		t.Fatalf("renomear: %s", r.Body)
	}
	expect(t, c.do("PUT", "/v1/fiscal/tributacoes/"+idBalcao, map[string]any{"nome": "Regra Balcao", "regras": regraGrupoTrib("400")}), 200)
	r = c.do("DELETE", "/v1/fiscal/tributacoes/"+idBalcao, nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "grupo de produtos") {
		t.Fatalf("excluir: %s", r.Body)
	}
	expect(t, c.do("PUT", "/v1/grupos-produtos/"+mercearia, map[string]any{"nome": "Mercearia"}), 200)
	expect(t, c.do("DELETE", "/v1/fiscal/tributacoes/"+idBalcao, nil), 204)
	expect(t, c.do("DELETE", "/v1/fiscal/tributacoes/"+idPropria, nil), 409) // segue em uso por produtos
}

// A antecipação parcial da compra lê a mesma regra que a nota: produto do grupo com saída por ST (CST 60) não antecipa.
func TestFiscalRegraDoGrupoNaAntecipacaoParcial(t *testing.T) {
	h := setup(t)
	c, b, _, confirmada := lojaNaBahia(t, h, "Antecipacao Regra de Grupo", 3)
	sp := fornecedorEm(t, c, "04221987000125", "Fornecedor Paulista", "SP")
	criarGrupoTrib(t, c, "Saida por ST", "60")
	r := c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Bebidas", "regras_fiscais": []map[string]any{{"grupo_tributacao": "Saida por ST"}}})
	expect(t, r, 201)
	grupo := r.M()["id"].(string)
	comprar := func(nome string, extra map[string]any) any {
		t.Helper()
		r := c.do("POST", "/v1/produtos", produto(b, nome, extra))
		expect(t, r, 201)
		item := r.M()["id"].(string)
		r = c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": sp, "data_emissao": "2026-11-18", "situacao_id": confirmada, "forma_pagamento": "avista",
			"itens": []map[string]any{{"item_id": item, "quantidade": "10", "custo_unit": "100,00"}}})
		expect(t, r, 201)
		return r.M()["antecipacao_parcial"]
	}
	if a := comprar("Sem grupo", nil); a == nil {
		t.Fatal("produto sem grupo antecipa")
	}
	if a := comprar("Refrigerante", map[string]any{"grupo_id": grupo}); a != nil {
		t.Fatalf("a regra do grupo (ST) tira a antecipação: %v", a)
	}
	// A compra não tem natureza: regra só de transferência não decide a antecipação; regra de uma natureza de venda decide.
	segmentado := func(nome, natureza string) string {
		r := c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": nome, "regras_fiscais": []map[string]any{{"grupo_tributacao": "Saida por ST", "natureza": natureza}}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	if a := comprar("Só na transferência", map[string]any{"grupo_id": segmentado("Transferidos", "Transferência entre lojas")}); a == nil {
		t.Fatal("regra só de transferência não tira a antecipação")
	}
	if a := comprar("Só no balcão", map[string]any{"grupo_id": segmentado("De balcão", "venda BALCÃO")}); a != nil {
		t.Fatalf("regra de natureza de venda (ST) tira a antecipação: %v", a)
	}
}

package app_test

import (
	"context"
	"maps"
	"strings"
	"testing"
)

// fiscal-54 (revisão M1): a regra geral do produto ou do grupo de produtos só troca o CFOP de venda. Transferência, bonificação,
// remessa, compra e devolução ficam com o CFOP da natureza; a regra que nomeia a natureza vale.
func TestFiscalRegraNaoTrocaCFOPDeOutraOperacao(t *testing.T) {
	h, c, x := cenarioEmissao(t, "CFOP da regra por operação", comRoteiro(novoRoteiro()), false)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	grupoICMS(t, c, "Tributado 00", map[string]any{"situacao": "00", "origem": 0, "aliquota": "18"})

	for _, n := range []struct{ nome, interno, inter string }{{"Bonificação", "5910", "6910"}, {"Remessa", "5949", "6949"}} {
		r := c.do("POST", "/v1/fiscal/naturezas", map[string]any{"nome": n.nome, "tipo": "saida", "finalidade": 1, "consumidor_final": false,
			"atendimento": 0, "grupo_id": x.grupo["Transferência entre lojas"], "cfop_interno": n.interno, "cfop_interestadual": n.inter, "lojas": []string{x.b.loja}})
		expect(t, r, 201)
		x.natureza[n.nome] = r.M()["id"].(string)
	}
	regra := func(interno, inter string) []map[string]any {
		return []map[string]any{{"grupo_tributacao": "Tributado 00", "cfop_interno": interno, "cfop_interestadual": inter}}
	}
	segmentada := append(regra("5403", "6403"), map[string]any{"grupo_tributacao": "Tributado 00", "cfop_interno": "5409",
		"cfop_interestadual": "6409", "natureza": " Transferência entre lojas "})
	grupoProdutos := func(nome string, regras []map[string]any) string {
		r := c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": nome, "regras_fiscais": regras})
		expect(t, r, 201)
		if r.M()["avisos"] != nil {
			t.Fatalf("grupo de tributação cadastrado não avisa: %s", r.Body)
		}
		return r.M()["id"].(string)
	}
	mercearia := grupoProdutos("Mercearia", regra("5403", "6403"))
	bebidas := grupoProdutos("Bebidas", segmentada)
	frios := grupoProdutos("Frios", regra("5102", "6102"))
	novo := func(nome string, extra map[string]any) string {
		extra["ncm"], extra["origem"], extra["valor_venda"] = "10063021", 0, "20.00"
		r := c.do("POST", "/v1/produtos", produto(x.b, nome, extra))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	proprio := novo("Regra própria", map[string]any{"regras_fiscais": regra("5403", "6403")})
	herdado := novo("Regra do grupo", map[string]any{"grupo_id": mercearia})
	segProprio := novo("Segmentada própria", map[string]any{"regras_fiscais": segmentada})
	segHerdado := novo("Segmentada do grupo", map[string]any{"grupo_id": bebidas})
	stProprio := novo("Com ST, regra própria", map[string]any{"regras_fiscais": regra("5102", "6102")})
	stHerdado := novo("Com ST, regra do grupo", map[string]any{"grupo_id": frios})

	rj := maps.Clone(destCompleto)
	rj["uf"], rj["cidade"], rj["codigo_municipio"], rj["cep"] = "RJ", "Rio de Janeiro", "3304557", "20040002"
	delete(rj, "ie")
	calcular := func(natureza string, dest map[string]any, item string) (string, string) {
		t.Helper()
		corpo := notaBody(x, natureza, dest, "1", "100")
		corpo["emissao"] = "2026-11-20T10:00"
		corpo["itens"] = []map[string]any{{"item_id": item, "quantidade": "1", "valor_unit": "100"}}
		r := c.do("POST", "/v1/fiscal/nfe/calcular", corpo)
		expect(t, r, 200)
		it := r.M()["itens"].([]any)[0].(map[string]any)
		return it["cfop"].(string), it["impostos"].(map[string]any)["icms"].(map[string]any)["situacao"].(string)
	}
	casos := []struct{ natureza, interno, inter string }{
		{"Venda de mercadoria", "5403", "6403"}, {"Venda balcão", "5403", "6403"}, // a balcão é 5102/6108 na natureza
		{"Transferência entre lojas", "5152", "6152"}, {"Bonificação", "5910", "6910"}, {"Remessa", "5949", "6949"},
		{"Compra para comercialização", "1102", "2102"}, {"Devolução de venda", "1202", "2202"}, {"Devolução de compra", "5202", "6202"},
	}
	for _, k := range casos {
		for _, item := range []string{proprio, herdado} {
			if dentro, _ := calcular(k.natureza, destCompleto, item); dentro != k.interno {
				t.Errorf("%s interna: %s, esperado %s", k.natureza, dentro, k.interno)
			}
			if fora, _ := calcular(k.natureza, rj, item); fora != k.inter {
				t.Errorf("%s interestadual: %s, esperado %s", k.natureza, fora, k.inter)
			}
		}
	}
	for _, item := range []string{segProprio, segHerdado} {
		if cfop, _ := calcular("Transferência entre lojas", destCompleto, item); cfop != "5409" {
			t.Errorf("regra que nomeia a transferência: %s", cfop)
		}
		if cfop, _ := calcular("Venda de mercadoria", destCompleto, item); cfop != "5403" {
			t.Errorf("venda com regra geral: %s", cfop)
		}
	}

	// Produtos comprados com ST: a venda segue trocando para CST 60 e 5405; a transferência fica sem a troca.
	forn := fornecedor(t, c, "04221987000125", "Espumil")
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	comprar := func(item string, numero int, icms string) string {
		t.Helper()
		xml := string(xmlNFeTeste("04221987000125", "Espumil", cnpjLoja, "Mercado", numero, true))
		if icms != "" {
			xml = strings.Replace(xml, `<ICMS><ICMSSN102><orig>0</orig><CSOSN>102</CSOSN></ICMSSN102></ICMS>`, icms, 1)
		}
		r := c.upload("/v1/compras/xml", "compra.xml", []byte(xml))
		expect(t, r, 200)
		previa := r.M()
		r = c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "situacao_id": sits[2]["id"], "data_emissao": "2026-11-05",
			"nfe_chave": previa["nfe_chave"], "comprovante_xml": previa["comprovante_xml"],
			"itens": []map[string]any{{"item_id": item, "quantidade": "2", "custo_unit": "10", "n_item_xml": 1}}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	comprar(stProprio, 9101, icms10Compra)
	comprar(stHerdado, 9102, icms10Compra)
	for _, item := range []string{stProprio, stHerdado} {
		if cfop, sit := calcular("Venda de mercadoria", destCompleto, item); cfop != "5405" || sit != "60" {
			t.Errorf("venda de produto com ST: %s/%s", cfop, sit)
		}
	}

	// Transferência gerada entre lojas.
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Norte"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/fiscal/config?loja_id="+filial, configBody(map[string]any{"razao_social": "Mercado Fiscal Filial", "cnpj": "11444777000161",
		"ie": "555666777", "fantasia": "Filial", "uf": "MG", "cidade": "Belo Horizonte", "codigo_municipio": "3106200", "crt": 3})), 200)
	var itensTransf []map[string]any
	for _, id := range []string{proprio, herdado, stProprio, stHerdado} {
		itensTransf = append(itensTransf, map[string]any{"item_id": id, "quantidade": "1"})
	}
	r = c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": x.b.loja, "loja_destino_id": filial, "itens": itensTransf})
	expect(t, r, 201)
	r = c.do("POST", "/v1/fiscal/nfe/de-transferencia", map[string]any{"transferencia_id": r.M()["id"]})
	expect(t, r, 201)
	for _, l := range r.M()["itens"].([]any) {
		linha := l.(map[string]any)
		if sit := linha["impostos"].(map[string]any)["icms"].(map[string]any)["situacao"]; linha["cfop"] != "6152" || sit != "00" {
			t.Errorf("transferência gerada: %v/%v (%v)", linha["cfop"], sit, linha["descricao"])
		}
	}

	// Devolução de venda gerada: 1202, e 1411 quando a venda saiu com ST.
	var itensVenda []map[string]any
	for _, id := range []string{proprio, herdado, stProprio, stHerdado} {
		itensVenda = append(itensVenda, map[string]any{"item_id": id, "quantidade": "1", "valor_unit": "20"})
	}
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": itensVenda})
	expect(t, r, 201)
	pedido := r.M()["id"].(string)
	corpo := notaBody(x, "Venda de mercadoria", destCompleto, "1", "20")
	corpo["itens"] = itensVenda
	r = c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, r, 201)
	n := r.M()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET pedido_id=$2,status='autorizada',chave=$3 WHERE id=$1`,
		n["id"], pedido, chaveTeste(cnpjLoja, 55, 1, int(n["numero"].(float64)))); err != nil {
		t.Fatal(err)
	}
	var devolver []map[string]any
	for i := range itensVenda {
		devolver = append(devolver, map[string]any{"ordem": i + 1, "quantidade": "1"})
	}
	r = c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": pedido, "tipo": "devolucao", "destino": "vale", "itens": devolver})
	expect(t, r, 201)
	r = c.do("POST", rotaNFeDevolucao, map[string]any{"id": r.M()["id"], "tipo": "venda"})
	expect(t, r, 200)
	for i, l := range r.M()["itens"].([]any) {
		linha, quer := l.(map[string]any), "1202"
		if i >= 2 {
			quer = "1411"
		}
		if linha["cfop"] != quer {
			t.Errorf("devolução de venda, linha %d: %v, esperado %s", i+1, linha["cfop"], quer)
		}
	}

	// Devolução de compra gerada: 5202 ou 6202.
	for i, item := range []string{proprio, herdado} {
		compra := comprar(item, 9103+i, "")
		r = c.do("POST", "/v1/compras-produtos/"+compra+"/devolucoes", map[string]any{"itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}})
		expect(t, r, 201)
		r = c.do("POST", rotaNFeDevolucao, map[string]any{"id": r.M()["id"], "tipo": "compra"})
		expect(t, r, 200)
		if cfop := r.M()["itens"].([]any)[0].(map[string]any)["cfop"]; cfop != "5202" && cfop != "6202" {
			t.Errorf("devolução de compra: %v", cfop)
		}
	}
}

// fiscal-54 (revisão m1 e n1): nome de grupo de tributação desconhecido avisa só na regra nova, sem bloquear; o vínculo pelo nome
// ignora maiúsculas e espaços, na contagem de produtos como no motor.
func TestFiscalRegraComNomeDeGrupoLivre(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Nome livre de grupo")
	b := carregarBase(t, c)
	id := criarGrupoTrib(t, c, "Tributado Livre", "102")

	regras := []map[string]any{{"grupo_tributacao": "Não existe"}}
	r := c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Antigos", "regras_fiscais": regras})
	expect(t, r, 201)
	if a, _ := r.M()["avisos"].([]any); len(a) != 1 || !strings.Contains(a[0].(string), "Não existe") {
		t.Fatalf("aviso no cadastro novo: %s", r.Body)
	}
	grupo := r.M()["id"].(string)
	r = c.do("PUT", "/v1/grupos-produtos/"+grupo, map[string]any{"nome": "Antigos", "regras_fiscais": regras})
	expect(t, r, 200)
	if r.M()["avisos"] != nil {
		t.Fatalf("regra já salva não avisa: %s", r.Body)
	}

	r = c.do("POST", "/v1/produtos", produto(b, "Com nome em outra caixa", map[string]any{"regras_fiscais": []map[string]any{{"grupo_tributacao": " tributado LIVRE "}}}))
	expect(t, r, 201)
	if r.M()["avisos"] != nil {
		t.Fatalf("caixa e espaços não são nome desconhecido: %s", r.Body)
	}
	r = c.do("PUT", "/v1/fiscal/tributacoes/"+id, map[string]any{"nome": "Outro", "regras": regraGrupoTrib("102")})
	expect(t, r, 422)
	expect(t, c.do("DELETE", "/v1/fiscal/tributacoes/"+id, nil), 409)
	// Mudar só maiúsculas não quebra o vínculo.
	expect(t, c.do("PUT", "/v1/fiscal/tributacoes/"+id, map[string]any{"nome": "TRIBUTADO LIVRE", "regras": regraGrupoTrib("102")}), 200)
}

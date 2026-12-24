package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// Achados da revisão do sped-58: saldo de produto que virou grade ou foi excluído, item sem NCM só no K200, uso e consumo sem
// crédito de ICMS e de PIS/Cofins, e ST sem crédito no VL_ITEM e no VL_MERC.

type escritorio58 struct {
	h      *harness
	c, ce  *client
	x      cenarioFiscal
	tenant string
	corpo  map[string]any
}

func abrir58(t *testing.T, nome, email string) escritorio58 {
	t.Helper()
	h := setup(t)
	c, _ := h.empresa(nome)
	x := montarFiscal(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	tenant := ctTenant(t, h, nome)
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador "+nome, emailContador(email), nil), senhaContador, true)
	return escritorio58{h: h, c: c, ce: abrirEmpresa(t, ct, tenant), x: x, tenant: tenant,
		corpo: map[string]any{"competencia": "2026-03", "loja_id": x.b.loja, "cod_receita": "0806", "vencimento": "2026-04-09"}}
}

func (e escritorio58) sql(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := e.h.db.Sys.Exec(context.Background(), q, args...); err != nil {
		t.Fatal(err)
	}
}

func (e escritorio58) gerar(t *testing.T) string {
	t.Helper()
	r := e.ce.do("POST", "/v1/contador/sped/icms-ipi", e.corpo)
	expect(t, r, 200)
	g := r.M()
	if g["gerado"] != true {
		t.Fatalf("geração: %s", r.Body)
	}
	arq := e.ce.do("GET", "/v1/contador/arquivos/"+g["id"].(string)+"/arquivo", nil)
	expect(t, arq, 200)
	return string(arq.Body)
}

// pendencia é a pendência com o código (e, se dado, com o trecho no texto ou na referência) na resposta da checagem.
func (e escritorio58) pendencia(t *testing.T, caminho, codigo, contem string) (gravidade, texto string) {
	t.Helper()
	r := e.ce.do("POST", caminho, e.corpo)
	expect(t, r, 200)
	var out struct {
		Pendencias []struct{ Gravidade, Codigo, Texto, Referencia string } `json:"pendencias"`
	}
	if err := json.Unmarshal(r.Body, &out); err != nil {
		t.Fatal(err)
	}
	for _, p := range out.Pendencias {
		if p.Codigo == codigo && strings.Contains(p.Texto+p.Referencia, contem) {
			return p.Gravidade, p.Texto + " [" + p.Referencia + "]"
		}
	}
	return "", ""
}

// registros58 devolve os campos de cada linha do registro (campo 1 = REG).
func registros58(arq, reg string) [][]string {
	var out [][]string
	for _, l := range strings.Split(arq, "\n") {
		if strings.HasPrefix(l, "|"+reg+"|") {
			out = append(out, strings.Split(strings.TrimRight(l, "\r"), "|"))
		}
	}
	return out
}

func (e escritorio58) produto(t *testing.T, nome string, extra map[string]any) (id, codigo string) {
	t.Helper()
	r := e.c.do("POST", "/v1/produtos", produto(e.x.b, nome, extra))
	expect(t, r, 201)
	return r.M()["id"].(string), r.M()["codigo"].(string)
}

// F1 e F2: o pai que virou grade não entra no H010 nem no K200 (só as variações); o produto excluído depois do fim do mês entra.
func TestSPED58SaldoDeGradeEExcluido(t *testing.T) {
	e := abrir58(t, "Contab Grade", "grade58")
	ncm := map[string]any{"ncm": "10063021"}
	virou, codVirou := e.produto(t, "Camisa antiga", ncm)
	depois, codDepois := e.produto(t, "Bermuda", ncm)
	fora, codFora := e.produto(t, "Boné", ncm)
	e.sql(t, `UPDATE estoque_movimentos SET created_at = '2026-03-10 12:00-03' WHERE tenant_id = $1`, e.tenant)
	paraGrade := func(id, nome, cod string) {
		t.Helper()
		expect(t, e.c.do("PUT", "/v1/produtos/"+id, produto(e.x.b, nome, map[string]any{"ncm": "10063021", "codigo": cod, "possui_variacoes": true,
			"variacoes": []map[string]any{{"variacao": "M", "estoque": []map[string]any{{"loja_id": e.x.b.loja, "atual": "3"}}}}})), 200)
	}
	paraGrade(virou, "Camisa antiga", codVirou)
	paraGrade(depois, "Bermuda", codDepois)
	// a «Camisa» virou grade dentro de março (o saldo do pai ficou congelado); a «Bermuda», só depois do fim do mês
	e.sql(t, `UPDATE itens SET created_at = '2026-03-15 12:00-03' WHERE tenant_id = $1 AND pai_id = $2`, e.tenant, virou)
	expect(t, e.c.do("DELETE", "/v1/produtos/"+fora, nil), 204)
	expect(t, e.c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "efd_bloco_k": true})), 200)
	e.corpo["incluir_inventario"] = true

	arq := e.gerar(t)
	for _, c := range []struct {
		cod, qtd string
		quer     bool
		nome     string
	}{
		{codVirou, "8,000", false, "pai que já era grade no fim do mês"},
		{codDepois, "8,000", true, "produto que só virou grade depois"},
		{codFora, "8,000", true, "excluído depois do fim do mês"},
	} {
		k := strings.Contains(arq, "|K200|31032026|"+c.cod+"|"+c.qtd+"|")
		h := strings.Contains(arq, "|H010|"+c.cod+"|UN|"+c.qtd+"|")
		if k != c.quer || h != c.quer {
			t.Errorf("%s (%s): K200=%v H010=%v, queria %v\n%s", c.nome, c.cod, k, h, c.quer, arq[:min(len(arq), 4000)])
		}
	}
	if !strings.Contains(arq, "|0200|"+codFora+"|") { // o arquivo é Latin-1: confere pelo código
		t.Errorf("0200 do produto excluído:\n%s", arq[:strings.Index(arq, "|C001|")])
	}

	// excluído antes do fim do mês: não estava no estoque na data
	e.sql(t, `UPDATE itens SET deleted_at = '2026-03-20 12:00-03' WHERE tenant_id = $1 AND id = $2`, e.tenant, fora)
	if arq := e.gerar(t); strings.Contains(arq, "|K200|31032026|"+codFora+"|") {
		t.Errorf("excluído no meio do mês ainda no K200")
	}
}

// F4: produto sem NCM que só está no K200 não bloqueia o arquivo (Guia 3.2.3, 0200, campo 08); importado continua bloqueando.
func TestSPED58K200SemNCM(t *testing.T) {
	e := abrir58(t, "Contab SemNCM", "semncm58")
	_, cod := e.produto(t, "Vassoura", map[string]any{"origem": 0})
	e.sql(t, `UPDATE estoque_movimentos SET created_at = '2026-03-10 12:00-03' WHERE tenant_id = $1`, e.tenant)
	expect(t, e.c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "efd_bloco_k": true})), 200)
	arq := e.gerar(t)
	if !strings.Contains(arq, "|K200|31032026|"+cod+"|8,000|") {
		t.Errorf("K200 do item sem NCM:\n%s", arq)
	}
	if g, texto := e.pendencia(t, "/v1/contador/sped/checar", "item_ncm", "Vassoura"); g != "aviso" {
		t.Errorf("item sem NCM só no K200: %q %s", g, texto)
	}
	// importado: o NCM é obrigatório, segue bloqueando
	e.produto(t, "Lanterna importada", map[string]any{"origem": 1})
	e.sql(t, `UPDATE estoque_movimentos SET created_at = '2026-03-10 12:00-03' WHERE tenant_id = $1`, e.tenant)
	if g, texto := e.pendencia(t, "/v1/contador/sped/checar", "item_ncm", "Lanterna"); g != "bloqueante" {
		t.Errorf("importado sem NCM: %q %s", g, texto)
	}
}

// Uso e consumo marcado na compra: sem crédito de ICMS (LC 87/96, art. 33, I) nem de PIS/Cofins, CFOP 1556/1407 e CST x90; ST e
// FCP-ST sem crédito somados ao VL_ITEM e ao VL_MERC (Guia 3.2.3, C100, pergunta 3).
func TestSPED58UsoConsumoSemCredito(t *testing.T) {
	e := abrir58(t, "Contab UsoConsumo", "uso58")
	semearSPED(t, e.h, e.tenant, e.x.b.loja, "2026-03", "10063021")
	// o fornecedor destaca PIS/Cofins tributados; o frete é por conta da loja, sem valor na nota
	e.sql(t, `UPDATE notas_compras SET xml = replace(replace(xml, '<CST>50</CST>', '<CST>01</CST>'), '<modFrete>9</modFrete>', '<modFrete>1</modFrete>') WHERE tenant_id = $1`, e.tenant)
	const cnpjForn = "45723174000110"
	// segunda nota: dois itens com ST e FCP-ST
	det := func(n, cprod string) string {
		return `<det nItem="` + n + `"><prod><cProd>` + cprod + `</cProd><cEAN>SEM GTIN</cEAN><xProd>Bebida ` + cprod + `</xProd><NCM>22021000</NCM><CFOP>5401</CFOP><uCom>UN</uCom><qCom>5.0000</qCom><vProd>100.00</vProd></prod>
<imposto><ICMS><ICMS10><orig>0</orig><CST>10</CST><vBC>100.00</vBC><pICMS>18.00</pICMS><vICMS>18.00</vICMS><vBCST>140.00</vBCST><pICMSST>18.00</pICMSST><vICMSST>7.20</vICMSST><vBCFCPST>140.00</vBCFCPST><pFCPST>2.00</pFCPST><vFCPST>2.80</vFCPST></ICMS10></ICMS></imposto></det>`
	}
	chaveST := chaveDe(int(seq.Add(1)) * 100)
	xml := `<nfeProc><NFe><infNFe Id="NFe` + chaveST + `" versao="4.00"><ide><mod>55</mod><serie>1</serie><nNF>88</nNF></ide><emit><CNPJ>` + cnpjForn + `</CNPJ><xNome>Fornecedor SPED</xNome><IE>5555</IE><enderEmit><xLgr>Rua F</xLgr><nro>1</nro><xBairro>Centro</xBairro><cMun>2927408</cMun></enderEmit></emit>` +
		det("1", "REVENDA") + det("2", "COPA") +
		`<total><ICMSTot><vBC>200.00</vBC><vICMS>36.00</vICMS><vBCST>280.00</vBCST><vST>14.40</vST><vFCPST>5.60</vFCPST><vProd>200.00</vProd><vNF>220.00</vNF></ICMSTot></total><transp><modFrete>9</modFrete></transp></infNFe></NFe></nfeProc>`
	e.sql(t, `INSERT INTO notas_compras (id, tenant_id, loja_id, tipo, chave, numero, serie, emissao, fornecedor_nome, fornecedor_documento, valor_total, xml)
		VALUES (gen_random_uuid(), $1, $2, 'nfe', $3, '88', '1', '2026-03-06', 'Fornecedor SPED', $5, 220, $4)`, e.tenant, e.x.b.loja, chaveST, xml, cnpjForn)
	// a nota 77 ganha o mesmo fornecedor e o Id, para a tela da compra conseguir ler o XML dela
	e.sql(t, `UPDATE notas_compras SET fornecedor_documento = $2, xml = replace(replace(xml, '44555666000100', $2), '<infNFe>', '<infNFe Id="NFe' || chave || '" versao="4.00">') WHERE tenant_id = $1 AND numero = '77'`, e.tenant, cnpjForn)
	var chave string
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT chave FROM notas_compras WHERE tenant_id = $1 AND numero = '77'`, e.tenant).Scan(&chave); err != nil {
		t.Fatal(err)
	}

	antes := e.gerar(t)
	const semMarca = "|C190|000|1102|18,00|100,00|100,00|18,00|"
	if !strings.Contains(antes, semMarca) {
		t.Fatalf("antes de marcar: %s", antes)
	}
	const contrib = "/v1/contador/sped/contribuicoes/checar"
	creditoPIS := func() any {
		t.Helper()
		r := e.ce.do("POST", contrib, map[string]any{"competencia": "2026-03"})
		expect(t, r, 200)
		return r.M()["resumo"].(map[string]any)["pis_credito"]
	}
	if c := creditoPIS(); c == "0.00" {
		t.Fatalf("crédito de PIS antes de marcar: %v", c)
	}

	// a marca é a da tela da compra (YT-01): a linha vira o serviço «Uso e consumo», ligada ao item da NF-e
	r := e.c.do("POST", "/v1/servicos/uso-consumo", nil)
	expect(t, r, 200)
	uc := r.M()["id"].(string)
	forn := e.c.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Fornecedor SPED", "documento": cnpjForn})
	expect(t, forn, 201)
	revenda, _ := e.produto(t, "Refrigerante de revenda", map[string]any{"ncm": "22021000"})
	comprar := func(chave string, n int, outros ...map[string]any) {
		t.Helper()
		var nota string
		if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT xml FROM notas_compras WHERE tenant_id = $1 AND chave = $2`, e.tenant, chave).Scan(&nota); err != nil {
			t.Fatal(err)
		}
		lido := e.c.upload("/v1/compras/xml", "nota.xml", []byte(nota))
		expect(t, lido, 200)
		expect(t, e.c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn.M()["id"], "data_emissao": "2026-03-06", "nfe_chave": chave,
			"comprovante_xml": lido.M()["comprovante_xml"],
			"itens":           append([]map[string]any{{"item_id": uc, "quantidade": "5", "custo_unit": "20", "n_item_xml": n, "uso_consumo": true, "detalhes": "material da loja"}}, outros...)}), 201)
	}
	comprar(chave, 1)
	// a compra da nota 88 é mista: tem a linha de uso e consumo e a de revenda
	comprar(chaveST, 2, map[string]any{"item_id": revenda, "quantidade": "5", "custo_unit": "20"})

	// chave da ST desligada: só o ICMS muda nas linhas marcadas
	arq := e.gerar(t)
	if !strings.Contains(arq, "|C190|090|1556|0,00|100,00|0,00|0,00|") || strings.Contains(arq, semMarca) {
		t.Errorf("C190 do uso e consumo:\n%s", arq)
	}
	for _, c := range registros58(arq, "C170") {
		if c[11] == "1556" && (c[10] != "090" || c[13] != "0,00" || c[14] != "0,00" && c[14] != "0" || c[15] != "0,00" || c[7] != "100,00") {
			t.Errorf("C170 1556: %v", c)
		}
	}
	for _, c := range registros58(arq, "C100") {
		if c[8] == "77" && (c[16] != "100,00" || c[21] != "0,00" || c[22] != "0,00") {
			t.Errorf("C100 da nota 77: %v", c)
		}
		if c[8] == "88" && (c[21] != "100,00" || c[22] != "18,00") {
			t.Errorf("C100 da nota 88: %v", c)
		}
	}
	if !strings.Contains(arq, "|C190|090|1407|") {
		t.Errorf("CFOP do uso e consumo com ST:\n%s", arq)
	}
	// E110: dos créditos sobra o da linha de revenda (18,00)
	if e110 := registros58(arq, "E110"); len(e110) != 1 || e110[0][6] != "18,00" {
		t.Errorf("créditos do E110: %v", e110)
	}
	g, texto := e.pendencia(t, "/v1/contador/sped/checar", "uso_consumo_sem_credito", "")
	if g != "aviso" || !strings.Contains(texto, "2 linhas") || !strings.Contains(texto, "36,00") {
		t.Errorf("aviso do uso e consumo: %q %s", g, texto)
	}
	if c := creditoPIS(); c != "0.00" {
		t.Errorf("crédito de PIS com tudo de uso e consumo: %v", c)
	}
	rc := e.ce.do("POST", contrib, map[string]any{"competencia": "2026-03"})
	if !strings.Contains(string(rc.Body), "uso_consumo_sem_credito") {
		t.Errorf("aviso nas contribuições: %s", rc.Body)
	}
	e.sql(t, `UPDATE notas_compras SET xml = replace(xml, '<CFOP>5102</CFOP>', '<CFOP>5551</CFOP>') WHERE tenant_id = $1 AND numero = '77'`, e.tenant)
	e.sql(t, `UPDATE compra_itens SET uso_consumo = false WHERE tenant_id = $1 AND n_item_xml = 1`, e.tenant)
	if _, texto := e.pendencia(t, "/v1/contador/sped/checar", "ciap", ""); !strings.Contains(texto, "compra comum") {
		t.Errorf("o aviso do ativo precisa dizer o que não vê: %s", texto)
	}
	e.sql(t, `UPDATE compra_itens SET uso_consumo = true WHERE tenant_id = $1 AND n_item_xml = 1`, e.tenant)
	e.sql(t, `UPDATE notas_compras SET xml = replace(xml, '<CFOP>5551</CFOP>', '<CFOP>5102</CFOP>') WHERE tenant_id = $1 AND numero = '77'`, e.tenant)
	// frete por conta da loja sem valor destacado: não diz «R$ 0,00»; o aviso do ativo não promete o que não vê
	if _, texto := e.pendencia(t, "/v1/contador/sped/checar", "frete_sem_cte", ""); texto == "" || strings.Contains(texto, "R$ 0,00") {
		t.Errorf("frete sem valor: %s", texto)
	}

	// F6: a compra lançada em outra loja que não a da nota vale do mesmo jeito (a marca é achada pela chave de acesso)
	outra := e.c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Uso", "cnpj": "11444777000161"})
	expect(t, outra, 201)
	e.sql(t, `UPDATE compras SET loja_id = $2 WHERE tenant_id = $1`, e.tenant, outra.M()["id"])
	naOutra := e.gerar(t)
	if x := registros58(naOutra, "E110"); len(x) != 1 || x[0][6] != "18,00" || !strings.Contains(naOutra, "|C190|090|1556|0,00|100,00|0,00|0,00|") {
		t.Errorf("compra em outra loja: E110 %v\n%s", x, naOutra)
	}
	if c := creditoPIS(); c != "0.00" {
		t.Errorf("crédito de PIS com a compra em outra loja: %v", c)
	}
	e.sql(t, `UPDATE compras SET loja_id = $2 WHERE tenant_id = $1`, e.tenant, e.x.b.loja)

	// sem o XML anexado não há número do item. Na nota 77 todas as linhas da compra são de uso e consumo: a nota inteira fica
	// sem crédito. A compra da nota 88 é mista: só avisa, sem adivinhar.
	e.sql(t, `UPDATE compra_itens SET n_item_xml = NULL WHERE tenant_id = $1 AND uso_consumo`, e.tenant)
	semLigacao := e.gerar(t)
	if x := registros58(semLigacao, "E110"); len(x) != 1 || x[0][6] != "36,00" {
		t.Errorf("créditos sem ligação (77 sem crédito, 88 mista): %v", x)
	}
	if g, texto := e.pendencia(t, "/v1/contador/sped/checar", "uso_consumo_sem_item", ""); g != "aviso" || !strings.Contains(texto, "1 linha") {
		t.Errorf("linha sem ligação ao item na compra mista: %q %s", g, texto)
	}
	if g, texto := e.pendencia(t, "/v1/contador/sped/checar", "uso_consumo_sem_credito", "nota inteira"); g != "aviso" {
		t.Errorf("aviso da nota inteira sem crédito: %q %s", g, texto)
	}
	if c := creditoPIS(); c != "0.00" {
		t.Errorf("crédito de PIS da nota toda de uso e consumo: %v", c)
	}
	e.sql(t, `UPDATE compra_itens SET uso_consumo = true WHERE tenant_id = $1 AND item_id = $2`, e.tenant, revenda)
	tudo := e.gerar(t)
	if x := registros58(tudo, "E110"); len(x) != 1 || x[0][6] != "0,00" {
		t.Errorf("créditos com as duas compras só de uso e consumo: %v", x)
	}
	if g, _ := e.pendencia(t, "/v1/contador/sped/checar", "uso_consumo_sem_item", ""); g != "" {
		t.Errorf("nota inteira sem crédito não avisa que o crédito continuou: %q", g)
	}
	e.sql(t, `UPDATE compra_itens SET uso_consumo = false WHERE tenant_id = $1 AND item_id = $2`, e.tenant, revenda)
	e.sql(t, `UPDATE compra_itens SET n_item_xml = CASE WHEN compra_id IN (SELECT id FROM compras WHERE nfe_chave = $2) THEN 2 ELSE 1 END
		WHERE tenant_id = $1 AND uso_consumo`, e.tenant, chaveST)

	// chave da ST ligada: ST e FCP-ST sem crédito entram no VL_ITEM e no VL_MERC, e os totais fecham
	expect(t, e.c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "efd_difal_st": true})), 200)
	st := e.gerar(t)
	itens := registros58(st, "C170")
	for _, c := range registros58(st, "C100") {
		if c[8] != "88" {
			continue
		}
		if c[16] != "220,00" || c[23] != "0,00" || c[24] != "0,00" {
			t.Errorf("C100 com ST sem crédito: %v", c)
		}
	}
	var com int
	for _, c := range itens {
		if c[11] == "1401" || c[11] == "1407" {
			com++
			if c[7] != "110,00" || c[16] != "0,00" || c[18] != "0,00" {
				t.Errorf("C170 com ST sem crédito: %v", c)
			}
		}
	}
	if com != 2 {
		t.Errorf("itens com ST: %d\n%s", com, st)
	}
	for _, c := range registros58(st, "C190") {
		if (c[3] == "1401" || c[3] == "1407") && c[5] != "110,00" {
			t.Errorf("C190 com ST: %v", c)
		}
	}
}

// F5: produto excluído não pode travar o arquivo, porque o cadastro dele não se edita mais. Sem NCM, só avisa; sem custo, fica
// de fora do H010 com aviso dizendo o código, a quantidade e a data.
func TestSPED58ExcluidoNaoBloqueia(t *testing.T) {
	e := abrir58(t, "Contab Excluido", "excluido58")
	semNCM, codSemNCM := e.produto(t, "Cadastro errado", map[string]any{"origem": 0})
	importado, codImp := e.produto(t, "Importado errado", map[string]any{"origem": 1, "ncm": "123"})
	semCusto, codSemCusto := e.produto(t, "Brinde", map[string]any{"ncm": "10063021"})
	e.sql(t, `UPDATE estoque_movimentos SET created_at = '2026-03-10 12:00-03' WHERE tenant_id = $1`, e.tenant)
	e.sql(t, `UPDATE itens SET custo = 0, custo_medio = 0 WHERE tenant_id = $1 AND id = $2`, e.tenant, semCusto)
	for _, id := range []string{semNCM, importado, semCusto} {
		expect(t, e.c.do("DELETE", "/v1/produtos/"+id, nil), 204)
	}
	e.corpo["incluir_inventario"] = true

	for _, blocoK := range []bool{false, true} {
		expect(t, e.c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "efd_bloco_k": blocoK})), 200)
		arq := e.gerar(t)
		for _, cod := range []string{codSemNCM, codImp} {
			if !strings.Contains(arq, "|H010|"+cod+"|UN|8,000|") || !strings.Contains(arq, "|0200|"+cod+"|") {
				t.Errorf("bloco K %v: excluído sem NCM fora do H010 ou do 0200 (%s)\n%s", blocoK, cod, arq)
			}
			if g, texto := e.pendencia(t, "/v1/contador/sped/checar", "item_ncm", cod); g != "aviso" || !strings.Contains(texto, "excluído") {
				t.Errorf("bloco K %v: excluído sem NCM: %q %s", blocoK, g, texto)
			}
		}
		if strings.Contains(arq, "|H010|"+codSemCusto+"|") {
			t.Errorf("bloco K %v: excluído sem custo no H010", blocoK)
		}
		g, texto := e.pendencia(t, "/v1/contador/sped/checar", "inv_excluido_sem_custo", codSemCusto)
		if g != "aviso" || !strings.Contains(texto, "8,000") || !strings.Contains(texto, "31/03/2026") {
			t.Errorf("bloco K %v: excluído sem custo: %q %s", blocoK, g, texto)
		}
		if k := strings.Contains(arq, "|K200|31032026|"+codSemCusto+"|8,000|"); k != blocoK {
			t.Errorf("bloco K %v: K200 do excluído sem custo: %v", blocoK, k)
		}
	}
	// o produto ativo sem custo continua bloqueando, como antes
	ativo, _ := e.produto(t, "Ativo sem custo", map[string]any{"ncm": "10063021"})
	e.sql(t, `UPDATE estoque_movimentos SET created_at = '2026-03-10 12:00-03' WHERE tenant_id = $1`, e.tenant)
	e.sql(t, `UPDATE itens SET custo = 0, custo_medio = 0 WHERE tenant_id = $1 AND id = $2`, e.tenant, ativo)
	if g, texto := e.pendencia(t, "/v1/contador/sped/checar", "inv_sem_custo", ""); g != "bloqueante" {
		t.Errorf("ativo sem custo: %q %s", g, texto)
	}
}

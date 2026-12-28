package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// V-02b: importar orçamentos e vendas por planilha. O documento importado é histórico: marcado «importado», sem baixa de estoque e
// sem lançamento no financeiro, mesmo na situação «Concretizada» (que lança os dois nas vendas normais).
func TestImportarPedidosPlanilha(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Importa Pedidos")
	x := montarVendas(t, c)
	ctx := context.Background()

	var arroz, copo map[string]any
	c.do("GET", "/v1/produtos/"+x.arroz, nil).JSON(&arroz)
	c.do("GET", "/v1/produtos/"+x.copo, nil).JSON(&copo)
	codArroz, codCopo := arroz["codigo"].(string), copo["codigo"].(string)
	saldo := func(item string) string {
		var s string
		if err := h.db.Sys.QueryRow(ctx, `SELECT coalesce(sum(atual),0)::text FROM item_lojas WHERE item_id = $1`, item).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	saldoArroz, saldoCopo := saldo(x.arroz), saldo(x.copo)

	csv := "Número;Data;CPF/CNPJ do cliente;Nome do cliente;Código do produto;Nome do produto;Quantidade;Valor unitário;Desconto;Frete;Situação;Coluna estranha\n" +
		"2001;05/03/2026;11.222.333/0001-81;Mercado Serra;" + codArroz + ";;2;25,90;;10,00;Concretizada;x\n" + // documento 2001 (2 linhas)
		"2001;05/03/2026;11.222.333/0001-81;Mercado Serra;;Copo;3;4,50;1,00;;;x\n" + // item achado pelo nome
		"2002;07/03/2026;;Mercado Serra;" + codCopo + ";;1;4,50;;;;x\n" + // cliente achado pelo nome
		"2003;08/03/2026;99.999.999/0001-99;Fantasma;" + codCopo + ";;1;4,50;;;;x\n" + // cliente que não existe
		"2004;09/03/2026;11.222.333/0001-81;;PRODUTO-NAO-EXISTE;;1;4,50;;;;x\n" + // produto que não existe
		"2005;10/03/2026;11.222.333/0001-81;;" + codCopo + ";;1;4,50;;;Situação inventada;x\n" // situação que não existe
	r := c.upload("/v1/vendas/importacoes", "vendas.csv", []byte(csv))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	mapa := r.M()["mapeamento"].(map[string]any)
	if mapa["Número"] != "numero" || mapa["CPF/CNPJ do cliente"] != "cliente_documento" || mapa["Código do produto"] != "item_codigo" || mapa["Coluna estranha"] != nil {
		t.Fatalf("mapeamento automático: %s", r.Body)
	}

	// mapeamento incompleto não passa
	incompleto := map[string]any{"Número": "numero", "Data": "data"}
	expect(t, c.do("PUT", "/v1/importacoes-pedidos/"+id+"/mapeamento", map[string]any{"mapeamento": incompleto}), 422)

	// conferência: nada é gravado, mas os erros aparecem por linha
	r = c.do("PUT", "/v1/importacoes-pedidos/"+id+"/mapeamento", map[string]any{"mapeamento": mapa})
	expect(t, r, 200)
	prev := r.M()
	if prev["total"].(float64) != 6 || prev["validas"].(float64) != 3 || prev["invalidas"].(float64) != 3 || prev["documentos"].(float64) != 2 {
		t.Fatalf("prévia: %s", r.Body)
	}
	if n := contaSQL(t, h, `SELECT count(*) FROM pedidos WHERE importado`); n != 0 {
		t.Fatalf("a conferência gravou %d pedidos", n)
	}

	r = c.do("POST", "/v1/importacoes-pedidos/"+id+"/confirmar", nil)
	expect(t, r, 200)
	if r.M()["importados"].(float64) != 2 || r.M()["status"] != "concluida" || len(r.M()["erros"].([]any)) != 3 {
		t.Fatalf("confirmação: %s", r.Body)
	}
	if !strings.Contains(string(r.Body), "Cliente não encontrado") || !strings.Contains(string(r.Body), "Produto ou serviço não encontrado") || !strings.Contains(string(r.Body), "Situação") {
		t.Fatalf("erros por linha: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/importacoes-pedidos/"+id+"/confirmar", nil), 200) // concluída: repetir devolve o resultado, sem gravar de novo

	// criou 2 vendas marcadas como importadas, com o número da planilha e os itens agrupados
	if n := contaSQL(t, h, `SELECT count(*) FROM pedidos WHERE importado AND etapa = 'venda' AND numero_venda IN (2001, 2002)`); n != 2 {
		t.Fatalf("pedidos importados: %d", n)
	}
	var pg struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/vendas", nil).JSON(&pg)
	var v2001 string
	for _, it := range pg.Items {
		if it["numero_venda"] == float64(2001) || it["numero"] == float64(2001) {
			v2001 = it["id"].(string)
		}
	}
	if v2001 == "" {
		t.Fatalf("lista de vendas sem a 2001: %v", pg.Items)
	}
	var v map[string]any
	c.do("GET", "/v1/vendas/"+v2001, nil).JSON(&v)
	// 2 × 25,90 + 3 × 4,50 − 1,00 + frete 10,00 = 74,30
	if v["importado"] != true || len(v["itens"].([]any)) != 2 || v["total"] != "74.30" || v["data_venda"] != "2026-03-05" || v["condicao"] != "sem" {
		t.Fatalf("venda importada: %v", v)
	}
	if v["situacao"].(map[string]any)["nome"] != "Concretizada" {
		t.Fatalf("a situação da planilha vale como rótulo: %v", v["situacao"])
	}

	// histórico: nem estoque nem financeiro, apesar de «Concretizada» lançar os dois nas vendas normais
	if saldo(x.arroz) != saldoArroz || saldo(x.copo) != saldoCopo {
		t.Fatalf("o estoque mexeu: arroz %s→%s copo %s→%s", saldoArroz, saldo(x.arroz), saldoCopo, saldo(x.copo))
	}
	if n := contaSQL(t, h, `SELECT count(*) FROM estoque_movimentos WHERE origem = 'venda'`); n != 0 {
		t.Fatalf("%d movimentos de estoque", n)
	}
	if n := contaSQL(t, h, `SELECT count(*) FROM lancamentos WHERE origem = 'venda'`); n != 0 {
		t.Fatalf("%d lançamentos no financeiro", n)
	}
	if v["estoque_lancado"] != false {
		t.Fatalf("estoque_lancado: %v", v["estoque_lancado"])
	}

	// trocar a situação de um importado também não lança nada
	expect(t, c.do("PUT", "/v1/vendas/"+v2001+"/situacao", map[string]any{"situacao_id": x.sitVen["Em aberto"]}), 200)
	expect(t, c.do("PUT", "/v1/vendas/"+v2001+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
	if n := contaSQL(t, h, `SELECT count(*) FROM estoque_movimentos WHERE origem = 'venda'`) + contaSQL(t, h, `SELECT count(*) FROM lancamentos WHERE origem = 'venda'`); n != 0 {
		t.Fatalf("a troca de situação do importado lançou %d registros", n)
	}
	// já uma venda comum, na mesma situação, baixa o estoque (a diferença é o sinal «importado»)
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-03-11", "situacao_id": x.sitVen["Concretizada"], "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	if saldo(x.arroz) == saldoArroz {
		t.Fatal("a venda comum deveria baixar o estoque")
	}

	// o mapeamento ficou guardado por empresa: a próxima planilha com as mesmas colunas já vem ligada, mesmo com nomes fora dos sinônimos
	r = c.upload("/v1/orcamentos/importacoes", "orc.csv", []byte("N do doc;Quando;Doc;Cod;Qt;Preco\n1;01/04/2026;11222333000181;"+codCopo+";1;4,50\n"))
	expect(t, r, 201)
	idOrc := r.M()["id"].(string)
	mapaOrc := map[string]any{"N do doc": "numero", "Quando": "data", "Doc": "cliente_documento", "Cod": "item_codigo", "Qt": "quantidade", "Preco": "valor_unit"}
	expect(t, c.do("PUT", "/v1/importacoes-pedidos/"+idOrc+"/mapeamento", map[string]any{"mapeamento": mapaOrc}), 200)
	r = c.upload("/v1/orcamentos/importacoes", "orc2.csv", []byte("N do doc;Quando;Doc;Cod;Qt;Preco\n"))
	// planilha sem linhas de dados é recusada pelo leitor; use uma com 1 linha
	expect(t, r, 422)
	r = c.upload("/v1/orcamentos/importacoes", "orc3.csv", []byte("N do doc;Quando;Doc;Cod;Qt;Preco\n2;02/04/2026;11222333000181;"+codCopo+";2;4,50\n"))
	expect(t, r, 201)
	if m := r.M()["mapeamento"].(map[string]any); m["N do doc"] != "numero" || m["Quando"] != "data" || m["Doc"] != "cliente_documento" || m["Cod"] != "item_codigo" || m["Qt"] != "quantidade" || m["Preco"] != "valor_unit" {
		t.Fatalf("mapeamento guardado não voltou: %s", r.Body)
	}
	idOrc3 := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/importacoes-pedidos/"+idOrc3+"/mapeamento", map[string]any{"mapeamento": r.M()["mapeamento"]}), 200)
	r = c.do("POST", "/v1/importacoes-pedidos/"+idOrc3+"/confirmar", nil)
	expect(t, r, 200)
	if r.M()["importados"].(float64) != 1 {
		t.Fatalf("orçamento importado: %s", r.Body)
	}
	if n := contaSQL(t, h, `SELECT count(*) FROM pedidos WHERE importado AND etapa = 'orcamento' AND numero_orcamento = 2`); n != 1 {
		t.Fatal("orçamento importado não existe")
	}
	// um orçamento importado vira venda sem baixar estoque
	var orc struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/orcamentos", nil).JSON(&orc)
	for _, o := range orc.Items {
		if o["numero_orcamento"] == float64(2) || o["numero"] == float64(2) {
			antes := saldo(x.copo)
			expect(t, c.do("POST", "/v1/orcamentos/"+o["id"].(string)+"/gerar-venda", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
			if saldo(x.copo) != antes {
				t.Fatal("gerar venda de orçamento importado baixou o estoque")
			}
		}
	}

	// histórico por etapa
	var hist []map[string]any
	c.do("GET", "/v1/vendas/importacoes", nil).JSON(&hist)
	if len(hist) != 1 || hist[0]["importados"].(float64) != 2 {
		t.Fatalf("histórico: %v", hist)
	}
	// modelo baixável
	r = c.do("GET", "/v1/vendas/importacoes/modelo", nil)
	expect(t, r, 200)
}

// Permissão, isolamento entre empresas e as tabelas novas.
func TestImportarPedidosIsolamentoEPermissao(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Importa Pedidos A")
	b, _ := h.empresa("Importa Pedidos B")
	xa := montarVendas(t, a)
	_ = montarVendas(t, b)
	ctx := context.Background()

	var p map[string]any
	a.do("GET", "/v1/produtos/"+xa.copo, nil).JSON(&p)
	csv := "Número;Data;Nome do cliente;Código do produto;Quantidade;Valor unitário\n1;01/03/2026;Mercado Serra;" + p["codigo"].(string) + ";1;4,50\n"
	r := a.upload("/v1/vendas/importacoes", "a.csv", []byte(csv))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, a.do("PUT", "/v1/importacoes-pedidos/"+id+"/mapeamento", map[string]any{"mapeamento": r.M()["mapeamento"]}), 200)

	// B não vê nem mexe na importação da A, e não tem o mapeamento dela
	expect(t, b.do("GET", "/v1/importacoes-pedidos/"+id, nil), 404)
	expect(t, b.do("PUT", "/v1/importacoes-pedidos/"+id+"/mapeamento", map[string]any{"mapeamento": r.M()["mapeamento"]}), 404)
	expect(t, b.do("POST", "/v1/importacoes-pedidos/"+id+"/confirmar", nil), 404)
	var hist []map[string]any
	b.do("GET", "/v1/vendas/importacoes", nil).JSON(&hist)
	if len(hist) != 0 {
		t.Fatalf("B viu o histórico da A: %v", hist)
	}
	if n := contaSQL(t, h, `SELECT count(*) FROM importacao_mapeamentos`); n != 1 {
		t.Fatalf("mapeamentos guardados: %d", n)
	}
	r = b.upload("/v1/vendas/importacoes", "b.csv", []byte("Número;Data;Nome do cliente;Código do produto;Quantidade;Valor unitário\n1;01/03/2026;X;Y;1;1\n"))
	expect(t, r, 201)
	if r.M()["mapeamento"].(map[string]any)["Número"] != "numero" {
		t.Fatalf("a sugestão da B vem dos sinônimos: %s", r.Body)
	}

	// RLS: sem empresa na sessão, a tabela nova não mostra nada
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM importacao_mapeamentos`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS em importacao_mapeamentos: %d %v", n, err)
	}
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Importa Pedidos B'`).Scan(&tenantB)
	if _, err := h.db.App.Exec(ctx, `INSERT INTO importacao_mapeamentos (tenant_id, entidade) VALUES ($1, 'x')`, tenantB); err == nil {
		t.Fatal("RLS deveria bloquear insert sem tenant")
	}

	// permissão: sem «importar», nada do assistente funciona
	u, _ := usuarioComPerms(t, h, a, "Vendedor Sem Importar", "semimportar@nitrous.test", []string{"vendas.vendas.ver", "vendas.vendas.criar"})
	expect(t, u.do("GET", "/v1/vendas/importacoes/modelo", nil), 403)
	expect(t, u.upload("/v1/vendas/importacoes", "a.csv", []byte(csv)), 403)
	expect(t, u.do("GET", "/v1/importacoes-pedidos/"+id, nil), 403)
	expect(t, u.do("POST", "/v1/importacoes-pedidos/"+id+"/confirmar", nil), 403)
	u2, _ := usuarioComPerms(t, h, a, "Vendedor Importa", "importa@nitrous.test", []string{"vendas.vendas.ver", "vendas.vendas.importar"})
	expect(t, u2.do("GET", "/v1/vendas/importacoes/modelo", nil), 200)
	expect(t, u2.upload("/v1/orcamentos/importacoes", "a.csv", []byte(csv)), 403) // a permissão é por etapa
}

// Documento importado: sem comissão, sem devolução, sem nota fiscal; a lista marca «importado»; gerar a venda do orçamento importado mantém o histórico.
func TestImportarPedidosFicaHistorico(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Historico")
	x := montarVendas(t, c)
	var p map[string]any
	c.do("GET", "/v1/produtos/"+x.copo, nil).JSON(&p)
	cod := p["codigo"].(string)
	csv := "Número;Data;Nome do cliente;Código do produto;Quantidade;Valor unitário;Situação\n7001;05/03/2026;Mercado Serra;" + cod + ";2;10,00;Concretizada\n"
	r := c.upload("/v1/vendas/importacoes", "h.csv", []byte(csv))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/importacoes-pedidos/"+id+"/mapeamento", map[string]any{"mapeamento": r.M()["mapeamento"]}), 200)
	expect(t, c.do("POST", "/v1/importacoes-pedidos/"+id+"/confirmar", nil), 200)
	var pg struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/vendas", nil).JSON(&pg)
	if len(pg.Items) != 1 || pg.Items[0]["importado"] != true {
		t.Fatalf("a lista não marca o importado: %v", pg.Items)
	}
	venda := pg.Items[0]["id"].(string)

	// comissão: mesmo com vendedor e situação que lança financeiro, o importado fica fora
	r = c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vendedor Comissao", "lojas": []string{x.b.loja}, "comissao_pct": "10", "comissao_liberacao": "integral", "acesso": map[string]any{"permitir": false}})
	expect(t, r, 201)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET vendedor_id = $1 WHERE id = $2`, r.M()["id"], venda); err != nil {
		t.Fatal(err)
	}
	r = c.do("GET", "/v1/vendas/comissoes?de=2026-03-01&ate=2026-03-31", nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "Vendedor Comissao") || strings.Contains(string(r.Body), "7001") {
		t.Fatalf("comissão contou o importado: %s", r.Body)
	}

	// devolução recusada com motivo claro
	r = c.do("GET", "/v1/devolucoes/venda?numero=7001", nil)
	expect(t, r, 200)
	if r.M()["pode_devolver"] != false || !strings.Contains(r.M()["motivo"].(string), "importada") {
		t.Fatalf("devolução do importado: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": venda, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 409) // conflito de estado, como a venda já toda devolvida

	// nota fiscal recusada (NF-e, NFC-e e NFS-e)
	for _, rota := range []string{"/v1/fiscal/nfe/de-venda", "/v1/fiscal/nfce/de-venda"} {
		r = c.do("POST", rota, map[string]any{"pedido_id": venda})
		if r.Status != 422 || !strings.Contains(string(r.Body), "importada") {
			t.Fatalf("%s: %d %s", rota, r.Status, r.Body)
		}
	}

	// orçamento importado → gerar venda: continua histórico (sem estoque), o selo permanece
	csv = "Número;Data;Nome do cliente;Código do produto;Quantidade;Valor unitário\n8001;06/03/2026;Mercado Serra;" + cod + ";1;10,00\n"
	r = c.upload("/v1/orcamentos/importacoes", "o.csv", []byte(csv))
	expect(t, r, 201)
	id = r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/importacoes-pedidos/"+id+"/mapeamento", map[string]any{"mapeamento": r.M()["mapeamento"]}), 200)
	expect(t, c.do("POST", "/v1/importacoes-pedidos/"+id+"/confirmar", nil), 200)
	var orc struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/orcamentos", nil).JSON(&orc)
	if orc.Items[0]["importado"] != true {
		t.Fatalf("lista de orçamentos: %v", orc.Items)
	}
	r = c.do("POST", "/v1/orcamentos/"+orc.Items[0]["id"].(string)+"/gerar-venda", map[string]any{"situacao_id": x.sitVen["Concretizada"]})
	expect(t, r, 200)
	if r.M()["importado"] != true || r.M()["estoque_lancado"] != false {
		t.Fatalf("venda gerada do orçamento importado: %s", r.Body)
	}
}

// Confirmação em partes, limite de linhas, renumerar, aviso do contador e conferência limitada.
func TestImportarPedidosEmPartesENumeracao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Partes")
	x := montarVendas(t, c)
	var p map[string]any
	c.do("GET", "/v1/produtos/"+x.copo, nil).JSON(&p)
	cod := p["codigo"].(string)
	const docs = 230
	var b strings.Builder
	b.WriteString("Número;Data;Nome do cliente;Código do produto;Quantidade;Valor unitário\n")
	for i := 1; i <= docs; i++ {
		fmt.Fprintf(&b, "%d;05/03/2026;Mercado Serra;%s;1;10,00\n", 5000+i, cod)
	}
	// número repetido com cliente diferente: não vira um segundo documento; o documento 5001 inteiro (as 2 linhas) fica com o erro e não é gravado
	const gravados = docs - 1
	fmt.Fprintf(&b, "5001;05/03/2026;Cliente Outro;%s;1;10,00\n", cod)
	r := c.upload("/v1/vendas/importacoes", "grande.csv", []byte(b.String()))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	r = c.do("PUT", "/v1/importacoes-pedidos/"+id+"/mapeamento", map[string]any{"mapeamento": r.M()["mapeamento"]})
	expect(t, r, 200)
	if r.M()["limitada"] != true || r.M()["total_documentos"].(float64) != docs {
		t.Fatalf("prévia limitada: %v", r.M()["limitada"])
	}
	if !strings.Contains(r.M()["aviso_numeracao"].(string), "será alterado de 0 para 5230") {
		t.Fatalf("aviso do contador: %v", r.M()["aviso_numeracao"])
	}
	if n := contaSQL(t, h, `SELECT count(*) FROM pedidos WHERE importado`); n != 0 {
		t.Fatal("a conferência gravou")
	}
	// confirma em partes de 100: 3 chamadas
	passos, status := 0, ""
	var res map[string]any
	for status != "concluida" && passos < 6 {
		r = c.do("POST", "/v1/importacoes-pedidos/"+id+"/confirmar", nil)
		expect(t, r, 200)
		res, status = r.M(), r.M()["status"].(string)
		passos++
		if status == "importando" {
			esperado := passos*100 - 1 // o documento 5001 está na primeira parte e não é gravado
			if n := contaSQL(t, h, `SELECT count(*) FROM pedidos WHERE importado`); n != esperado {
				t.Fatalf("depois da parte %d há %d documentos (cada parte tem o seu commit)", passos, n)
			}
		}
	}
	if passos != 3 || res["importados"].(float64) != gravados || res["processadas"].(float64) != docs {
		t.Fatalf("partes %d: %v", passos, res)
	}
	if len(res["erros"].([]any)) != 2 { // as duas linhas do documento 5001 (a repetida, de cliente diferente, e a original)
		t.Fatalf("erros: %v", res["erros"])
	}
	// repetir não grava de novo
	expect(t, c.do("POST", "/v1/importacoes-pedidos/"+id+"/confirmar", nil), 200)
	if n := contaSQL(t, h, `SELECT count(*) FROM pedidos WHERE importado`); n != gravados {
		t.Fatalf("repetição duplicou: %d", n)
	}

	// renumerar na sequência: ignora os números da planilha e guarda o original nas observações internas
	csv := "Número;Data;Nome do cliente;Código do produto;Quantidade;Valor unitário\n9999;05/03/2026;Mercado Serra;" + cod + ";1;10,00\n"
	r = c.upload("/v1/orcamentos/importacoes", "o.csv", []byte(csv))
	expect(t, r, 201)
	id = r.M()["id"].(string)
	r = c.do("PUT", "/v1/importacoes-pedidos/"+id+"/mapeamento", map[string]any{"mapeamento": r.M()["mapeamento"], "renumerar": true})
	expect(t, r, 200)
	if r.M()["aviso_numeracao"] != nil {
		t.Fatalf("renumerar não avisa: %v", r.M()["aviso_numeracao"])
	}
	expect(t, c.do("POST", "/v1/importacoes-pedidos/"+id+"/confirmar", nil), 200)
	var obs string
	var numero int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT numero_orcamento, observacoes_internas FROM pedidos WHERE etapa = 'orcamento' AND importado`).Scan(&numero, &obs); err != nil {
		t.Fatal(err)
	}
	if numero == 9999 || !strings.Contains(obs, "9999") {
		t.Fatalf("renumerar: nº %d obs %q", numero, obs)
	}

	// limite de linhas
	var g strings.Builder
	g.WriteString("Número;Data;Nome do cliente;Código do produto;Quantidade;Valor unitário\n")
	for i := 0; i < 2001; i++ {
		fmt.Fprintf(&g, "%d;05/03/2026;Mercado Serra;%s;1;10,00\n", i+1, cod)
	}
	expect(t, c.upload("/v1/vendas/importacoes", "enorme.csv", []byte(g.String())), 422)
}

// Importação pela metade: nova planilha é recusada até continuar; mudança nos cadastros entre as partes pede para recomeçar;
// número em linhas não seguidas gera aviso.
func TestImportarPedidosContinuarEMudancaDeCadastro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Continuar")
	x := montarVendas(t, c)
	var p map[string]any
	c.do("GET", "/v1/produtos/"+x.copo, nil).JSON(&p)
	cod := p["codigo"].(string)
	planilha := func(n int, inicio int) []byte {
		var b strings.Builder
		b.WriteString("Número;Data;Nome do cliente;Código do produto;Quantidade;Valor unitário\n")
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "%d;05/03/2026;Mercado Serra;%s;1;10,00\n", inicio+i, cod)
		}
		return []byte(b.String())
	}
	preparar := func(csv []byte) string {
		r := c.upload("/v1/vendas/importacoes", "p.csv", csv)
		expect(t, r, 201)
		id := r.M()["id"].(string)
		expect(t, c.do("PUT", "/v1/importacoes-pedidos/"+id+"/mapeamento", map[string]any{"mapeamento": r.M()["mapeamento"]}), 200)
		return id
	}
	id := preparar(planilha(150, 100))
	r := c.do("POST", "/v1/importacoes-pedidos/"+id+"/confirmar", nil)
	expect(t, r, 200)
	if r.M()["status"] != "importando" || r.M()["processadas"].(float64) != 100 {
		t.Fatalf("primeira parte: %s", r.Body)
	}
	// nova planilha do mesmo tipo é recusada, apontando para «Continuar»
	r = c.upload("/v1/vendas/importacoes", "outra.csv", planilha(1, 900))
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Continuar") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	// o histórico mostra o andamento e continuar termina
	var hist []map[string]any
	c.do("GET", "/v1/vendas/importacoes", nil).JSON(&hist)
	if len(hist) != 1 || hist[0]["status"] != "importando" || hist[0]["processadas"].(float64) != 100 {
		t.Fatalf("histórico: %v", hist)
	}
	r = c.do("POST", "/v1/importacoes-pedidos/"+id+"/confirmar", nil)
	expect(t, r, 200)
	if r.M()["status"] != "concluida" || r.M()["importados"].(float64) != 150 {
		t.Fatalf("continuar: %s", r.Body)
	}

	// M2: o cliente some entre as partes → a lista de documentos mudou → recusa e pede para recomeçar
	id = preparar(planilha(150, 1000))
	expect(t, c.do("POST", "/v1/importacoes-pedidos/"+id+"/confirmar", nil), 200)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET deleted_at = now() WHERE id = $1`, x.cliente); err != nil {
		t.Fatal(err)
	}
	r = c.do("POST", "/v1/importacoes-pedidos/"+id+"/confirmar", nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "mudaram") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	if n := contaSQL(t, h, `SELECT count(*) FROM pedidos WHERE importado AND numero_venda >= 1000`); n != 100 {
		t.Fatalf("só a primeira parte fica gravada: %d", n)
	}
	// a importação pela metade foi encerrada (não trava o envio de outra planilha) e o que entrou fica
	var hist2 []map[string]any
	c.do("GET", "/v1/vendas/importacoes", nil).JSON(&hist2)
	if hist2[0]["status"] != "erro" {
		t.Fatalf("a importação sem como continuar deve encerrar: %v", hist2[0])
	}
	expect(t, c.do("POST", "/v1/importacoes-pedidos/"+id+"/confirmar", nil), 409)
	expect(t, c.upload("/v1/vendas/importacoes", "nova.csv", planilha(1, 5000)), 201)
}

func TestImportarPedidosAvisaNumeroEmLinhasSalteadas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Salteadas")
	x := montarVendas(t, c)
	var p map[string]any
	c.do("GET", "/v1/produtos/"+x.copo, nil).JSON(&p)
	cod := p["codigo"].(string)
	csv := "Número;Data;Nome do cliente;Código do produto;Quantidade;Valor unitário\n" +
		"10;05/03/2026;Mercado Serra;" + cod + ";1;10,00\n11;05/03/2026;Mercado Serra;" + cod + ";1;10,00\n10;05/03/2026;Mercado Serra;" + cod + ";2;10,00\n"
	r := c.upload("/v1/vendas/importacoes", "s.csv", []byte(csv))
	expect(t, r, 201)
	r = c.do("PUT", "/v1/importacoes-pedidos/"+r.M()["id"].(string)+"/mapeamento", map[string]any{"mapeamento": r.M()["mapeamento"]})
	expect(t, r, 200)
	if !strings.Contains(fmt.Sprint(r.M()["aviso_linhas"]), "10") || r.M()["total_documentos"].(float64) != 2 {
		t.Fatalf("aviso: %s", r.Body)
	}
}

// Documento importado é histórico: com a reserva de estoque ligada na loja ele não segura saldo — nem ao importar, nem depois (edição,
// troca de situação, religar a opção). Um orçamento feito à mão na mesma situação reserva (controle).
func TestImportarPedidosNaoReservaEstoque(t *testing.T) {
	h := setup(t)
	r := novoCenarioReserva(t, h, "Importa Sem Reserva")
	r.ligar(t, true)
	var p map[string]any
	r.c.do("GET", "/v1/produtos/"+r.x.arroz, nil).JSON(&p)
	cod := p["codigo"].(string)

	csv := "Número;Data;Nome do cliente;Código do produto;Quantidade;Valor unitário;Situação\n9101;08/11/2026;Mercado Serra;" + cod + ";2;10,00;Concretizado\n"
	up := r.c.upload("/v1/orcamentos/importacoes", "r.csv", []byte(csv))
	expect(t, up, 201)
	id := up.M()["id"].(string)
	expect(t, r.c.do("PUT", "/v1/importacoes-pedidos/"+id+"/mapeamento", map[string]any{"mapeamento": up.M()["mapeamento"]}), 200)
	expect(t, r.c.do("POST", "/v1/importacoes-pedidos/"+id+"/confirmar", nil), 200)
	var lista struct {
		Items []map[string]any `json:"items"`
	}
	r.c.do("GET", "/v1/orcamentos", nil).JSON(&lista)
	if len(lista.Items) != 1 || lista.Items[0]["importado"] != true {
		t.Fatalf("orçamento importado: %v", lista.Items)
	}
	doc := lista.Items[0]["id"].(string)
	if n := r.reservado(t, r.x.arroz); n != "0" {
		t.Fatalf("importar não reserva: %s", n)
	}
	// depois, por uma pessoa: trocar a situação e religar a opção também não reservam o histórico
	r.situacao(t, "orcamentos", doc, r.x.sitOrc["Cancelado"])
	r.situacao(t, "orcamentos", doc, r.x.sitOrc["Concretizado"])
	r.ligar(t, false)
	r.ligar(t, true)
	if n := r.reservado(t, r.x.arroz); n != "0" {
		t.Fatalf("o histórico não reserva depois: %s", n)
	}
	// controle: o mesmo orçamento feito à mão reserva
	o := r.orcamento(t, r.x.arroz, "2", nil)
	r.situacao(t, "orcamentos", o["id"].(string), r.x.sitOrc["Concretizado"])
	if n := r.reservado(t, r.x.arroz); n != "2" {
		t.Fatalf("o orçamento à mão reserva: %s", n)
	}
}

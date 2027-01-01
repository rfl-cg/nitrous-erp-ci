package app_test

import (
	"strings"
	"testing"
)

// gestaoclick-63: a linha por embalagem sem tabela escolhida parte da tabela própria da loja, como a linha por unidade. REST, MCP,
// Assistente (incluir e repetir) e pedido por arquivo passam pela mesma conta. Dados inventados.
func TestPrecoNaLojaLinhaPorEmbalagem(t *testing.T) {
	k := novoCenarioGC(t, "GC Preço Fardo")
	k.f.catalogoDeDuasLojas()
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"produtos"}, nil))
	un := k.idDe(t, `SELECT unidade_id::text FROM itens WHERE tenant_id = $1 AND codigo = 'REF01'`)
	padrao := k.idDe(t, `SELECT id::text FROM tabelas_preco WHERE tenant_id = $1 AND padrao`)
	propria := k.idDe(t, `SELECT id::text FROM tabelas_preco WHERE tenant_id = $1 AND forma_utilizacao = 'regras'`)

	// item de R$ 30,00 na padrão e R$ 32,00 na RDM, com fardo de 10
	comFardo := func(codigo string, fardo map[string]any) (item, embalagem string) {
		t.Helper()
		r := k.c.do("POST", "/v1/produtos", produto(base{loja: k.lojaA, un: un}, "Produto "+codigo, map[string]any{"codigo": codigo,
			"lojas":  []map[string]any{{"loja_id": k.lojaA}, {"loja_id": k.lojaB}},
			"precos": []map[string]any{{"tabela_id": padrao, "valor": "30.00"}, {"tabela_id": propria, "valor": "32.00"}}}))
		expect(t, r, 201)
		item = r.M()["id"].(string)
		expect(t, k.c.do("POST", "/v1/produtos/"+item+"/embalagens", emb("Fardo com 10", "FD", "10", "", fardo)), 201)
		return item, embalagensDe(t, k.c, item)[0]["id"].(string)
	}
	cliente := func(nome string) string {
		t.Helper()
		r := k.c.do("POST", "/v1/clientes", map[string]any{"nome": nome, "tipo_pessoa": "PF"})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	naRDM := k.naLoja(t, k.lojaB)
	cli := cliente("Cliente Fardo")
	corpo := func(cli string, linha map[string]any) map[string]any {
		return map[string]any{"cliente_id": cli, "data": diaRelogio(0), "condicao": "avista", "itens": []map[string]any{linha}}
	}
	confere := func(onde string, pedido map[string]any, item, unitario, fardo string) {
		t.Helper()
		l := objetoDe(pedido["itens"], item)
		if l == nil {
			t.Fatalf("%s: o item não entrou: %v", onde, pedido)
		}
		igualPreco(t, onde+", por unidade", l["valor_unit"], unitario)
		igualPreco(t, onde+", por fardo", l["embalagem_valor"], fardo)
	}

	// REST, na RDM e na Luxus
	item, fd := comFardo("FD1", nil)
	linha := map[string]any{"item_id": item, "quantidade": "1", "embalagem_id": fd}
	r := naRDM.do("POST", "/v1/orcamentos", corpo(cli, linha))
	expect(t, r, 201)
	confere("REST na RDM", r.M(), item, "32.00", "320.00")
	igualPreco(t, "total na RDM", r.M()["total"], "320.00")
	r = k.naLoja(t, k.lojaA).do("POST", "/v1/orcamentos", corpo(cli, linha))
	expect(t, r, 201)
	confere("REST na Luxus", r.M(), item, "30.00", "300.00")

	// MCP (a chave atua na loja de quem a criou)
	s := k.h.sessaoMCP(t, naRDM, "mcp:read", "mcp:write")
	confere("MCP", chamarS08(t, s, "criar_orcamento", corpo(cli, linha)), item, "32.00", "320.00")

	// Assistente: repetir o último pedido (o preço de hoje, não o gravado) e incluir pelo toque
	outro := cliente("Cliente Repete")
	repetido, fdRepetido := comFardo("FD2", nil)
	expect(t, naRDM.do("POST", "/v1/orcamentos", corpo(outro, map[string]any{"item_id": repetido, "quantidade": "1", "embalagem_id": fdRepetido, "valor_unit": "310.00"})), 201)
	comandoVivo(t, naRDM, map[string]any{"toque": map[string]any{"tipo": "cliente", "cliente_id": outro}})
	falarVivo(t, naRDM, "repete o último pedido")
	incluido, fdIncluido := comFardo("FD3", nil)
	comandoVivo(t, naRDM, map[string]any{"toque": map[string]any{"tipo": "adicionar", "item_id": incluido, "embalagem_id": fdIncluido, "quantidade": "1"}})
	// o cartão do produto traz o fardo (produto não tem preço de venda no cadastro) e pelo preço desta loja
	cartao := objetoDe(falarVivo(t, naRDM, "quanto tem de FD3")["cartoes"], incluido)
	fardos, _ := cartao["embalagens"].([]any)
	if len(fardos) != 1 || !strings.Contains(fardos[0].(map[string]any)["preco"].(string), "320,00") {
		t.Fatalf("fardo no cartão do chat: %v", cartao)
	}

	// pedido lido de arquivo, no mesmo pedido vivo
	lido, _ := comFardo("FD4", nil)
	r = naRDM.do("POST", "/v1/ia/pedido-vivo/ler-arquivo/aplicar", map[string]any{"linhas": []map[string]any{{"item_id": lido, "quantidade": "1", "unidade": "fd"}}})
	expect(t, r, 200)
	v := naRDM.do("GET", "/v1/orcamentos/"+pedidoVivoDe(r.M())["pedido_id"].(string), nil)
	expect(t, v, 200)
	confere("Assistente, repetir", v.M(), repetido, "32.00", "320.00")
	confere("Assistente, incluir", v.M(), incluido, "32.00", "320.00")
	confere("pedido por arquivo", v.M(), lido, "32.00", "320.00")

	// a simulação (REST e MCP) parte do mesmo preço da gravação
	simulado, fdSimulado := comFardo("FD7", nil)
	sim := porFardo(simulado, fdSimulado)
	r = naRDM.do("POST", "/v1/promocoes/simular", sim)
	expect(t, r, 200)
	confereSimulacao(t, "simulação na RDM", r.M(), "32.00", "320.00")
	r = k.naLoja(t, k.lojaA).do("POST", "/v1/promocoes/simular", sim)
	expect(t, r, 200)
	confereSimulacao(t, "simulação na Luxus", r.M(), "30.00", "300.00")
	confereSimulacao(t, "simular_cupom na RDM", chamarS08(t, s, "simular_cupom", sim), "32.00", "320.00")

	// o fardo com preço próprio continua com ele nas duas lojas
	caro, fdCaro := comFardo("FD5", map[string]any{"preco_venda": "250.00"})
	r = naRDM.do("POST", "/v1/orcamentos", corpo(cli, map[string]any{"item_id": caro, "quantidade": "1", "embalagem_id": fdCaro}))
	expect(t, r, 201)
	confere("fardo com preço próprio", r.M(), caro, "25.00", "250.00")

	// sem preço nenhum, o fardo também é recusado (0 só se for digitado)
	semPreco, fdSem := comFardo("FD6", nil)
	execSys(t, k.h, `DELETE FROM item_precos WHERE item_id = $1`, semPreco)
	execSys(t, k.h, `UPDATE itens SET valor_venda = NULL WHERE id = $1`, semPreco)
	linha = map[string]any{"item_id": semPreco, "quantidade": "1", "embalagem_id": fdSem}
	r = naRDM.do("POST", "/v1/orcamentos", corpo(cli, linha))
	if r.Status != 422 || !strings.Contains(string(r.Body), "não tem preço cadastrado") {
		t.Fatalf("fardo sem preço: %d %s", r.Status, r.Body)
	}
	linha["valor_unit"] = "0.00"
	expect(t, naRDM.do("POST", "/v1/orcamentos", corpo(cli, linha)), 201)
}

// porFardo pede a simulação de um fardo de 10, sem preço digitado nem tabela escolhida.
func porFardo(item, embalagem string) map[string]any {
	return map[string]any{"itens": []map[string]any{{"item_id": item, "quantidade": "10", "embalagem_id": embalagem}}}
}

func confereSimulacao(t *testing.T, onde string, sim map[string]any, unitario, total string) {
	t.Helper()
	linhas, _ := sim["linhas"].([]any)
	if len(linhas) != 1 {
		t.Fatalf("%s: %v", onde, sim)
	}
	igualPreco(t, onde+", por unidade", linhas[0].(map[string]any)["valor_unit"], unitario)
	igualPreco(t, onde+", total", sim["total"], total)
}

// Com uma tabela só, a simulação por embalagem segue na padrão, em REST e MCP.
func TestPrecoNaLojaSimulacaoComUmaTabela(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Simulação Uma Tabela")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Produto Fardo", map[string]any{"codigo": "UNI1", "precos": []map[string]any{{"tabela_id": b.tabela, "valor": "30.00"}}}))
	expect(t, r, 201)
	item := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/produtos/"+item+"/embalagens", emb("Fardo com 10", "FD", "10", "", nil)), 201)
	sim := porFardo(item, embalagensDe(t, c, item)[0]["id"].(string))
	r = c.do("POST", "/v1/promocoes/simular", sim)
	expect(t, r, 200)
	confereSimulacao(t, "simulação", r.M(), "30.00", "300.00")
	confereSimulacao(t, "simular_cupom", chamarS08(t, h.sessaoMCP(t, c, "mcp:read", "mcp:write"), "simular_cupom", sim), "30.00", "300.00")
}

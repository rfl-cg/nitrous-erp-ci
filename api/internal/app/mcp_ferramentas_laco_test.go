package app_test

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	bancoapi "nitrous/api/internal/bancos/api"
)

// TEST-33: chamada, por uma chave de API de verdade, das 20 ferramentas MCP que o servidor monta em laço (o nome só existe como
// texto montado, então o grep não o acha): emitir_boleto_<banco>, importar_extrato_<banco>, criar_venda e as de cadastro
// (criar_/ver_/buscar_ de fornecedor, transportadora e serviço). O laço é o ponto único de defeito: um erro no gerador quebra a
// família inteira. A guarda do TEST-31 procura o nome inteiro entre aspas, por isso cada família lista os nomes numa tabela
// literal e chama a ferramenta por ela. Os bancos são o simulado em memória (nada é transmitido a banco real).

// bancoLaco liga o banco às duas ferramentas geradas para ele. Inter só emite aqui: o extrato dele já tem teste no HTTP e na
// permissão (banco_api_test.go).
type bancoLaco struct {
	emitir, extrato string
	bk              bancoCaso
}

var bancosLaco = []bancoLaco{
	{"emitir_boleto_inter", "", bancoCaso{"077", "Inter", "Banco Inter"}},
	{"emitir_boleto_itau", "importar_extrato_itau", bancoCaso{"341", "Itau", "Itaú"}},
	{"emitir_boleto_c6", "importar_extrato_c6", bancoCaso{"336", "C6", "C6 Bank"}},
	{"emitir_boleto_bb", "importar_extrato_bb", bancoCaso{"001", "BB", "Banco do Brasil"}},
	{"emitir_boleto_sicoob", "importar_extrato_sicoob", bancoCaso{"756", "Sicoob", "Sicoob"}},
	{"emitir_boleto_bradesco", "importar_extrato_bradesco", bancoCaso{"237", "Bradesco", "Bradesco"}},
	{"emitir_boleto_sicredi", "importar_extrato_sicredi", bancoCaso{"748", "Sicredi", "Sicredi"}},
}

// TestMCPBoletoPorBanco: a ferramenta de cada banco emite o boleto simulado, grava um só, devolve o mesmo que o HTTP mostra e
// recusa o lançamento de outra empresa.
func TestMCPBoletoPorBanco(t *testing.T) {
	for _, b := range bancosLaco {
		t.Run(b.bk.codigo, func(t *testing.T) {
			h := setupInter(t)
			e := montarBanco(t, h, "Laco Boleto "+b.bk.nome, b.bk)
			bc, _ := h.empresa("Laco Boleto " + b.bk.nome + " Outra")
			for _, cl := range []*client{e.c, bc} {
				regrasMCP(t, cl, true, map[string]string{"financeiro": "liberar"})
			}
			ag, _ := novoAgente(t, h, e.c, "Agente boleto "+b.bk.nome)
			agB, _ := novoAgente(t, h, bc, "Agente boleto outra "+b.bk.nome)
			ids := e.receber(t, nil)

			bol := mapaMCP(t, ag, b.emitir, map[string]any{"lancamento_id": ids[0]})
			id, _ := bol["id"].(string)
			if id == "" || bol["canal"] != "api" || bol["situacao"] != "enviado" || bol["nosso_numero"] == "" || bol["linha_digitavel"] == "" || bol["pix_copia_e_cola"] == "" || bol["lancamento_id"] != ids[0] {
				t.Fatalf("%s: boleto simulado: %v", b.emitir, bol)
			}
			// o que o HTTP mostra é o que a ferramenta gravou
			http := e.boleto(t, id)
			if http["nosso_numero"] != bol["nosso_numero"] || http["situacao"] != "enviado" || http["lancamento_id"] != ids[0] || http["banco"] != b.bk.codigo {
				t.Fatalf("%s: o HTTP difere do MCP: %v / %v", b.emitir, http, bol)
			}
			if n := contaSQL(t, h, `SELECT count(*) FROM boletos WHERE lancamento_id = $1`, ids[0]); n != 1 {
				t.Fatalf("%s: esperava 1 boleto gravado, vieram %d", b.emitir, n)
			}
			if n := len(bancoapi.Simulado.Codigos()); n != 1 {
				t.Fatalf("%s: o banco simulado recebeu %d emissões", b.emitir, n)
			}
			// segundo boleto no mesmo lançamento: recusado, sem gravar nem emitir de novo
			if r := ag.chama(b.emitir, map[string]any{"lancamento_id": ids[0]}); !r.IsError {
				t.Fatalf("%s: o segundo boleto do mesmo lançamento deveria ser recusado: %s", b.emitir, textoMCP(r))
			}
			if r := ag.chama(b.emitir, map[string]any{"lancamento_id": "nao-e-uuid"}); !r.IsError {
				t.Fatalf("%s: lancamento_id malformado deveria falhar", b.emitir)
			}
			// outra empresa: recusada, e nada novo no banco nem no simulador
			outro := e.receber(t, nil)
			if r := agB.chama(b.emitir, map[string]any{"lancamento_id": outro[0]}); !r.IsError {
				t.Fatalf("%s: a outra empresa não pode emitir o boleto da A: %s", b.emitir, textoMCP(r))
			}
			if n := contaSQL(t, h, `SELECT count(*) FROM boletos WHERE lancamento_id = $1`, outro[0]); n != 0 {
				t.Fatalf("%s: a recusa da outra empresa gravou %d boleto(s)", b.emitir, n)
			}
			if n := len(bancoapi.Simulado.Codigos()); n != 1 {
				t.Fatalf("%s: a recusa da outra empresa chegou ao banco simulado (%d emissões)", b.emitir, n)
			}
		})
	}
}

// TestMCPExtratoPorBanco: a ferramenta lê o extrato do banco simulado e importa o mesmo que o HTTP, sem duplicar; Bradesco e
// Sicredi não têm extrato por API e a ferramenta recusa como o HTTP. A outra empresa não importa na conta da A.
func TestMCPExtratoPorBanco(t *testing.T) {
	for _, b := range bancosLaco {
		if b.extrato == "" {
			continue
		}
		t.Run(b.bk.codigo, func(t *testing.T) {
			h := setupInter(t)
			e := montarBanco(t, h, "Laco Extrato "+b.bk.nome, b.bk)
			bc, _ := h.empresa("Laco Extrato " + b.bk.nome + " Outra")
			for _, cl := range []*client{e.c, bc} {
				regrasMCP(t, cl, true, map[string]string{"financeiro": "liberar"})
			}
			ag, _ := novoAgente(t, h, e.c, "Agente extrato "+b.bk.nome)
			agB, _ := novoAgente(t, h, bc, "Agente extrato outra "+b.bk.nome)
			base := "/v1/financeiro/contas-bancarias/" + e.conta + "/api/extrato"
			linhas := func() int { return contaSQL(t, h, `SELECT count(*) FROM extrato_linhas`) }

			if semPixAvulso(b.bk) {
				if r := ag.chama(b.extrato, map[string]any{"conta_id": e.conta}); !r.IsError {
					t.Fatalf("%s: o %s não tem extrato por API e a ferramenta devia recusar: %s", b.extrato, b.bk.nomeBanco, textoMCP(r))
				}
				expect(t, e.c.do("POST", base, map[string]any{}), 409) // o HTTP recusa do mesmo jeito
				if linhas() != 0 {
					t.Fatalf("%s: a recusa não pode importar linha", b.extrato)
				}
				return
			}

			hoje, err := time.Parse("2006-01-02", diaRelogio(0))
			if err != nil {
				t.Fatal(err)
			}
			bancoapi.Simulado.Extratos(bancoapi.Lancamento{ID: "E-" + b.bk.codigo, Data: hoje, Valor: decimal.RequireFromString("20.00"), Tipo: "PIX", Descricao: "Pix recebido"})
			ext := mapaMCP(t, ag, b.extrato, map[string]any{"conta_id": e.conta})
			if ext["linhas"] != float64(1) || ext["novas"] != float64(1) || ext["ja_importadas"] != float64(0) {
				t.Fatalf("%s: extrato importado: %v", b.extrato, ext)
			}
			if cr, _ := ext["creditos"].(string); cr == "" || !decimal.RequireFromString(cr).Equal(decimal.RequireFromString("20")) {
				t.Fatalf("%s: créditos do extrato: %v", b.extrato, ext["creditos"])
			}
			if linhas() != 1 {
				t.Fatalf("%s: esperava 1 linha gravada, vieram %d", b.extrato, linhas())
			}
			// o HTTP já enxerga a linha como importada (mesmo caminho): nada novo, e a ferramenta também não duplica
			r := e.c.do("POST", base, map[string]any{"dias": 5})
			expect(t, r, 200)
			if r.M()["novas"] != float64(0) || r.M()["ja_importadas"] != float64(1) {
				t.Fatalf("%s: o HTTP viu a importação do MCP diferente: %s", b.extrato, r.Body)
			}
			again := mapaMCP(t, ag, b.extrato, map[string]any{"conta_id": e.conta, "dias": 5})
			if again["novas"] != float64(0) || again["ja_importadas"] != float64(1) || linhas() != 1 {
				t.Fatalf("%s: a segunda importação duplicou: %v (%d linhas)", b.extrato, again, linhas())
			}
			// outra empresa e conta malformada: recusadas, sem linha nova
			if r := agB.chama(b.extrato, map[string]any{"conta_id": e.conta}); !r.IsError {
				t.Fatalf("%s: a outra empresa não pode importar o extrato da conta da A: %s", b.extrato, textoMCP(r))
			}
			if r := ag.chama(b.extrato, map[string]any{"conta_id": "nao-e-uuid"}); !r.IsError {
				t.Fatalf("%s: conta_id malformado deveria falhar", b.extrato)
			}
			if linhas() != 1 {
				t.Fatalf("%s: as recusas não podem gravar linha (%d)", b.extrato, linhas())
			}
		})
	}
}

// TestMCPVendaCriarVenda: criar_venda cria o pedido com os mesmos totais do HTTP, baixa o estoque, respeita a chave de idempotência
// e recusa item e cliente de outra empresa.
func TestMCPVendaCriarVenda(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Laco Venda A")
	bc, _ := h.empresa("Laco Venda B")
	x := montarVendas(t, c)
	xb := montarVendas(t, bc)
	for _, cl := range []*client{c, bc} {
		regrasMCP(t, cl, true, map[string]string{"vendas_compras": "liberar"})
	}
	ag, _ := novoAgente(t, h, c, "Agente venda A")
	agB, _ := novoAgente(t, h, bc, "Agente venda B")

	corpo := func(cliente string, itens ...map[string]any) map[string]any {
		return map[string]any{"cliente_id": cliente, "data": diaRelogio(0), "frete": "10,00", "itens": itens}
	}
	linhas := []map[string]any{{"item_id": x.arroz, "quantidade": "2"}, {"item_id": x.servico, "quantidade": "1"}}

	// venda criada pela ferramenta e pelo HTTP com os mesmos dados: mesmos totais, números em sequência, estoque baixado duas vezes
	mcp := mapaMCP(t, ag, "criar_venda", corpo(x.cliente, linhas...))
	r := c.do("POST", "/v1/vendas", corpo(x.cliente, linhas...))
	expect(t, r, 201)
	http := r.M()
	id, _ := mcp["id"].(string)
	if id == "" || id == http["id"] || mcp["numero_venda"] != float64(1) || http["numero_venda"] != float64(2) || mcp["numero_orcamento"] != nil {
		t.Fatalf("criar_venda: números e ids: %v / %v", mcp, http)
	}
	for _, k := range []string{"total", "total_produtos", "total_servicos", "frete", "desconto_valor"} {
		if mcp[k] == nil || mcp[k] != http[k] {
			t.Fatalf("criar_venda: %s difere do HTTP: %v / %v", k, mcp[k], http[k])
		}
	}
	if len(mapasDe(mcp, "itens")) != 2 || mcp["cliente_id"] != x.cliente {
		t.Fatalf("criar_venda: itens e cliente: %v", mcp)
	}
	// o que o HTTP lê depois é o que a ferramenta gravou, e ver_venda devolve o mesmo
	var lido map[string]any
	c.do("GET", "/v1/vendas/"+id, nil).JSON(&lido)
	if lido["id"] != id || lido["total"] != mcp["total"] || lido["numero_venda"] != float64(1) {
		t.Fatalf("o HTTP não vê a venda do MCP: %v", lido)
	}
	if ver := mapaMCP(t, ag, "ver_venda", map[string]any{"id": id}); ver["total"] != mcp["total"] {
		t.Fatalf("ver_venda difere de criar_venda: %v", ver)
	}
	if s := saldo(t, c, x.b.loja, x.arroz); s != "4" { // 8 - 2 (MCP) - 2 (HTTP)
		t.Fatalf("o estoque do arroz deveria ter baixado duas vezes (4), veio %s", s)
	}

	// idempotência: a mesma chave devolve a mesma venda e não baixa o estoque de novo; outro corpo com a mesma chave é recusado
	um := corpo(x.cliente, map[string]any{"item_id": x.arroz, "quantidade": "1"})
	um["idempotency_key"] = "laco-venda-1"
	v1 := mapaMCP(t, ag, "criar_venda", um)
	v2 := mapaMCP(t, ag, "criar_venda", um)
	if v1["id"] == nil || v1["id"] != v2["id"] {
		t.Fatalf("a mesma chave deveria devolver a mesma venda: %v / %v", v1["id"], v2["id"])
	}
	if s := saldo(t, c, x.b.loja, x.arroz); s != "3" {
		t.Fatalf("a chave repetida não pode baixar o estoque de novo (3), veio %s", s)
	}

	// o que o service recusa: sem itens e item inexistente (nada gravado)
	vendasAntes := contaSQL(t, h, `SELECT count(*) FROM pedidos WHERE etapa = 'venda'`)
	if r := ag.chama("criar_venda", corpo(x.cliente)); !r.IsError {
		t.Fatalf("venda sem itens deveria falhar: %s", textoMCP(r))
	}
	if contaSQL(t, h, `SELECT count(*) FROM pedidos WHERE etapa = 'venda'`) != vendasAntes {
		t.Fatal("a venda recusada não pode gravar pedido")
	}

	// outra empresa: item e cliente da A não valem na B; o pedido não nasce e o estoque da A não muda
	vendasAntes = contaSQL(t, h, `SELECT count(*) FROM pedidos WHERE etapa = 'venda'`)
	for nome, in := range map[string]map[string]any{
		"item da A":               corpo(xb.cliente, map[string]any{"item_id": x.arroz, "quantidade": "1"}),
		"cliente da A":            corpo(x.cliente, map[string]any{"item_id": xb.arroz, "quantidade": "1"}),
		"item e cliente da A":     corpo(x.cliente, map[string]any{"item_id": x.arroz, "quantidade": "1"}),
		"serviço da A, cliente B": corpo(xb.cliente, map[string]any{"item_id": x.servico, "quantidade": "1"}),
	} {
		if r := agB.chama("criar_venda", in); !r.IsError {
			t.Fatalf("criar_venda pela B com %s deveria ser recusada: %s", nome, textoMCP(r))
		}
	}
	if contaSQL(t, h, `SELECT count(*) FROM pedidos WHERE etapa = 'venda'`) != vendasAntes {
		t.Fatal("a recusa da B não pode gravar pedido em nenhuma empresa")
	}
	if s := saldo(t, c, x.b.loja, x.arroz); s != "3" {
		t.Fatalf("o estoque da A mudou por chamada da B: %s", s)
	}
	var listaB struct {
		Total int `json:"total"`
	}
	bc.do("GET", "/v1/vendas", nil).JSON(&listaB)
	if listaB.Total != 0 {
		t.Fatalf("a B não pode ter venda, tem %d", listaB.Total)
	}
	if r := agB.chama("ver_venda", map[string]any{"id": id}); !r.IsError {
		t.Fatalf("a B leu a venda da A: %s", textoMCP(r))
	}
}

// TestMCPFornecedorTransportadoraServicoEmLaco: criar_/ver_/buscar_ de fornecedor e transportadora (pessoas) e ver_/buscar_ de serviço (itens)
// batem com o HTTP para os mesmos dados; a outra empresa não vê nem lê nada.
func TestMCPFornecedorTransportadoraServicoEmLaco(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Laco Cadastro A")
	bc, _ := h.empresa("Laco Cadastro B")
	x := montarVendas(t, c) // traz a loja e a unidade do serviço
	for _, cl := range []*client{c, bc} {
		regrasMCP(t, cl, true, map[string]string{"cadastros": "liberar"})
	}
	ag, _ := novoAgente(t, h, c, "Agente cadastro A")
	agB, _ := novoAgente(t, h, bc, "Agente cadastro B")

	pessoas := []struct {
		criar, ver, buscar, rota, doc, nome string
	}{
		{"criar_fornecedor", "ver_fornecedor", "buscar_fornecedores", "/v1/fornecedores", "04221987000125", "Laco Fornecedor"},
		{"criar_transportadora", "ver_transportadora", "buscar_transportadoras", "/v1/transportadoras", "42407426000104", "Laco Transportadora"},
	}
	for _, p := range pessoas {
		t.Run(p.criar, func(t *testing.T) {
			mcp := mapaMCP(t, ag, p.criar, clientePJ(p.doc, p.nome))
			id, _ := mcp["id"].(string)
			if id == "" || mcp["nome"] != p.nome || mcp["documento"] != p.doc {
				t.Fatalf("%s: %v", p.criar, mcp)
			}
			// o HTTP lê o que a ferramenta gravou
			var http map[string]any
			expect(t, c.do("GET", p.rota+"/"+id, nil), 200)
			c.do("GET", p.rota+"/"+id, nil).JSON(&http)
			for _, k := range []string{"id", "nome", "razao_social", "documento", "email", "codigo", "papel"} {
				if http[k] == nil || http[k] != mcp[k] {
					t.Fatalf("%s: %s difere do HTTP: %v / %v", p.criar, k, mcp[k], http[k])
				}
			}
			// ver_<papel> devolve o mesmo cadastro
			ver := mapaMCP(t, ag, p.ver, map[string]any{"id": id})
			for _, k := range []string{"id", "nome", "razao_social", "documento", "email", "codigo", "papel"} {
				if ver[k] != http[k] {
					t.Fatalf("%s: %s difere do HTTP: %v / %v", p.ver, k, ver[k], http[k])
				}
			}
			// buscar_<plural> acha o cadastro e conta como a lista do HTTP
			var lista struct {
				Total int `json:"total"`
			}
			c.do("GET", p.rota+"?q=Laco", nil).JSON(&lista)
			busca := mapaMCP(t, ag, p.buscar, map[string]any{"busca": "Laco"})
			if lista.Total != 1 || busca["total"] != float64(lista.Total) || !listaTemID(mapasDe(busca, "itens"), id) {
				t.Fatalf("%s difere do HTTP (%d): %v", p.buscar, lista.Total, busca)
			}
			if vazio := mapaMCP(t, ag, p.buscar, map[string]any{"busca": "nada-parecido-zzz"}); vazio["total"] != float64(0) {
				t.Fatalf("%s: busca sem resultado: %v", p.buscar, vazio)
			}
			// entrada inválida: sem tipo de pessoa não cria nada
			if r := ag.chama(p.criar, map[string]any{"nome": "Sem tipo"}); !r.IsError {
				t.Fatalf("%s sem tipo_pessoa deveria falhar: %s", p.criar, textoMCP(r))
			}
			c.do("GET", p.rota+"?q=Laco", nil).JSON(&lista)
			if lista.Total != 1 {
				t.Fatalf("%s: a entrada inválida criou cadastro (%d)", p.criar, lista.Total)
			}
			// outra empresa: não vê, não lê e a busca vem vazia
			if outra := mapaMCP(t, agB, p.buscar, map[string]any{"busca": "Laco"}); outra["total"] != float64(0) {
				t.Fatalf("%s: a B viu cadastro da A: %v", p.buscar, outra)
			}
			if r := agB.chama(p.ver, map[string]any{"id": id}); !r.IsError {
				t.Fatalf("%s: a B leu o cadastro da A: %s", p.ver, textoMCP(r))
			}
			if r := ag.chama(p.ver, map[string]any{"id": "nao-e-uuid"}); !r.IsError {
				t.Fatalf("%s: id malformado deveria falhar", p.ver)
			}
		})
	}

	t.Run("servicos", func(t *testing.T) {
		const nome = "Servico Laco Teste33"
		r := c.do("POST", "/v1/servicos", map[string]any{"nome": nome, "custo": "80", "valor_venda": "250,00", "lojas": []map[string]any{{"loja_id": x.b.loja}}})
		expect(t, r, 201)
		id := r.M()["id"].(string)
		var http map[string]any
		c.do("GET", "/v1/servicos/"+id, nil).JSON(&http)
		ver := mapaMCP(t, ag, "ver_servico", map[string]any{"id": id})
		for _, k := range []string{"id", "nome", "tipo", "codigo", "valor_venda"} {
			if http[k] == nil || ver[k] != http[k] {
				t.Fatalf("ver_servico: %s difere do HTTP: %v / %v", k, ver[k], http[k])
			}
		}
		var lista struct {
			Total int `json:"total"`
		}
		c.do("GET", "/v1/servicos?q=Laco", nil).JSON(&lista)
		busca := mapaMCP(t, ag, "buscar_servicos", map[string]any{"busca": "Laco"})
		if lista.Total != 1 || busca["total"] != float64(1) || !listaTemID(mapasDe(busca, "itens"), id) {
			t.Fatalf("buscar_servicos difere do HTTP (%d): %v", lista.Total, busca)
		}
		// outra empresa: busca vazia e leitura recusada
		if outra := mapaMCP(t, agB, "buscar_servicos", map[string]any{"busca": "Laco"}); outra["total"] != float64(0) {
			t.Fatalf("a B viu serviço da A: %v", outra)
		}
		if r := agB.chama("ver_servico", map[string]any{"id": id}); !r.IsError {
			t.Fatalf("a B leu o serviço da A: %s", textoMCP(r))
		}
		if r := ag.chama("ver_servico", map[string]any{"id": "nao-e-uuid"}); !r.IsError {
			t.Fatal("ver_servico com id malformado deveria falhar")
		}
	})
}

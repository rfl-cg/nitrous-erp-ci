package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CT-10: linha da compra marcada como ativo imobilizado. Como o uso e consumo, é um serviço genérico: vale no financeiro e não
// entra no estoque; na EFD não dá crédito direto de ICMS nem de PIS/Cofins.

func servicoAtivo(t *testing.T, c *client) string {
	t.Helper()
	r := c.do("POST", "/v1/servicos/ativo-imobilizado", nil)
	expect(t, r, 200)
	if r.M()["tipo"] != "servico" || r.M()["nome"] != "Ativo imobilizado" {
		t.Fatalf("serviço de ativo imobilizado: %s", r.Body)
	}
	return r.M()["id"].(string)
}

func TestCompraAtivoImobilizado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Ativo")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Máquinas Sul")
	rp := c.do("POST", "/v1/produtos", produto(b, "Arroz", nil))
	expect(t, rp, 201)
	prod := rp.M()["id"].(string)
	at := servicoAtivo(t, c)
	if outra := servicoAtivo(t, c); outra != at {
		t.Fatalf("o serviço é um só: %s e %s", at, outra)
	}
	ru := c.do("POST", "/v1/servicos/uso-consumo", nil)
	expect(t, ru, 200)
	uc := ru.M()["id"].(string)

	compra := map[string]any{"fornecedor_id": forn, "data_emissao": "2026-03-06", "itens": []map[string]any{
		{"item_id": prod, "quantidade": "4", "custo_unit": "20"},
		{"item_id": at, "quantidade": "1", "custo_unit": "1000", "ativo_imobilizado": true, "detalhes": "Balcão refrigerado"},
	}}
	r := c.do("POST", "/v1/compras-produtos", compra)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	linha := r.M()["itens"].([]any)[1].(map[string]any)
	if r.M()["total"] != "1080.00" || linha["ativo_imobilizado"] != true || linha["uso_consumo"] != false || linha["tipo"] != "servico" {
		t.Fatalf("compra: %s", r.Body)
	}
	if primeira := r.M()["itens"].([]any)[0].(map[string]any); primeira["ativo_imobilizado"] != nil {
		t.Fatalf("linha sem a marca não ganha campo novo: %v", primeira)
	}
	// estoque: só o arroz entra; a conta a pagar leva tudo
	if s := saldo(t, c, b.loja, prod); s != "12" {
		t.Fatalf("estoque do produto: %s", s)
	}
	if cs := custosDaCompra(t, h, id); len(cs) != 1 {
		t.Fatalf("movimentos de estoque: %v", cs)
	}
	if cs := contasDaOrigem(t, c, "pagar", "compra", id); len(cs) != 1 || cs[0]["valor"] != "1080.00" {
		t.Fatalf("contas a pagar: %v", cs)
	}
	r = c.do("GET", "/v1/compras-produtos/"+id, nil)
	expect(t, r, 200)
	if r.M()["itens"].([]any)[1].(map[string]any)["ativo_imobilizado"] != true {
		t.Fatalf("reabrir: %s", r.Body)
	}

	// uma marca ou a outra, e só no serviço dela
	for nome, l := range map[string]map[string]any{
		"as duas marcas":          {"item_id": at, "uso_consumo": true, "ativo_imobilizado": true},
		"serviço da outra marca":  {"item_id": uc, "ativo_imobilizado": true},
		"uso no serviço do ativo": {"item_id": at, "uso_consumo": true},
		"produto marcado":         {"item_id": prod, "ativo_imobilizado": true},
	} {
		l["quantidade"], l["custo_unit"] = "1", "10"
		if r := c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-03-06", "itens": []map[string]any{l}}); r.Status != 422 {
			t.Errorf("%s: %d %s", nome, r.Status, r.Body)
		}
	}

	// aprovação: trocar a marca muda o item, e o item faz parte do conteúdo preso (como no uso e consumo)
	impressao := func(linha map[string]any) string {
		t.Helper()
		linha["quantidade"], linha["custo_unit"] = "4", "20"
		r := c.do("PUT", "/v1/compras-produtos/"+id, map[string]any{"fornecedor_id": forn, "data_emissao": "2026-03-06", "itens": []map[string]any{linha,
			{"item_id": at, "quantidade": "1", "custo_unit": "1000", "ativo_imobilizado": true}}})
		expect(t, r, 200)
		var h1 string
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT encode(app_hash_documento('compra', $1), 'hex')`, id).Scan(&h1); err != nil {
			t.Fatal(err)
		}
		return h1
	}
	revenda := impressao(map[string]any{"item_id": prod})
	uso := impressao(map[string]any{"item_id": uc, "uso_consumo": true})
	ativo := impressao(map[string]any{"item_id": at, "ativo_imobilizado": true})
	if revenda == uso || revenda == ativo || uso == ativo {
		t.Errorf("a troca de marca não mudou a impressão: %s %s %s", revenda, uso, ativo)
	}

	// permissão: quem não importa nem lança compra não pede o serviço genérico
	sem, _ := usuarioNoGrupo(t, h, c, "Leitor", []string{"estoque.compras.ver", "itens.produtos.ver"})
	expect(t, sem.do("POST", "/v1/servicos/ativo-imobilizado", nil), 403)

	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "servico_ativo_imobilizado", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), at) {
		t.Fatalf("servico_ativo_imobilizado: %v %+v", err, res)
	}
}

// Na EFD ICMS/IPI a linha do ativo sai com CFOP 1551, CST x90 e sem ICMS (FAQ 11.1.9.1: o crédito vai pelo bloco G, 1/48 ao
// mês); na EFD Contribuições, sem crédito no C170 (CST 98; o crédito, se houver, é de F120 ou F130).
func TestSPEDAtivoImobilizado(t *testing.T) {
	e := abrir58(t, "Contab Ativo", "ativo59")
	semearSPED(t, e.h, e.tenant, e.x.b.loja, "2026-03", "10063021")
	const cnpjForn = "45723174000110"
	e.sql(t, `UPDATE notas_compras SET fornecedor_documento = $2, xml = replace(replace(xml, '44555666000100', $2), '<infNFe>', '<infNFe Id="NFe' || chave || '" versao="4.00">') WHERE tenant_id = $1 AND numero = '77'`, e.tenant, cnpjForn)
	var chave, nota string
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT chave, xml FROM notas_compras WHERE tenant_id = $1 AND numero = '77'`, e.tenant).Scan(&chave, &nota); err != nil {
		t.Fatal(err)
	}
	antes := e.gerar(t)
	if !strings.Contains(antes, "|C190|000|1102|18,00|100,00|100,00|18,00|") {
		t.Fatalf("antes de marcar: %s", antes)
	}

	at := servicoAtivo(t, e.c)
	forn := e.c.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Fornecedor SPED", "documento": cnpjForn})
	expect(t, forn, 201)
	lido := e.c.upload("/v1/compras/xml", "nota.xml", []byte(nota))
	expect(t, lido, 200)
	lancada := e.c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn.M()["id"], "data_emissao": "2026-03-06", "nfe_chave": chave,
		"comprovante_xml": lido.M()["comprovante_xml"],
		"itens":           []map[string]any{{"item_id": at, "quantidade": "5", "custo_unit": "20", "n_item_xml": 1, "ativo_imobilizado": true, "detalhes": "Balcão"}}})
	expect(t, lancada, 201)

	const contrib = "/v1/contador/sped/contribuicoes/checar"
	confere := func(caso string) {
		t.Helper()
		arq := e.gerar(t)
		if !strings.Contains(arq, "|C190|090|1551|0,00|100,00|0,00|0,00|") {
			t.Errorf("%s: C190 do ativo:\n%s", caso, arq)
		}
		itens := 0
		for _, c := range registros58(arq, "C170") {
			if c[11] != "1551" {
				continue
			}
			itens++
			if c[10] != "090" || c[13] != "0,00" || c[15] != "0,00" || c[7] != "100,00" {
				t.Errorf("%s: C170 do ativo: %v", caso, c)
			}
			if tipo := registros58(arq, "0200"); !strings.Contains(arq, "|0200|"+c[3]+"|") || !temTipo(tipo, c[3], "08") {
				t.Errorf("%s: 0200 com TIPO_ITEM 08: %v", caso, tipo)
			}
		}
		if itens != 1 {
			t.Errorf("%s: itens do ativo no C170: %d", caso, itens)
		}
		if x := registros58(arq, "E110"); len(x) != 1 || x[0][6] != "0,00" {
			t.Errorf("%s: créditos do E110: %v", caso, x)
		}
		g, texto := e.pendencia(t, "/v1/contador/sped/checar", "ativo_ciap", "")
		if g != "aviso" || !strings.Contains(texto, "1 linha") || !strings.Contains(texto, "R$ 18,00") || !strings.Contains(texto, "1/48") {
			t.Errorf("%s: aviso do CIAP: %q %s", caso, g, texto)
		}
		for _, cod := range []string{"ciap", "uso_consumo_sem_credito", "uso_consumo_sem_item"} {
			if g, texto := e.pendencia(t, "/v1/contador/sped/checar", cod, ""); g != "" {
				t.Errorf("%s: aviso que não é do ativo: %s %s", caso, cod, texto)
			}
		}
		r := e.ce.do("POST", contrib, map[string]any{"competencia": "2026-03"})
		expect(t, r, 200)
		var f130 string
		for _, p := range r.M()["pendencias"].([]any) {
			if m := p.(map[string]any); m["codigo"] == "ativo_f120_f130" {
				f130 = m["gravidade"].(string) + " " + m["texto"].(string)
			}
		}
		if !strings.HasPrefix(f130, "aviso ") || !strings.Contains(f130, "1 linha") || !strings.Contains(f130, "F130") {
			t.Errorf("%s: aviso das contribuições: %q %s", caso, f130, r.Body)
		}
		if c := r.M()["resumo"].(map[string]any)["pis_credito"]; c != "0.00" {
			t.Errorf("%s: crédito de PIS do ativo: %v", caso, c)
		}
	}
	confere("ligada ao item da NF-e")
	// compra sem o XML anexado: a linha não sabe o item, mas toda a compra é do ativo, então a nota inteira também
	e.sql(t, `UPDATE compra_itens SET n_item_xml = NULL WHERE tenant_id = $1 AND ativo_imobilizado`, e.tenant)
	confere("sem a ligação ao item")
	// compra digitada: o serviço escolhido à mão, sem a marca no corpo, dá o mesmo arquivo
	expect(t, e.c.do("PUT", "/v1/compras-produtos/"+lancada.M()["id"].(string), map[string]any{"fornecedor_id": forn.M()["id"], "data_emissao": "2026-03-06", "nfe_chave": chave,
		"itens": []map[string]any{{"item_id": at, "quantidade": "5", "custo_unit": "20"}}}), 200)
	confere("serviço escolhido à mão")
}

// O serviço genérico da linha já é a marca: pela API, na edição, pelo MCP e ao salvar de novo uma linha antiga, sem o campo no corpo.
func TestCompraMarcaPeloServico(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Marca")
	forn := fornecedor(t, c, "04221987000125", "Máquinas Sul")
	at := servicoAtivo(t, c)
	ru := c.do("POST", "/v1/servicos/uso-consumo", nil)
	expect(t, ru, 200)
	uc := ru.M()["id"].(string)
	regrasMCP(t, c, true, map[string]string{"estoque": "liberar", "vendas_compras": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente ativo")

	compra := func() map[string]any {
		return map[string]any{"fornecedor_id": forn, "data_emissao": "2026-03-06", "itens": []map[string]any{
			{"item_id": at, "quantidade": "1", "custo_unit": "1000"},
			{"item_id": uc, "quantidade": "1", "custo_unit": "50"},
		}}
	}
	marcas := func(caso string, m map[string]any) {
		t.Helper()
		itens := m["itens"].([]any)
		a, u := itens[0].(map[string]any), itens[1].(map[string]any)
		if a["ativo_imobilizado"] != true || a["uso_consumo"] != false || u["uso_consumo"] != true || u["ativo_imobilizado"] != nil {
			t.Errorf("%s: marcas pelo serviço: %v / %v", caso, a, u)
		}
	}
	r := c.do("POST", "/v1/compras-produtos", compra())
	expect(t, r, 201)
	marcas("API", r.M())
	id := r.M()["id"].(string)
	r = c.do("PUT", "/v1/compras-produtos/"+id, compra())
	expect(t, r, 200)
	marcas("edição", r.M())
	// linha gravada antes, sem a marca: ganha ao salvar de novo
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE compra_itens SET uso_consumo = false, ativo_imobilizado = false WHERE compra_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	r = c.do("PUT", "/v1/compras-produtos/"+id, compra())
	expect(t, r, 200)
	marcas("linha antiga", r.M())
	marcas("MCP", mapaMCP(t, ag, "lancar_compra", map[string]any{"tipo": "produto", "compra": compra()}))
}

// Com o rateio ligado, a linha do ativo e a de uso e consumo levam a própria parte do frete; o custo da mercadoria não a paga.
// O serviço comum continua como era (o frete vai todo para os produtos).
func TestCompraRateioDasLinhasMarcadas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Rateio")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Máquinas Sul")
	novoProduto := func(nome string, extra map[string]any) string {
		r := c.do("POST", "/v1/produtos", produto(b, nome, extra))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	arroz, pesado := novoProduto("Arroz", nil), novoProduto("Feijão", map[string]any{"peso_liquido": "2"})
	at := servicoAtivo(t, c)
	ru := c.do("POST", "/v1/servicos/uso-consumo", nil)
	expect(t, ru, 200)
	uc := ru.M()["id"].(string)
	rs := c.do("POST", "/v1/servicos", map[string]any{"nome": "Montagem", "valor_venda": "50", "lojas": []map[string]any{{"loja_id": b.loja}}})
	expect(t, rs, 201)
	comum := rs.M()["id"].(string)
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	for _, k := range []struct{ caso, modo, produto, outra, parte, parteOutra, custo string }{
		{"ativo", "valor", arroz, at, "10.00", "90.00", "11"},
		{"uso e consumo", "valor", arroz, uc, "10.00", "90.00", "11"},
		{"serviço comum", "valor", arroz, comum, "100.00", "0.00", "20"},
		// por peso: a linha marcada não tem peso, então a compra reparte por valor, como com um produto sem peso
		{"ativo por peso", "peso", pesado, at, "10.00", "90.00", "11"},
		{"serviço comum por peso", "peso", pesado, comum, "100.00", "0.00", "20"},
	} {
		cfg["compra_ratear"] = k.modo
		expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
		r := c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-03-06", "frete": "100,00", "itens": []map[string]any{
			{"item_id": k.produto, "quantidade": "10", "custo_unit": "10"},
			{"item_id": k.outra, "quantidade": "1", "custo_unit": "900"},
		}})
		expect(t, r, 201)
		itens := r.M()["itens"].([]any)
		p, o := itens[0].(map[string]any), itens[1].(map[string]any)
		if p["rateio"] != k.parte || o["rateio"] != k.parteOutra {
			t.Errorf("%s: rateio %v / %v, queria %s / %s", k.caso, p["rateio"], o["rateio"], k.parte, k.parteOutra)
		}
		if cs := custosDaCompra(t, h, r.M()["id"].(string)); len(cs) != 1 || cs[0][1] != k.custo {
			t.Errorf("%s: custo de entrada %v, queria %s", k.caso, cs, k.custo)
		}
	}
}

// Por peso, a linha marcada (sem peso) leva a parte dela por valor e os produtos repartem o resto pelo peso: marcar um item da nota
// não muda o critério dos produtos.
func TestCompraRateioPorPesoComLinhaMarcada(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Peso")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Máquinas Sul")
	novoProduto := func(nome, peso string) string {
		r := c.do("POST", "/v1/produtos", produto(b, nome, map[string]any{"peso_liquido": peso}))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	saco, pacote := novoProduto("Saco", "50"), novoProduto("Pacote", "1")
	ru := c.do("POST", "/v1/servicos/uso-consumo", nil)
	expect(t, ru, 200)
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	cfg["compra_ratear"] = "peso"
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	produtos := []map[string]any{{"item_id": saco, "quantidade": "10", "custo_unit": "10"}, {"item_id": pacote, "quantidade": "10", "custo_unit": "10"}}
	for _, k := range []struct {
		caso   string
		itens  []map[string]any
		rateio []string
	}{
		{"só produtos", produtos, []string{"100.00", "2.00"}},
		{"com uso e consumo", append(slices.Clone(produtos), map[string]any{"item_id": ru.M()["id"], "quantidade": "1", "custo_unit": "20"}), []string{"90.90", "1.82", "9.28"}},
	} {
		r := c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-03-06", "frete": "102,00", "itens": k.itens})
		expect(t, r, 201)
		if got := rateios59(r.M()); !slices.Equal(got, k.rateio) {
			t.Errorf("%s: rateio %v, queria %v", k.caso, got, k.rateio)
		}
	}
}

func rateios59(compra map[string]any) []string {
	out := []string{}
	for _, it := range compra["itens"].([]any) {
		out = append(out, it.(map[string]any)["rateio"].(string))
	}
	return out
}

// Compra gravada antes da marca do ativo (até a migration 2230): a linha de uso e consumo, marcada ou não, tinha rateio 0 e o produto
// levava o frete inteiro. Salvar de novo mudando só a observação não mexe no rateio nem no estoque, mesmo com o estoque fechado.
func TestCompraAntigaSalvaDeNovoNaoMexeNoCusto(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Antiga")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Máquinas Sul")
	rp := c.do("POST", "/v1/produtos", produto(b, "Arroz", nil))
	expect(t, rp, 201)
	prod := rp.M()["id"].(string)
	ru := c.do("POST", "/v1/servicos/uso-consumo", nil)
	expect(t, ru, 200)
	uc := ru.M()["id"].(string)
	rs := c.do("POST", "/v1/servicos", map[string]any{"nome": "Montagem", "valor_venda": "50", "lojas": []map[string]any{{"loja_id": b.loja}}})
	expect(t, rs, 201)
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	ratear := func(modo string) {
		t.Helper()
		cfg["compra_ratear"] = modo
		expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	}
	corpo := func(obs, qtd, outro string) map[string]any {
		return map[string]any{"fornecedor_id": forn, "data_emissao": "2026-03-06", "frete": "50,00", "observacoes": obs, "itens": []map[string]any{
			{"item_id": prod, "quantidade": qtd, "custo_unit": "10"},
			{"item_id": outro, "quantidade": "1", "custo_unit": "100"},
		}}
	}
	movimentos := func(id string) (n int) {
		t.Helper()
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM estoque_movimentos WHERE origem_id = $1`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	ratear("valor")
	// a compra antiga se faz com um serviço comum (que, como antes, não leva rateio) e a troca da linha direto no banco
	antiga := func(marcada bool) string {
		t.Helper()
		r := c.do("POST", "/v1/compras-produtos", corpo("", "10", rs.M()["id"].(string)))
		expect(t, r, 201)
		id := r.M()["id"].(string)
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE compra_itens SET item_id = $2, uso_consumo = $3 WHERE compra_id = $1 AND tipo = 'servico'`, id, uc, marcada); err != nil {
			t.Fatal(err)
		}
		return id
	}
	salvar := func(caso, id string, in map[string]any, rateio []string, movs int) {
		t.Helper()
		r := c.do("PUT", "/v1/compras-produtos/"+id, in)
		if r.Status != 200 {
			t.Errorf("%s: %d %s", caso, r.Status, r.Body)
			return
		}
		if got := rateios59(r.M()); !slices.Equal(got, rateio) {
			t.Errorf("%s: rateio %v, queria %v", caso, got, rateio)
		}
		if n := movimentos(id); n != movs {
			t.Errorf("%s: movimentos de estoque %d, queria %d", caso, n, movs)
		}
	}
	marcada, semMarca, mudada := antiga(true), antiga(false), antiga(true)
	for caso, id := range map[string]string{"uso e consumo marcado": marcada, "serviço genérico sem marca": semMarca} {
		salvar(caso, id, corpo("só a observação", "10", uc), []string{"50.00", "0.00"}, 1)
		salvar(caso+", de novo", id, corpo("outra observação", "10", uc), []string{"50.00", "0.00"}, 1)
	}
	// mudou o que decide o rateio (a quantidade): vale a regra de agora, e o estoque é refeito
	salvar("quantidade mudada", mudada, corpo("", "20", uc), []string{"33.33", "16.67"}, 3)
	// mudou o critério da empresa: recalcula, como já acontecia
	ratear("nao")
	salvar("sem rateio", semMarca, corpo("", "10", uc), []string{"0.00", "0.00"}, 3)
	ratear("valor")
	fecharArea(t, c, "estoque", "2026-03-31")
	salvar("estoque fechado", marcada, corpo("com o estoque fechado", "10", uc), []string{"50.00", "0.00"}, 1)
}

// Quem não vê o custo não grava linha de uso e consumo ou do ativo sem valor: não há custo de cadastro para o serviço genérico, e a
// tela dele não deixa digitar. Com o item da NF-e de uma compra nova, o valor vem da nota.
func TestCompraMarcadaSemVerOCusto(t *testing.T) {
	s := montar58(t, "Ativo Sem Custo")
	x := s.x
	at := servicoAtivo(t, x.admin)
	ru := x.admin.do("POST", "/v1/servicos/uso-consumo", nil)
	expect(t, ru, 200)
	id := s.criar(t, map[string]any{"fornecedor_id": s.forn, "data_emissao": diaRelogio(0), "itens": []map[string]any{{"item_id": s.item, "quantidade": "1", "custo_unit": "450"}}})
	s.ocultarCusto(t)
	for caso, item := range map[string]any{"ativo": at, "uso e consumo": ru.M()["id"]} {
		linha := map[string]any{"item_id": item, "quantidade": "1", "custo_unit": ""}
		for onde, r := range map[string]resp{
			"compra nova": x.admin.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": s.forn, "data_emissao": diaRelogio(0), "itens": []map[string]any{linha}}),
			"edição":      x.admin.do("PUT", "/v1/compras-produtos/"+id, map[string]any{"fornecedor_id": s.forn, "data_emissao": diaRelogio(0), "itens": []map[string]any{linha}}),
		} {
			if r.Status != 422 || !strings.Contains(string(r.Body), "quem tem acesso ao custo") {
				t.Errorf("%s, %s: %d %s", caso, onde, r.Status, r.Body)
			}
		}
	}
	s.verCusto(t)
	mesmoNumero(t, "total que ficou", s.ficha(t, id).Total, "450")
}

// Nota com um item de revenda (credita) e um bem: no arquivo das Contribuições o bem vai no C170 com CST 98 e sem valor.
func TestContribAtivoNoArquivo(t *testing.T) {
	e := abrir58(t, "Contab Ativo CST", "ativocst59")
	semearSPED(t, e.h, e.tenant, e.x.b.loja, "2026-03", "10063021")
	const cnpjForn = "45723174000110"
	const bem = `<det nItem="2"><prod><cProd>BEM1</cProd><cEAN>SEM GTIN</cEAN><xProd>Balcao do fornecedor</xProd><NCM>84186999</NCM><CFOP>5102</CFOP><uCom>UN</uCom><qCom>1.0000</qCom><vProd>100.00</vProd></prod>` +
		`<imposto><ICMS><ICMS00><orig>0</orig><CST>00</CST><vBC>100.00</vBC><pICMS>18.00</pICMS><vICMS>18.00</vICMS></ICMS00></ICMS><PIS><PISAliq><CST>01</CST><vBC>100.00</vBC><pPIS>1.65</pPIS><vPIS>1.65</vPIS></PISAliq></PIS><COFINS><COFINSAliq><CST>01</CST><vBC>100.00</vBC><pCOFINS>7.60</pCOFINS><vCOFINS>7.60</vCOFINS></COFINSAliq></COFINS></imposto></det>`
	e.sql(t, `UPDATE notas_compras SET fornecedor_documento = $2, valor_total = 200,
		xml = replace(replace(replace(replace(replace(xml, '44555666000100', $2), '<infNFe>', '<infNFe Id="NFe' || chave || '" versao="4.00">'), '<CST>50</CST>', '<CST>01</CST>'),
			'<vBC>100.00</vBC><vICMS>18.00</vICMS><vProd>100.00</vProd><vNF>100.00</vNF><vPIS>1.65</vPIS><vCOFINS>7.60</vCOFINS></ICMSTot>',
			'<vBC>200.00</vBC><vICMS>36.00</vICMS><vProd>200.00</vProd><vNF>200.00</vNF><vPIS>3.30</vPIS><vCOFINS>15.20</vCOFINS></ICMSTot>'),
			'<total>', $3::text || '<total>')
		WHERE tenant_id = $1 AND numero = '77'`, e.tenant, cnpjForn, bem)
	var chave, nota string
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT chave, xml FROM notas_compras WHERE tenant_id = $1 AND numero = '77'`, e.tenant).Scan(&chave, &nota); err != nil {
		t.Fatal(err)
	}
	feijao, _ := e.produto(t, "Feijão", nil)
	at := servicoAtivo(t, e.c)
	forn := e.c.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Fornecedor SPED", "documento": cnpjForn})
	expect(t, forn, 201)
	lido := e.c.upload("/v1/compras/xml", "nota.xml", []byte(nota))
	expect(t, lido, 200)
	expect(t, e.c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn.M()["id"], "data_emissao": "2026-03-06", "nfe_chave": chave,
		"comprovante_xml": lido.M()["comprovante_xml"],
		"itens": []map[string]any{
			{"item_id": feijao, "quantidade": "5", "custo_unit": "20", "n_item_xml": 1},
			{"item_id": at, "quantidade": "1", "custo_unit": "100", "n_item_xml": 2, "ativo_imobilizado": true},
		}}), 201)
	r := e.ce.do("POST", "/v1/contador/sped/contribuicoes", map[string]any{"competencia": "2026-03", "conta_receita": "3.1.01", "conta_compras": "1.1.05", "conta_despesa": "4.1.01"})
	expect(t, r, 200)
	if r.M()["gerado"] != true {
		t.Fatalf("geração: %s", r.Body)
	}
	a := e.ce.do("GET", "/v1/contador/arquivos/"+r.M()["id"].(string)+"/arquivo", nil)
	expect(t, a, 200)
	arq := string(a.Body)
	var bens, revendas int
	for _, c := range registros58(arq, "C170") {
		zero := func(i int) bool { return c[i] == "" || c[i] == "0,00" || c[i] == "0" }
		switch c[11] {
		case "1551":
			bens++
			if c[25] != "98" || c[31] != "98" || !zero(30) || !zero(36) {
				t.Errorf("C170 do bem: %v", c)
			}
		case "1102":
			revendas++
			if c[25] != "50" || c[31] != "50" || zero(30) || zero(36) {
				t.Errorf("C170 da revenda: %v", c)
			}
		}
	}
	if bens != 1 || revendas != 1 {
		t.Errorf("C170: bem %d, revenda %d\n%s", bens, revendas, arq)
	}
}

func temTipo(linhas [][]string, cod, tipo string) bool {
	for _, c := range linhas {
		if c[2] == cod {
			return c[7] == tipo
		}
	}
	return false
}

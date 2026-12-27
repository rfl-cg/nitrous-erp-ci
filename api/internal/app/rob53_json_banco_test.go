package app_test

import (
	"context"
	"testing"
)

// ROB-53: coluna jsonb com formato que não cabe no destino (jsonb não guarda texto torto, só valor de outro tipo, como um
// formato antigo) falha a operação em vez de virar «vazio». O dado válido continua passando (varredura abaixo).

func TestROB53ReajusteComRegraQuebradaNoBanco(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rob53 Reajuste")
	b := carregarBase(t, c)
	a := criarProdutoReaj(t, c, b, "Alfa", "8,00", "10,00")
	r := c.do("POST", "/v1/reajustes-preco", map[string]any{"filtro": map[string]any{"ids": []string{a}}, "regra": regraReaj("percentual", "10", []string{"preco"}, "nenhum")})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("GET", "/v1/reajustes-preco/"+id, nil), 200)

	// o reajuste é imutável por gatilho (migration 1205): o formato antigo entra com os gatilhos desligados, como um dado que já estava no banco
	semGatilhos(t, h, `UPDATE reajustes_preco SET regra = '"formato antigo"'::jsonb WHERE id = $1`, id)
	// o detalhe falha (a regra é o que o histórico mostra); a lista abre, com a linha sem regra
	if got := c.do("GET", "/v1/reajustes-preco/"+id, nil); got.Status != 500 {
		t.Fatalf("detalhe com a regra quebrada: esperava 500, veio %d: %s", got.Status, got.Body)
	}
	lista := c.do("GET", "/v1/reajustes-preco", nil)
	expect(t, lista, 200)
	var hist struct{ Items []map[string]any }
	lista.JSON(&hist)
	if len(hist.Items) != 1 || hist.Items[0]["id"] != id {
		t.Fatalf("a lista devia trazer o reajuste de regra ilegível: %s", lista.Body)
	}
	if precoDoProduto(t, c, a) != "11.00" {
		t.Fatal("ler o histórico quebrado não pode mexer nos preços")
	}
}

func TestROB53ImportacaoComMapeamentoQuebradoNaoGravaLinhas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rob53 Importacao")
	csv := "Nome;CPF/CNPJ\nAna Paula Ribeiro;529.982.247-25\nBruno Lima;111.444.777-35\n"
	lote := lancaMigracao(t, c, "tipo=pessoas&papel=cliente", "rob53.csv", []byte(csv))
	id := lote["id"].(string)
	previaMigracao(t, c, id, nil)

	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE migracoes SET mapeamento = '"formato antigo"'::jsonb WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if got := c.do("POST", "/v1/migracao-gestaoclick/lotes/"+id+"/confirmar", nil); got.Status != 500 {
		t.Fatalf("confirmar com o mapeamento quebrado: esperava 500, veio %d: %s", got.Status, got.Body)
	}
	if n := totalLista(t, c, "/v1/clientes"); n != 0 {
		t.Fatalf("o lote quebrado gravou %d cliente(s)", n)
	}
}

// Tela de configuração ilegível abre com o padrão (a pessoa salva de novo); o fluxo de dinheiro que lê a mesma coluna falha.
func TestROB53ConfigIlegivelAbreAMasFluxoFalha(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rob53 Config")
	for _, rota := range []string{"/v1/vendas-config", "/v1/estoque/configuracoes"} {
		cfg := c.do("GET", rota, nil)
		expect(t, cfg, 200)
		expect(t, c.do("PUT", rota, cfg.M()), 200) // garante a linha da empresa
	}
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `UPDATE vendas_config SET config = '"formato antigo"'::jsonb`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE estoque_config SET config = '"formato antigo"'::jsonb`); err != nil {
		t.Fatal(err)
	}
	for _, rota := range []string{"/v1/vendas-config", "/v1/estoque/configuracoes"} {
		expect(t, c.do("GET", rota, nil), 200)
	}
	// o fluxo de compra lê a config do estoque: com ela ilegível, a operação falha em vez de seguir com o padrão
	b := carregarBase(t, c)
	forn := fornecedorEm(t, c, "04221987000125", "Fornecedor Rob53", "SP")
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	item := c.do("POST", "/v1/produtos", produto(b, "Produto Rob53", nil))
	expect(t, item, 201)
	r := c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-18", "situacao_id": sits[2]["id"], "forma_pagamento": "avista",
		"itens": []map[string]any{{"item_id": item.M()["id"], "quantidade": "1", "custo_unit": "10,00"}}})
	if r.Status != 500 {
		t.Fatalf("compra com a config do estoque ilegível: esperava 500, veio %d: %s", r.Status, r.Body)
	}
}

// Registro com campos extras ilegíveis abre (o campo extra só enfeita a tela).
func TestROB53CamposExtrasIlegiveisNaoTrancamOPedidoNemACompra(t *testing.T) {
	h := setup(t)
	c, b, _, confirmada := lojaNaBahia(t, h, "Rob53 Extras", 3)
	forn := fornecedorEm(t, c, "04221987000125", "Fornecedor Extras", "SP")
	compra := comprarPara(t, c, b, forn, confirmada, "1", "10,00")
	id := compra["id"].(string)
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `UPDATE compras SET campos_extras = '"formato antigo"'::jsonb WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	r := c.do("GET", "/v1/compras-produtos/"+id, nil)
	expect(t, r, 200)
	if extras, ok := r.M()["campos_extras"].(map[string]any); !ok || len(extras) != 0 {
		t.Fatalf("campos_extras devia voltar vazio: %s", r.Body)
	}
}

// Varredura: dados criados pelos fluxos reais de uma empresa nova continuam lendo sem erro depois da troca por DecodificarJSON.
func TestROB53VarreduraLeiturasDeColunaJSON(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rob53 Varredura")
	b := carregarBase(t, c)
	a := criarProdutoReaj(t, c, b, "Alfa", "8,00", "10,00")
	r := c.do("POST", "/v1/reajustes-preco", map[string]any{"filtro": map[string]any{"ids": []string{a}}, "regra": regraReaj("percentual", "10", []string{"preco", "custo"}, "nenhum")})
	expect(t, r, 201)
	idReaj := r.M()["id"].(string)
	lote := lancaMigracao(t, c, "tipo=pessoas&papel=cliente", "varredura.csv", []byte("Nome;CPF/CNPJ\nAna Paula Ribeiro;529.982.247-25\n"))
	idLote := lote["id"].(string)
	previaMigracao(t, c, idLote, nil)
	rotas := []string{
		"/v1/reajustes-preco", "/v1/reajustes-preco/" + idReaj,
		"/v1/migracao-gestaoclick/lotes", "/v1/migracao-gestaoclick/lotes/" + idLote,
		"/v1/estoque/configuracoes", "/v1/vendas-config", "/v1/produtos/" + a,
	}
	for _, rota := range rotas {
		if got := c.do("GET", rota, nil); got.Status != 200 {
			t.Errorf("GET %s: esperava 200, veio %d: %s", rota, got.Status, got.Body)
		}
	}
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+idLote+"/confirmar", nil), 200)
}

// Varredura dos fluxos fiscais e financeiros: o dado criado pelos fluxos reais continua lendo sem erro (NF-e, NFS-e, pacote do
// contador, EFD Contribuições, importação de lançamentos, antecipação parcial e compras).
func TestROB53VarreduraFluxosFiscaisEFinanceiros(t *testing.T) {
	h := setup(t)

	t.Run("NF-e", func(t *testing.T) {
		c, _ := h.empresa("Rob53 NFe")
		x := montarFiscal(t, c)
		r := c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", map[string]any{"pessoa_id": x.cliente}, "3", "20,00"))
		expect(t, r, 201)
		id := r.M()["id"].(string)
		got := c.do("GET", "/v1/fiscal/nfe/"+id, nil)
		expect(t, got, 200)
		if itens, _ := got.M()["itens"].([]any); len(itens) != 1 {
			t.Fatalf("nota lida: %s", got.Body)
		}
	})

	t.Run("NFS-e", func(t *testing.T) {
		c, _ := h.empresa("Rob53 NFSe")
		x := montarNFSe(t, c)
		r := c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"impostos": map[string]any{"pis": map[string]any{"aliquota": "0.65"}}}))
		expect(t, r, 201)
		id := r.M()["id"].(string)
		expect(t, c.do("GET", "/v1/fiscal/nfse/"+id, nil), 200)
		expect(t, c.do("GET", "/v1/fiscal/nfse", nil), 200)
	})

	t.Run("pacote do contador", func(t *testing.T) {
		c := semearPacote(t, h, "Rob53 Pacote")
		adm := c.x.admin
		r := adm.do("POST", "/v1/fiscal/pacote-contador", map[string]any{"mes": mesPacote})
		expect(t, r, 200)
		p := esperarPacote(t, adm, r.M()["id"].(string))
		if p["status"] != "pronto" {
			t.Fatalf("pacote: %v", p)
		}
		expect(t, adm.do("GET", "/v1/fiscal/pacote-contador", nil), 200)
	})

	t.Run("EFD Contribuições", func(t *testing.T) {
		c, _ := h.empresa("Rob53 Contab")
		x := montarFiscal(t, c)
		expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
		tenant := ctTenant(t, h, "Rob53 Contab")
		ym := mesContribCT
		semearSPED(t, h, tenant, x.b.loja, ym, "10063021")
		ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador Rob53", emailContador("rob53"), nil), senhaContador, true)
		ce := abrirEmpresa(t, ct, tenant)
		expect(t, ce.do("POST", "/v1/contador/sped/contribuicoes/checar", map[string]any{"competencia": ym}), 200)
	})

	t.Run("importação de lançamentos", func(t *testing.T) {
		c, _ := h.empresa("Rob53 Fin Importar")
		montarFin(t, c)
		csv := "Histórico;Data de vencimento;Qtd Reais;Plano de contas\nAluguel jan;10/01/2027;2.500,00;1.1.1\n"
		up := c.upload("/v1/financeiro/contas-a-pagar/importacoes", "rob53.csv", []byte(csv))
		expect(t, up, 201)
		id := up.M()["id"].(string)
		mapa := up.M()["mapeamento"].(map[string]any)
		mapa["Qtd Reais"] = "valor"
		expect(t, c.do("PUT", "/v1/importacoes-financeiro/"+id+"/mapeamento", map[string]any{"mapeamento": mapa}), 200)
		r := c.do("POST", "/v1/importacoes-financeiro/"+id+"/confirmar", nil)
		expect(t, r, 200)
		if r.M()["importados"].(float64) != 1 {
			t.Fatalf("importação: %s", r.Body)
		}
	})

	t.Run("antecipação parcial e compra", func(t *testing.T) {
		c, b, _, confirmada := lojaNaBahia(t, h, "Rob53 Antecipacao", 3)
		sp := fornecedorEm(t, c, "04221987000125", "Fornecedor Paulista", "SP")
		compra := comprarPara(t, c, b, sp, confirmada, "10", "100,00")
		if compra["antecipacao_parcial"] == nil {
			t.Fatalf("a compra SP → BA devia calcular a antecipação: %v", compra)
		}
		got := c.do("GET", "/v1/compras-produtos/"+compra["id"].(string), nil)
		expect(t, got, 200)
		if got.M()["antecipacao_parcial"] == nil {
			t.Fatalf("a compra lida perdeu a antecipação: %s", got.Body)
		}
	})
}

// Pedido com endereço de entrega e campos extras ilegíveis abre: sem endereço e com os campos vazios.
func TestROB53PedidoComExtrasEEnderecoIlegiveisAbre(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rob53 Pedido")
	x := montarFiscal(t, c)
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)

	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pedidos SET campos_extras = '"x"'::jsonb, endereco_entrega = '"x"'::jsonb WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	got := c.do("GET", "/v1/orcamentos/"+id, nil)
	expect(t, got, 200)
	m := got.M()
	if extras, ok := m["campos_extras"].(map[string]any); !ok || len(extras) != 0 {
		t.Fatalf("campos_extras devia voltar vazio: %s", got.Body)
	}
	if m["endereco_entrega"] != nil {
		t.Fatalf("o endereço ilegível devia voltar sem endereço: %v", m["endereco_entrega"])
	}
}

// Histórico: uma linha ilegível não esconde as outras (a lista abre; o detalhe continua estrito).
func TestROB53HistoricoComUmaLinhaIlegivelListaAsOutras(t *testing.T) {
	h := setup(t)
	ctx := context.Background()

	t.Run("lotes da migração", func(t *testing.T) {
		c, _ := h.empresa("Rob53 Hist Migracao")
		ids := []string{}
		for _, nome := range []string{"a.csv", "b.csv"} {
			ids = append(ids, lancaMigracao(t, c, "tipo=pessoas&papel=cliente", nome, []byte("Nome;CPF/CNPJ\nAna Paula Ribeiro;529.982.247-25\n"))["id"].(string))
		}
		if _, err := h.db.Sys.Exec(ctx, `UPDATE migracoes SET parametros = '"formato antigo"'::jsonb WHERE id = $1`, ids[0]); err != nil {
			t.Fatal(err)
		}
		r := c.do("GET", "/v1/migracao-gestaoclick/lotes", nil)
		expect(t, r, 200)
		var lista []map[string]any
		r.JSON(&lista)
		if len(lista) != 2 {
			t.Fatalf("a lista devia trazer os dois lotes: %s", r.Body)
		}
		if got := c.do("GET", "/v1/migracao-gestaoclick/lotes/"+ids[0], nil); got.Status != 500 {
			t.Fatalf("o detalhe do lote ilegível segue estrito: %d %s", got.Status, got.Body)
		}
		expect(t, c.do("GET", "/v1/migracao-gestaoclick/lotes/"+ids[1], nil), 200)
	})

	t.Run("importações de cadastros", func(t *testing.T) {
		c, _ := h.empresa("Rob53 Hist Cadastros")
		csv := []byte("Nome;CPF/CNPJ\nAna Paula Ribeiro;529.982.247-25\n")
		a := c.upload("/v1/clientes/importacoes", "a.csv", csv)
		expect(t, a, 201)
		expect(t, c.upload("/v1/clientes/importacoes", "b.csv", csv), 201)
		if _, err := h.db.Sys.Exec(ctx, `UPDATE importacoes SET erros = '"formato antigo"'::jsonb WHERE id = $1`, a.M()["id"]); err != nil {
			t.Fatal(err)
		}
		r := c.do("GET", "/v1/clientes/importacoes", nil)
		expect(t, r, 200)
		var lista []map[string]any
		r.JSON(&lista)
		if len(lista) != 2 {
			t.Fatalf("o histórico devia trazer as duas importações: %s", r.Body)
		}
		if got := c.do("GET", "/v1/importacoes/"+a.M()["id"].(string), nil); got.Status != 500 {
			t.Fatalf("o detalhe da importação ilegível segue estrito: %d %s", got.Status, got.Body)
		}
	})

	t.Run("importações de lançamentos", func(t *testing.T) {
		c, _ := h.empresa("Rob53 Hist Lancamentos")
		montarFin(t, c)
		csv := []byte("Histórico;Data de vencimento;Qtd Reais;Plano de contas\nAluguel jan;10/01/2027;2.500,00;1.1.1\n")
		a := c.upload("/v1/financeiro/contas-a-pagar/importacoes", "a.csv", csv)
		expect(t, a, 201)
		expect(t, c.upload("/v1/financeiro/contas-a-pagar/importacoes", "b.csv", csv), 201)
		if _, err := h.db.Sys.Exec(ctx, `UPDATE importacoes SET erros = '"formato antigo"'::jsonb WHERE id = $1`, a.M()["id"]); err != nil {
			t.Fatal(err)
		}
		r := c.do("GET", "/v1/financeiro/contas-a-pagar/importacoes", nil)
		expect(t, r, 200)
		var lista []map[string]any
		r.JSON(&lista)
		if len(lista) != 2 {
			t.Fatalf("o histórico devia trazer as duas importações: %s", r.Body)
		}
		if got := c.do("GET", "/v1/importacoes-financeiro/"+a.M()["id"].(string), nil); got.Status != 500 {
			t.Fatalf("o detalhe da importação ilegível segue estrito: %d %s", got.Status, got.Body)
		}
	})
}

package app_test

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/perms"
)

// Achados da revisão independente da Onda 1 (OE-01 a OE-09): cada um com o teste que o prende.

// OE-01: a automação de situação e a devolução não mexem em contas a receber de período fechado do financeiro.
func TestFechamentoFinanceiroAutomacoesEDevolucao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao Fechamento Fin")
	x := montarVendas(t, c)
	venda := vendaArroz(t, c, x, "3", map[string]any{}) // a receber em aberto, competência 2026-11-08
	id := venda["id"].(string)
	if len(contasDaOrigem(t, c, "receber", "venda", id)) == 0 {
		t.Fatal("a venda deveria ter lançado o financeiro")
	}
	fecharArea(t, c, "financeiro", "2026-11-10")

	// trocar para uma situação que não lança financeiro removeria a conta de período fechado
	r := c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Período fechado") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	if len(contasDaOrigem(t, c, "receber", "venda", id)) == 0 {
		t.Fatal("a conta a receber de período fechado não pode sumir")
	}
	// uma venda nova de competência fechada não cria a conta a receber
	expect(t, c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}), 409)
	// devolução (hoje) de venda de período fechado: abateria a conta fechada
	devolver := func() resp {
		return c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": id, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}})
	}
	r = devolver()
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "exceção") {
		t.Fatalf("a recusa tem de dizer como liberar: %s", r.Body)
	}
	if saldo(t, c, x.b.loja, x.arroz) != "5" {
		t.Fatal("a devolução recusada não pode devolver estoque")
	}
	// com exceção do financeiro, a devolução passa
	expect(t, c.do("POST", "/v1/config/fechamento/excecoes", map[string]any{"area": "financeiro", "minutos": 30, "motivo": "devolução de venda antiga"}), 201)
	expect(t, devolver(), 201)
	if saldo(t, c, x.b.loja, x.arroz) != "6" {
		t.Fatal("com exceção a devolução devolve o estoque")
	}
}

// OE-03: o bloqueio de venda abaixo do custo vale ao gerar a venda de um orçamento e quando o desconto geral piora.
func TestVendaAbaixoDoCustoGerarVendaEDescontoGeral(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao Abaixo Custo")
	x := montarVendas(t, c)
	b := x.b
	perfil := []string{"vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.orcamentos.editar", "vendas.vendas.ver", "vendas.vendas.criar", "vendas.vendas.editar", "cadastros.clientes.ver", "itens.produtos.ver"}
	g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Vendedor revisão", "permissoes": perfil})
	expect(t, g, 201)
	acesso := map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vendedor", "email": "rev.vendedor@nitrous.test", "lojas": []string{b.loja}, "acesso": acesso}), 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Gerente", "email": "rev.gerente@nitrous.test", "lojas": []string{b.loja}, "codigo_gerente": "4321", "acesso": acesso}), 201)
	u := login(t, h, "rev.vendedor@nitrous.test", "senha-forte-123")
	var cfg map[string]any
	c.do("GET", "/v1/vendas-config", nil).JSON(&cfg)
	cfg["abaixo_custo"] = "bloquear"
	expect(t, c.do("PUT", "/v1/vendas-config", cfg), 200)

	itens := func(valor string) []map[string]any {
		return []map[string]any{{"item_id": x.arroz, "quantidade": "2", "valor_unit": valor}}
	}
	// orçamento abaixo do custo (12,00) só avisa; gerar a venda é que bloqueia
	r := u.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": itens("10,00")})
	expect(t, r, 201)
	orc := r.M()["id"].(string)
	gerar := func(cli *client, body map[string]any) resp {
		return cli.do("POST", "/v1/orcamentos/"+orc+"/gerar-venda", body)
	}
	r = gerar(u, map[string]any{})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "abaixo do mínimo permitido") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	if strings.Contains(string(r.Body), "abaixo do custo") {
		t.Fatalf("a mensagem revela o custo a quem não tem relatorios.custos.ver: %s", r.Body)
	}
	expect(t, gerar(u, map[string]any{"codigo_gerente": "0000"}), 422)
	r = gerar(u, map[string]any{"codigo_gerente": "4321"})
	expect(t, r, 200)
	if r.M()["etapa"] != "venda" {
		t.Fatalf("depois do código a venda é gerada: %s", r.Body)
	}
	// quem tem a permissão (o administrador) gera sem código
	r = c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": itens("10,00")})
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/orcamentos/"+r.M()["id"].(string)+"/gerar-venda", map[string]any{}), 200)

	// desconto geral: a venda acima do custo (31,20 contra 24,00) não pode ir abaixo só por um desconto geral maior
	aberta := x.sitVen["Em aberto"] // situação que não trava os campos: o desconto geral pode mudar
	r = u.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": aberta, "itens": itens("15,60")})
	expect(t, r, 201)
	vid := r.M()["id"].(string)
	edita := func(desc string) resp {
		return u.do("PUT", "/v1/vendas/"+vid, map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": aberta, "desconto": desc, "itens": itens("15,60")})
	}
	expect(t, edita("2,00"), 200)
	expect(t, edita("8,00"), 422) // 31,20 - 8,00 = 23,20 < 24,00
	expect(t, edita("2,00"), 200)

	// e a linha que já estava abaixo do custo não ganha passe livre quando o desconto geral piora
	r = u.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": aberta, "codigo_gerente": "4321", "itens": itens("10,00")})
	expect(t, r, 201)
	liberada := r.M()["id"].(string)
	edit := func(desc string) resp {
		return u.do("PUT", "/v1/vendas/"+liberada, map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": aberta, "desconto": desc, "observacoes": "x", "itens": itens("10,00")})
	}
	expect(t, edit("0"), 200)    // nada piorou
	expect(t, edit("3,00"), 422) // o desconto geral piorou: confere de novo
}

// OE-09: os motivos de perda padrão não voltam depois de apagados, e a consulta não grava.
func TestMotivosPerdaNaoReaparecem(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao Motivos Perda")
	var ms []map[string]any
	c.do("GET", "/v1/motivos-perda-estoque", nil).JSON(&ms)
	if len(ms) != 5 {
		t.Fatalf("a empresa nasce com os cinco motivos: %v", ms)
	}
	for _, m := range ms {
		expect(t, c.do("DELETE", "/v1/motivos-perda-estoque/"+m["id"].(string), nil), 204)
	}
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200) // salvar a configuração não pode semear de novo
	c.do("GET", "/v1/motivos-perda-estoque", nil).JSON(&ms)
	if len(ms) != 0 {
		t.Fatalf("os motivos apagados não voltam: %v", ms)
	}
}

// OE-04: salvar o orçamento sem informar validade_ate mantém a que ele tinha; vazio remove.
func TestOrcamentoValidadeOmitidaMantem(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao Validade")
	x := montarVendas(t, c)
	itens := []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "validade_ate": "2999-12-31", "itens": itens})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	r = c.do("PUT", "/v1/orcamentos/"+id, map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "observacoes": "sem validade_ate", "itens": itens})
	expect(t, r, 200)
	if r.M()["validade_ate"] != "2999-12-31" {
		t.Fatalf("omitido mantém a validade: %v", r.M()["validade_ate"])
	}
	r = c.do("PUT", "/v1/orcamentos/"+id, map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "validade_ate": "", "itens": itens})
	expect(t, r, 200)
	if r.M()["validade_ate"] != "" {
		t.Fatalf("vazio remove: %v", r.M()["validade_ate"])
	}
}

// OE-02: o estorno só desfaz o custo médio de uma compra que o atualizou.
func TestEstornoCustoMedioSoSeAtualizou(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao Custo Medio")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Distribuidora")
	r := c.do("POST", "/v1/produtos", produto(b, "Arroz", nil)) // custo 12
	expect(t, r, 201)
	arroz := r.M()["id"].(string)
	custo := func() string {
		var p map[string]any
		c.do("GET", "/v1/produtos/"+arroz, nil).JSON(&p)
		return decimal.RequireFromString(p["custo"].(string)).StringFixed(2)
	}
	compra := func() string {
		r := c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05", "itens": []map[string]any{{"item_id": arroz, "quantidade": "8", "custo_unit": "20,00"}}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	// compra feita em "não atualizar" (o padrão): o custo não mexe
	antiga := compra()
	inicial := custo()
	if _ = compra; inicial != "10.00" {
		t.Fatalf("custo com não atualizar: %s", inicial)
	}
	// a empresa passa para "médio" e uma compra nova atualiza o custo
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	cfg["custo_compra"] = "medio"
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	nova := compra()
	depois := custo()
	if depois == inicial {
		t.Fatal("a compra em médio atualiza o custo")
	}
	// estornar a compra antiga (que não mexeu no custo) não pode mexer nele
	expect(t, c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{antiga}}), 200)
	if custo() != depois {
		t.Fatalf("estornar uma compra que não atualizou o custo não o altera: %s -> %s", depois, custo())
	}
	// estornar a que atualizou desfaz o efeito dela
	expect(t, c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{nova}}), 200)
	if custo() == depois {
		t.Fatal("estornar a compra que atualizou o custo médio o desfaz")
	}
}

// OE-01: chave de API (agente) não fecha, reabre nem abre exceção de período; só uma pessoa logada.
func TestFechamentoChaveDeAPINaoReabre(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao Chave Fechamento")
	fecharArea(t, c, "vendas", "2026-11-10")
	r := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente", "escopos": []string{"mcp:read", "mcp:write"}})
	expect(t, r, 201)
	k := &client{h: h, token: r.M()["chave"].(string)}
	for _, rq := range []resp{
		k.do("PUT", "/v1/config/fechamento", map[string]any{"area": "vendas", "bloqueado_ate": ""}),
		k.do("POST", "/v1/config/fechamento/excecoes", map[string]any{"area": "vendas", "minutos": 30, "motivo": "agente"}),
	} {
		if rq.Status == 200 || rq.Status == 201 {
			t.Fatalf("a chave de API não pode mexer no fechamento: %d %s", rq.Status, rq.Body)
		}
	}
	var est map[string]any
	c.do("GET", "/v1/config/fechamento", nil).JSON(&est)
	if !strings.Contains(string(c.do("GET", "/v1/config/fechamento", nil).Body), "2026-11-10") {
		t.Fatalf("o fechamento continua: %v", est)
	}
	// as ferramentas do MCP também não existem mais para a chave
	// (confere a chave inteira: config.fechamento.ver, só de leitura, entra no mcp:read desde o MCP-31)
	for _, e := range escoposDoMCP() {
		if e == "config.fechamento" || e == "config.fechamento.excecao" {
			t.Fatalf("o escopo do MCP não pode trazer %s", e)
		}
	}
}

func escoposDoMCP() []string {
	var out []string
	for _, v := range perms.Escopos {
		out = append(out, v...)
	}
	return out
}

// OE-01 (2ª revisão): duplicar, gerar fatura de conta fixa e excluir transferência também respeitam o período fechado.
func TestFechamentoFinanceiroDuplicarFixaTransferencia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao Fechamento Fin2")
	b := montarFin(t, c)
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(nil)) // competência 2026-11-01
	expect(t, r, 201)
	lid := r.M()["id"].(string)
	r = c.do("POST", "/v1/financeiro/transferencias", map[string]any{"conta_origem_id": b.conta2, "conta_destino_id": b.conta, "valor": "10,00", "forma_pagamento_id": b.din, "vencimento": "2026-11-08"})
	expect(t, r, 201)
	tid := r.M()["id"].(string)
	// conta fixa com a próxima fatura em novembro/2026 (gerar_agora desligado para criar antes do fechamento)
	r = c.do("POST", "/v1/financeiro/contas-fixas", map[string]any{"descricao": "Aluguel", "valor": "100,00", "plano_conta_id": b.despesa, "forma_pagamento_id": b.boleto,
		"conta_bancaria_id": b.conta, "proximo_vencimento": "2026-11-05", "gerar_agora": false})
	expect(t, r, 201)
	fid := r.M()["id"].(string)

	// a transferência nasce com a competência de hoje: fecha até hoje
	var est struct{ Hoje string }
	c.do("GET", "/v1/config/fechamento", nil).JSON(&est)
	fecharArea(t, c, "financeiro", est.Hoje)
	// duplicar copia a competência do original: cai em período fechado
	r = c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/duplicar", nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Período fechado") {
		t.Fatalf("duplicar: %s", r.Body)
	}
	// gerar a fatura manualmente: 409; o gerar em lote pula a conta fixa e não gera nada
	expect(t, c.do("POST", "/v1/financeiro/contas-fixas/"+fid+"/gerar-agora", nil), 409)
	r = c.do("POST", "/v1/financeiro/contas-fixas/gerar", nil)
	expect(t, r, 200)
	if r.M()["gerados"].(float64) != 0 {
		t.Fatalf("o lote não gera fatura em período fechado: %v", r.M())
	}
	// excluir a transferência de período fechado
	expect(t, c.do("DELETE", "/v1/financeiro/transferencias/"+tid, nil), 409)
	if c.do("GET", "/v1/financeiro/transferencias", nil).M()["total"].(float64) != 1 {
		t.Fatal("a transferência recusada continua")
	}

	// com exceção do financeiro tudo passa
	expect(t, c.do("POST", "/v1/config/fechamento/excecoes", map[string]any{"area": "financeiro", "minutos": 30, "motivo": "ajuste autorizado"}), 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/duplicar", nil), 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-fixas/"+fid+"/gerar-agora", nil), 200)
	expect(t, c.do("DELETE", "/v1/financeiro/transferencias/"+tid, nil), 204)
}

// OE-02 (2ª revisão): editar a compra sem mexer nas linhas mantém a marca do custo médio, e o estorno ainda o desfaz.
func TestEditarCompraMantemCustoMedioNoEstorno(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao Custo Medio Edicao")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Distribuidora")
	r := c.do("POST", "/v1/produtos", produto(b, "Arroz", nil))
	expect(t, r, 201)
	arroz := r.M()["id"].(string)
	custo := func() string {
		var p map[string]any
		c.do("GET", "/v1/produtos/"+arroz, nil).JSON(&p)
		return decimal.RequireFromString(p["custo"].(string)).StringFixed(2)
	}
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	cfg["custo_compra"] = "medio"
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	inicial := custo()
	corpo := map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05", "itens": []map[string]any{{"item_id": arroz, "quantidade": "8", "custo_unit": "20,00"}}}
	r = c.do("POST", "/v1/compras-produtos", corpo)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	depois := custo()
	if depois == inicial {
		t.Fatal("a compra em médio atualiza o custo")
	}
	corpo["observacoes"] = "só uma observação"
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id, corpo), 200)
	if custo() != depois {
		t.Fatalf("editar só a observação não mexe no custo: %s -> %s", depois, custo())
	}
	expect(t, c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{id}}), 200)
	if custo() == depois {
		t.Fatal("o estorno depois da edição ainda desfaz o custo médio")
	}
}

// OE-09 (2ª revisão): motivos de perda (orçamento e estoque) de uma empresa não aparecem nem se editam em outra.
func TestIsolamentoMotivosPerda(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Motivos Isolamento A")
	o, _ := h.empresa("Motivos Isolamento B")
	for _, rota := range []string{"/v1/motivos-perda", "/v1/motivos-perda-estoque"} {
		r := a.do("POST", rota, map[string]any{"nome": "Só da empresa A"})
		expect(t, r, 201)
		id := r.M()["id"].(string)
		var lista []map[string]any
		o.do("GET", rota, nil).JSON(&lista)
		for _, m := range lista {
			if m["id"] == id || m["nome"] == "Só da empresa A" {
				t.Fatalf("%s: B viu o motivo da A", rota)
			}
		}
		expect(t, o.do("PUT", rota+"/"+id, map[string]any{"nome": "Invadido"}), 404)
		expect(t, o.do("DELETE", rota+"/"+id, nil), 404)
		var minhas []map[string]any
		a.do("GET", rota, nil).JSON(&minhas)
		achou := false
		for _, m := range minhas {
			if m["id"] == id {
				achou = m["nome"] == "Só da empresa A"
			}
		}
		if !achou {
			t.Fatalf("%s: o motivo da A foi alterado ou apagado por B", rota)
		}
	}
}

// 3ª revisão (Onda 1): devolução de venda, edição de saldo no cadastro e importação de saldos também respeitam o fechamento
// do estoque, como o ajuste. Com exceção do estoque, passam; salvar um produto sem mudar o saldo passa mesmo fechado.
func TestFechamentoEstoqueDevolucaoSaldoEImportacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao Fechamento Estoque")
	x := montarVendas(t, c)
	b := x.b

	// produtos da planilha de saldos: importados antes do fechamento
	lote := lancaMigracao(t, c, "tipo=itens&tipo_item=produto", "produtos.csv", []byte(planilhaItens))
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+lote["id"].(string)+"/confirmar", nil), 200)
	var cafeLista struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/produtos?q=CAFE500", nil).JSON(&cafeLista)
	cafe := cafeLista.Items[0]["id"].(string)

	venda := vendaArroz(t, c, x, "1", map[string]any{})
	vid := venda["id"].(string)
	r := c.do("POST", "/v1/produtos", produto(b, "Biscoito fechado", map[string]any{}))
	expect(t, r, 201)
	pid := r.M()["id"].(string)
	antesDevolucao := saldo(t, c, b.loja, x.arroz)

	var est struct{ Hoje string }
	c.do("GET", "/v1/config/fechamento", nil).JSON(&est)
	fecharArea(t, c, "estoque", est.Hoje)

	// devolução de venda de hoje: o estoque está fechado
	devolver := func() resp {
		return c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": vid, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}})
	}
	r = devolver()
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Período fechado") {
		t.Fatalf("devolução: %s", r.Body)
	}
	if saldo(t, c, b.loja, x.arroz) != antesDevolucao {
		t.Fatal("a devolução recusada não pode devolver estoque")
	}

	// editar o saldo no cadastro muda o estoque de hoje: 409
	mudaSaldo := produto(b, "Biscoito fechado", map[string]any{"lojas": []map[string]any{{"loja_id": b.loja, "minimo": "5", "maximo": "100", "atual": "15"}}})
	expect(t, c.do("PUT", "/v1/produtos/"+pid, mudaSaldo), 409)
	// salvar sem mudar o saldo (8, o de criação) passa
	expect(t, c.do("PUT", "/v1/produtos/"+pid, produto(b, "Biscoito fechado renomeado", map[string]any{})), 200)

	// importação de saldos: a linha de período fechado vira erro no relatório, sem gravar
	saldoCSV := []byte("Código;Quantidade\nCAFE500;10\n")
	l := lancaMigracao(t, c, "tipo=saldos&loja_id="+b.loja, "estoque.csv", saldoCSV)
	p := previaMigracao(t, c, l["id"].(string), nil)
	if num(p, "criar") != 0 || num(p, "com_erro") != 1 {
		t.Fatalf("prévia com estoque fechado: %v", p)
	}
	r = c.do("POST", "/v1/migracao-gestaoclick/lotes/"+l["id"].(string)+"/confirmar", nil)
	expect(t, r, 200)
	if num(r.M(), "criados") != 0 || num(r.M(), "com_erro") != 1 {
		t.Fatalf("importação com estoque fechado: %v", r.M())
	}
	rel := c.do("GET", "/v1/migracao-gestaoclick/lotes/"+l["id"].(string)+"/relatorio", nil)
	if !strings.Contains(string(rel.Body), "fechado") {
		t.Fatalf("o relatório deveria dizer o motivo: %s", rel.Body)
	}
	if saldo(t, c, b.loja, cafe) != "0" {
		t.Fatal("a linha recusada não pode gravar saldo")
	}

	// com exceção do estoque, tudo passa
	expect(t, c.do("POST", "/v1/config/fechamento/excecoes", map[string]any{"area": "estoque", "minutos": 30, "motivo": "acerto autorizado"}), 201)
	expect(t, devolver(), 201)
	if saldo(t, c, b.loja, x.arroz) == antesDevolucao {
		t.Fatal("com exceção a devolução devolve o estoque")
	}
	expect(t, c.do("PUT", "/v1/produtos/"+pid, mudaSaldo), 200)
	// outra planilha: a mesma já confirmada não entra duas vezes (a linha de AGUA500 zerada só muda o conteúdo)
	l = lancaMigracao(t, c, "tipo=saldos&loja_id="+b.loja, "estoque2.csv", []byte("Código;Quantidade\nCAFE500;10\nAGUA500;0\n"))
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+l["id"].(string)+"/confirmar", nil), 200)
	if saldo(t, c, b.loja, cafe) != "10" {
		t.Fatalf("com exceção a importação grava o saldo: %s", saldo(t, c, b.loja, cafe))
	}
}

// 3ª revisão (Onda 1): o lote de contas fixas pula a conta cuja fatura cai em período fechado e gera as outras.
func TestFixasLotePulaPeriodoFechadoEGeraAsOutras(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao Fixas Lote")
	b := montarFin(t, c)
	fixa := func(desc, venc string) string {
		r := c.do("POST", "/v1/financeiro/contas-fixas", map[string]any{"descricao": desc, "valor": "100,00", "plano_conta_id": b.despesa, "forma_pagamento_id": b.boleto,
			"conta_bancaria_id": b.conta, "proximo_vencimento": venc, "gerar_agora": false})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	var est struct{ Hoje string }
	c.do("GET", "/v1/config/fechamento", nil).JSON(&est)
	fechada := fixa("Aluguel", "2026-11-05")
	aberta := fixa("Internet", est.Hoje)
	fecharArea(t, c, "financeiro", "2026-11-10")

	r := c.do("POST", "/v1/financeiro/contas-fixas/gerar", nil)
	expect(t, r, 200)
	if r.M()["gerados"].(float64) != 1 {
		t.Fatalf("o lote deveria gerar só a conta aberta: %v", r.M())
	}
	var cf struct {
		ProximoVencimento string `json:"proximo_vencimento"`
	}
	c.do("GET", "/v1/financeiro/contas-fixas/"+fechada, nil).JSON(&cf)
	if cf.ProximoVencimento != "2026-11-05" {
		t.Fatalf("a conta de período fechado não pode avançar: %s", cf.ProximoVencimento)
	}
	c.do("GET", "/v1/financeiro/contas-fixas/"+aberta, nil).JSON(&cf)
	if cf.ProximoVencimento == est.Hoje {
		t.Fatal("a conta aberta deveria ter avançado para a próxima fatura")
	}
	// a geração manual da conta fechada segue recusada
	expect(t, c.do("POST", "/v1/financeiro/contas-fixas/"+fechada+"/gerar-agora", nil), 409)
}

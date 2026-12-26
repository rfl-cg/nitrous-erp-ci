package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// VU-21 e VU-18: as linhas de cada «última compra» da ficha do cliente, para repetir o pedido com os preços de hoje, e o filtro `ids` do
// catálogo de campo, que é por onde o aparelho busca o preço e o saldo de agora.

type linhaDeCompra struct {
	item     string
	qtd      string
	valor    string
	desconto string
}

// compraNaLoja grava uma venda do cliente na loja dada com as linhas dadas (dados de preparo).
func compraNaLoja(t *testing.T, h *harness, loja, cliente, vendedor string, numero, dias int, linhas ...linhaDeCompra) string {
	t.Helper()
	var id string
	quando := relogioFixo(t).AddDate(0, 0, -dias)
	err := h.db.Sys.QueryRow(context.Background(), `INSERT INTO pedidos(id,tenant_id,loja_id,cliente_id,vendedor_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,token,created_at)
		SELECT gen_random_uuid(), l.tenant_id, l.id, $2, $3, 'venda', $4,
		       (SELECT id FROM situacoes_pedido WHERE tenant_id = l.tenant_id AND etapa = 'venda' AND NOT cancela ORDER BY id LIMIT 1),
		       ($5::timestamptz AT TIME ZONE 'America/Sao_Paulo')::date, 100, 100, gen_random_uuid()::text, $5
		FROM lojas l WHERE l.id = $1 RETURNING id::text`, loja, cliente, vendedor, numero, quando).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	for i, l := range linhas {
		desc := l.desconto
		if desc == "" {
			desc = "0"
		}
		if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,unidade,tabela_id,valor_unit,desconto,subtotal)
			SELECT p.tenant_id, p.id, $2, $3, 'produto', $4::numeric, 'UN', (SELECT id FROM tabelas_preco WHERE tenant_id = p.tenant_id AND padrao), $5::numeric, $6::numeric, $4::numeric * $5::numeric
			FROM pedidos p WHERE p.id = $1`, id, i+1, l.item, l.qtd, l.valor, desc); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

// linhasDaCompra acha, na resposta do Cliente 360, as linhas da compra pedida; devolve por item.
func linhasDaCompra(t *testing.T, ficha map[string]any, pedido string) map[string]map[string]any {
	t.Helper()
	for _, c := range ficha["ultimas_compras"].([]any) {
		m := c.(map[string]any)
		if m["pedido_id"] != pedido {
			continue
		}
		out := map[string]map[string]any{}
		for _, l := range m["linhas"].([]any) {
			x := l.(map[string]any)
			out[x["item_id"].(string)] = x
		}
		return out
	}
	t.Fatalf("a ficha não traz a compra %s: %v", pedido, ficha["ultimas_compras"])
	return nil
}

func idsDoCatalogo(t *testing.T, c *client, query string) map[string]map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/campo/catalogo?"+query, nil)
	expect(t, r, 200)
	out := map[string]map[string]any{}
	for _, i := range r.M()["items"].([]any) {
		m := i.(map[string]any)
		out[m["id"].(string)] = m
	}
	return out
}

func TestRepetirPedidoLinhasDaFichaECatalogo(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Repetir Ficha")
	vende, vendeID := funcionarioComAcesso(t, h, c.x.admin, "Vendedor Pedido",
		[]string{"rotas.visitar", "cadastros.clientes.ver", "vendas.orcamentos.ver", "vendas.orcamentos.criar", "itens.produtos.ver"}, []string{c.x.lojaA})
	cli := c.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Mercado Repete", "vendedor_id": vendeID})
	expect(t, cli, 201)
	cliente := cli.M()["id"].(string)

	b := carregarBase(t, c.x.admin)
	semSaldo := []map[string]any{{"loja_id": c.x.lojaA, "atual": "0"}}
	comSaldo := []map[string]any{{"loja_id": c.x.lojaA, "atual": "40"}}
	cria := func(nome string, extra map[string]any) string {
		p := produto(b, nome, extra)
		if extra["lojas"] == nil {
			p["lojas"] = comSaldo
		}
		r := c.x.admin.do("POST", "/v1/produtos", p)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	ok := cria("Arroz Repete", nil)
	inativo := cria("Feijao Inativo", nil)
	semEstoque := cria("Oleo Zerado", map[string]any{"lojas": semSaldo})
	excluido := cria("Sal Excluido", nil)
	kit := cria("Kit Repete", map[string]any{"possui_composicao": true, "componentes": []map[string]any{{"item_id": ok, "quantidade": "2"}}})
	r := c.x.admin.do("POST", "/v1/produtos", produto(b, "Sabao Repete", map[string]any{"possui_variacoes": true, "lojas": comSaldo, "variacoes": []map[string]any{
		{"variacao": "Coco", "estoque": []map[string]any{{"loja_id": c.x.lojaA, "atual": "9"}}},
		{"variacao": "Limao", "estoque": []map[string]any{{"loja_id": c.x.lojaA, "atual": "9"}}},
	}}))
	expect(t, r, 201)
	pai := r.M()["id"].(string)
	coco := r.M()["variacoes"].([]any)[0].(map[string]any)["id"].(string)
	limao := r.M()["variacoes"].([]any)[1].(map[string]any)["id"].(string)

	linha := func(id, qtd string) linhaDeCompra { return linhaDeCompra{item: id, qtd: qtd, valor: "9.00"} }
	pedido := compraNaLoja(t, h, c.x.lojaA, cliente, vendeID, 950, 6, linhaDeCompra{item: ok, qtd: "24", valor: "9.00", desconto: "1"},
		linha(inativo, "2"), linha(semEstoque, "3"), linha(excluido, "1"), linha(kit, "1"), linha(coco, "4"), linha(limao, "5"))
	// outra loja (B), que o vendedor não enxerga: aparece na lista de compras como sempre, mas sem linhas para repetir
	outraLoja := compraNaLoja(t, h, c.x.lojaB, cliente, vendeID, 951, 2, linha(ok, "1"))

	for _, sql := range []struct{ q, id string }{
		{`UPDATE itens SET ativo = false WHERE id = $1`, inativo},
		{`UPDATE itens SET deleted_at = now() WHERE id = $1`, excluido},
		{`UPDATE itens SET ativo = false WHERE id = $1`, limao},
	} {
		if _, err := h.db.Sys.Exec(context.Background(), sql.q, sql.id); err != nil {
			t.Fatal(err)
		}
	}

	ficha := vende.do("GET", "/v1/crm-campo/clientes/"+cliente+"/360", nil)
	expect(t, ficha, 200)
	linhas := linhasDaCompra(t, ficha.M(), pedido)
	if len(linhas) != 7 {
		t.Fatalf("linhas: %v", linhas)
	}
	quer := map[string]string{ok: "", inativo: "inativo", semEstoque: "", excluido: "excluido", kit: "", coco: "", limao: "variacao"}
	for id, fora := range quer {
		if linhas[id]["fora"] != fora {
			t.Fatalf("fora de %v: quer %q", linhas[id], fora)
		}
	}
	if l := linhas[ok]; l["quantidade"] != "24" || l["valor_anterior"] != "9.00" || l["com_desconto"] != true || l["pai_id"] != ok || l["tabela_id"] != nil {
		t.Fatalf("linha normal: %v", l)
	}
	if l := linhas[coco]; l["pai_id"] != pai || l["variacao"] != "Coco" || l["nome"] != "Sabao Repete" || l["com_desconto"] != false {
		t.Fatalf("variação: %v", l)
	}
	if linhas[semEstoque]["sem_estoque"] != true || linhas[ok]["sem_estoque"] != false {
		t.Fatalf("saldo: %v %v", linhas[semEstoque], linhas[ok])
	}
	if linhas[kit]["kit"] != true || linhas[ok]["kit"] != false {
		t.Fatalf("kit: %v %v", linhas[kit], linhas[ok])
	}
	if outra := linhasDaCompra(t, ficha.M(), outraLoja); len(outra) != 0 {
		t.Fatalf("compra de loja que o vendedor não enxerga não pode ser repetida: %v", outra)
	}

	// «Costuma levar e não levou» traz o produto do catálogo e a quantidade já arredondada, para o «Pôr N»
	for n, dias := range []int{30, 20} {
		compraNaLoja(t, h, c.x.lojaA, cliente, vendeID, 960+n, dias, linhaDeCompra{item: coco, qtd: []string{"2", "3"}[n], valor: "9.00"})
	}
	compraNaLoja(t, h, c.x.lojaA, cliente, vendeID, 970, 1, linha(ok, "1"))
	var levou map[string]any
	for _, x := range vende.do("GET", "/v1/crm-campo/clientes/"+cliente+"/360", nil).M()["nao_levou"].([]any) {
		if m := x.(map[string]any); m["item_id"] == coco {
			levou = m
		}
	}
	if levou == nil || levou["pai_id"] != pai || levou["quantidade"] != "3" || levou["qtd_media"] != "3.0" {
		t.Fatalf("não levou: %v", levou)
	}

	// quem só faz visita (não cria pedido) recebe a ficha como antes, sem as linhas
	semPedido := c.vend.do("GET", "/v1/crm-campo/clientes/"+c.clientes[0]+"/360", nil)
	expect(t, semPedido, 200)
	compraNaLoja(t, h, c.x.lojaA, c.clientes[0], c.vendID, 952, 3, linha(ok, "1"))
	semPedido = c.vend.do("GET", "/v1/crm-campo/clientes/"+c.clientes[0]+"/360", nil)
	expect(t, semPedido, 200)
	for _, x := range semPedido.M()["ultimas_compras"].([]any) {
		if n := len(x.(map[string]any)["linhas"].([]any)); n != 0 {
			t.Fatalf("sem «criar orçamento» não há linhas: %d", n)
		}
	}
	// cliente de outra carteira: como se não existisse (nada muda)
	expect(t, vende.do("GET", "/v1/crm-campo/clientes/"+c.clientes[0]+"/360", nil), 404)

	// o catálogo por ids é o preço e o saldo de hoje, com a mesma regra de visibilidade: o zerado e o inativo somem para o vendedor
	todos := strings.Join([]string{ok, inativo, semEstoque, excluido, kit, pai}, ",")
	cat := idsDoCatalogo(t, vende, "ids="+todos+"&per_page=200")
	if len(cat) != 3 || cat[ok] == nil || cat[kit] == nil || cat[pai] == nil {
		t.Fatalf("catálogo por ids: %v", cat)
	}
	if vs := cat[pai]["variacoes"].([]any); len(vs) != 1 || vs[0].(map[string]any)["item_id"] != coco {
		t.Fatalf("a variação inativa não vem: %v", vs)
	}
	// preço mudado: o catálogo traz o de agora, e a compra continua dizendo o de então
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE item_precos SET valor = 12.5 WHERE item_id = $1`, ok); err != nil {
		t.Fatal(err)
	}
	if p := idsDoCatalogo(t, vende, "ids="+ok)[ok]["precos"].([]any)[0].(map[string]any)["valor"]; p != "12.50" {
		t.Fatalf("preço de hoje: %v", p)
	}
	if l := linhasDaCompra(t, vende.do("GET", "/v1/crm-campo/clientes/"+cliente+"/360", nil).M(), pedido)[ok]; l["valor_anterior"] != "9.00" {
		t.Fatalf("o preço da compra não muda: %v", l)
	}
	expect(t, vende.do("GET", "/v1/campo/catalogo?ids=abc", nil), 422)

	// isolamento: outra empresa não vê a ficha nem os itens
	outra := novoCenarioRotas(t, h, "Repetir Outra")
	expect(t, outra.ger.do("GET", "/v1/crm-campo/clientes/"+cliente+"/360", nil), 404)
	if cat := idsDoCatalogo(t, outra.x.admin, "ids="+todos+","+uuid.NewString()); len(cat) != 0 {
		t.Fatalf("itens de outra empresa: %v", cat)
	}
}

// VU-21: a Conversa («repete o último pedido») usa a mesma regra: o que não pode mais ser vendido fica de fora, dito pelo nome.
func TestConversaRepetirDizOQueFicouDeFora(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Conversa Repete")
	x := montarVendas(t, c)
	expect(t, c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-01", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "3"}, {"item_id": x.copo, "quantidade": "2"}}}), 201)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE itens SET ativo = false WHERE id = $1`, x.copo); err != nil {
		t.Fatal(err)
	}
	falarVivo(t, c, "cliente mercado serra")
	o := falarVivo(t, c, "repete o último pedido")
	msg := o["mensagem"].(string)
	if len(linhasVivo(o)) != 1 || !strings.Contains(msg, "Repeti o último pedido (1 item") || !strings.Contains(msg, "Ficou de fora: Copo (está inativo)") {
		t.Fatalf("repetir com item inativo: %v %v", msg, linhasVivo(o))
	}
}

// Revisão do pacote vendedor-repetir-59: o que os testes abaixo cobrem veio dos casos que ela reproduziu.

type cenarioRepetir struct {
	c *client
	x cenarioVenda
}

// novoRepetir é a empresa com o cliente «Mercado Serra» de `montarVendas`.
func novoRepetir(t *testing.T, h *harness, nome string) cenarioRepetir {
	t.Helper()
	c, _ := h.empresa(nome)
	return cenarioRepetir{c: c, x: montarVendas(t, c)}
}

// produtoRepetir cria um produto com saldo de sobra (Varejo 15.60, o das regras do cenário).
func (k cenarioRepetir) produto(t *testing.T, nome string, extra map[string]any) string {
	t.Helper()
	p := produto(k.x.b, nome, map[string]any{"lojas": []map[string]any{{"loja_id": k.x.b.loja, "atual": "500"}}})
	for c, v := range extra {
		p[c] = v
	}
	r := k.c.do("POST", "/v1/produtos", p)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func (k cenarioRepetir) caixa(t *testing.T, item, preco string) string {
	t.Helper()
	expect(t, k.c.do("POST", "/v1/produtos/"+item+"/embalagens", emb("Caixa com 12", "CX", "12", "", map[string]any{"preco_venda": preco, "uso": "ambos"})), 201)
	for _, e := range embalagensDe(t, k.c, item) {
		if e["sigla"] == "CX" {
			return e["id"].(string)
		}
	}
	t.Fatal("sem a caixa")
	return ""
}

// porItem devolve as linhas de um pedido por item.
func (k cenarioRepetir) porItem(t *testing.T, id string) map[string]map[string]any {
	t.Helper()
	r := k.c.do("GET", "/v1/orcamentos/"+id, nil)
	expect(t, r, 200)
	out := map[string]map[string]any{}
	for _, l := range r.M()["itens"].([]any) {
		m := l.(map[string]any)
		out[m["item_id"].(string)] = m
	}
	return out
}

// falarRepetir pede à Conversa que repita o último pedido do cliente e devolve a mensagem e as linhas do orçamento que ela montou.
func (k cenarioRepetir) falarRepetir(t *testing.T, cliente string) (string, map[string]map[string]any) {
	t.Helper()
	falarVivo(t, k.c, "cliente "+cliente)
	o := falarVivo(t, k.c, "repete o último pedido")
	id, _ := pedidoVivoDe(o)["pedido_id"].(string)
	if id == "" {
		return o["mensagem"].(string), map[string]map[string]any{}
	}
	return o["mensagem"].(string), k.porItem(t, id)
}

func TestRepetirPrecoIgualAoDigitadoAMao(t *testing.T) {
	h := setup(t)
	k := novoRepetir(t, h, "Loja Repete Preco")
	c, x := k.c, k.x
	normal := k.produto(t, "Cafe Normal", nil)
	porQtd := k.produto(t, "Farinha Quantidade", nil)
	regraAntiga := k.produto(t, "Feijao Regra", nil)
	promo := k.produto(t, "Acucar Promo", nil)
	vip := k.produto(t, "Oleo Vip", nil)
	leite := k.produto(t, "Leite Caixa", nil)
	cx := k.caixa(t, leite, "100,00")
	tabela := func(nome, forma, lucro string) string {
		r := c.do("POST", "/v1/tabelas-preco", map[string]any{"nome": nome, "lucro_pct": lucro, "forma_utilizacao": forma, "lojas": []string{x.b.loja}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	tabVip := tabela("Cliente VIP", "ilimitada", "10")
	atacado := tabela("Atacado por regras", "regras", "5")
	regra := func(item string) {
		expect(t, c.do("POST", "/v1/tabelas-preco/"+atacado+"/regras", map[string]any{"escopo": "item", "item_id": item, "qtd_minima": "12", "tipo_ajuste": "valor", "valor": "14,00"}), 201)
	}
	regra(regraAntiga) // já vale na compra: a linha dela guarda a tabela da regra

	linhas := []map[string]any{
		{"item_id": normal, "quantidade": "3"},
		{"item_id": porQtd, "quantidade": "24"},
		{"item_id": regraAntiga, "quantidade": "12"},
		{"item_id": promo, "quantidade": "2"},
		{"item_id": vip, "quantidade": "2", "tabela_id": tabVip},
		{"item_id": leite, "quantidade": "2", "embalagem_id": cx},
	}
	compra := pedidoPromo(t, c, x, "vendas", nil, linhas...)
	expect(t, compra, 201)
	// depois da compra: a regra por quantidade e a promoção
	regra(porQtd)
	promoOK(t, c, map[string]any{"nome": "Acucar", "tipo": "percentual", "valor": "10", "escopo": "item", "alvos": alvosItem(promo)})

	// a ficha do cliente (o botão): a tabela só vai quando é das que se escolhe à mão e não é a padrão; a caixa vai como caixa
	ficha := c.do("GET", "/v1/crm-campo/clientes/"+x.cliente+"/360", nil)
	expect(t, ficha, 200)
	rep := linhasDaCompra(t, ficha.M(), compra.M()["id"].(string))
	for _, id := range []string{normal, porQtd, regraAntiga, promo, leite} {
		if rep[id]["tabela_id"] != nil {
			t.Fatalf("tabela padrão ou «por regras» não vai como escolha: %v", rep[id])
		}
	}
	if rep[vip]["tabela_id"] != tabVip {
		t.Fatalf("tabela do cliente: %v", rep[vip])
	}
	if rep[leite]["embalagem_id"] != cx || rep[leite]["embalagem"] != "CX" || rep[leite]["quantidade"] != "24" {
		t.Fatalf("caixa: %v", rep[leite])
	}

	// à mão, hoje: os mesmos itens, sem preço nenhum
	mao := pedidoPromo(t, c, x, "orcamentos", nil, linhas...)
	expect(t, mao, 201)
	digitado := k.porItem(t, mao.M()["id"].(string))
	msg, voz := k.falarRepetir(t, "mercado serra")
	if len(voz) != len(digitado) {
		t.Fatalf("linhas pela voz: %s %v", msg, voz)
	}
	for id, d := range digitado {
		v := voz[id]
		for _, campo := range []string{"quantidade", "valor_unit", "subtotal", "tabela_id", "embalagem_id", "desconto_promocao"} {
			if v[campo] != d[campo] {
				t.Fatalf("%v: %s repetido %v, digitado à mão %v", d["nome"], campo, v[campo], d[campo])
			}
		}
	}
	// e os números são os de hoje
	if digitado[porQtd]["valor_unit"] != "14.00" || digitado[regraAntiga]["valor_unit"] != "14.00" || digitado[leite]["subtotal"] != "200.00" {
		t.Fatalf("cenário: %v %v %v", digitado[porQtd]["valor_unit"], digitado[regraAntiga]["valor_unit"], digitado[leite]["subtotal"])
	}
}

func TestRepetirCaixaQueDeixouDeExistirEKitSemEstoqueProprio(t *testing.T) {
	h := setup(t)
	k := novoRepetir(t, h, "Loja Repete Caixa")
	c, x := k.c, k.x
	leite := k.produto(t, "Leite Caixa", nil)
	cx := k.caixa(t, leite, "100,00")
	parte := k.produto(t, "Parte do Kit", nil)
	kit := k.produto(t, "Kit Sem Saldo", map[string]any{"possui_composicao": true, "componentes": []map[string]any{{"item_id": parte, "quantidade": "2"}},
		"lojas": []map[string]any{{"loja_id": x.b.loja, "atual": "0"}}})
	compra := pedidoPromo(t, c, x, "vendas", nil, map[string]any{"item_id": leite, "quantidade": "2", "embalagem_id": cx}, map[string]any{"item_id": kit, "quantidade": "1"})
	expect(t, compra, 201)
	expect(t, c.do("DELETE", "/v1/produtos/"+leite+"/embalagens/"+cx, nil), 200)

	ficha := c.do("GET", "/v1/crm-campo/clientes/"+x.cliente+"/360", nil)
	expect(t, ficha, 200)
	rep := linhasDaCompra(t, ficha.M(), compra.M()["id"].(string))
	if rep[leite]["embalagem_id"] != nil || rep[leite]["embalagem"] != "CX" || rep[leite]["quantidade"] != "24" {
		t.Fatalf("caixa que saiu do cadastro: %v", rep[leite])
	}
	if rep[kit]["kit_por_componentes"] != true || rep[kit]["sem_estoque"] != false {
		t.Fatalf("kit sem estoque próprio não tem saldo a conferir: %v", rep[kit])
	}
	msg, voz := k.falarRepetir(t, "mercado serra")
	if len(voz) != 2 || voz[leite]["quantidade"] != "24" || voz[leite]["embalagem_id"] != nil || voz[leite]["valor_unit"] != "15.60" || !strings.Contains(msg, "Leite Caixa era CX: entrou por unidade") {
		t.Fatalf("voz com a caixa que saiu: %s %v", msg, voz)
	}
}

func TestRepetirNaoOfereceCancelada(t *testing.T) {
	h := setup(t)
	k := novoRepetir(t, h, "Loja Repete Cancela")
	c, x := k.c, k.x
	cancelada := func(etapa string) string {
		r := c.do("POST", "/v1/situacoes-pedido/"+etapa, map[string]any{"nome": "Anulada", "cor": "vermelho", "cancela": true})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	cancela := func(coluna, id, situacao string) {
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET `+coluna+` = $2 WHERE id = $1`, id, situacao); err != nil {
			t.Fatal(err)
		}
	}
	linha := func(qtd string) map[string]any { return map[string]any{"item_id": x.arroz, "quantidade": qtd} }

	// só vendas: a anulada é a mais nova
	antiga := pedidoPromo(t, c, x, "vendas", nil, linha("2"))
	expect(t, antiga, 201)
	nova := pedidoPromo(t, c, x, "vendas", nil, linha("7"))
	expect(t, nova, 201)
	cancela("situacao_venda_id", nova.M()["id"].(string), cancelada("venda"))
	ficha := c.do("GET", "/v1/crm-campo/clientes/"+x.cliente+"/360", nil)
	expect(t, ficha, 200)
	if l := linhasDaCompra(t, ficha.M(), nova.M()["id"].(string)); len(l) != 0 {
		t.Fatalf("venda cancelada não se repete: %v", l)
	}
	if l := linhasDaCompra(t, ficha.M(), antiga.M()["id"].(string)); len(l) != 1 {
		t.Fatalf("a anterior segue: %v", l)
	}
	if msg, voz := k.falarRepetir(t, "mercado serra"); len(voz) != 1 || voz[x.arroz]["quantidade"] != "2" {
		t.Fatalf("a voz pegou a cancelada: %s %v", msg, voz)
	}

	// só orçamentos: o anulado é o mais novo
	o := novoRepetir(t, h, "Loja Repete Orcamento")
	sit := func() string {
		r := o.c.do("POST", "/v1/situacoes-pedido/orcamento", map[string]any{"nome": "Anulado", "cor": "vermelho", "cancela": true})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}()
	velho := pedidoPromo(t, o.c, o.x, "orcamentos", nil, map[string]any{"item_id": o.x.arroz, "quantidade": "2"})
	expect(t, velho, 201)
	novo := pedidoPromo(t, o.c, o.x, "orcamentos", nil, map[string]any{"item_id": o.x.arroz, "quantidade": "7"})
	expect(t, novo, 201)
	cancela("situacao_orcamento_id", novo.M()["id"].(string), sit)
	if msg, voz := o.falarRepetir(t, "mercado serra"); len(voz) != 1 || voz[o.x.arroz]["quantidade"] != "2" {
		t.Fatalf("a voz pegou o orçamento cancelado: %s %v", msg, voz)
	}
}

// Tetos do que vai para o celular: 200 linhas por compra e 2000 por resposta (a rota baixada), as compras mais novas primeiro.
func TestRepetirTetosDeLinhas(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Repetir Tetos")
	vende, vendeID := funcionarioComAcesso(t, h, c.x.admin, "Vendedor Teto",
		[]string{"rotas.visitar", "cadastros.clientes.ver", "vendas.orcamentos.ver", "vendas.orcamentos.criar", "itens.produtos.ver"}, []string{c.x.lojaA})
	r := c.x.admin.do("POST", "/v1/produtos", produto(carregarBase(t, c.x.admin), "Item do Teto", nil))
	expect(t, r, 201)
	item := r.M()["id"].(string)
	cliente := func(nome string) string {
		r := c.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": nome, "vendedor_id": vendeID})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	numero := 500
	compra := func(cli string, dias, linhas int) {
		numero++
		id := compraNaLoja(t, h, c.x.lojaA, cli, vendeID, numero, dias)
		if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,unidade,valor_unit,subtotal)
			SELECT p.tenant_id, p.id, n, $2, 'produto', 1, 'UN', 1, 1 FROM pedidos p, generate_series(1, $3::int) n WHERE p.id = $1`, id, item, linhas); err != nil {
			t.Fatal(err)
		}
	}
	paradas := []map[string]any{}
	clientes := []string{}
	for _, nome := range []string{"Teto Um", "Teto Dois", "Teto Tres", "Teto Quatro"} {
		cli := cliente(nome)
		clientes = append(clientes, cli)
		paradas = append(paradas, map[string]any{"cliente_id": cli})
		for _, dias := range []int{3, 13, 23} {
			compra(cli, dias, 200)
		}
	}
	expect(t, c.ger.do("POST", "/v1/rotas-visita", map[string]any{"vendedor_id": vendeID, "data": diaRelogio(0), "paradas": paradas}), 201)

	// a rota leva 10 compras de 200 linhas; as duas que sobram são as mais antigas e dizem por quê
	rota := vende.do("GET", "/v1/campo/rota", nil)
	expect(t, rota, 200)
	comLinhas, deFora := 0, 0
	for _, f := range rota.M()["clientes_360"].([]any) {
		for i, x := range f.(map[string]any)["ultimas_compras"].([]any) {
			m := x.(map[string]any)
			switch {
			case m["linhas_omitidas"] == "" && len(m["linhas"].([]any)) == 200:
				comLinhas++
			case m["linhas_omitidas"] == "rota" && len(m["linhas"].([]any)) == 0 && i == 2:
				deFora++
			default:
				t.Fatalf("compra %d: %v com %d linhas", i, m["linhas_omitidas"], len(m["linhas"].([]any)))
			}
		}
	}
	if comLinhas != 10 || deFora != 2 {
		t.Fatalf("na rota: %d com linhas, %d de fora", comLinhas, deFora)
	}
	// com sinal, a ficha de um cliente traz as três
	ficha := vende.do("GET", "/v1/crm-campo/clientes/"+clientes[3]+"/360", nil)
	expect(t, ficha, 200)
	for _, x := range ficha.M()["ultimas_compras"].([]any) {
		if m := x.(map[string]any); m["linhas_omitidas"] != "" || len(m["linhas"].([]any)) != 200 {
			t.Fatalf("ficha: %v", m["linhas_omitidas"])
		}
	}
	// acima de 200 linhas não vai para o celular
	grande := cliente("Teto Grande")
	compra(grande, 2, 201)
	ficha = vende.do("GET", "/v1/crm-campo/clientes/"+grande+"/360", nil)
	expect(t, ficha, 200)
	if m := ficha.M()["ultimas_compras"].([]any)[0].(map[string]any); m["linhas_omitidas"] != "grande" || len(m["linhas"].([]any)) != 0 {
		t.Fatalf("compra grande: %v", m["linhas_omitidas"])
	}
}

// Sobras da 2ª revisão (F1, F2, F3) e a data que a Conversa diz quando pulou um pedido mais novo.
func TestRepetirSobrasDaRevisao(t *testing.T) {
	h := setup(t)
	anula := func(k cenarioRepetir, etapa string, pedidos ...string) {
		t.Helper()
		r := k.c.do("POST", "/v1/situacoes-pedido/"+etapa, map[string]any{"nome": "Anulada", "cor": "vermelho", "cancela": true})
		expect(t, r, 201)
		for _, id := range pedidos {
			if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET situacao_venda_id = $2 WHERE id = $1`, id, r.M()["id"]); err != nil {
				t.Fatal(err)
			}
		}
	}
	grava := func(k cenarioRepetir, rota string, dias int, linhas ...map[string]any) string {
		t.Helper()
		r := pedidoPromo(t, k.c, k.x, rota, map[string]any{"data": diaRelogio(-dias)}, linhas...)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	linha := func(item, qtd string) map[string]any { return map[string]any{"item_id": item, "quantidade": qtd} }
	opcional := func(item, qtd string) map[string]any {
		return map[string]any{"item_id": item, "quantidade": qtd, "opcional": true}
	}

	// F1: a opcional que o cliente não aceitou não entra pela voz, nem somada à linha cobrada, venha antes ou depois dela
	k := novoRepetir(t, h, "Loja Sobra Opcional")
	grava(k, "orcamentos", 1, linha(k.x.arroz, "2"), opcional(k.x.arroz, "10"), opcional(k.x.copo, "5"), linha(k.x.copo, "1"))
	msg, voz := k.falarRepetir(t, "mercado serra")
	if len(voz) != 2 || voz[k.x.arroz]["quantidade"] != "2" || voz[k.x.arroz]["opcional"] != false || voz[k.x.copo]["quantidade"] != "1" || voz[k.x.copo]["opcional"] != false || !strings.Contains(msg, "(2 itens") {
		t.Fatalf("opcional não aceita: %s %v", msg, voz)
	}

	// F2: venda cancelada não conta em «costuma levar e não levou», nem vale como a última venda
	k = novoRepetir(t, h, "Loja Sobra Levou")
	outro := k.produto(t, "Leite do Levou", nil)
	grava(k, "vendas", 40, linha(k.x.copo, "1"))
	grava(k, "vendas", 35, linha(k.x.copo, "1"))
	grava(k, "vendas", 10, linha(outro, "1"))
	anula(k, "venda", grava(k, "vendas", 30, linha(k.x.arroz, "1")), grava(k, "vendas", 20, linha(k.x.arroz, "1")), grava(k, "vendas", 1, linha(k.x.copo, "1")))
	ficha := k.c.do("GET", "/v1/crm-campo/clientes/"+k.x.cliente+"/360", nil)
	expect(t, ficha, 200)
	levou := []string{}
	for _, x := range ficha.M()["nao_levou"].([]any) {
		levou = append(levou, x.(map[string]any)["item_id"].(string))
	}
	if len(levou) != 1 || levou[0] != k.x.copo {
		t.Fatalf("costuma levar e não levou: %v (copo %s, arroz %s)", levou, k.x.copo, k.x.arroz)
	}

	// F3 e a voz: a cancelada grande não vira «grande demais», e a Conversa diz a data do pedido que repetiu
	k = novoRepetir(t, h, "Loja Sobra Grande")
	antiga := grava(k, "vendas", 20, linha(k.x.arroz, "2"))
	nova := grava(k, "vendas", 2, linha(k.x.arroz, "7"))
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,unidade,valor_unit,subtotal)
		SELECT p.tenant_id, p.id, n, $2, 'produto', 1, 'UN', 1, 1 FROM pedidos p, generate_series(2, 201) n WHERE p.id = $1`, nova, k.x.arroz); err != nil {
		t.Fatal(err)
	}
	anula(k, "venda", nova)
	ficha = k.c.do("GET", "/v1/crm-campo/clientes/"+k.x.cliente+"/360", nil)
	expect(t, ficha, 200)
	for _, x := range ficha.M()["ultimas_compras"].([]any) {
		if m := x.(map[string]any); m["pedido_id"] == nova && (m["linhas_omitidas"] != "" || len(m["linhas"].([]any)) != 0) {
			t.Fatalf("cancelada grande: %v", m["linhas_omitidas"])
		}
	}
	if l := linhasDaCompra(t, ficha.M(), antiga); len(l) != 1 {
		t.Fatalf("a anterior segue: %v", l)
	}
	d := diaRelogio(-20)
	msg, voz = k.falarRepetir(t, "mercado serra")
	if voz[k.x.arroz]["quantidade"] != "2" || !strings.Contains(msg, "Repeti o pedido de "+d[8:10]+"/"+d[5:7]+" (1 item") || strings.Contains(msg, "último") {
		t.Fatalf("a data do pedido repetido: %s %v", msg, voz)
	}
}

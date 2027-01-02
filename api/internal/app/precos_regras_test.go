package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// OE-24: regras de preço por tabela (vigência, quantidade mínima, alcance, prioridade) e o pedido que aplica o preço.
type cenarioPreco struct {
	cenarioVenda
	atacado string
	marca   string // id do campo extra «Marca»
	feijao  string
	grupo   string
}

func montarPrecos(t *testing.T, c *client) cenarioPreco {
	t.Helper()
	x := cenarioPreco{cenarioVenda: montarVendas(t, c)}
	// Atacado de uso «por regras»: arroz custa 13,20 nela (custo 12 + 10%)
	r := c.do("POST", "/v1/tabelas-preco", map[string]any{"nome": "Atacado", "lucro_pct": "10", "forma_utilizacao": "regras", "lojas": []string{x.b.loja}})
	expect(t, r, 201)
	x.atacado = r.M()["id"].(string)
	r = c.do("POST", "/v1/campos-extras", map[string]any{"entidade": "produto", "nome": "Marca", "tipo": "texto"})
	expect(t, r, 201)
	x.marca = r.M()["id"].(string)
	r = c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Mercearia"})
	expect(t, r, 201)
	x.grupo = r.M()["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(x.b, "Feijão 1 kg", map[string]any{"grupo_id": x.grupo, "campos_extras": map[string]any{x.marca: "Tio João"}}))
	expect(t, r, 201)
	x.feijao = r.M()["id"].(string)
	return x
}

func (x cenarioPreco) regra(t *testing.T, c *client, corpo map[string]any) string {
	t.Helper()
	if corpo["tipo_ajuste"] == nil {
		corpo["tipo_ajuste"] = "valor"
	}
	r := c.do("POST", "/v1/tabelas-preco/"+x.atacado+"/regras", corpo)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func (x cenarioPreco) resolve(t *testing.T, c *client, item, qtd, extra string) map[string]any {
	t.Helper()
	r := c.do("GET", fmt.Sprintf("/v1/precos/resolver?item_id=%s&quantidade=%s%s", item, qtd, extra), nil)
	expect(t, r, 200)
	return r.M()
}

func confereValor(t *testing.T, r map[string]any, valor, origem string) {
	t.Helper()
	if r["valor"] != valor {
		t.Fatalf("valor: quero %s, veio %v (%v)", valor, r["valor"], r)
	}
	if o, _ := r["origem"].(string); o != origem {
		t.Fatalf("origem: quero %q, veio %q", origem, o)
	}
}

func TestPrecoRegrasResolucao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Regras Preco")
	x := montarPrecos(t, c)

	// sem regra: o preço de sempre (tabela padrão), sem origem
	r := x.resolve(t, c, x.arroz, "100", "")
	confereValor(t, r, "15.60", "")
	if r["regra_id"] != nil {
		t.Fatalf("sem regra: %v", r)
	}

	// geral a partir de 12: abaixo disso nada muda
	x.regra(t, c, map[string]any{"escopo": "geral", "qtd_minima": "12", "valor": "14,00"})
	confereValor(t, x.resolve(t, c, x.arroz, "11", ""), "15.60", "")
	confereValor(t, x.resolve(t, c, x.arroz, "12", ""), "14.00", "Tabela Atacado · a partir de 12 un")

	// marca vence geral (mesmo com a quantidade mínima menor); a marca do feijão é «Tio João»
	x.regra(t, c, map[string]any{"escopo": "marca", "marca": "tio joão", "valor": "9,50"})
	confereValor(t, x.resolve(t, c, x.feijao, "12", ""), "9.50", "Tabela Atacado")
	confereValor(t, x.resolve(t, c, x.arroz, "12", ""), "14.00", "Tabela Atacado · a partir de 12 un") // arroz não tem marca

	// categoria vence marca
	x.regra(t, c, map[string]any{"escopo": "categoria", "grupo_id": x.grupo, "valor": "9,00"})
	confereValor(t, x.resolve(t, c, x.feijao, "1", ""), "9.00", "Tabela Atacado")

	// item vence categoria; faixas de quantidade: a maior mínima que couber
	x.regra(t, c, map[string]any{"escopo": "item", "item_id": x.feijao, "qtd_minima": "6", "valor": "8,50"})
	x.regra(t, c, map[string]any{"escopo": "item", "item_id": x.feijao, "qtd_minima": "24", "valor": "8,00"})
	confereValor(t, x.resolve(t, c, x.feijao, "5", ""), "9.00", "Tabela Atacado")
	confereValor(t, x.resolve(t, c, x.feijao, "6", ""), "8.50", "Tabela Atacado · a partir de 6 un")
	confereValor(t, x.resolve(t, c, x.feijao, "23", ""), "8.50", "Tabela Atacado · a partir de 6 un")
	confereValor(t, x.resolve(t, c, x.feijao, "24", ""), "8.00", "Tabela Atacado · a partir de 24 un")

	// variação: a regra da variação vale para todas as variações do produto; a do item (a variação exata) vence
	x.regra(t, c, map[string]any{"escopo": "variacao", "item_id": pai(t, h, x.coco), "tipo_ajuste": "percentual", "valor": "-10"})
	coco := x.resolve(t, c, x.coco, "1", "")
	if coco["regra_id"] == nil || coco["valor"] == coco["preco_base"] {
		t.Fatalf("regra da variação não valeu no coco: %v", coco)
	}
	x.regra(t, c, map[string]any{"escopo": "item", "item_id": x.limao, "valor": "17,00"})
	confereValor(t, x.resolve(t, c, x.limao, "1", ""), "17.00", "Tabela Atacado")
	// ajuste em %: -10% sobre o preço do coco na Atacado (13,20) = 11,88
	confereValor(t, x.resolve(t, c, x.coco, "1", "&tabela_id="+x.atacado), "11.88", "Tabela Atacado")

	// empate de alcance e quantidade: a prioridade explícita decide
	x.regra(t, c, map[string]any{"escopo": "geral", "qtd_minima": "50", "valor": "13,00", "prioridade": 1})
	x.regra(t, c, map[string]any{"escopo": "geral", "qtd_minima": "50", "valor": "12,50", "prioridade": 5})
	confereValor(t, x.resolve(t, c, x.arroz, "50", ""), "12.50", "Tabela Atacado · a partir de 50 un")

	// regra feita para um cliente vence a geral de mesma quantidade
	x.regra(t, c, map[string]any{"escopo": "geral", "qtd_minima": "50", "valor": "12,00", "cliente_id": x.cliente, "prioridade": -5})
	confereValor(t, x.resolve(t, c, x.arroz, "50", "&cliente_id="+x.cliente), "12.00", "Tabela Atacado · a partir de 50 un")
	confereValor(t, x.resolve(t, c, x.arroz, "50", ""), "12.50", "Tabela Atacado · a partir de 50 un")

	// regra inativa não vale
	lista := c.do("GET", "/v1/tabelas-preco/"+x.atacado+"/regras", nil)
	expect(t, lista, 200)
	var regras []map[string]any
	lista.JSON(&regras)
	if len(regras) != 10 {
		t.Fatalf("regras listadas: %d", len(regras))
	}

	// validações
	url := "/v1/tabelas-preco/" + x.atacado + "/regras"
	expect(t, c.do("POST", url, map[string]any{"escopo": "item", "tipo_ajuste": "valor", "valor": "1"}), 422)
	expect(t, c.do("POST", url, map[string]any{"escopo": "geral", "tipo_ajuste": "valor", "valor": "1", "inicio": "2026-12-10", "fim": "2026-12-09"}), 422)
	expect(t, c.do("POST", url, map[string]any{"escopo": "geral", "tipo_ajuste": "percentual", "valor": "-100"}), 422)
	expect(t, c.do("POST", url, map[string]any{"escopo": "marca", "tipo_ajuste": "valor", "valor": "1"}), 422)
}

// pai devolve o produto pai da variação (GET /produtos/{id} só abre o produto pai, não a variação).
func pai(t *testing.T, h *harness, variacao string) string {
	t.Helper()
	var p string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(pai_id::text, '') FROM itens WHERE id = $1`, variacao).Scan(&p); err != nil || p == "" {
		t.Fatalf("variação sem pai: %q %v", p, err)
	}
	return p
}

func TestPrecoRegrasVigenciaEFuso(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Regras Vigencia")
	x := montarPrecos(t, c)
	dia := func(d int) string { return diaRelogio(d) }

	// fronteiras: início e fim valem inclusive. O ano fica 5 à frente do relógio de Brasília: com data fixa, a regra «geral»
	// passaria a valer hoje no dia em que a CI rodasse dentro da janela (foi o que aconteceu em 10/12/2026)
	ano := relogioDia().Year() + 5
	d := func(md string) string { return fmt.Sprintf("%d-%s", ano, md) }
	x.regra(t, c, map[string]any{"escopo": "geral", "valor": "14,00", "inicio": d("12-10"), "fim": d("12-12")})
	for data, quer := range map[string]string{d("12-09"): "15.60", d("12-10"): "14.00", d("12-12"): "14.00", d("12-13"): "15.60"} {
		confereValor(t, x.resolve(t, c, x.arroz, "1", "&data="+data), quer, map[string]string{"14.00": "Tabela Atacado · até 12/12"}[quer])
	}
	expect(t, c.do("GET", "/v1/precos/resolver?item_id="+x.arroz+"&data=10-12-2026", nil), 422)

	// «hoje» é o dia de Brasília (o servidor roda em UTC): promoção de hoje vale, a de amanhã e a de ontem não
	x.regra(t, c, map[string]any{"escopo": "item", "item_id": x.feijao, "valor": "7,00", "inicio": dia(0), "fim": dia(0)})
	x.regra(t, c, map[string]any{"escopo": "item", "item_id": x.copo, "valor": "7,00", "inicio": dia(1)})
	x.regra(t, c, map[string]any{"escopo": "item", "item_id": x.limao, "valor": "7,00", "fim": dia(-1)})
	if r := x.resolve(t, c, x.feijao, "1", ""); r["valor"] != "7.00" {
		t.Fatalf("promoção de hoje: %v", r)
	}
	if r := x.resolve(t, c, x.copo, "1", ""); r["regra_id"] != nil {
		t.Fatalf("promoção de amanhã não vale hoje: %v", r)
	}
	if r := x.resolve(t, c, x.limao, "1", ""); r["regra_id"] != nil {
		t.Fatalf("promoção de ontem venceu: %v", r)
	}

	// o pedido usa a data do documento: o preço promocional só vale na data da promoção
	venda := func(data string) map[string]any {
		r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": data, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
		expect(t, r, 201)
		return r.M()["itens"].([]any)[0].(map[string]any)
	}
	if it := venda(d("12-11")); it["valor_unit"] != "14.00" || it["preco_origem"] != "Tabela Atacado · até 12/12" || it["tabela_nome"] != "Atacado" {
		t.Fatalf("pedido dentro da vigência: %v", it)
	}
	if it := venda(d("12-20")); it["valor_unit"] != "15.60" || it["preco_origem"] != "" {
		t.Fatalf("pedido fora da vigência: %v", it)
	}
}

func TestPrecoRegrasPedido(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Regras Pedido")
	x := montarPrecos(t, c)
	regra := x.regra(t, c, map[string]any{"escopo": "geral", "qtd_minima": "12", "valor": "14,00"})
	linha := func(qtd string, extra map[string]any) []map[string]any {
		l := map[string]any{"item_id": x.arroz, "quantidade": qtd}
		for k, v := range extra {
			l[k] = v
		}
		return []map[string]any{l}
	}
	criar := func(itens []map[string]any) resp {
		return c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": itens})
	}
	item := func(r resp) map[string]any { expect(t, r, 201); return r.M()["itens"].([]any)[0].(map[string]any) }

	// sem preço digitado: a regra entra sozinha, com a tabela e o texto de origem
	it := item(criar(linha("12", nil)))
	if it["valor_unit"] != "14.00" || it["preco_origem"] != "Tabela Atacado · a partir de 12 un" || it["tabela_nome"] != "Atacado" {
		t.Fatalf("regra aplicada: %v", it)
	}
	// quantidade abaixo da faixa: preço da tabela, sem origem
	it = item(criar(linha("11", nil)))
	if it["valor_unit"] != "15.60" || it["preco_origem"] != "" {
		t.Fatalf("abaixo da faixa: %v", it)
	}
	// o que a tela manda (preço da regra e a tabela) mantém a origem; preço digitado diferente é manual e fica como foi digitado
	it = item(criar(linha("12", map[string]any{"valor_unit": "14,00", "tabela_id": x.atacado})))
	if it["valor_unit"] != "14.00" || it["preco_origem"] == "" {
		t.Fatalf("preço da regra enviado: %v", it)
	}
	it = item(criar(linha("12", map[string]any{"valor_unit": "13,99"})))
	if it["valor_unit"] != "13.99" || it["preco_origem"] != "manual" {
		t.Fatalf("preço manual: %v", it)
	}

	// pedido gravado nunca muda: mexer na regra não altera nem a edição com o mesmo preço
	r := criar(linha("12", nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	var pe map[string]any
	r.JSON(&pe)
	expect(t, c.do("PUT", "/v1/tabelas-preco/"+x.atacado+"/regras/"+regra, map[string]any{"escopo": "geral", "qtd_minima": "12", "tipo_ajuste": "valor", "valor": "13,00"}), 200)
	edita := func(itens []map[string]any, recalcular bool) resp {
		return c.do("PUT", "/v1/orcamentos/"+id, map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "observacoes": "editado", "recalcular_precos": recalcular,
			"versao": pe["atualizado_em"], "itens": itens})
	}
	r = edita(linha("12", map[string]any{"valor_unit": "14,00", "tabela_id": x.atacado}), false)
	expect(t, r, 200)
	it = r.M()["itens"].([]any)[0].(map[string]any)
	if it["valor_unit"] != "14.00" || it["preco_origem"] != "Tabela Atacado · a partir de 12 un" {
		t.Fatalf("edição comum mudou o preço gravado: %v", it)
	}
	r.JSON(&pe)
	// com «recalcular preços» a linha segue a regra de hoje
	r = edita(linha("12", map[string]any{"valor_unit": "14,00", "tabela_id": x.atacado}), true)
	expect(t, r, 200)
	it = r.M()["itens"].([]any)[0].(map[string]any)
	if it["valor_unit"] != "13.00" || it["preco_origem"] == "" {
		t.Fatalf("recalcular preços: %v", it)
	}
	r.JSON(&pe)
	// ... e, sem regra que valha, volta para o preço da tabela
	r = edita(linha("2", map[string]any{"valor_unit": "13,00", "tabela_id": x.atacado}), true)
	expect(t, r, 200)
	it = r.M()["itens"].([]any)[0].(map[string]any)
	if it["valor_unit"] != "15.60" || it["preco_origem"] != "" {
		t.Fatalf("recalcular sem regra: %v", it)
	}

	// abaixo do custo (12,00): o preço da regra passa pela regra OE-03 da empresa
	var cfg map[string]any
	c.do("GET", "/v1/vendas-config", nil).JSON(&cfg)
	cfg["abaixo_custo"] = "avisar"
	expect(t, c.do("PUT", "/v1/vendas-config", cfg), 200)
	expect(t, c.do("PUT", "/v1/tabelas-preco/"+x.atacado+"/regras/"+regra, map[string]any{"escopo": "geral", "qtd_minima": "12", "tipo_ajuste": "valor", "valor": "10,00"}), 200)
	r = criar(linha("12", nil))
	expect(t, r, 201)
	if r.M()["itens"].([]any)[0].(map[string]any)["valor_unit"] != "10.00" || !strings.Contains(fmt.Sprint(r.M()["aviso_abaixo_custo"]), "abaixo do custo") {
		t.Fatalf("regra abaixo do custo: %s", r.Body)
	}
	if r.M()["itens"].([]any)[0].(map[string]any)["abaixo_custo"] != true {
		t.Fatalf("linha deveria marcar abaixo do custo: %s", r.Body)
	}
}

func TestPrecoRegrasTabelaSemRegraNaoMuda(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Regras Legado")
	x := montarPrecos(t, c)
	// tabela Atacado existe mas sem regra: tudo como antes (preço da padrão; a escolhida pelo id)
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{
		{"item_id": x.arroz, "quantidade": "100"}, {"item_id": x.arroz, "quantidade": "100", "tabela_id": x.atacado}}})
	expect(t, r, 201)
	its := r.M()["itens"].([]any)
	a, b := its[0].(map[string]any), its[1].(map[string]any)
	if a["valor_unit"] != "15.60" || b["valor_unit"] != "13.20" || a["preco_origem"] != "" || b["preco_origem"] != "" {
		t.Fatalf("sem regras: %v %v", a, b)
	}
	// regra desativada também não vale
	id := x.regra(t, c, map[string]any{"escopo": "geral", "valor": "9,00"})
	expect(t, c.do("PUT", "/v1/tabelas-preco/"+x.atacado+"/regras/"+id, map[string]any{"escopo": "geral", "tipo_ajuste": "valor", "valor": "9,00", "ativo": false}), 200)
	if v := x.resolve(t, c, x.arroz, "1", ""); v["regra_id"] != nil || v["valor"] != "15.60" {
		t.Fatalf("regra inativa: %v", v)
	}
	expect(t, c.do("DELETE", "/v1/tabelas-preco/"+x.atacado+"/regras/"+id, nil), 204)
	expect(t, c.do("DELETE", "/v1/tabelas-preco/"+x.atacado+"/regras/"+id, nil), 404)
}

func TestIsolamentoPrecoRegras(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Regras Isola A")
	b, _ := h.empresa("Regras Isola B")
	x := montarPrecos(t, a)
	id := x.regra(t, a, map[string]any{"escopo": "geral", "valor": "9,00"})
	expect(t, b.do("GET", "/v1/tabelas-preco/"+x.atacado+"/regras", nil), 404)
	expect(t, b.do("PUT", "/v1/tabelas-preco/"+x.atacado+"/regras/"+id, map[string]any{"escopo": "geral", "tipo_ajuste": "valor", "valor": "1"}), 404)
	expect(t, b.do("DELETE", "/v1/tabelas-preco/"+x.atacado+"/regras/"+id, nil), 404)
	expect(t, b.do("GET", "/v1/precos/resolver?item_id="+x.arroz, nil), 404)
	ctx := context.Background()
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM tabela_preco_regras`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS: %d linhas sem tenant (%v)", n, err)
	}
	// FK composta: regra da B não aponta para tabela nem item da A
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Regras Isola B'`).Scan(&tenantB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO tabela_preco_regras (tenant_id, tabela_id, escopo, tipo_ajuste, valor) VALUES ($1, $2, 'geral', 'valor', 1)`, tenantB, x.atacado)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta da tabela deveria barrar: %v", err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO tabela_preco_regras (tenant_id, tabela_id, escopo, item_id, tipo_ajuste, valor)
		SELECT $1, t.id, 'item', $2::uuid, 'valor', 1 FROM tabelas_preco t WHERE t.tenant_id = $1 AND t.padrao`, tenantB, x.arroz)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta do item deveria barrar: %v", err)
	}
}

func TestMCPPrecoResolvido(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Regras MCP")
	x := montarPrecos(t, c)
	x.regra(t, c, map[string]any{"escopo": "geral", "qtd_minima": "12", "valor": "14,00"})
	s := h.sessaoMCP(t, c)
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "preco_resolvido", Arguments: map[string]any{"item_id": x.arroz, "quantidade": "12", "cliente_id": x.cliente}})
	if res.IsError || !strings.Contains(textoMCP(res), `"valor":"14.00"`) || !strings.Contains(textoMCP(res), "a partir de 12 un") {
		t.Fatalf("preco_resolvido: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "preco_resolvido", Arguments: map[string]any{"item_id": x.arroz, "quantidade": "3"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"valor":"15.60"`) {
		t.Fatalf("preco_resolvido sem regra: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "regras_de_preco", Arguments: map[string]any{"id": x.atacado}})
	if res.IsError || !strings.Contains(textoMCP(res), `"qtd_minima":"12"`) {
		t.Fatalf("regras_de_preco: %s", textoMCP(res))
	}
}

// Edição que muda a quantidade (como faz a conversa ou o MCP, devolvendo o pedido inteiro): a linha que não é manual
// é resolvida de novo; a manual (preco_origem = manual) nunca é refeita.
func TestPrecoRegrasEdicaoMudaQuantidade(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Regras Edicao")
	x := montarPrecos(t, c)
	x.regra(t, c, map[string]any{"escopo": "geral", "qtd_minima": "12", "valor": "14,00"})
	criar := func(item map[string]any) map[string]any {
		r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{item}})
		expect(t, r, 201)
		return r.M()
	}
	editar := func(p map[string]any, item map[string]any) map[string]any {
		r := c.do("PUT", "/v1/orcamentos/"+p["id"].(string), map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "versao": p["atualizado_em"], "itens": []map[string]any{item}})
		expect(t, r, 200)
		return r.M()
	}
	linha := func(p map[string]any) map[string]any { return p["itens"].([]any)[0].(map[string]any) }

	p := criar(map[string]any{"item_id": x.arroz, "quantidade": "5"})
	if l := linha(p); l["valor_unit"] != "15.60" || l["preco_origem"] != "" {
		t.Fatalf("antes: %v", l)
	}
	// sobe para a faixa: o preço devolvido é o gravado, mas a quantidade mudou e a linha não é manual
	p = editar(p, map[string]any{"item_id": x.arroz, "quantidade": "12", "valor_unit": "15,60"})
	if l := linha(p); l["valor_unit"] != "14.00" || l["preco_origem"] != "Tabela Atacado · a partir de 12 un" {
		t.Fatalf("subiu de faixa: %v", l)
	}
	// sem mudar nada: nada muda, nem se a regra mudar depois
	p = editar(p, map[string]any{"item_id": x.arroz, "quantidade": "12", "valor_unit": "14,00", "tabela_id": linha(p)["tabela_id"]})
	if l := linha(p); l["valor_unit"] != "14.00" {
		t.Fatalf("sem mudança: %v", l)
	}
	// desce da faixa: volta ao preço da tabela padrão
	p = editar(p, map[string]any{"item_id": x.arroz, "quantidade": "3", "valor_unit": "14,00", "tabela_id": linha(p)["tabela_id"]})
	if l := linha(p); l["valor_unit"] != "15.60" || l["preco_origem"] != "" {
		t.Fatalf("desceu de faixa: %v", l)
	}

	// manual explícito: vale mesmo com o preço igual ao da tabela, e a quantidade não o refaz
	m := criar(map[string]any{"item_id": x.arroz, "quantidade": "5", "valor_unit": "15,60", "preco_origem": "manual"})
	if l := linha(m); l["preco_origem"] != "manual" || l["valor_unit"] != "15.60" {
		t.Fatalf("manual: %v", l)
	}
	m = editar(m, map[string]any{"item_id": x.arroz, "quantidade": "30", "valor_unit": "15,60"})
	if l := linha(m); l["valor_unit"] != "15.60" || l["preco_origem"] != "manual" {
		t.Fatalf("manual não pode ser refeito: %v", l)
	}
	// preço digitado diferente do da tabela também fica marcado como manual
	m = criar(map[string]any{"item_id": x.arroz, "quantidade": "5", "valor_unit": "13,00"})
	if l := linha(m); l["preco_origem"] != "manual" {
		t.Fatalf("digitado: %v", l)
	}
	m = editar(m, map[string]any{"item_id": x.arroz, "quantidade": "30", "valor_unit": "13,00"})
	if l := linha(m); l["valor_unit"] != "13.00" {
		t.Fatalf("digitado não pode ser refeito: %v", l)
	}
}

// A tabela escolhida na linha nunca é trocada por regra de outra tabela; sem tabela, valem a padrão e as «por regras».
func TestPrecoRegrasTabelaExplicita(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Regras Explicita")
	x := montarPrecos(t, c)
	x.regra(t, c, map[string]any{"escopo": "geral", "qtd_minima": "12", "valor": "14,00"})
	if v := x.resolve(t, c, x.arroz, "12", "&tabela_id="+x.b.tabela); v["regra_id"] != nil || v["valor"] != "15.60" {
		t.Fatalf("tabela explícita trocada por regra de outra: %v", v)
	}
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{
		{"item_id": x.arroz, "quantidade": "12", "tabela_id": x.b.tabela}, {"item_id": x.arroz, "quantidade": "12"}}})
	expect(t, r, 201)
	its := r.M()["itens"].([]any)
	if its[0].(map[string]any)["valor_unit"] != "15.60" || its[1].(map[string]any)["valor_unit"] != "14.00" {
		t.Fatalf("pedido: %v", its)
	}
}

// Quem monta pedido lê o resolvedor; quem só vê produtos não vê a negociação por cliente.
func TestPrecoRegrasPermissoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Regras Perm")
	x := montarPrecos(t, c)
	x.regra(t, c, map[string]any{"escopo": "geral", "valor": "14,00"})
	x.regra(t, c, map[string]any{"escopo": "geral", "valor": "13,00", "cliente_id": x.cliente})
	acesso := func(nome, email string, perms []string) *client {
		g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": nome, "permissoes": perms})
		expect(t, g, 201)
		expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []string{x.b.loja}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
		return login(t, h, email, "senha-forte-123")
	}
	vendedor := acesso("Vendedor preços", "regras.vendedor@nitrous.test", []string{"vendas.orcamentos.ver", "vendas.orcamentos.criar", "cadastros.clientes.ver", "itens.produtos.ver"})
	expect(t, vendedor.do("GET", "/v1/precos/resolver?item_id="+x.arroz, nil), 200)
	sem := acesso("Sem preços", "regras.sem@nitrous.test", []string{"cadastros.clientes.ver"})
	expect(t, sem.do("GET", "/v1/precos/resolver?item_id="+x.arroz, nil), 403)
	var regras []map[string]any
	vendedor.do("GET", "/v1/tabelas-preco/"+x.atacado+"/regras", nil).JSON(&regras)
	if len(regras) != 1 {
		t.Fatalf("quem só vê produtos não vê a regra do cliente: %d", len(regras))
	}
	c.do("GET", "/v1/tabelas-preco/"+x.atacado+"/regras", nil).JSON(&regras)
	if len(regras) != 2 {
		t.Fatalf("quem vê as auxiliares vê todas: %d", len(regras))
	}
}

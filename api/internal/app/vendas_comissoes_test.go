package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/br"
)

// Fixture da comissão (tudo em março e abril de 2020, para não depender do relógio):
//
//	Ana   3,5% integral:  V1 10/03 total 33,33 (arroz 15,60 + frete 17,73) · V2 20/03 total 31,20 · V3 05/04 total 15,60
//	                      V4 12/03 Cancelada · orçamento em março (nenhum entra)
//	Bruno 10% ao receber: V5 05/03 total 250,00, financeiro em duas parcelas (100 baixada em 15/03, 150 em 10/04)
//	                      V6 08/03 concretizada, sem nenhuma baixa (nada recebido, não entra)
type comFix struct {
	cenarioVenda
	loja          string
	ana, bruno    string
	v1, v2, v5    string
	anaC, gerente *client
}

func montarComissoes(t *testing.T, h *harness, c *client) comFix {
	t.Helper()
	f := comFix{cenarioVenda: montarVendas(t, c)}
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	f.loja = me["loja_atual"].(map[string]any)["id"].(string)
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	vend := ""
	for _, g := range grupos {
		if g["nome"] == "Vendedor" {
			vend = g["id"].(string)
		}
	}
	r := c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Ana Lima", "email": "ana@com.nitrous.test", "lojas": []string{f.loja}, "comissao_pct": "3,5", "comissao_liberacao": "integral",
		"acesso": map[string]any{"permitir": true, "grupo_id": vend, "senha": "comissao-123"}})
	expect(t, r, 201)
	f.ana = r.M()["id"].(string)
	r = c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Bruno Reis", "lojas": []string{f.loja}, "comissao_pct": "10", "comissao_liberacao": "parcial", "acesso": map[string]any{"permitir": false}})
	expect(t, r, 201)
	f.bruno = r.M()["id"].(string)

	f.anaC = login(t, h, "ana@com.nitrous.test", "comissao-123")
	r = c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Gerência", "permissoes": []string{"vendas.comissoes.ver", "vendas.comissoes.todos"}})
	expect(t, r, 201)
	r = c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Gil Gerente", "email": "gil@com.nitrous.test", "lojas": []string{f.loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": r.M()["id"], "senha": "comissao-123"}})
	expect(t, r, 201)
	f.gerente = login(t, h, "gil@com.nitrous.test", "comissao-123")

	venda := func(vendedor, data, sit string, itens []map[string]any, extra map[string]any) string {
		t.Helper()
		in := map[string]any{"cliente_id": f.cliente, "vendedor_id": vendedor, "data": data, "situacao_id": sit, "itens": itens}
		for k, v := range extra {
			in[k] = v
		}
		r := c.do("POST", "/v1/vendas", in)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	conc, canc := f.sitVen["Concretizada"], f.sitVen["Cancelada"]
	arroz := func(q string) []map[string]any { return []map[string]any{{"item_id": f.arroz, "quantidade": q}} }
	f.v1 = venda(f.ana, "2020-03-10", conc, arroz("1"), map[string]any{"frete": "17,73"})
	f.v2 = venda(f.ana, "2020-03-20", conc, arroz("2"), nil)
	venda(f.ana, "2020-04-05", conc, arroz("1"), nil)
	venda(f.ana, "2020-03-12", canc, arroz("1"), nil)
	r = c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": f.cliente, "vendedor_id": f.ana, "data": "2020-03-15", "itens": arroz("1")})
	expect(t, r, 201)
	serv := []map[string]any{{"item_id": f.servico, "quantidade": "1"}}
	boleto := formasPorTipo(t, c)["boleto"]
	f.v5 = venda(f.bruno, "2020-03-05", conc, serv, map[string]any{"condicao": "parcelado", "parcelas": []map[string]any{
		{"vencimento": "2020-03-15", "valor": "100,00", "forma_id": boleto},
		{"vencimento": "2020-04-10", "valor": "150,00", "forma_id": boleto},
	}})
	venda(f.bruno, "2020-03-08", conc, arroz("1"), nil)

	// o financeiro da V5 nasce com a venda (F-04): duas parcelas, baixadas nas datas combinadas
	cs := contasDaOrigem(t, c, "receber", "venda", f.v5)
	if len(cs) != 2 {
		t.Fatalf("parcelas da V5: %v", cs)
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+cs[0]["id"].(string)+"/baixas", map[string]any{"data": "2020-03-15", "valor": "100,00"}), 200)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+cs[1]["id"].(string)+"/baixas", map[string]any{"data": "2020-04-10", "valor": "150,00"}), 200)
	return f
}

func login(t testing.TB, h *harness, email, senha string) *client {
	t.Helper()
	r := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": senha})
	expect(t, r, 200)
	return &client{h: h, token: r.M()["access_token"].(string)}
}

func comissaoDe(t *testing.T, rel map[string]any, nome string) map[string]any {
	t.Helper()
	for _, x := range rel["vendedores"].([]any) {
		if v := x.(map[string]any); v["nome"] == nome {
			return v
		}
	}
	t.Fatalf("%s não está no relatório: %v", nome, rel["vendedores"])
	return nil
}

func TestComissoesIntegralEAoReceber(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Comissao")
	f := montarComissoes(t, h, c)

	r := c.do("GET", "/v1/vendas/comissoes?de=2020-03-01&ate=2020-03-31", nil)
	expect(t, r, 200)
	rel := r.M()
	// Ana (integral): V1 e V2 de março. Frete excluído: 15,60×3,5% = 0,546 → 0,55; 31,20×3,5% = 1,092 → 1,09
	ana := comissaoDe(t, rel, "Ana Lima")
	vs := ana["vendas"].([]any)
	if len(vs) != 2 || ana["percentual"] != "3.50" || ana["liberacao"] != "integral" || ana["base"] != "46.80" || ana["comissao"] != "1.64" {
		t.Fatalf("Ana: %v", ana)
	}
	v1 := vs[0].(map[string]any)
	if v1["pedido_id"] != f.v1 || v1["total"] != "33.33" || v1["base"] != "15.60" || v1["comissao"] != "0.55" || v1["data"] != "2020-03-10" || v1["cliente_nome"] != "Mercado Serra" {
		t.Fatalf("V1: %v", v1)
	}
	if vs[1].(map[string]any)["comissao"] != "1.09" {
		t.Fatalf("V2: %v", vs[1])
	}
	// Bruno (ao receber): só o que entrou em março (100 de 250), sem a venda sem lançamentos
	bruno := comissaoDe(t, rel, "Bruno Reis")
	b5 := bruno["vendas"].([]any)
	if len(b5) != 1 || bruno["liberacao"] != "parcial" || b5[0].(map[string]any)["pedido_id"] != f.v5 {
		t.Fatalf("Bruno: %v", bruno)
	}
	if x := b5[0].(map[string]any); x["total"] != "250.00" || x["recebido"] != "100.00" || x["base"] != "100.00" || x["comissao"] != "10.00" {
		t.Fatalf("V5 em março: %v", x)
	}
	if rel["qtd_vendas"].(float64) != 3 || rel["total_base"] != "146.80" || rel["total_comissao"] != "11.64" || len(rel["vendedores"].([]any)) != 2 {
		t.Fatalf("totais: %v", rel)
	}

	// abril: a venda de Ana de 05/04 e os 150 recebidos de Bruno (a V5 volta com a parte restante)
	rel = c.do("GET", "/v1/vendas/comissoes?de=2020-04-01&ate=2020-04-30", nil).M()
	if a := comissaoDe(t, rel, "Ana Lima"); len(a["vendas"].([]any)) != 1 || a["comissao"] != "0.55" { // 15,60 × 3,5% = 0,546
		t.Fatalf("Ana em abril: %v", a)
	}
	if b := comissaoDe(t, rel, "Bruno Reis"); b["base"] != "150.00" || b["comissao"] != "15.00" {
		t.Fatalf("Bruno em abril: %v", b)
	}

	// as duas parcelas juntas fecham a comissão inteira da venda (250 × 10%)
	rel = c.do("GET", "/v1/vendas/comissoes?de=2020-03-01&ate=2020-04-30&vendedor_id="+f.bruno, nil).M()
	if b := comissaoDe(t, rel, "Bruno Reis"); b["base"] != "250.00" || b["comissao"] != "25.00" || len(rel["vendedores"].([]any)) != 1 {
		t.Fatalf("Bruno março+abril: %v", rel)
	}

	// baixa estornada não conta: nada recebido no período = a venda sai do relatório
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lancamento_baixas SET estornada_em = now() WHERE data = '2020-04-10'`); err != nil {
		t.Fatal(err)
	}
	rel = c.do("GET", "/v1/vendas/comissoes?de=2020-04-01&ate=2020-04-30&vendedor_id="+f.bruno, nil).M()
	if len(rel["vendedores"].([]any)) != 0 || rel["total_comissao"] != "0.00" {
		t.Fatalf("baixa estornada: %v", rel)
	}

	// período sem nada
	rel = c.do("GET", "/v1/vendas/comissoes?de=2019-01-01&ate=2019-01-31", nil).M()
	if len(rel["vendedores"].([]any)) != 0 || rel["total_base"] != "0.00" || rel["total_comissao"] != "0.00" || rel["qtd_vendas"].(float64) != 0 {
		t.Fatalf("vazio: %v", rel)
	}
	// loja: outra loja não tem nada; 'todas' tem tudo
	expect(t, c.do("GET", "/v1/vendas/comissoes?de=2020-03-01&ate=2020-03-31&loja_id=00000000-0000-0000-0000-000000000001", nil), 422)
	rel = c.do("GET", "/v1/vendas/comissoes?de=2020-03-01&ate=2020-03-31&loja_id=todas", nil).M()
	if len(rel["vendedores"].([]any)) != 2 {
		t.Fatalf("todas as lojas: %v", rel)
	}

	// validações
	expect(t, c.do("GET", "/v1/vendas/comissoes?de=2020-05-01&ate=2020-04-01", nil), 422)
	expect(t, c.do("GET", "/v1/vendas/comissoes?de=ontem", nil), 422)
	expect(t, c.do("GET", "/v1/vendas/comissoes?vendedor_id=x", nil), 422)
	expect(t, c.do("GET", "/v1/vendas/comissoes?loja_id=x", nil), 422)
}

func TestComissoesDevolucaoAbate(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Comissao Dev")
	f := montarComissoes(t, h, c)
	hoje := br.Hoje()
	q := "?de=" + hoje + "&ate=" + hoje

	// nada devolvido ainda: hoje não há nada no relatório
	if rel := c.do("GET", "/v1/vendas/comissoes"+q, nil).M(); len(rel["vendedores"].([]any)) != 0 || rel["qtd_devolucoes"].(float64) != 0 {
		t.Fatalf("antes da devolução: %v", rel)
	}

	// integral (Ana): devolver 1 arroz da V1 abate 15,60 × 3,5% = 0,546 → 0,55, na data da devolução
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": f.v1, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 201)
	rel := c.do("GET", "/v1/vendas/comissoes"+q, nil).M()
	ana := comissaoDe(t, rel, "Ana Lima")
	ds := ana["devolucoes"].([]any)
	if len(ds) != 1 || len(ana["vendas"].([]any)) != 0 || ana["base"] != "-15.60" || ana["comissao"] != "-0.55" || ana["abatido"] != "0.55" {
		t.Fatalf("Ana com devolução: %v", ana)
	}
	d := ds[0].(map[string]any)
	if d["pedido_id"] != f.v1 || d["valor"] != "15.60" || d["base"] != "-15.60" || d["comissao"] != "-0.55" || d["tipo"] != "devolucao" || d["data"] != hoje {
		t.Fatalf("linha da devolução: %v", d)
	}
	if rel["qtd_devolucoes"].(float64) != 1 || rel["qtd_vendas"].(float64) != 0 || rel["total_comissao"] != "-0.55" || rel["total_abatido"] != "0.55" || rel["total_base"] != "-15.60" {
		t.Fatalf("totais com devolução: %v", rel)
	}
	// o período da venda não muda: março continua com as duas vendas inteiras
	if a := comissaoDe(t, c.do("GET", "/v1/vendas/comissoes?de=2020-03-01&ate=2020-03-31", nil).M(), "Ana Lima"); a["comissao"] != "1.64" || len(a["devolucoes"].([]any)) != 0 {
		t.Fatalf("março depois da devolução: %v", a)
	}

	// ao receber (Bruno): a V5 tem 100 de 250 recebidos até hoje (a baixa de abril foi estornada) → abate 40%
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lancamento_baixas SET estornada_em = now() WHERE data = '2020-04-10'`); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": f.v5, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 201)
	bruno := comissaoDe(t, c.do("GET", "/v1/vendas/comissoes"+q+"&vendedor_id="+f.bruno, nil).M(), "Bruno Reis")
	if len(bruno["devolucoes"].([]any)) != 1 || bruno["base"] != "-100.00" || bruno["comissao"] != "-10.00" {
		t.Fatalf("Bruno ao receber: %v", bruno)
	}
}

func TestComissoesPermissoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Comissao Perm")
	f := montarComissoes(t, h, c)
	q := "?de=2020-03-01&ate=2020-04-30"

	// a vendedora vê só a própria comissão, mesmo sem filtro
	rel := f.anaC.do("GET", "/v1/vendas/comissoes"+q, nil).M()
	if len(rel["vendedores"].([]any)) != 1 || comissaoDe(t, rel, "Ana Lima")["comissao"] != "2.19" { // 1,64 + 0,55
		t.Fatalf("Ana vendo o relatório: %v", rel)
	}
	if rel["total_comissao"] != "2.19" {
		t.Fatalf("total da vendedora: %v", rel["total_comissao"])
	}
	rel = f.anaC.do("GET", "/v1/vendas/comissoes"+q+"&vendedor_id="+f.ana, nil).M()
	if len(rel["vendedores"].([]any)) != 1 {
		t.Fatalf("Ana pedindo a própria: %v", rel)
	}
	// ...e não consegue pedir a de outra pessoa
	expect(t, f.anaC.do("GET", "/v1/vendas/comissoes"+q+"&vendedor_id="+f.bruno, nil), 403)

	// o gerente e a administração veem todas
	for _, cl := range []*client{f.gerente, c} {
		rel = cl.do("GET", "/v1/vendas/comissoes"+q, nil).M()
		if len(rel["vendedores"].([]any)) != 2 {
			t.Fatalf("quem vê todos: %v", rel)
		}
	}

	// sem a permissão: 403
	r := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Só vendas", "permissoes": []string{"vendas.vendas.ver"}})
	expect(t, r, 201)
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Sem comissão", "email": "sem@com.nitrous.test", "lojas": []string{loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": r.M()["id"], "senha": "comissao-123"}}), 201)
	expect(t, login(t, h, "sem@com.nitrous.test", "comissao-123").do("GET", "/v1/vendas/comissoes"+q, nil), 403)
	expect(t, h.anon().do("GET", "/v1/vendas/comissoes"+q, nil), 401)
}

func TestIsolamentoComissoes(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Comissao A")
	b, _ := h.empresa("Comissao B")
	fa := montarComissoes(t, h, a)
	montarVendas(t, b)

	rel := b.do("GET", "/v1/vendas/comissoes?de=2020-03-01&ate=2020-04-30&loja_id=todas", nil).M()
	if len(rel["vendedores"].([]any)) != 0 || rel["total_comissao"] != "0.00" || rel["qtd_vendas"].(float64) != 0 {
		t.Fatalf("B viu comissões da A: %v", rel)
	}
	// ids da A nos filtros da B não trazem nada nem vazam
	expect(t, b.do("GET", "/v1/vendas/comissoes?de=2020-03-01&ate=2020-04-30&vendedor_id="+fa.ana+"&loja_id="+fa.loja, nil), 422)
	// e a A continua vendo as suas
	if len(a.do("GET", "/v1/vendas/comissoes?de=2020-03-01&ate=2020-04-30", nil).M()["vendedores"].([]any)) != 2 {
		t.Fatal("A deixou de ver as próprias comissões")
	}
}

// SEG-17: sem vendas.comissoes.todos a chave só de leitura enxerga no máximo a própria comissão: a dona da chave sem
// vínculo com funcionário recebe 403; a ligada a um vendedor (SEG-20) recebe só os dados dele.
func TestMCPRelatorioComissoesSoPropria(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Comissao MCP")
	f := montarComissoes(t, h, c)
	chamar := func(cl *client) (*mcp.CallToolResult, string) {
		t.Helper()
		s := h.sessaoMCP(t, cl)
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "relatorio_comissoes", Arguments: map[string]any{"de": "2020-03-01", "ate": "2020-03-31"}})
		if err != nil {
			t.Fatal(err)
		}
		return res, textoMCP(res)
	}
	// dona da chave sem vínculo com funcionário: 403, sem dados de ninguém
	semVinculoFuncionario(t, h, c) // o cadastro liga o admin a um funcionário; sem isso a chave veria as comissões dele (SEG-20)
	res, texto := chamar(c)
	if !res.IsError || !strings.Contains(texto, "não está vinculado a um funcionário") || strings.Contains(texto, "11.64") || strings.Contains(texto, "Ana Lima") || strings.Contains(texto, "Bruno Reis") {
		t.Fatalf("chave sem vínculo: esperava recusa sem dados, veio %v: %s", res.IsError, texto)
	}
	// SEG-20: a chave criada por um vendedor ligado a funcionário (a Ana; o grupo Vendedor ganha config.chaves_api só para ela criar a chave)
	// vale pelo funcionário do criador (Principal.DonoID): vê a própria comissão e nunca a dos outros.
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	for _, g := range grupos {
		if g["nome"] == "Vendedor" {
			ps := append(g["permissoes"].([]any), "config.chaves_api")
			expect(t, c.do("PUT", "/v1/grupos-acesso/"+g["id"].(string), map[string]any{"nome": "Vendedor", "permissoes": ps, "versao": g["versao"]}), 200)
		}
	}
	res, texto = chamar(f.anaC)
	if res.IsError || !strings.Contains(texto, "Ana Lima") || strings.Contains(texto, "Bruno Reis") || strings.Contains(texto, "Gil Gerente") {
		t.Fatalf("chave da Ana: esperava só a comissão dela, veio %v: %s", res.IsError, texto)
	}
}

// Uma devolução reduz também a comissão das baixas posteriores, sem alterar períodos anteriores.
func TestComissoesRecebimentoAposDevolucao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Comissão após devolução")
	f := montarComissoes(t, h, c)
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": f.v5, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "0,5"}}}), 201)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE devolucoes SET created_at = '2020-03-20 12:00:00-03' WHERE pedido_id = $1`, f.v5); err != nil {
		t.Fatal(err)
	}
	rel := c.do("GET", "/v1/vendas/comissoes?de=2020-03-01&ate=2020-04-30&vendedor_id="+f.bruno, nil).M()
	b := comissaoDe(t, rel, "Bruno Reis")
	if b["comissao"] != "12.50" || b["base"] != "125.00" {
		t.Fatalf("recebimento após devolução: %v", b)
	}
}

func TestComissoesPercentualItemDescontoEFrete(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Comissao por item")
	f := montarComissoes(t, h, c)
	_, err := h.db.Sys.Exec(context.Background(), `UPDATE itens SET comissao_pct=20 WHERE id=$1`, f.arroz)
	if err != nil {
		t.Fatal(err)
	}
	q := "/v1/vendas/comissoes?de=2020-03-20&ate=2020-03-20&vendedor_id=" + f.ana
	a := comissaoDe(t, c.do("GET", q, nil).M(), "Ana Lima")
	if a["comissao"] != "6.24" {
		t.Fatalf("comissao especifica: %v", a)
	}
	// Desconto geral de 10% e frete de 50: somente os 28,08 liquidos do item entram.
	_, err = h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET desconto=10, desconto_tipo='percentual', frete=50, total=78.08 WHERE id=$1`, f.v2)
	if err != nil {
		t.Fatal(err)
	}
	a = comissaoDe(t, c.do("GET", q, nil).M(), "Ana Lima")
	if a["base"] != "28.08" || a["comissao"] != "5.62" {
		t.Fatalf("desconto e frete: %v", a)
	}
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": f.v2, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 201)
	a = comissaoDe(t, c.do("GET", "/v1/vendas/comissoes?de="+br.Hoje()+"&ate="+br.Hoje()+"&vendedor_id="+f.ana, nil).M(), "Ana Lima")
	if a["base"] != "-14.04" || a["comissao"] != "-2.81" {
		t.Fatalf("devolucao por item: %v", a)
	}
}

func TestComissoesCentavosEntrePeriodos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Centavos comissao")
	f := montarComissoes(t, h, c)
	_, err := h.db.Sys.Exec(context.Background(), `UPDATE funcionarios SET comissao_pct=3.5 WHERE id=$1`, f.bruno)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.db.Sys.Exec(context.Background(), `UPDATE lancamento_baixas SET valor=125 WHERE lancamento_id IN (SELECT id FROM lancamentos WHERE origem_id=$1)`, f.v5)
	if err != nil {
		t.Fatal(err)
	}
	for _, caso := range []struct{ de, ate, com string }{{"2020-03-01", "2020-03-31", "4.38"}, {"2020-04-01", "2020-04-30", "4.37"}, {"2020-03-01", "2020-04-30", "8.75"}} {
		b := comissaoDe(t, c.do("GET", "/v1/vendas/comissoes?de="+caso.de+"&ate="+caso.ate+"&vendedor_id="+f.bruno, nil).M(), "Bruno Reis")
		if b["comissao"] != caso.com {
			t.Fatalf("%s: %v", caso.de, b)
		}
	}
}

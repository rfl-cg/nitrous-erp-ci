package app_test

import (
	"context"
	"strings"
	"testing"
)

// LX-14d: compras × custo vendido. «Custo que subiu» e «Custo defasado» leem a última compra (já na unidade de estoque) contra o
// custo cadastrado; «Atualizar custo» passa pela reavaliação da OE-21 (histórico e auditoria), nunca por UPDATE direto.

type relCusto struct {
	Total   int `json:"total"`
	Cartoes []struct {
		Rotulo string `json:"rotulo"`
		Valor  string `json:"valor"`
	} `json:"cartoes"`
	Blocos []struct {
		Colunas []struct {
			ID string `json:"id"`
		} `json:"colunas"`
		Linhas [][]string `json:"linhas"`
	} `json:"blocos"`
	Acoes []struct {
		ItemID        string `json:"item_id"`
		LojaID        string `json:"loja_id"`
		Produto       string `json:"produto"`
		Loja          string `json:"loja"`
		CustoAtual    string `json:"custo_atual"`
		CustoSugerido string `json:"custo_sugerido"`
		PodeAtualizar bool   `json:"pode_atualizar"`
	} `json:"acoes_custo"`
}

// mapas devolve cada linha como mapa coluna → texto (as colunas padrão mais as pedidas).
func (r relCusto) mapas() []map[string]string {
	out := []map[string]string{}
	if len(r.Blocos) == 0 {
		return out
	}
	for _, l := range r.Blocos[0].Linhas {
		m := map[string]string{}
		for i, c := range r.Blocos[0].Colunas {
			m[c.ID] = l[i]
		}
		out = append(out, m)
	}
	return out
}

const colunasCusto = "codigo,produto,loja,situacao,custo_registrado,custo_compra,alta_pct,ultima_compra,compra,dias,orcamentos,impacto_orcamentos,margem_orcamentos,margem_orcamentos_nova,tabelas_abaixo,margem_tabela_nova"

func gerarCusto(t *testing.T, c *client, id, filtros string) relCusto {
	t.Helper()
	r := c.do("GET", "/v1/relatorios/"+id+"?per_page=100&colunas="+colunasCusto+filtros, nil)
	expect(t, r, 200)
	var out relCusto
	r.JSON(&out)
	return out
}

func porProduto(l []map[string]string, produto, loja string) map[string]string {
	for _, m := range l {
		if m["produto"] == produto && (loja == "" || m["loja"] == loja) {
			return m
		}
	}
	return nil
}

func TestRelatorioCustoQueSubiuEDefasado(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Custo Compras")
	c, cb := x.admin, x.adminB
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Distribuidora")
	duasLojas := func(atualA, atualB string) map[string]any {
		return map[string]any{"lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "0", "maximo": "0", "atual": atualA}, {"loja_id": x.lojaB, "minimo": "0", "maximo": "0", "atual": atualB}}}
	}
	novo := func(nome string, extra map[string]any) string {
		r := c.do("POST", "/v1/produtos", produto(b, nome, extra)) // custo cadastrado 12,00
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	detergente := novo("Detergente", map[string]any{"precos": []map[string]any{{"tabela_id": b.tabela, "valor": "15,60"}}})
	caixa := novo("Refrigerante", map[string]any{"fator_compra": "12"})
	estavel := novo("Sabão", nil)
	barato := novo("Barato", map[string]any{"precos": []map[string]any{{"tabela_id": b.tabela, "valor": "14,00"}}})
	novo("Brinde", map[string]any{"custo": "0", "despesas_acessorias": "0"})
	novoB := novo("Só na B", duasLojas("0", "5"))

	comprar := func(cli *client, item, qtd, custo string, emb bool) string {
		t.Helper()
		l := map[string]any{"item_id": item, "quantidade": qtd, "custo_unit": custo}
		if emb {
			l["em_embalagem"] = true
		}
		r := cli.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05", "itens": []map[string]any{l}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	comprar(c, detergente, "10", "15,00", false) // +25% sobre 12
	comprar(c, caixa, "2", "168,00", true)       // 2 caixas de 12 = 24 un a 14,00 (+16,67%), não 168
	comprar(c, estavel, "10", "12,50", false)    // +4,17%: abaixo dos 5% padrão
	comprar(c, barato, "5", "16,00", false)      // acima do preço de tabela (14)
	comprar(cb, novoB, "5", "18,00", false)      // loja B: +50%
	// orçamento aberto do detergente na loja A: 2 un a 30 (custo cadastrado 12 → margem 60%; com 15 → 50%)
	r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Custo", "documento": "52998224725", "email": "custo@cliente.nitrous.test"})
	expect(t, r, 201)
	cliente := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": detergente, "quantidade": "2", "valor_unit": "30,00"}}}), 201)
	// uma venda não é orçamento aberto
	expect(t, c.do("POST", "/v1/vendas", map[string]any{"cliente_id": cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": detergente, "quantidade": "1", "valor_unit": "30,00"}}}), 201)

	// ---- Custo que subiu (padrão 5%)
	rel := gerarCusto(t, c, "custo-que-subiu", "")
	m := rel.mapas()
	if rel.Total != 4 || len(m) != 4 {
		t.Fatalf("subiu: total %d linhas %v", rel.Total, m)
	}
	d := porProduto(m, "Detergente", "")
	mesmoNumero(t, "custo registrado", d["custo_registrado"], "12")
	mesmoNumero(t, "custo da compra", d["custo_compra"], "15")
	mesmoNumero(t, "alta", d["alta_pct"], "25")
	mesmoNumero(t, "orçamentos", d["orcamentos"], "1")
	mesmoNumero(t, "impacto nos orçamentos (2 × 3)", d["impacto_orcamentos"], "6")
	mesmoNumero(t, "margem do orçamento", d["margem_orcamentos"], "60")
	mesmoNumero(t, "margem nova do orçamento", d["margem_orcamentos_nova"], "50")
	mesmoNumero(t, "pior margem de tabela (15,60 contra 15)", d["margem_tabela_nova"], "3.85")
	mesmoNumero(t, "tabelas abaixo do custo", d["tabelas_abaixo"], "0")
	if d["situacao"] != "Subiu" || d["ultima_compra"] == "" || d["compra"] == "" {
		t.Fatalf("detergente: %v", d)
	}
	cx := porProduto(m, "Refrigerante", "")
	mesmoNumero(t, "custo por unidade de estoque (fator 12)", cx["custo_compra"], "14")
	mesmoNumero(t, "alta com fator", cx["alta_pct"], "16.67")
	mesmoNumero(t, "tabela abaixo do custo", porProduto(m, "Barato", "")["tabelas_abaixo"], "1")
	if porProduto(m, "Sabão", "") != nil || porProduto(m, "Brinde", "") != nil {
		t.Fatalf("estável (4,17%%) ou sem compra não entram: %v", m)
	}
	if len(rel.Cartoes) != 3 || rel.Cartoes[0].Valor != "4" {
		t.Fatalf("cartões: %+v", rel.Cartoes)
	}
	// limiar: 20% deixa só o detergente (25%) e o da loja B (50%); 5% é o padrão, 4% traz o sabão
	if n := gerarCusto(t, c, "custo-que-subiu", "&alta_minima=20").Total; n != 3 {
		t.Fatalf("limiar 20%%: %d", n)
	}
	if n := gerarCusto(t, c, "custo-que-subiu", "&alta_minima=4").Total; n != 5 {
		t.Fatalf("limiar 4%%: %d", n)
	}
	expect(t, c.do("GET", "/v1/relatorios/custo-que-subiu?alta_minima=abc", nil), 422)
	expect(t, c.do("GET", "/v1/relatorios/custo-que-subiu?dias_defasado=10", nil), 422) // filtro de outro relatório
	// por loja
	if n := gerarCusto(t, c, "custo-que-subiu", "&loja_id="+x.lojaB).Total; n != 1 {
		t.Fatalf("só a loja B: %d", n)
	}
	// o cadastro não mudou: a compra com a regra «não atualizar» deixa o custo registrado como estava
	mesmoNumero(t, "cadastro intacto", custoGlobal(t, c, detergente), "12")

	// ---- Custo defasado: sem custo + custo parado há mais de N dias com compra depois
	// «Custo atualizado em» vem da criação do produto, do histórico de custo e do de/para de custo no audit_log (OE-07), não do
	// updated_at: o sabão nasceu há 120 dias e só teve o preço editado hoje (não conta); o detergente teve o custo editado há 100 dias.
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `UPDATE itens SET created_at = now() - interval '120 days' WHERE id = ANY($1::uuid[])`, []string{estavel, detergente}); err != nil {
		t.Fatal(err)
	}
	auditar := func(item, dados, idade string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO audit_log (id, tenant_id, entidade, entidade_id, acao, ator_tipo, canal, dados, created_at)
			SELECT gen_random_uuid(), tenant_id, 'produto', id, 'atualizado', 'user', 'web', $2::jsonb, now() - $3::interval FROM itens WHERE id = $1`, item, dados, idade); err != nil {
			t.Fatal(err)
		}
	}
	auditar(estavel, `{"campos":["valor_venda"],"mudancas":{"valor_venda":{"de":"15","para":"16"}}}`, "0 days")
	auditar(detergente, `{"campos":["custo"],"mudancas":{"custo":{"de":"9","para":"10"}}}`, "100 days")
	rel = gerarCusto(t, c, "custo-defasado", "&dias_defasado=90&loja_id="+x.lojaA)
	m = rel.mapas()
	if rel.Total != 3 {
		t.Fatalf("defasado: %v", m)
	}
	if s := porProduto(m, "Sabão", "")["situacao"]; s != "Defasado" {
		t.Fatalf("sabão defasado: %v", m)
	}
	if mm := porProduto(m, "Detergente", ""); mm["situacao"] != "Defasado" || mm["dias"] != "100" {
		t.Fatalf("a alta de preço não impede a defasagem; vale a última mudança de custo: %v", mm)
	}
	mesmoNumero(t, "o preço editado hoje não renova o custo do sabão", porProduto(m, "Sabão", "")["dias"], "120")
	b2 := porProduto(m, "Brinde", "")
	if b2 == nil || b2["situacao"] != "Sem custo" {
		t.Fatalf("sem custo: %v", m)
	}
	if n := gerarCusto(t, c, "custo-defasado", "&dias_defasado=200&loja_id="+x.lojaA).Total; n != 1 { // só o «Sem custo»
		t.Fatalf("200 dias: %d", n)
	}

	// ---- Atualizar custo pelo fluxo de reavaliação (OE-21): em lote, com motivo, histórico e auditoria
	rel = gerarCusto(t, c, "custo-que-subiu", "&loja_id="+x.lojaA)
	var itens []map[string]any
	for _, a := range rel.Acoes {
		if !a.PodeAtualizar || a.CustoSugerido == "" {
			t.Fatalf("ação sem custo sugerido: %+v", a)
		}
		itens = append(itens, map[string]any{"item_id": a.ItemID, "loja_id": a.LojaID, "custo": a.CustoSugerido})
	}
	if len(itens) != 3 {
		t.Fatalf("ações: %+v", rel.Acoes)
	}
	expect(t, c.do("POST", "/v1/custos-estoque/reavaliacoes/lote", map[string]any{"motivo": "  ", "itens": itens}), 422)
	// o mesmo produto e loja duas vezes, ou mais de 200 linhas, são recusados antes de gravar qualquer coisa
	dup := append(append([]map[string]any{}, itens...), itens[0])
	if r := c.do("POST", "/v1/custos-estoque/reavaliacoes/lote", map[string]any{"motivo": "Compra nova", "itens": dup}); r.Status != 422 || !strings.Contains(string(r.Body), "já está na linha 1") {
		t.Fatalf("duplicado: %d %s", r.Status, r.Body)
	}
	muitos := make([]map[string]any, 201)
	for i := range muitos {
		muitos[i] = map[string]any{"item_id": detergente, "loja_id": x.lojaA, "custo": "1"}
	}
	expect(t, c.do("POST", "/v1/custos-estoque/reavaliacoes/lote", map[string]any{"motivo": "Compra nova", "itens": muitos}), 422)
	// tudo ou nada: uma linha inválida desfaz as outras
	ruim := append([]map[string]any{}, itens...)
	ruim = append(ruim, map[string]any{"item_id": detergente, "loja_id": x.lojaA, "custo": "-1"})
	expect(t, c.do("POST", "/v1/custos-estoque/reavaliacoes/lote", map[string]any{"motivo": "Compra nova", "itens": ruim}), 422)
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM custo_historico WHERE origem = 'reavaliacao' AND item_id = $1`, detergente).Scan(&n); err != nil || n != 0 {
		t.Fatalf("lote recusado gravou histórico: %d %v", n, err)
	}
	r = c.do("POST", "/v1/custos-estoque/reavaliacoes/lote", map[string]any{"motivo": "Compra nova", "itens": itens})
	expect(t, r, 201)
	if len(r.M()["itens"].([]any)) != 3 {
		t.Fatalf("lote: %s", r.Body)
	}
	if cu, proprio := fichaDe(t, c, detergente, x.lojaA).custoNa(t, x.lojaA); cu != "15.0000" || !proprio {
		t.Fatalf("custo depois do lote: %s %v", cu, proprio)
	}
	mesmoNumero(t, "o custo da empresa (cadastro) fica", custoGlobal(t, c, detergente), "12")
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM custo_historico WHERE origem = 'reavaliacao' AND motivo = 'Compra nova' AND ator_nome IS NOT NULL`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("histórico: %d %v", n, err)
	}
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE entidade = 'custo_loja' AND acao = 'reavaliado'`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("auditoria: %d %v", n, err)
	}
	if got := gerarCusto(t, c, "custo-que-subiu", "&loja_id="+x.lojaA); got.Total != 0 {
		t.Fatalf("depois de atualizar, nada sobe: %v", got.mapas())
	}
	if got := gerarCusto(t, c, "custo-que-subiu", "&loja_id="+x.lojaB); got.Total != 1 {
		t.Fatalf("a loja B não mudou: %d", got.Total)
	}

	// ---- permissões e lojas
	base := []string{"relatorios.estoque.ver"}
	semCusto2 := usuarioComLojas(t, h, c, "Sem custos", base, []string{x.lojaA, x.lojaB})
	expect(t, semCusto2.do("GET", "/v1/relatorios/custo-que-subiu", nil), 403)
	var cat []map[string]any
	semCusto2.do("GET", "/v1/relatorios", nil).JSON(&cat)
	for _, r := range cat {
		if strings.HasPrefix(r["id"].(string), "custo-") {
			t.Fatalf("relatório de custo no catálogo de quem não vê custos: %v", r["id"])
		}
	}
	soB := usuarioComLojas(t, h, c, "So B custos", []string{"relatorios.estoque.ver", "relatorios.custos.ver", "estoque.custo.reavaliar"}, []string{x.lojaB})
	if got := gerarCusto(t, soB, "custo-que-subiu", "&loja_id=todas"); got.Total != 1 || got.mapas()[0]["loja"] == "" {
		t.Fatalf("só vê a loja B: %v", got.mapas())
	}
	expect(t, soB.do("GET", "/v1/relatorios/custo-que-subiu?loja_id="+x.lojaA, nil), 403)
	// reavaliar em lote numa loja sem acesso, ou sem a permissão, é negado e não muda nada
	expect(t, soB.do("POST", "/v1/custos-estoque/reavaliacoes/lote", map[string]any{"motivo": "x", "itens": []map[string]any{{"item_id": estavel, "loja_id": x.lojaA, "custo": "1"}}}), 403)
	soVer := usuarioComLojas(t, h, c, "So ver custos", []string{"relatorios.estoque.ver", "relatorios.custos.ver"}, []string{x.lojaA})
	expect(t, soVer.do("POST", "/v1/custos-estoque/reavaliacoes/lote", map[string]any{"motivo": "x", "itens": []map[string]any{{"item_id": estavel, "loja_id": x.lojaA, "custo": "1"}}}), 403)
	if cu, _ := fichaDe(t, c, estavel, x.lojaA).custoNa(t, x.lojaA); cu != "12.0000" {
		t.Fatalf("custo mudou sem permissão: %s", cu)
	}
}

func TestIsolamentoRelatorioCustoQueSubiu(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Custo Subiu Isolamento A")
	o, _ := h.empresa("Custo Subiu Isolamento B")
	ba := carregarBase(t, a)
	forn := fornecedor(t, a, "04221987000125", "Distribuidora")
	r := a.do("POST", "/v1/produtos", produto(ba, "Só da A", nil))
	expect(t, r, 201)
	item := r.M()["id"].(string)
	expect(t, a.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05",
		"itens": []map[string]any{{"item_id": item, "quantidade": "3", "custo_unit": "20,00"}}}), 201)
	if gerarCusto(t, a, "custo-que-subiu", "").Total != 1 {
		t.Fatal("a empresa A deveria ver o produto")
	}
	if n := gerarCusto(t, o, "custo-que-subiu", "").Total; n != 0 {
		t.Fatalf("a outra empresa vê %d linhas", n)
	}
	if n := gerarCusto(t, o, "custo-defasado", "").Total; n != 0 {
		t.Fatalf("a outra empresa vê %d defasados", n)
	}
	bo := carregarBase(t, o)
	expect(t, o.do("POST", "/v1/custos-estoque/reavaliacoes/lote", map[string]any{"motivo": "invasão", "itens": []map[string]any{{"item_id": item, "loja_id": bo.loja, "custo": "1"}}}), 422)
}

package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ---------- apoio ----------

type painelRes struct {
	Status   string         `json:"status"`
	Mensagem string         `json:"mensagem"`
	Escopo   string         `json:"escopo"`
	Dados    map[string]any `json:"dados"`
}

func painelDados(t *testing.T, c *client, corpo map[string]any) map[string]painelRes {
	t.Helper()
	r := c.do("POST", "/v1/painel/dados", corpo)
	expect(t, r, 200)
	var out map[string]painelRes
	r.JSON(&out)
	return out
}

func widget(uid, tipo string, opcoes ...string) map[string]any {
	o := map[string]string{}
	for i := 0; i+1 < len(opcoes); i += 2 {
		o[opcoes[i]] = opcoes[i+1]
	}
	return map[string]any{"uid": uid, "tipo": tipo, "opcoes": o}
}

func itemLayout(uid, tipo, tam string) map[string]any {
	return map[string]any{"uid": uid, "tipo": tipo, "tamanho": tam, "opcoes": map[string]string{}}
}

func valorDe(t *testing.T, r painelRes, campo string) string {
	t.Helper()
	if r.Status != "ok" {
		t.Fatalf("widget %s: %s", r.Status, r.Mensagem)
	}
	v, _ := r.Dados[campo].(string)
	return v
}

// cenarioPainel monta duas lojas com uma venda em cada (20948.22, custo 12916.68, frete 10) em 2026-11-08, a da loja A
// vendida por um funcionário com usuário (vendedor) que enxerga as duas lojas.
type cenarioPainel struct {
	cenarioLojas
	v        cenarioVenda
	vendedor *client
	funcID   string
}

// funcionarioProprio devolve o funcionário ligado ao usuário da sessão (o cadastro da empresa já liga o administrador a um).
func funcionarioProprio(t *testing.T, c *client) string {
	t.Helper()
	var fs struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/funcionarios?acesso=sim&per_page=200", nil).JSON(&fs)
	for _, f := range fs.Items {
		// «proprio» só vem no detalhe do funcionário, não na lista
		id := f["id"].(string)
		if c.do("GET", "/v1/funcionarios/"+id, nil).M()["proprio"] == true {
			return id
		}
	}
	t.Fatal("o usuário deveria estar ligado a um funcionário")
	return ""
}

// semVinculoFuncionario desliga o usuário da sessão do funcionário dele: a chave de API que ele criar vale por alguém
// sem vendas próprias (SEG-17/SEG-20).
func semVinculoFuncionario(t *testing.T, h *harness, c *client) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE funcionarios SET user_id = NULL WHERE id = $1`, funcionarioProprio(t, c)); err != nil {
		t.Fatal(err)
	}
}

func montarPainel(t *testing.T, h *harness, nome string) cenarioPainel {
	t.Helper()
	x := novoCenarioLojas(t, h, nome)
	v := montarVendas(t, x.admin)
	ctx := context.Background()
	for _, loja := range []string{x.lojaA, x.lojaB} {
		_, err := h.db.Sys.Exec(ctx, `INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,frete,token)
 SELECT gen_random_uuid(),tenant_id,id,'venda',901,$2,'2026-11-08',20948.22,20938.22,10,gen_random_uuid()::text FROM lojas WHERE id=$1`, loja, v.sitVen["Concretizada"])
		if err != nil {
			t.Fatal(err)
		}
		if _, err = h.db.Sys.Exec(ctx, `INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,custo_unit,valor_unit,subtotal) SELECT tenant_id,id,1,$2,'produto',1,12916.68,20938.22,20938.22 FROM pedidos WHERE loja_id=$1 AND numero_venda=901`, loja, v.arroz); err != nil {
			t.Fatal(err)
		}
		if _, err = h.db.Sys.Exec(ctx, `INSERT INTO pedido_parcelas(tenant_id,pedido_id,numero,vencimento,valor,forma_id) SELECT tenant_id,id,1,'2026-11-08',20948.22,$2 FROM pedidos WHERE loja_id=$1 AND numero_venda=901`, loja, v.formaDinheiro); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pedidos SET cliente_id = $1 WHERE numero_venda = 901`, v.cliente); err != nil {
		t.Fatal(err)
	}
	vend := usuarioComLojas(t, h, x.admin, "Painel Vendedor", []string{"relatorios.vendas.ver", "vendas.vendas.ver", "relatorios.custos.ver", "vendas.orcamentos.ver"}, []string{x.lojaA, x.lojaB})
	var func_ string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM funcionarios WHERE nome = 'Usuário Painel Vendedor'`).Scan(&func_); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pedidos SET vendedor_id = $2 WHERE loja_id = $1 AND numero_venda = 901`, x.lojaA, func_); err != nil {
		t.Fatal(err)
	}
	return cenarioPainel{cenarioLojas: x, v: v, vendedor: vend, funcID: func_}
}

const periodoNov = "de=2026-11-01&ate=2026-11-30"

// ---------- D-01: layouts ----------

func TestPainelLayoutsCRUDLimitesEIsolamento(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Painel Layouts")
	a := x.admin
	b := usuarioComLojas(t, h, a, "Painel Outro Usuario", []string{"relatorios.vendas.ver"}, []string{x.lojaA})
	outra, outraEmail := h.empresa("Painel Layouts Outra")

	expect(t, h.anon().do("GET", "/v1/painel/layouts", nil), 401)
	expect(t, h.anon().do("POST", "/v1/painel/dados", map[string]any{"widgets": []any{}}), 401)

	itens := []map[string]any{itemLayout("k1", "kpi_faturamento", "S"), itemLayout("g1", "vendas_tempo", "L")}
	r := a.do("POST", "/v1/painel/layouts", map[string]any{"nome": "Meu dia", "itens": itens})
	expect(t, r, 201)
	idA := r.M()["id"].(string)
	if r.M()["padrao"] != false || len(r.M()["itens"].([]any)) != 2 {
		t.Fatalf("layout: %s", r.Body)
	}

	// validação com campos
	for nome, corpo := range map[string]map[string]any{
		"tipo":      {"nome": "x1", "itens": []map[string]any{itemLayout("a", "nao_existe", "S")}},
		"tamanho":   {"nome": "x2", "itens": []map[string]any{itemLayout("a", "vendas_tempo", "S")}},
		"opcao":     {"nome": "x3", "itens": []map[string]any{{"uid": "a", "tipo": "vendas_tempo", "tamanho": "M", "opcoes": map[string]string{"metrica": "lucro_loucura"}}}},
		"opcaodes":  {"nome": "x4", "itens": []map[string]any{{"uid": "a", "tipo": "vendas_tempo", "tamanho": "M", "opcoes": map[string]string{"foo": "bar"}}}},
		"uidrep":    {"nome": "x5", "itens": []map[string]any{itemLayout("a", "kpi_faturamento", "S"), itemLayout("a", "kpi_vendas", "S")}},
		"nomevazio": {"nome": "  ", "itens": []map[string]any{}},
	} {
		if res := a.do("POST", "/v1/painel/layouts", corpo); res.Status != 422 {
			t.Errorf("%s: esperava 422, veio %d %s", nome, res.Status, res.Body)
		}
	}
	if res := a.do("POST", "/v1/painel/layouts", map[string]any{"nome": "x6", "itens": []map[string]any{itemLayout("a", "nao_existe", "S")}}); !strings.Contains(string(res.Body), "itens[0].tipo") {
		t.Errorf("422 sem o campo: %s", res.Body)
	}
	// nome repetido (sem diferenciar maiúsculas) e mais de 40 widgets
	expect(t, a.do("POST", "/v1/painel/layouts", map[string]any{"nome": "MEU DIA", "itens": itens}), 409)
	muitos := make([]map[string]any, 41)
	for i := range muitos {
		muitos[i] = itemLayout(fmt.Sprintf("u%d", i), "kpi_vendas", "S")
	}
	if res := a.do("POST", "/v1/painel/layouts", map[string]any{"nome": "Grande", "itens": muitos}); res.Status != 422 {
		t.Errorf("41 itens: %d", res.Status)
	}

	// atualizar e padrão único
	r = a.do("PUT", "/v1/painel/layouts/"+idA, map[string]any{"nome": "Meu dia 2", "itens": itens[:1]})
	expect(t, r, 200)
	if len(r.M()["itens"].([]any)) != 1 || r.M()["nome"] != "Meu dia 2" {
		t.Fatalf("PUT: %s", r.Body)
	}
	r = a.do("POST", "/v1/painel/layouts", map[string]any{"nome": "Segundo", "itens": itens})
	expect(t, r, 201)
	idA2 := r.M()["id"].(string)
	expect(t, a.do("POST", "/v1/painel/layouts/"+idA+"/padrao", nil), 200)
	expect(t, a.do("POST", "/v1/painel/layouts/"+idA2+"/padrao", nil), 200)
	var lista struct{ Items []map[string]any }
	a.do("GET", "/v1/painel/layouts", nil).JSON(&lista)
	padroes := 0
	for _, l := range lista.Items {
		if l["padrao"] == true {
			padroes++
			if l["id"] != idA2 {
				t.Errorf("o padrão devia ser o segundo: %v", l)
			}
		}
	}
	if len(lista.Items) != 2 || padroes != 1 {
		t.Fatalf("lista: %+v", lista)
	}

	// outro usuário da mesma empresa: não lê, não edita, não apaga, não marca
	b.do("GET", "/v1/painel/layouts", nil).JSON(&lista)
	if len(lista.Items) != 0 {
		t.Fatalf("usuário B vê layouts do A: %+v", lista)
	}
	expect(t, b.do("PUT", "/v1/painel/layouts/"+idA, map[string]any{"nome": "roubado", "itens": itens}), 404)
	expect(t, b.do("DELETE", "/v1/painel/layouts/"+idA, nil), 404)
	expect(t, b.do("POST", "/v1/painel/layouts/"+idA+"/padrao", nil), 404)
	expect(t, b.do("DELETE", "/v1/painel/layouts/"+idA+"/padrao", nil), 404)
	// o mesmo nome em outro usuário é permitido
	expect(t, b.do("POST", "/v1/painel/layouts", map[string]any{"nome": "Meu dia 2", "itens": itens}), 201)
	// outra empresa
	outra.do("GET", "/v1/painel/layouts", nil).JSON(&lista)
	if len(lista.Items) != 0 {
		t.Fatalf("outra empresa vê layouts: %+v", lista)
	}
	expect(t, outra.do("DELETE", "/v1/painel/layouts/"+idA, nil), 404)

	// RLS: a empresa B não enxerga a tabela (só a empresa A tem linhas)
	txEmpresa(t, h, tenantDe(t, h, outraEmail), false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM painel_layouts`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return fmt.Errorf("a outra empresa enxerga %d layout(s)", n)
		}
		return nil
	})

	// excluir e limite de 20
	expect(t, a.do("DELETE", "/v1/painel/layouts/"+idA, nil), 204)
	expect(t, a.do("DELETE", "/v1/painel/layouts/"+idA, nil), 404)
	for i := 0; i < 19; i++ {
		expect(t, a.do("POST", "/v1/painel/layouts", map[string]any{"nome": fmt.Sprintf("L%d", i), "itens": []any{}}), 201)
	}
	expect(t, a.do("POST", "/v1/painel/layouts", map[string]any{"nome": "L20", "itens": []any{}}), 409)
}

func TestIsolamentoPainelLayouts(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Painel Iso A")
	b, emailB := h.empresa("Painel Iso B")
	expect(t, a.do("POST", "/v1/painel/layouts", map[string]any{"nome": "A", "itens": []any{itemLayout("a", "kpi_vendas", "S")}}), 201)
	var l struct{ Items []any }
	b.do("GET", "/v1/painel/layouts", nil).JSON(&l)
	if len(l.Items) != 0 {
		t.Fatal("a empresa B vê layouts da A")
	}
	txEmpresa(t, h, tenantDe(t, h, emailB), false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM painel_layouts`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return fmt.Errorf("RLS: %d linhas", n)
		}
		// não consegue gravar numa empresa que não é a sua
		if _, err := tx.Exec(ctx, `INSERT INTO painel_layouts(id, tenant_id, user_id, nome) VALUES (gen_random_uuid(), $1, gen_random_uuid(), 'x')`, tenantDe(t, h, emailA)); err == nil {
			return fmt.Errorf("gravou em outra empresa")
		}
		return nil
	})
}

// ---------- catálogo, modelos e entrada ----------

func TestPainelCatalogoModelosEInicial(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Painel Catalogo")
	type widgetInfo struct {
		Tipo              string `json:"tipo"`
		Formato           string `json:"formato"`
		Liberado          bool   `json:"liberado"`
		PermissaoFaltante string `json:"permissao_faltante"`
	}
	var catalogo struct {
		Widgets []widgetInfo `json:"widgets"`
	}
	x.admin.do("GET", "/v1/painel/catalogo", nil).JSON(&catalogo)
	if len(catalogo.Widgets) < 24 {
		t.Fatalf("catálogo pequeno: %d", len(catalogo.Widgets))
	}
	achouMetas := false
	for _, w := range catalogo.Widgets {
		if !w.Liberado {
			t.Errorf("admin sem acesso a %s", w.Tipo)
		}
		if w.Tipo == "metas" {
			achouMetas = true
		}
	}
	if !achouMetas {
		t.Error("o widget Metas (LX-01) deveria estar no catálogo")
	}
	u := usuarioComLojas(t, h, x.admin, "Painel Vendas Basico", []string{"relatorios.vendas.ver", "vendas.vendas.ver", "vendas.orcamentos.ver"}, []string{x.lojaA})
	u.do("GET", "/v1/painel/catalogo", nil).JSON(&catalogo)
	achou := map[string]widgetInfo{}
	for _, w := range catalogo.Widgets {
		achou[w.Tipo] = w
	}
	if w := achou["kpi_lucro"]; w.Liberado || w.PermissaoFaltante != "relatorios.custos.ver" {
		t.Errorf("kpi_lucro: %+v", w)
	}
	if w := achou["kpi_faturamento"]; !w.Liberado {
		t.Errorf("kpi_faturamento: %+v", w)
	}
	if w := achou["kpi_receber"]; w.Liberado || w.PermissaoFaltante != "financeiro.receber.ver" {
		t.Errorf("kpi_receber: %+v", w)
	}

	var modelos struct {
		Modelos []struct {
			ID      string           `json:"id"`
			Itens   []map[string]any `json:"itens"`
			Ocultos int              `json:"ocultos"`
		}
	}
	u.do("GET", "/v1/painel/modelos", nil).JSON(&modelos)
	if len(modelos.Modelos) != 5 {
		t.Fatalf("modelos: %d", len(modelos.Modelos))
	}
	var dono, financeiro int
	for _, m := range modelos.Modelos {
		for _, it := range m.Itens {
			if it["tipo"] == "kpi_lucro" || it["tipo"] == "kpi_receber" {
				t.Errorf("modelo %s traz widget bloqueado %v", m.ID, it["tipo"])
			}
		}
		if m.ID == "dono" {
			dono = m.Ocultos
		}
		if m.ID == "financeiro" {
			financeiro = m.Ocultos
		}
	}
	if dono == 0 || financeiro == 0 {
		t.Errorf("ocultos: dono=%d financeiro=%d", dono, financeiro)
	}

	// entrada: modelo do perfil; depois o layout padrão
	var ini struct {
		Origem   string           `json:"origem"`
		ModeloID string           `json:"modelo_id"`
		Itens    []map[string]any `json:"itens"`
	}
	x.admin.do("GET", "/v1/painel/inicial", nil).JSON(&ini)
	if ini.Origem != "modelo" || ini.ModeloID != "dono" || len(ini.Itens) < 10 {
		t.Fatalf("inicial do admin: %+v", ini)
	}
	temInativos := false
	for _, item := range ini.Itens {
		if item["tipo"] == "kpi_inativos" {
			temInativos = true
		}
	}
	if !temInativos {
		t.Fatal("modelo Dono deve trazer clientes inativos (decisão do Rafael, 26/11/2026)")
	}
	u.do("GET", "/v1/painel/inicial", nil).JSON(&ini)
	if ini.Origem != "modelo" || ini.ModeloID != "vendedor" {
		t.Fatalf("inicial do vendedor: %+v", ini)
	}
	for _, item := range ini.Itens {
		if item["tipo"] == "kpi_inativos" {
			t.Fatal("clientes inativos deve ser acrescentado pelo catálogo")
		}
	}

	r := u.do("POST", "/v1/painel/layouts", map[string]any{"nome": "Meu", "itens": []any{itemLayout("a", "kpi_vendas", "S")}, "padrao": true})
	expect(t, r, 201)
	u.do("GET", "/v1/painel/inicial", nil).JSON(&ini)
	if ini.Origem != "layout" || len(ini.Itens) != 1 {
		t.Fatalf("inicial com layout: %+v", ini)
	}
	expect(t, u.do("DELETE", "/v1/painel/layouts/"+r.M()["id"].(string)+"/padrao", nil), 200)
	u.do("GET", "/v1/painel/inicial", nil).JSON(&ini)
	if ini.Origem != "modelo" {
		t.Fatalf("depois de desmarcar: %+v", ini)
	}
}

// ---------- D-02 e D-09: dados, paridade, permissões, escopo, cache ----------

func TestPainelDadosParidadeComRelatorios(t *testing.T) {
	h := setup(t)
	x := montarPainel(t, h, "Painel Paridade")
	adm := x.admin
	corpo := map[string]any{"de": "2026-11-01", "ate": "2026-11-30", "widgets": []any{
		widget("fat", "kpi_faturamento"), widget("qtd", "kpi_vendas"), widget("tik", "kpi_ticket"), widget("luc", "kpi_lucro"),
		widget("tempo", "vendas_tempo"), widget("lojas", "faturamento_loja"), widget("dow", "vendas_dia_semana"),
		widget("formas", "formas_pagamento"), widget("prod", "produtos_top"), widget("cli", "clientes_top"),
		widget("desconhecido", "nao_existe"), widget("tabela", "vendas_tempo", "metrica", "vendas", "agrupar", "mes"),
	}}
	res := painelDados(t, adm, corpo)

	rel := gerarRel(t, adm, "/v1/relatorios/vendas?loja_id=todas&"+periodoNov)
	if rel.Total != 2 || rel.Cartoes[0]["valor"] != "41896.44" {
		t.Fatalf("relatório: %+v", rel)
	}
	if v := valorDe(t, res["fat"], "valor"); v != rel.Cartoes[0]["valor"] {
		t.Errorf("faturamento %s != relatório %v", v, rel.Cartoes[0]["valor"])
	}
	if v := valorDe(t, res["qtd"], "valor"); v != "2" {
		t.Errorf("vendas: %s", v)
	}
	if v := valorDe(t, res["tik"], "valor"); v != "20948.22" {
		t.Errorf("ticket: %s", v)
	}
	if v := valorDe(t, res["luc"], "valor"); v != fmt.Sprint(rel.Cartoes[2]["valor"]) {
		t.Errorf("lucro %s != relatório %v", v, rel.Cartoes[2]["valor"])
	}
	for campo, esperado := range map[string]string{"margem_pct": "62.18", "markup_pct": "62.18", "margem_venda_pct": "38.34"} {
		if v := valorDe(t, res["luc"], campo); v != esperado {
			t.Errorf("%s = %s, esperado %s", campo, v, esperado)
		}
	}
	if detalhe := valorDe(t, res["luc"], "detalhe"); detalhe != rel.Cartoes[2]["detalhe"] {
		t.Errorf("indicadores do painel %q != relatório %q", detalhe, rel.Cartoes[2]["detalhe"])
	}
	if res["desconhecido"].Status != "erro" || res["fat"].Status != "ok" {
		t.Errorf("falha isolada: %+v", res["desconhecido"])
	}
	// série: soma dos pontos = faturamento do relatório; dia 08 tem as duas vendas
	pontos := res["tempo"].Dados["pontos"].([]any)
	if len(pontos) != 30 {
		t.Fatalf("pontos: %d", len(pontos))
	}
	soma := 0.0
	for _, p := range pontos {
		var f float64
		fmt.Sscan(p.(map[string]any)["valor"].(string), &f)
		soma += f
		if p.(map[string]any)["x"] == "2026-11-08" && p.(map[string]any)["valor"] != "41896.44" {
			t.Errorf("dia 08: %v", p)
		}
	}
	if fmt.Sprintf("%.2f", soma) != "41896.44" || res["tempo"].Dados["total"] != "41896.44" {
		t.Errorf("soma da série %.2f", soma)
	}
	if m := res["tabela"].Dados; m["agrupamento"] != "mes" || len(m["pontos"].([]any)) != 1 || m["pontos"].([]any)[0].(map[string]any)["valor"] != "2" {
		t.Errorf("série mensal por nº de vendas: %v", m)
	}
	// por loja
	lojas := res["lojas"].Dados["pontos"].([]any)
	if len(lojas) != 2 || lojas[0].(map[string]any)["valor"] != "20948.22" {
		t.Errorf("por loja: %v", lojas)
	}
	// dia da semana: 2026-11-08 é domingo
	dow := res["dow"].Dados["pontos"].([]any)
	if len(dow) != 7 || dow[0].(map[string]any)["rotulo"] != "Dom" || dow[0].(map[string]any)["valor"] != "41896.44" || dow[1].(map[string]any)["valor"] != "0.00" {
		t.Errorf("dia da semana: %v", dow)
	}
	// formas de pagamento = pagamentos do relatório
	formas := res["formas"].Dados["itens"].([]any)
	if len(formas) != len(rel.Pagamentos) || formas[0].(map[string]any)["valor"] != rel.Pagamentos[0]["valor"] {
		t.Errorf("formas: %v vs %v", formas, rel.Pagamentos)
	}
	// produtos que mais vendem = linha do relatório de produtos vendidos
	prodRel := gerarRel(t, adm, "/v1/relatorios/produtos-vendidos?loja_id=todas&"+periodoNov+"&sort=valor_total&order=desc")
	nomeRel := prodRel.Blocos[0].Linhas[0][0]
	prod := res["prod"].Dados["itens"].([]any)
	if len(prod) != 1 || prod[0].(map[string]any)["rotulo"] != nomeRel || prod[0].(map[string]any)["valor"] != prodRel.Blocos[0].Linhas[0][4] {
		t.Errorf("produtos: %v vs %v", prod, prodRel.Blocos[0].Linhas[0])
	}
	if cli := res["cli"].Dados["itens"].([]any); len(cli) != 1 {
		t.Errorf("clientes: %v", cli)
	}

	// filtro de lojas: só a loja B; loja inexistente 422; comparação com o período anterior
	res = painelDados(t, adm, map[string]any{"de": "2026-11-01", "ate": "2026-11-30", "lojas": []string{x.lojaB}, "comparar": "anterior", "widgets": []any{widget("fat", "kpi_faturamento")}})
	if valorDe(t, res["fat"], "valor") != "20948.22" || valorDe(t, res["fat"], "anterior") != "0.00" {
		t.Errorf("loja B com comparação: %v", res["fat"].Dados)
	}
	if res["fat"].Dados["variacao_pct"] != nil {
		t.Errorf("variação sem base: %v", res["fat"].Dados)
	}
	expect(t, adm.do("POST", "/v1/painel/dados", map[string]any{"lojas": []string{uuid.NewString()}, "widgets": []any{}}), 422)
	expect(t, adm.do("POST", "/v1/painel/dados", map[string]any{"de": "2026-13-01", "widgets": []any{}}), 422)
	expect(t, adm.do("POST", "/v1/painel/dados", map[string]any{"widgets": []any{widget("a", "kpi_vendas", "topo", "99")}}), 422)
	// período próprio do widget e comparação do ano passado, calculada no servidor
	res = painelDados(t, adm, map[string]any{"de": "2026-10-01", "ate": "2026-10-31", "comparar": "ano_passado", "widgets": []any{widget("fat", "kpi_faturamento", "de", "2026-11-01", "ate", "2026-11-30"), widget("outro", "kpi_vendas", "comparar", "nenhum")}})
	if valorDe(t, res["fat"], "valor") != "41896.44" {
		t.Errorf("período próprio: %v", res["fat"].Dados)
	}
	r := adm.do("POST", "/v1/painel/dados", map[string]any{"de": "2026-10-01", "ate": "2026-10-31", "comparar": "ano_passado", "widgets": []any{widget("fat", "kpi_faturamento", "de", "2026-11-01", "ate", "2026-11-30")}})
	if !strings.Contains(string(r.Body), `"comparacao":{"de":"2025-11-01","ate":"2025-11-30"}`) || !strings.Contains(string(r.Body), `"periodo":{"de":"2026-11-01","ate":"2026-11-30"}`) {
		t.Errorf("períodos na resposta: %s", r.Body)
	}

	// outra empresa não enxerga nada
	outra, _ := h.empresa("Painel Paridade Outra")
	res = painelDados(t, outra, corpo)
	if valorDe(t, res["fat"], "valor") != "0.00" || valorDe(t, res["qtd"], "valor") != "0" {
		t.Errorf("vazou empresa: %v", res["fat"].Dados)
	}
}

func TestPainelPermissoesPorWidgetECustos(t *testing.T) {
	h := setup(t)
	x := montarPainel(t, h, "Painel Perms")
	// sem permissão de custo e sem todos os vendedores: o vendedor sem vínculo não é o caso aqui
	semCusto := usuarioComLojas(t, h, x.admin, "Painel Sem Custo", []string{"relatorios.vendas.ver", "vendas.vendas.ver", "vendas.comissoes.todos"}, []string{x.lojaA, x.lojaB})
	finOnly := usuarioComLojas(t, h, x.admin, "Painel Financeiro", []string{"financeiro.receber.ver"}, []string{x.lojaA})
	ws := []any{widget("fat", "kpi_faturamento"), widget("luc", "kpi_lucro"), widget("prodv", "produtos_top"), widget("prodl", "produtos_top", "metrica", "lucro"),
		widget("rec", "kpi_receber"), widget("pag", "kpi_pagar"), widget("estoque", "estoque_alerta"), widget("notas", "notas_situacao"), widget("boletos", "boletos"), widget("fluxo", "fluxo_projetado")}

	res := painelDados(t, semCusto, map[string]any{"de": "2026-11-01", "ate": "2026-11-30", "widgets": ws})
	if res["fat"].Status != "ok" || valorDe(t, res["fat"], "valor") != "41896.44" {
		t.Errorf("faturamento: %+v", res["fat"])
	}
	for _, uid := range []string{"luc", "prodl", "rec", "pag", "estoque", "notas", "boletos", "fluxo"} {
		if res[uid].Status != "proibido" || res[uid].Dados != nil {
			t.Errorf("%s devia ser proibido sem dados: %+v", uid, res[uid])
		}
	}
	// ranking de produtos por valor não traz custo nem lucro
	raw, _ := json.Marshal(res["prodv"])
	if res["prodv"].Status != "ok" || strings.Contains(string(raw), "lucro") || strings.Contains(string(raw), "custo") {
		t.Errorf("ranking vaza custo: %s", raw)
	}
	r := semCusto.do("POST", "/v1/painel/dados", map[string]any{"de": "2026-11-01", "ate": "2026-11-30", "widgets": []any{widget("fat", "kpi_faturamento")}})
	if strings.Contains(string(r.Body), "margem") {
		t.Errorf("margem sem permissão: %s", r.Body)
	}

	res = painelDados(t, finOnly, map[string]any{"widgets": ws})
	if res["rec"].Status != "ok" || res["fat"].Status != "proibido" || res["pag"].Status != "proibido" {
		t.Errorf("financeiro: rec=%s fat=%s pag=%s", res["rec"].Status, res["fat"].Status, res["pag"].Status)
	}
	// loja sem acesso: 403
	soA := usuarioComLojas(t, h, x.admin, "Painel So Loja A", []string{"relatorios.vendas.ver", "vendas.vendas.ver"}, []string{x.lojaA})
	expect(t, soA.do("POST", "/v1/painel/dados", map[string]any{"lojas": []string{x.lojaB}, "widgets": []any{widget("fat", "kpi_faturamento")}}), 403)
}

func TestPainelEscopoDoVendedor(t *testing.T) {
	h := setup(t)
	x := montarPainel(t, h, "Painel Escopo")
	corpo := map[string]any{"de": "2026-11-01", "ate": "2026-11-30", "widgets": []any{widget("fat", "kpi_faturamento"), widget("qtd", "kpi_vendas"), widget("lojas", "faturamento_loja"), widget("prod", "produtos_top"), widget("funil", "funil")}}

	// vendedor (sem vendas.comissoes.todos): só a venda dele (loja A)
	res := painelDados(t, x.vendedor, corpo)
	if res["fat"].Escopo != "proprio" || valorDe(t, res["fat"], "valor") != "20948.22" || valorDe(t, res["qtd"], "valor") != "1" {
		t.Errorf("escopo próprio: %+v / %+v", res["fat"], res["qtd"])
	}
	if pts := res["lojas"].Dados["pontos"].([]any); len(pts) != 1 {
		t.Errorf("por loja do vendedor: %v", pts)
	}
	// o administrador e quem tem «todos» enxergam tudo
	res = painelDados(t, x.admin, corpo)
	if res["fat"].Escopo != "" || valorDe(t, res["fat"], "valor") != "41896.44" {
		t.Errorf("admin: %+v", res["fat"])
	}
	todos := usuarioComLojas(t, h, x.admin, "Painel Todos", []string{"relatorios.vendas.ver", "vendas.vendas.ver", "vendas.comissoes.todos"}, []string{x.lojaA, x.lojaB})
	res = painelDados(t, todos, corpo)
	if valorDe(t, res["fat"], "valor") != "41896.44" {
		t.Errorf("com todos: %+v", res["fat"])
	}
	// usuário sem funcionário ligado: nada para mostrar, e não vaza a empresa
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE funcionarios SET user_id = NULL WHERE nome = 'Usuário Painel Vendedor'`); err != nil {
		t.Fatal(err)
	}
	res = painelDados(t, x.vendedor, corpo)
	if res["fat"].Status != "ok" || res["fat"].Escopo != "proprio" || valorDe(t, res["fat"], "valor") != "0" && valorDe(t, res["fat"], "valor") != "0.00" {
		t.Errorf("sem vínculo: %+v", res["fat"])
	}
}

func TestPainelCapitalGiro(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Capital de giro")
	b := montarFin(t, x.admin)
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"valor": "700,00", "vencimento": "2020-01-10"})), 201)
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"valor": "300,00", "vencimento": "2030-01-10"})), 201)
	expect(t, x.admin.do("POST", "/v1/produtos", map[string]any{
		"nome": "Produto Capital", "custo": "10", "lojas": []map[string]any{
			{"loja_id": x.lojaA, "atual": "5"}, {"loja_id": x.lojaB, "atual": "10"},
		},
	}), 201)

	pedido := map[string]any{"de": "2026-11-01", "ate": "2026-11-30", "lojas": []string{x.lojaA}, "widgets": []any{
		widget("giro", "kpi_capital_giro"), widget("saldo", "kpi_saldo_contas"),
	}}
	resultados := painelDados(t, x.admin, pedido)
	r := resultados["giro"]
	if r.Status != "ok" {
		t.Fatalf("capital de giro: %+v", r)
	}
	caixa := valorDe(t, resultados["saldo"], "valor")
	if caixa != "1000.00" || valorDe(t, r, "valor") != "1450.00" {
		t.Fatalf("capital de giro: %+v, saldo %s", r, caixa)
	}
	componentes := r.Dados["componentes"].([]any)
	for i, esperado := range []string{"1000.00", "700.00", "50.00", "300.00"} {
		if v := componentes[i].(map[string]any)["valor"]; v != esperado {
			t.Errorf("componente %d = %v, esperado %s", i, v, esperado)
		}
	}
	if _, ok := r.Dados["anterior"]; ok {
		t.Error("saldo atual não tem comparação por período")
	}

	permsFin := []string{"financeiro.receber.ver", "financeiro.pagar.ver"}
	semCusto := usuarioComLojas(t, h, x.admin, "Capital sem custo", permsFin, []string{x.lojaA})
	if r := painelDados(t, semCusto, pedido)["giro"]; r.Status != "proibido" || len(r.Dados) != 0 {
		t.Errorf("capital de giro sem acesso aos custos: %+v", r)
	}
	comCusto := usuarioComLojas(t, h, x.admin, "Capital com custo", append(permsFin, "relatorios.custos.ver"), []string{x.lojaA})
	delete(pedido, "lojas")
	if r := painelDados(t, comCusto, pedido)["giro"]; valorDe(t, r, "valor") != "1450.00" {
		t.Errorf("capital de giro da loja permitida: %+v", r)
	}
	if r := painelDados(t, x.admin, pedido)["giro"]; valorDe(t, r, "valor") != "1550.00" {
		t.Errorf("capital de giro de todas as lojas: %+v", r)
	}
	contaB := x.adminB.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Banco da filial", "banco": "Teste"})
	expect(t, contaB, 201)
	expect(t, x.adminB.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"valor": "80,00", "conta_bancaria_id": contaB.M()["id"]})), 201)
	if r := painelDados(t, x.admin, pedido)["giro"]; valorDe(t, r, "valor") != "1470.00" {
		t.Fatalf("título da filial ativa: %+v", r)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lojas SET ativo=false WHERE id=$1`, x.lojaB); err != nil {
		t.Fatal(err)
	}
	if r := painelDados(t, x.admin, pedido)["giro"]; valorDe(t, r, "valor") != "1450.00" || strings.Contains(valorDe(t, r, "detalhe"), "Filial B") {
		t.Fatalf("capital de giro sem lojas inativas: %+v", r)
	}
}

func TestPainelDadosFinanceiroParidade(t *testing.T) {
	h := setup(t)
	x := montarPainel(t, h, "Painel Financeiro")
	b := montarFin(t, x.admin)
	hoje := relogioFixo(t)
	venc := hoje.AddDate(0, 0, 5).Format("2006-01-02")
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"vencimento": "2020-01-10", "valor": "700,00", "competencia": "2020-01-01"})), 201)
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"vencimento": venc, "valor": "500,00"})), 201)
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"vencimento": venc, "valor": "300,00"})), 201)

	de, ate := hoje.AddDate(0, 0, -10).Format("2006-01-02"), hoje.AddDate(0, 0, 30).Format("2006-01-02")
	var resumo struct {
		Receber, Pagar map[string]any
		SaldoContas    string `json:"saldo_contas"`
	}
	x.admin.do("GET", "/v1/financeiro/resumo?de="+de+"&ate="+ate, nil).JSON(&resumo)
	res := painelDados(t, x.admin, map[string]any{"de": de, "ate": ate, "lojas": []string{x.lojaA}, "widgets": []any{
		widget("rec", "kpi_receber"), widget("pag", "kpi_pagar"), widget("saldo", "kpi_saldo_contas"), widget("atraso", "kpi_atraso"),
		widget("vencidas", "contas_vencer", "aba", "vencidas"), widget("proximos", "contas_vencer", "aba", "proximos", "lado", "pagar"),
		widget("fluxo", "fluxo_projetado", "horizonte", "15"), widget("contas", "saldo_conta"), widget("boletos", "boletos")}})
	if valorDe(t, res["rec"], "valor") != resumo.Receber["aberto"] || valorDe(t, res["pag"], "valor") != resumo.Pagar["aberto"] || valorDe(t, res["saldo"], "valor") != resumo.SaldoContas {
		t.Errorf("KPIs financeiros %v %v %v diferem do resumo %+v", res["rec"].Dados, res["pag"].Dados, res["saldo"].Dados, resumo)
	}
	var largo struct{ Receber map[string]any }
	x.admin.do("GET", "/v1/financeiro/resumo?de=2000-01-01&ate=2099-12-31", nil).JSON(&largo)
	if valorDe(t, res["atraso"], "valor") != largo.Receber["vencido"] || valorDe(t, res["atraso"], "valor") != "700.00" {
		t.Errorf("em atraso %v != %v", res["atraso"].Dados, largo.Receber["vencido"])
	}
	if l := res["vencidas"].Dados["itens"].([]any); res["vencidas"].Dados["total"].(float64) != 1 || len(l) != 1 || l[0].(map[string]any)["valor"] != "700.00" {
		t.Errorf("vencidas: %v", res["vencidas"].Dados)
	}
	if res["proximos"].Dados["total"].(float64) != 1 || res["proximos"].Dados["soma"] != "300.00" {
		t.Errorf("próximos a pagar: %v", res["proximos"].Dados)
	}
	var fluxo struct {
		Cartoes struct {
			SaldoAnterior string `json:"saldo_anterior"`
		}
		Dias []map[string]any
	}
	x.admin.do("GET", "/v1/financeiro/fluxo-de-caixa?relatorio=diario&incluir_saldo_anterior=true&loja_id="+x.lojaA+"&de="+hoje.Format("2006-01-02")+"&ate="+hoje.AddDate(0, 0, 14).Format("2006-01-02"), nil).JSON(&fluxo)
	dias := res["fluxo"].Dados["dias"].([]any)
	if len(dias) != 15 || len(fluxo.Dias) != 15 || res["fluxo"].Dados["saldo_inicial"] != fluxo.Cartoes.SaldoAnterior {
		t.Fatalf("fluxo: %d dias, saldo inicial %v (esperava %s)", len(dias), res["fluxo"].Dados["saldo_inicial"], fluxo.Cartoes.SaldoAnterior)
	}
	for i := range dias {
		if dias[i].(map[string]any)["saldo"] != fluxo.Dias[i]["saldo"] {
			t.Errorf("dia %d: saldo %v != %v", i, dias[i], fluxo.Dias[i])
		}
	}
	if len(res["contas"].Dados["itens"].([]any)) == 0 {
		t.Errorf("saldo por conta vazio: %v", res["contas"].Dados)
	}
	// boletos: quatro faixas, todas zeradas (nenhum boleto emitido)
	if bs := res["boletos"].Dados["itens"].([]any); len(bs) != 4 || bs[0].(map[string]any)["valor"] != "0" {
		t.Errorf("boletos: %v", bs)
	}
}

func TestPainelFunilNotasEOutros(t *testing.T) {
	h := setup(t)
	x := montarPainel(t, h, "Painel Funil")
	ctx := context.Background()
	// loja A: a venda 901 veio de um orçamento de 2020-01-05; mais um orçamento aberto vencido e um cancelado
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pedidos SET numero_orcamento = 800, data_orcamento = '2020-01-05' WHERE loja_id = $1 AND numero_venda = 901`, x.lojaA); err != nil {
		t.Fatal(err)
	}
	for i, sit := range []string{"Cancelado", ""} {
		sq := `NULL`
		args := []any{x.lojaA, 801 + i}
		if sit != "" {
			sq = `$3`
			args = append(args, x.v.sitOrc[sit])
		}
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_orcamento,situacao_orcamento_id,data_orcamento,validade,total,total_produtos,token)
 SELECT gen_random_uuid(),tenant_id,id,'orcamento',$2,`+sq+`,'2020-01-05','5 dias',100,100,gen_random_uuid()::text FROM lojas WHERE id=$1`, args...); err != nil {
			t.Fatal(err)
		}
	}
	res := painelDados(t, x.admin, map[string]any{"de": "2020-01-01", "ate": "2020-01-31", "widgets": []any{widget("funil", "funil"), widget("cad", "cadastros"), widget("atalhos", "atalhos"), widget("aniv", "aniversariantes"), widget("notas", "notas_situacao")}})
	f := res["funil"]
	etapas := f.Dados["etapas"].([]any)
	q := func(i int) float64 { return etapas[i].(map[string]any)["quantidade"].(float64) }
	if q(0) != 3 || q(1) != 1 || q(2) != 0 {
		t.Errorf("etapas: %v", etapas)
	}
	if f.Dados["recusados"].(map[string]any)["quantidade"].(float64) != 1 || f.Dados["vencidos"].(map[string]any)["quantidade"].(float64) != 1 {
		t.Errorf("recusados/vencidos: %v", f.Dados)
	}
	if etapas[0].(map[string]any)["valor"] != "21148.22" {
		t.Errorf("valor dos orçamentos: %v", etapas[0])
	}
	// o vendedor (só o próprio): a venda 901 da loja A é dele, os orçamentos soltos não
	res = painelDados(t, x.vendedor, map[string]any{"de": "2020-01-01", "ate": "2020-01-31", "widgets": []any{widget("funil", "funil")}})
	if e := res["funil"].Dados["etapas"].([]any); e[0].(map[string]any)["quantidade"].(float64) != 1 {
		t.Errorf("funil do vendedor: %v", e)
	}
	if c := res["cad"]; c.Status != "" && c.Status != "ok" {
		t.Errorf("cadastros: %+v", c)
	}
}

func TestPainelCacheNaoVazaEntrePermissoes(t *testing.T) {
	h := setup(t)
	x := montarPainel(t, h, "Painel Cache")
	svc := h.app.Painel.ComCache(30 * time.Second)
	corpo := map[string]any{"de": "2026-11-01", "ate": "2026-11-30", "widgets": []any{widget("fat", "kpi_faturamento"), widget("prod", "produtos_top")}}
	painelDados(t, x.admin, corpo)
	n1 := svc.Execucoes()
	painelDados(t, x.admin, corpo)
	if n := svc.Execucoes(); n != n1 {
		t.Errorf("segunda chamada devia vir do cache: %d -> %d", n1, n)
	}
	// outra empresa e outro conjunto de permissões não reaproveitam o cache
	outra, _ := h.empresa("Painel Cache Outra")
	painelDados(t, outra, corpo)
	painelDados(t, x.vendedor, corpo)
	if n := svc.Execucoes(); n != n1+4 {
		t.Errorf("outra empresa e outro perfil recalculam: %d -> %d", n1, n)
	}
	// o vendedor (só o próprio) não recebe o número do administrador, mesmo com o cache quente
	res := painelDados(t, x.vendedor, corpo)
	if valorDe(t, res["fat"], "valor") != "20948.22" {
		t.Errorf("cache vazou o escopo: %v", res["fat"].Dados)
	}
	// o TTL vale: depois de 30 s volta a calcular
	antes := svc.Execucoes()
	svc.AvancarRelogioParaTeste(31 * time.Second)
	painelDados(t, x.admin, corpo)
	if n := svc.Execucoes(); n != antes+2 {
		t.Errorf("após o TTL o administrador recalcula os 2 widgets: %d -> %d", antes, n)
	}
}

// ---------- D-08: MCP ----------

func TestPainelMCPIgualAoHTTP(t *testing.T) {
	h := setup(t)
	x := montarPainel(t, h, "Painel MCP")
	semVinculoFuncionario(t, h, x.admin) // desde o SEG-20 a chave vale pelo funcionário do criador; o SEG-17 trata o criador sem vínculo
	s := h.sessaoMCPNome(t, x.admin, "Agente painel", "mcp:read")
	ctx := context.Background()
	tools, err := s.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	achou := 0
	for _, tl := range tools.Tools {
		if tl.Name == "listar_widgets_painel" || tl.Name == "consultar_painel" {
			achou++
			if tl.Annotations == nil || !tl.Annotations.ReadOnlyHint {
				t.Errorf("%s devia ser somente leitura", tl.Name)
			}
		}
	}
	if achou != 2 {
		t.Fatalf("tools do painel: %d", achou)
	}
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_widgets_painel", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), "kpi_faturamento") {
		t.Fatalf("listar_widgets_painel: %v %s", err, textoMCP(res))
	}
	res, err = s.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_painel", Arguments: map[string]any{
		"de": "2026-11-01", "ate": "2026-11-30",
		"widgets": []map[string]any{{"tipo": "kpi_faturamento"}, {"tipo": "kpi_lucro"}, {"tipo": "kpi_capital_giro"}, {"tipo": "kpi_faturamento"}}}})
	if err != nil || res.IsError {
		t.Fatalf("consultar_painel: %v %s", err, textoMCP(res))
	}
	var out struct {
		Resultados map[string]painelRes `json:"resultados"`
	}
	if err := json.Unmarshal([]byte(textoMCP(res)), &out); err != nil {
		t.Fatalf("saída: %v %s", err, textoMCP(res))
	}
	// SEG-17: widgets de vendas pela chave mcp:read voltam «proibido» (nunca 0 com ok); os demais seguem iguais ao HTTP.
	if out.Resultados["kpi_faturamento"].Status != "proibido" || out.Resultados["kpi_faturamento_2"].Status != "proibido" {
		t.Errorf("faturamento pela chave de leitura devia ser proibido: %v", out.Resultados)
	}
	res, err = s.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_painel", Arguments: map[string]any{
		"de": "2026-11-01", "ate": "2026-11-30", "widgets": []map[string]any{{"tipo": "kpi_receber"}}}})
	if err != nil || res.IsError {
		t.Fatalf("consultar_painel kpi_receber: %v %s", err, textoMCP(res))
	}
	if err := json.Unmarshal([]byte(textoMCP(res)), &out); err != nil {
		t.Fatalf("saída: %v", err)
	}
	http := painelDados(t, x.admin, map[string]any{"de": "2026-11-01", "ate": "2026-11-30", "widgets": []any{widget("kpi_receber", "kpi_receber")}})
	if valorDe(t, out.Resultados["kpi_receber"], "valor") != valorDe(t, http["kpi_receber"], "valor") {
		t.Errorf("MCP difere do HTTP em widget fora de vendas: %v / %v", out.Resultados, http)
	}
	// a chave de leitura não tem custo: o lucro vem proibido
	for _, tipo := range []string{"kpi_lucro", "kpi_capital_giro"} {
		if out.Resultados[tipo].Status != "proibido" {
			t.Errorf("%s pela chave sem custo: %+v", tipo, out.Resultados[tipo])
		}
	}
	// opção inválida vira erro de ferramenta
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_painel", Arguments: map[string]any{"widgets": []map[string]any{{"tipo": "produtos_top", "opcoes": map[string]string{"topo": "7"}}}}})
	if !res.IsError {
		t.Errorf("opção inválida devia falhar: %s", textoMCP(res))
	}
}

var _ = uuid.Nil

// Sem cache por padrão: o que foi gravado depois da primeira leitura aparece na leitura seguinte, na hora.
func TestPainelVeDadoRecemGravado(t *testing.T) {
	h := setup(t)
	x := montarPainel(t, h, "Painel Fresco")
	corpo := map[string]any{"de": "2026-11-01", "ate": "2026-11-30", "widgets": []any{widget("fat", "kpi_faturamento"), widget("qtd", "kpi_vendas")}}
	res := painelDados(t, x.admin, corpo)
	if valorDe(t, res["qtd"], "valor") != "2" {
		t.Fatalf("antes: %v", res["qtd"].Dados)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,token)
 SELECT gen_random_uuid(),tenant_id,id,'venda',950,$2,'2026-11-09',100,100,gen_random_uuid()::text FROM lojas WHERE id=$1`, x.lojaA, x.v.sitVen["Concretizada"]); err != nil {
		t.Fatal(err)
	}
	res = painelDados(t, x.admin, corpo)
	if valorDe(t, res["qtd"], "valor") != "3" || valorDe(t, res["fat"], "valor") != "41996.44" {
		t.Errorf("venda nova não apareceu: %v %v", res["qtd"].Dados, res["fat"].Dados)
	}
}

func TestPainelTetoDePeriodo(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Painel Teto")
	expect(t, a.do("POST", "/v1/painel/dados", map[string]any{"de": "0001-01-01", "ate": "9999-12-31", "widgets": []any{widget("t", "vendas_tempo", "agrupar", "dia")}}), 422)
	expect(t, a.do("POST", "/v1/painel/dados", map[string]any{"widgets": []any{widget("t", "vendas_tempo", "de", "0001-01-01", "ate", "9999-12-31", "agrupar", "dia")}}), 422)
	expect(t, a.do("POST", "/v1/painel/layouts", map[string]any{"nome": "Longo", "itens": []any{map[string]any{"uid": "a", "tipo": "vendas_tempo", "tamanho": "M", "opcoes": map[string]string{"de": "0001-01-01", "ate": "9999-12-31"}}}}), 422)
	expect(t, a.do("POST", "/v1/painel/dados", map[string]any{"de": "2022-01-01", "ate": "2026-12-31", "widgets": []any{widget("t", "vendas_tempo", "agrupar", "dia")}}), 200)
}

func TestPainelEstoqueRespeitaAsLojasEscolhidas(t *testing.T) {
	h := setup(t)
	x := montarPainel(t, h, "Painel Estoque")
	r := x.admin.do("POST", "/v1/lojas", map[string]any{"nome": "Filial C", "cnpj": "11444777000161"})
	expect(t, r, 201)
	lojaC := r.M()["id"].(string)
	ctx := context.Background()
	for loja, atual := range map[string]int{x.lojaA: 1, x.lojaB: 50, lojaC: 1} {
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO item_lojas(tenant_id, item_id, loja_id, minimo, atual) SELECT tenant_id, $1, $2, 5, $3 FROM lojas WHERE id = $2
			ON CONFLICT (item_id, loja_id) DO UPDATE SET minimo = 5, atual = $3`, x.v.arroz, loja, atual); err != nil {
			t.Fatal(err)
		}
	}
	tem := func(lojas []string) bool {
		res := painelDados(t, x.admin, map[string]any{"lojas": lojas, "widgets": []any{widget("e", "estoque_alerta", "topo", "10")}})
		if res["e"].Status != "ok" {
			t.Fatalf("estoque: %+v", res["e"])
		}
		for _, it := range res["e"].Dados["itens"].([]any) {
			if it.(map[string]any)["titulo"] == "Arroz 5 kg" {
				return true
			}
		}
		return false
	}
	// A+C somam 2 (mínimo 10): alerta; B sozinha tem 50: nada; A+B somam 51: nada; todas somam 52: nada
	if !tem([]string{x.lojaA, lojaC}) {
		t.Error("com as lojas A e C escolhidas o arroz devia estar em alerta")
	}
	if tem([]string{x.lojaB}) || tem([]string{x.lojaA, x.lojaB}) || tem(nil) {
		t.Error("o arroz não devia estar em alerta fora de A+C")
	}
}

func TestPainelSaldoDasContasExigeAPermissaoDoResumo(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Painel Saldo")
	so := usuarioComLojas(t, h, x.admin, "Painel So Receber", []string{"financeiro.receber.ver"}, []string{x.lojaA})
	ambos := usuarioComLojas(t, h, x.admin, "Painel Receber Pagar", []string{"financeiro.receber.ver", "financeiro.pagar.ver"}, []string{x.lojaA})
	aux := usuarioComLojas(t, h, x.admin, "Painel Aux", []string{"financeiro.receber.ver", "financeiro.auxiliares.ver"}, []string{x.lojaA})
	ws := []any{widget("k", "kpi_saldo_contas"), widget("c", "saldo_conta"), widget("r", "kpi_receber")}
	res := painelDados(t, so, map[string]any{"widgets": ws})
	if res["k"].Status != "proibido" || res["c"].Status != "proibido" || res["r"].Status != "ok" {
		t.Errorf("só receber: %s %s %s", res["k"].Status, res["c"].Status, res["r"].Status)
	}
	for nome, c := range map[string]*client{"receber e pagar": ambos, "auxiliares": aux} {
		res = painelDados(t, c, map[string]any{"widgets": ws})
		if res["k"].Status != "ok" || res["c"].Status != "ok" {
			t.Errorf("%s: %s %s", nome, res["k"].Status, res["c"].Status)
		}
	}
	var cat struct {
		Widgets []struct {
			Tipo     string `json:"tipo"`
			Liberado bool   `json:"liberado"`
		} `json:"widgets"`
	}
	so.do("GET", "/v1/painel/catalogo", nil).JSON(&cat)
	for _, w := range cat.Widgets {
		if (w.Tipo == "kpi_saldo_contas" || w.Tipo == "saldo_conta") && w.Liberado {
			t.Errorf("%s devia estar bloqueado para quem só vê contas a receber", w.Tipo)
		}
	}
}

func TestPainelPadraoConcorrenteNaoDa500(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Painel Concorrente")
	var ids []string
	for _, n := range []string{"Um", "Dois"} {
		r := a.do("POST", "/v1/painel/layouts", map[string]any{"nome": n, "itens": []any{}})
		expect(t, r, 201)
		ids = append(ids, r.M()["id"].(string))
	}
	var wg sync.WaitGroup
	status := make([]int, 16)
	for i := range status {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			switch i % 3 {
			case 0, 1:
				status[i] = a.do("POST", "/v1/painel/layouts/"+ids[i%2]+"/padrao", nil).Status
			default:
				status[i] = a.do("PUT", "/v1/painel/layouts/"+ids[i%2], map[string]any{"nome": fmt.Sprintf("Nome %d", i), "itens": []any{}}).Status
			}
		}(i)
	}
	wg.Wait()
	for i, s := range status {
		if s != 200 {
			t.Errorf("chamada %d: %d", i, s)
		}
	}
	var lista struct{ Items []map[string]any }
	a.do("GET", "/v1/painel/layouts", nil).JSON(&lista)
	padroes := 0
	for _, l := range lista.Items {
		if l["padrao"] == true {
			padroes++
		}
	}
	if padroes != 1 {
		t.Errorf("devia haver exatamente um padrão, há %d", padroes)
	}
}

// SEG-17: sem vendas.comissoes.todos, a chave de leitura de quem não está ligado a um funcionário roda os widgets de
// vendas como «próprio»: volta «proibido», sem números nem erro 500.
func TestPainelMCPChaveLeituraSemVinculoProibido(t *testing.T) {
	h := setup(t)
	x := montarPainel(t, h, "Painel MCP sem vinculo")
	semVinculoFuncionario(t, h, x.admin) // o cadastro liga o admin a um funcionário; sem isso a chave veria as vendas dele (SEG-20)
	s := h.sessaoMCPNome(t, x.admin, "Agente painel", "mcp:read")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "consultar_painel", Arguments: map[string]any{
		"de": "2026-11-01", "ate": "2026-11-30", "widgets": []map[string]any{{"tipo": "kpi_faturamento"}}}})
	if err != nil || res.IsError {
		t.Fatalf("consultar_painel: %v %s", err, textoMCP(res))
	}
	var out struct {
		Resultados map[string]painelRes `json:"resultados"`
	}
	if err := json.Unmarshal([]byte(textoMCP(res)), &out); err != nil {
		t.Fatalf("saída: %v %s", err, textoMCP(res))
	}
	if r := out.Resultados["kpi_faturamento"]; r.Status == "ok" || len(r.Dados) != 0 || !strings.Contains(r.Mensagem, "criador da chave não está vinculado a um funcionário") {
		t.Errorf("chave sem vínculo devia receber proibido, sem números: %+v", r)
	}
}

// ROB-35: os aniversariantes vêm na ordem do próximo aniversário (com a virada do ano), depois o nome; o total conta todos,
// não só os 10 que voltam.
func TestPainelAniversariantesOrdemETotal(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Painel Aniversariantes")
	h.app.Painel.DefinirHoje(func() time.Time { return time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC) })
	for _, p := range []struct{ nome, nasc string }{
		{"Lia Tres", "1990-01-03"}, {"Kai Tres", "1990-01-03"}, {"Joao Dois", "1990-01-02"}, {"Iara Dois", "1990-01-02"},
		{"Hugo Ano Novo", "1991-01-01"}, {"Gil Reveillon", "1990-12-31"}, {"Fabio Trinta", "1990-12-30"}, {"Eva Trinta", "1990-12-30"},
		{"Davi Vinte e Nove", "1990-12-29"}, {"Caio Vinte e Nove", "1990-12-29"}, {"Bruna Hoje", "1990-12-28"}, {"Alice Hoje", "1985-12-28"},
		{"Mauro Ontem", "1990-12-27"}, // fora da janela de 7 dias
	} {
		expect(t, x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": p.nome, "data_nascimento": p.nasc}), 201)
	}
	res := painelDados(t, x.admin, map[string]any{"widgets": []any{widget("aniv", "aniversariantes")}})["aniv"]
	if res.Dados["total"] != float64(12) {
		t.Fatalf("total: %v", res.Dados["total"])
	}
	itens := res.Dados["itens"].([]any)
	var nomes []string
	for _, it := range itens {
		nomes = append(nomes, it.(map[string]any)["titulo"].(string))
	}
	esperado := []string{"Alice Hoje", "Bruna Hoje", "Caio Vinte e Nove", "Davi Vinte e Nove", "Eva Trinta", "Fabio Trinta", "Gil Reveillon", "Hugo Ano Novo", "Iara Dois", "Joao Dois"}
	if strings.Join(nomes, "|") != strings.Join(esperado, "|") {
		t.Fatalf("ordem: %v", nomes)
	}
	if a, n := itens[0].(map[string]any), itens[7].(map[string]any); a["data"] != "2026-12-28" || a["subtitulo"] != "Faz 41 anos" || n["data"] != "2027-01-01" || n["subtitulo"] != "Faz 36 anos" {
		t.Fatalf("datas e idades: %v / %v", a, n)
	}
}

// Um tipo de widget que não existe mais (painel salvo antes de o widget sair do catálogo) responde «erro» só naquele quadro.
// Os outros são calculados em paralelo: sem a trava no mapa do resultado, o processo da API morria («concurrent map writes»).
func TestPainelWidgetExtintoNaoDerrubaOsOutros(t *testing.T) {
	h := setup(t)
	adm, _ := h.empresa("Painel Widget Extinto")
	var ws []any
	for i := range 20 {
		ws = append(ws, widget(fmt.Sprintf("ok%d", i), "atalhos"), widget(fmt.Sprintf("fora%d", i), "widget_extinto"))
	}
	for range 200 {
		res := painelDados(t, adm, map[string]any{"widgets": ws})
		if len(res) != len(ws) {
			t.Fatalf("resultados: %d, esperava %d", len(res), len(ws))
		}
		for i := range 20 {
			if r := res[fmt.Sprintf("ok%d", i)]; r.Status != "ok" {
				t.Fatalf("widget existente: %s %s", r.Status, r.Mensagem)
			}
			if r := res[fmt.Sprintf("fora%d", i)]; r.Status != "erro" || r.Mensagem != "Este widget não existe mais." {
				t.Fatalf("widget extinto: %s %s", r.Status, r.Mensagem)
			}
		}
	}
}

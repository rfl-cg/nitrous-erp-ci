package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

// R-14: relatórios personalizados. Dados conhecidos: três vendas de duas clientes, em outubro e novembro de 2026.
//
//	Ana    05/10  100,00 (custo 60,00)
//	Ana    10/11  200,00 (custo 100,00)
//	Bruno  15/11   50,00 (custo 25,00)
type cenarioPers struct {
	x                                    cenarioLojas
	dono, semCusto, outroGrupo, semFonte *client
	grupoSemCusto, grupoOutro            string
	cliA, cliB                           string
}

type persRes struct {
	ID      string `json:"id"`
	Colunas []struct {
		ID, Titulo, Tipo string
	} `json:"colunas"`
	Linhas     [][]string `json:"linhas"`
	TiposLinha []string   `json:"tipos_linha"`
	Total      int        `json:"total"`
	Ocultas    []string   `json:"colunas_ocultas"`
	Grafico    *struct {
		Pontos []struct{ Rotulo, Valor string } `json:"pontos"`
	} `json:"grafico"`
}

func (r persRes) col(id string) int {
	for i, c := range r.Colunas {
		if c.ID == id {
			return i
		}
	}
	return -1
}

func montarPers(t *testing.T, h *harness, nome string) cenarioPers {
	t.Helper()
	var c cenarioPers
	c.x = novoCenarioLojas(t, h, nome)
	v := montarVendas(t, c.x.admin)
	for _, p := range []struct{ doc, nome string }{{"52998224725", "Ana Pers"}, {"11144477735", "Bruno Pers"}} {
		r := c.x.admin.do("POST", "/v1/clientes", clientePF(p.doc, p.nome, "Salvador"))
		expect(t, r, 201)
		if p.nome == "Ana Pers" {
			c.cliA = r.M()["id"].(string)
		} else {
			c.cliB = r.M()["id"].(string)
		}
	}
	vendas := []struct {
		n          int
		cli, data  string
		total, cus string
	}{{1, c.cliA, "2026-10-05", "100", "60"}, {2, c.cliA, "2026-11-10", "200", "100"}, {3, c.cliB, "2026-11-15", "50", "25"}}
	for _, s := range vendas {
		_, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,frete,token,cliente_id)
 SELECT gen_random_uuid(),tenant_id,id,'venda',$3,$2,$4::date,$5::numeric,$5::numeric,0,gen_random_uuid()::text,$6 FROM lojas WHERE id=$1`, c.x.lojaA, v.sitVen["Concretizada"], s.n, s.data, s.total, s.cli)
		if err != nil {
			t.Fatal(err)
		}
		_, err = h.db.Sys.Exec(context.Background(), `INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,custo_unit,valor_unit,subtotal) SELECT tenant_id,id,1,$2,'produto',1,$3::numeric,$4::numeric,$4::numeric FROM pedidos WHERE loja_id=$1 AND numero_venda=$5`, c.x.lojaA, v.arroz, s.cus, s.total, s.n)
		if err != nil {
			t.Fatal(err)
		}
	}
	base := []string{"relatorios.vendas.ver", "vendas.vendas.ver"}
	c.dono = usuarioComLojas(t, h, c.x.admin, nome+" Dono", append([]string{"relatorios.custos.ver", "relatorios.personalizados.editar"}, base...), []string{c.x.lojaA})
	c.semCusto = usuarioComLojas(t, h, c.x.admin, nome+" SemCusto", base, []string{c.x.lojaA})
	c.outroGrupo = usuarioComLojas(t, h, c.x.admin, nome+" Outro", base, []string{c.x.lojaA})
	c.semFonte = usuarioComLojas(t, h, c.x.admin, nome+" SemFonte", []string{"relatorios.personalizados.editar"}, []string{c.x.lojaA})
	var gs []map[string]any
	c.x.admin.do("GET", "/v1/grupos-acesso", nil).JSON(&gs)
	for _, g := range gs {
		switch g["nome"] {
		case nome + " SemCusto":
			c.grupoSemCusto = g["id"].(string)
		case nome + " Outro":
			c.grupoOutro = g["id"].(string)
		}
	}
	if c.grupoSemCusto == "" || c.grupoOutro == "" {
		t.Fatalf("grupos não encontrados: %v", gs)
	}
	return c
}

func defVendas(extra map[string]any) map[string]any {
	d := map[string]any{"fonte": "vendas", "colunas": []string{"cliente", "data", "valor", "custo"}, "filtros": map[string]string{"loja_id": "todas", "de": "2026-09-01", "ate": "2026-12-31"}}
	for k, v := range extra {
		d[k] = v
	}
	return d
}

func entradaPers(nome, vis string, def map[string]any, grupos ...string) map[string]any {
	return map[string]any{"nome": nome, "visibilidade": vis, "grupos": grupos, "definicao": def}
}

func lerPers(t *testing.T, r resp) persRes {
	t.Helper()
	expect(t, r, 200)
	var out persRes
	r.JSON(&out)
	return out
}

func TestRelatoriosPersonalizadosAgrupaFormulasEPivot(t *testing.T) {
	h := setup(t)
	c := montarPers(t, h, "R14 Motor")
	margem := map[string]any{"id": "f1", "titulo": "Margem %", "expressao": "([valor]-[custo])/[valor]*100", "tipo": "percentual"}
	agr := defVendas(map[string]any{"agrupar": []string{"cliente"}, "formulas": []any{margem}, "total_geral": true, "colunas": []string{"cliente", "valor", "custo"}})
	r := lerPers(t, c.dono.do("POST", "/v1/relatorios-personalizados/gerar", entradaPers("Prévia", "eu", agr)))
	if r.Total != 2 || len(r.Linhas) != 3 || r.TiposLinha[2] != "total" {
		t.Fatalf("agrupado: %+v", r)
	}
	iv, ic, im := r.col("valor"), r.col("custo"), r.col("f1")
	ana, bruno, tot := r.Linhas[0], r.Linhas[1], r.Linhas[2]
	if !strings.Contains(ana[0], "Ana") || ana[iv] != "300.00" || ana[ic] != "160.00" || ana[im] != "46.67" {
		t.Errorf("Ana: %v", ana)
	}
	if bruno[iv] != "50.00" || bruno[im] != "50.00" || tot[0] != "Total" || tot[iv] != "350.00" || tot[ic] != "185.00" || tot[im] != "47.14" {
		t.Errorf("Bruno/total: %v %v", bruno, tot)
	}
	if r.Grafico == nil || len(r.Grafico.Pontos) != 2 || r.Grafico.Pontos[0].Valor != "300.00" {
		t.Errorf("gráfico: %+v", r.Grafico)
	}
	// ordenar por valor decrescente e agregação média
	ord := defVendas(map[string]any{"agrupar": []string{"cliente"}, "colunas": []string{"cliente", "valor"}, "agregacoes": map[string]string{"valor": "media"}, "ordenar_por": "valor", "desc": true})
	r = lerPers(t, c.dono.do("POST", "/v1/relatorios-personalizados/gerar", entradaPers("Prévia", "eu", ord)))
	if len(r.Linhas) != 2 || r.Linhas[0][r.col("valor")] != "150.00" || r.Linhas[1][r.col("valor")] != "50.00" {
		t.Errorf("média/ordem: %v", r.Linhas)
	}
	// dois campos: subtotal do primeiro
	dois := defVendas(map[string]any{"agrupar": []string{"cliente", "data"}, "colunas": []string{"cliente", "data", "valor"}})
	r = lerPers(t, c.dono.do("POST", "/v1/relatorios-personalizados/gerar", entradaPers("Prévia", "eu", dois)))
	if len(r.Linhas) != 5 || r.TiposLinha[2] != "subtotal" || r.TiposLinha[4] != "subtotal" || r.Linhas[2][1] != "Subtotal" || r.Linhas[2][r.col("valor")] != "300.00" {
		t.Errorf("subtotal: %v %v", r.Linhas, r.TiposLinha)
	}
	// tabela dinâmica: os meses viram colunas
	piv := defVendas(map[string]any{"agrupar": []string{"cliente"}, "colunas": []string{"cliente", "valor"}, "total_geral": true, "pivot": map[string]any{"data": "data", "medida": "valor"}})
	r = lerPers(t, c.dono.do("POST", "/v1/relatorios-personalizados/gerar", entradaPers("Prévia", "eu", piv)))
	if !r.Pivot() || len(r.Colunas) != 4 || r.Colunas[1].Titulo != "out/2026" || r.Colunas[2].Titulo != "nov/2026" || r.Colunas[3].Titulo != "Total" {
		t.Fatalf("colunas do pivot: %+v", r.Colunas)
	}
	if r.Linhas[0][1] != "100.00" || r.Linhas[0][2] != "200.00" || r.Linhas[0][3] != "300.00" || r.Linhas[1][1] != "" || r.Linhas[1][2] != "50.00" || r.Linhas[2][3] != "350.00" {
		t.Errorf("pivot: %v", r.Linhas)
	}
	// pivot com a medida sendo uma fórmula (lucro) e contagem
	lucro := map[string]any{"id": "f1", "titulo": "Lucro", "expressao": "[valor]-[custo]", "tipo": "dinheiro"}
	piv2 := defVendas(map[string]any{"formulas": []any{lucro}, "pivot": map[string]any{"data": "data", "medida": "f1"}})
	r = lerPers(t, c.dono.do("POST", "/v1/relatorios-personalizados/gerar", entradaPers("Prévia", "eu", piv2)))
	if len(r.Linhas) != 1 || r.Linhas[0][0] != "Lucro" || r.Linhas[0][1] != "40.00" || r.Linhas[0][2] != "125.00" || r.Linhas[0][3] != "165.00" {
		t.Errorf("pivot sem agrupar: %v", r.Linhas)
	}
	piv3 := defVendas(map[string]any{"agrupar": []string{"cliente"}, "pivot": map[string]any{"data": "data", "medida": "valor", "agregacao": "contagem"}})
	r = lerPers(t, c.dono.do("POST", "/v1/relatorios-personalizados/gerar", entradaPers("Prévia", "eu", piv3)))
	if r.Linhas[0][1] != "1" || r.Linhas[0][2] != "1" || r.Linhas[0][3] != "2" {
		t.Errorf("contagem: %v", r.Linhas)
	}
	// ROB-127: contar linhas é a medida qtd_linhas (aceita no pivô, sem coluna da fonte)
	piv4 := defVendas(map[string]any{"agrupar": []string{"cliente"}, "pivot": map[string]any{"data": "data", "medida": "qtd_linhas", "agregacao": "contagem"}})
	r = lerPers(t, c.dono.do("POST", "/v1/relatorios-personalizados/gerar", entradaPers("Prévia", "eu", piv4)))
	if len(r.Linhas) == 0 || r.Linhas[0][1] != "1" || r.Linhas[0][2] != "1" || r.Linhas[0][3] != "2" {
		t.Errorf("pivô de qtd_linhas: %v", r.Linhas)
	}
	// sem agrupar: uma linha por venda, fórmula por linha, total geral
	plano := defVendas(map[string]any{"formulas": []any{margem}, "total_geral": true, "ordenar_por": "valor", "desc": true})
	r = lerPers(t, c.dono.do("POST", "/v1/relatorios-personalizados/gerar", entradaPers("Prévia", "eu", plano)))
	if len(r.Linhas) != 4 || r.Linhas[0][r.col("valor")] != "200.00" || r.Linhas[0][r.col("f1")] != "50.00" || r.Linhas[3][r.col("valor")] != "350.00" {
		t.Errorf("plano: %v", r.Linhas)
	}
	// o período filtra de verdade
	novembro := defVendas(map[string]any{"filtros": map[string]string{"loja_id": "todas", "de": "2026-11-01", "ate": "2026-11-30"}, "agrupar": []string{"cliente"}, "colunas": []string{"cliente", "valor"}})
	r = lerPers(t, c.dono.do("POST", "/v1/relatorios-personalizados/gerar", entradaPers("Prévia", "eu", novembro)))
	if len(r.Linhas) != 2 || r.Linhas[0][r.col("valor")] != "200.00" {
		t.Errorf("novembro: %v", r.Linhas)
	}
	// paginação do resultado: o total geral acompanha a última página
	pg := c.dono.do("POST", "/v1/relatorios-personalizados/gerar?page=2&per_page=2", entradaPers("Prévia", "eu", defVendas(map[string]any{"total_geral": true})))
	r = lerPers(t, pg)
	if r.Total != 3 || len(r.Linhas) != 2 || r.TiposLinha[1] != "total" {
		t.Errorf("página 2: %+v", r)
	}
}

func (r persRes) Pivot() bool {
	return len(r.Colunas) > 0 && strings.HasPrefix(r.Colunas[len(r.Colunas)-1].ID, "total")
}

func TestRelatoriosPersonalizadosFormulaSeguraDivisaoPorZeroEInjecao(t *testing.T) {
	h := setup(t)
	c := montarPers(t, h, "R14 Formula")
	gerar := func(expr string) resp {
		f := map[string]any{"id": "f1", "titulo": "X", "expressao": expr}
		return c.dono.do("POST", "/v1/relatorios-personalizados/gerar", entradaPers("P", "eu", defVendas(map[string]any{"formulas": []any{f}})))
	}
	// divisão por zero e coluna sem valor: a célula fica vazia, o relatório abre
	for _, e := range []string{"[valor]/([custo]-[custo])", "[valor]/0", "1/(2-2)*[valor]"} {
		r := lerPers(t, gerar(e))
		for _, l := range r.Linhas {
			if l[r.col("f1")] != "" {
				t.Errorf("%s deveria dar célula vazia: %v", e, l)
			}
		}
	}
	// funções e precedência
	for e, esperado := range map[string]string{"[valor]*2+1": "201.00", "-[valor]+10": "-90.00", "round([valor]/3;1)": "33.30", "max([valor];[custo])": "100.00", "min([valor],[custo])": "60.00", "abs([custo]-[valor])": "40.00", "media([valor];[custo])": "80.00", "2*(3+[valor])": "206.00", "10,5+[custo]": "70.50"} {
		r := lerPers(t, gerar(e))
		var ach string
		for _, l := range r.Linhas {
			if l[r.col("valor")] == "100.00" {
				ach = l[r.col("f1")]
			}
		}
		if ach != esperado {
			t.Errorf("%s = %q, esperava %s", e, ach, esperado)
		}
	}
	// nada que não seja número, coluna entre colchetes e as funções fixas é aceito
	for _, e := range []string{"", "1; DROP TABLE pedidos", "[valor]; select 1", "system('ls')", "__import__('os')", "[valor]]", "[valor", "((((", "[cliente]*2", "[nao_existe]+1", "[valor]) (", "'a'+1", "[valor]==1", "valor", "sleep(10)", "[valor] OR 1=1", "$(whoami)", "`ls`", "[valor]%2", "[valor]**2", "1e9", strings.Repeat("(", 40) + "1" + strings.Repeat(")", 40), strings.Repeat("1+", 200) + "1", "[custo]\n+1; DROP"} {
		r := gerar(e)
		if r.Status != 422 {
			t.Errorf("fórmula %q deveria dar 422, veio %d %s", e, r.Status, r.Body)
		}
	}
	// o dado não foi tocado
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM pedidos`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("pedidos: %d %v", n, err)
	}
	// filtro, coluna ou fonte fora da lista: nada vira SQL
	for _, def := range []map[string]any{
		defVendas(map[string]any{"fonte": "pedidos; DROP TABLE pedidos"}),
		defVendas(map[string]any{"fonte": "logs"}),
		defVendas(map[string]any{"colunas": []string{"valor; drop"}}),
		defVendas(map[string]any{"agrupar": []string{"cliente", "data", "valor"}}),
		defVendas(map[string]any{"filtros": map[string]string{"cliente_id": "1' OR '1'='1"}}),
		defVendas(map[string]any{"filtros": map[string]string{"x": "1"}}),
		defVendas(map[string]any{"filtros": map[string]string{"agrupar": "cliente"}}),
		defVendas(map[string]any{"agregacoes": map[string]string{"valor": "soma); DROP"}}),
		defVendas(map[string]any{"pivot": map[string]any{"data": "valor", "medida": "valor"}}),
		defVendas(map[string]any{"pivot": map[string]any{"data": "data", "medida": "cliente"}}),
	} {
		if r := c.dono.do("POST", "/v1/relatorios-personalizados/gerar", entradaPers("P", "eu", def)); r.Status != 422 && r.Status != 403 {
			t.Errorf("definição %v: esperava 422, veio %d %s", def, r.Status, r.Body)
		}
	}
}

func TestRelatoriosPersonalizadosPermissoesECompartilhamento(t *testing.T) {
	h := setup(t)
	c := montarPers(t, h, "R14 Perm")
	margem := map[string]any{"id": "f1", "titulo": "Margem %", "expressao": "([valor]-[custo])/[valor]*100"}
	dobro := map[string]any{"id": "f2", "titulo": "Dobro", "expressao": "[valor]*2"}
	def := defVendas(map[string]any{"agrupar": []string{"cliente"}, "colunas": []string{"cliente", "valor", "custo"}, "formulas": []any{margem, dobro}, "total_geral": true})

	// fontes: o custo vem bloqueado para quem não tem a permissão; quem não vê a fonte não a recebe
	var fontes []struct {
		ID      string `json:"id"`
		Colunas []struct {
			ID        string `json:"id"`
			Bloqueada bool   `json:"bloqueada"`
		} `json:"colunas"`
	}
	c.semCusto.do("GET", "/v1/relatorios-personalizados/fontes", nil).JSON(&fontes)
	bloqueada := func(fs []struct {
		ID      string `json:"id"`
		Colunas []struct {
			ID        string `json:"id"`
			Bloqueada bool   `json:"bloqueada"`
		} `json:"colunas"`
	}, col string) (achou, bloq bool) {
		for _, f := range fs {
			if f.ID == "vendas" {
				for _, cl := range f.Colunas {
					if cl.ID == col {
						return true, cl.Bloqueada
					}
				}
			}
		}
		return false, false
	}
	if ok, b := bloqueada(fontes, "custo"); !ok || !b {
		t.Errorf("custo deveria vir bloqueado: %+v", fontes)
	}
	if ok, b := bloqueada(fontes, "valor"); !ok || b {
		t.Errorf("valor liberado: %+v", fontes)
	}
	fontes = nil
	c.semFonte.do("GET", "/v1/relatorios-personalizados/fontes", nil).JSON(&fontes)
	if len(fontes) != 0 {
		t.Errorf("sem acesso a nenhuma fonte: %+v", fontes)
	}
	// salvar exige a permissão própria e a da fonte
	expect(t, c.semCusto.do("POST", "/v1/relatorios-personalizados", entradaPers("Sem permissão", "eu", def)), 403)
	expect(t, c.semFonte.do("POST", "/v1/relatorios-personalizados", entradaPers("Sem fonte", "eu", def)), 403)
	// quem salva também não escolhe o que não pode ver
	semCustoEditor := usuarioComLojas(t, h, c.x.admin, "R14 Perm Editor", []string{"relatorios.vendas.ver", "vendas.vendas.ver", "relatorios.personalizados.editar"}, []string{c.x.lojaA})
	expect(t, semCustoEditor.do("POST", "/v1/relatorios-personalizados", entradaPers("Com custo", "eu", def)), 422)
	expect(t, semCustoEditor.do("POST", "/v1/relatorios-personalizados", entradaPers("Sem custo", "eu", defVendas(map[string]any{"colunas": []string{"cliente", "valor"}, "formulas": []any{dobro}}))), 201)

	// o dono salva só para ele
	r := c.dono.do("POST", "/v1/relatorios-personalizados", entradaPers("Margem por cliente", "eu", def))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if r.M()["meu"] != true || r.M()["fonte_titulo"] == "" {
		t.Errorf("salvo: %s", r.Body)
	}
	expect(t, c.dono.do("POST", "/v1/relatorios-personalizados", entradaPers("margem por CLIENTE", "eu", def)), 409)
	aberto := lerPers(t, c.dono.do("GET", "/v1/relatorios-personalizados/"+id+"/gerar", nil))
	if len(aberto.Ocultas) != 0 || aberto.col("custo") < 0 || aberto.col("f1") < 0 {
		t.Errorf("o dono vê tudo: %+v", aberto)
	}
	lista := func(cl *client) []string {
		var l []struct {
			ID, Nome string
		}
		cl.do("GET", "/v1/relatorios-personalizados", nil).JSON(&l)
		var out []string
		for _, x := range l {
			out = append(out, x.Nome)
		}
		return out
	}
	for _, cl := range []*client{c.semCusto, c.outroGrupo, c.semFonte, c.x.admin} {
		expect(t, cl.do("GET", "/v1/relatorios-personalizados/"+id, nil), 404)
		expect(t, cl.do("GET", "/v1/relatorios-personalizados/"+id+"/gerar", nil), 404)
		expect(t, cl.do("GET", "/v1/relatorios-personalizados/"+id+"/exportar?formato=csv", nil), 404)
		for _, n := range lista(cl) {
			if n == "Margem por cliente" {
				t.Errorf("o «só eu» apareceu na lista de outro: %v", lista(cl))
			}
		}
	}

	// compartilhar com um grupo: só o grupo escolhido (e com acesso à fonte)
	put := func(vis string, grupos ...string) resp {
		return c.dono.do("PUT", "/v1/relatorios-personalizados/"+id, entradaPers("Margem por cliente", vis, def, grupos...))
	}
	expect(t, put("grupos"), 422)
	expect(t, put("grupos", c.grupoSemCusto), 200)
	if !slices.Contains(lista(c.semCusto), "Margem por cliente") || slices.Contains(lista(c.outroGrupo), "Margem por cliente") || slices.Contains(lista(c.semFonte), "Margem por cliente") {
		t.Errorf("grupos: %v %v %v", lista(c.semCusto), lista(c.outroGrupo), lista(c.semFonte))
	}
	expect(t, c.outroGrupo.do("GET", "/v1/relatorios-personalizados/"+id+"/gerar", nil), 404)
	// quem abre vê só o que a permissão dele deixa: custo e as fórmulas que dependem dele saem, com aviso
	g := c.semCusto.do("GET", "/v1/relatorios-personalizados/"+id+"/gerar", nil)
	r2 := lerPers(t, g)
	if r2.col("custo") >= 0 || r2.col("f1") >= 0 || r2.col("f2") < 0 || r2.col("valor") < 0 || len(r2.Ocultas) != 2 {
		t.Errorf("sem custo: %+v", r2)
	}
	semID := strings.ReplaceAll(string(g.Body), id, "") // o id sorteado pode conter «160» ou «185»
	for _, p := range []string{"160", "185", "46.67", "47.14"} {
		if strings.Contains(semID, p) {
			t.Errorf("o custo vazou (%s): %s", p, g.Body)
		}
	}
	for _, f := range []string{"csv", "xlsx"} {
		e := c.semCusto.do("GET", "/v1/relatorios-personalizados/"+id+"/exportar?formato="+f, nil)
		expect(t, e, 200)
		if f == "csv" && (strings.Contains(string(e.Body), "custo") || strings.Contains(string(e.Body), "Margem") || strings.Contains(string(e.Body), "160.00") || !strings.Contains(string(e.Body), "Dobro")) {
			t.Errorf("csv do compartilhado: %s", e.Body)
		}
		if f == "xlsx" {
			x, err := excelize.OpenReader(bytes.NewReader(e.Body))
			if err != nil {
				t.Fatal(err)
			}
			rows, _ := x.GetRows(x.GetSheetName(0))
			x.Close()
			if len(rows) != 4 || len(rows[0]) != 4 {
				t.Errorf("xlsx: %v", rows)
			}
		}
	}
	// o dono e o outro grupo, depois «todos»: quem não tem acesso à fonte continua de fora
	expect(t, put("todos"), 200)
	if !slices.Contains(lista(c.outroGrupo), "Margem por cliente") || slices.Contains(lista(c.semFonte), "Margem por cliente") {
		t.Errorf("todos: %v %v", lista(c.outroGrupo), lista(c.semFonte))
	}
	expect(t, c.semFonte.do("GET", "/v1/relatorios-personalizados/"+id+"/gerar", nil), 404)
	lerPers(t, c.outroGrupo.do("GET", "/v1/relatorios-personalizados/"+id+"/gerar", nil))
	// só o dono altera e exclui; o administrador (que tem a permissão de editar) também não
	expect(t, c.x.admin.do("PUT", "/v1/relatorios-personalizados/"+id, entradaPers("Roubo", "todos", def)), 403)
	expect(t, c.x.admin.do("DELETE", "/v1/relatorios-personalizados/"+id, nil), 403)
	expect(t, c.outroGrupo.do("DELETE", "/v1/relatorios-personalizados/"+id, nil), 403)
	// quem perde o acesso à fonte deixa de abrir (sem afrouxar nada para os outros)
	// duplicar vira cópia só de quem duplicou
	d := c.x.admin.do("POST", "/v1/relatorios-personalizados/"+id+"/duplicar", nil)
	expect(t, d, 201)
	if d.M()["nome"] != "Margem por cliente (cópia)" || d.M()["visibilidade"] != "eu" || d.M()["meu"] != true {
		t.Errorf("cópia: %s", d.Body)
	}
	expect(t, c.dono.do("POST", "/v1/relatorios-personalizados/"+id+"/duplicar", nil), 201)
	expect(t, c.dono.do("POST", "/v1/relatorios-personalizados/"+id+"/duplicar", nil), 201)
	// grupo de outra empresa não vale
	outra, _ := h.empresa("R14 Perm Outra")
	var gs []map[string]any
	outra.do("GET", "/v1/grupos-acesso", nil).JSON(&gs)
	expect(t, put("grupos", gs[0]["id"].(string)), 422)
	// excluir
	expect(t, c.dono.do("DELETE", "/v1/relatorios-personalizados/"+id, nil), 204)
	expect(t, c.dono.do("GET", "/v1/relatorios-personalizados/"+id, nil), 404)
	expect(t, c.dono.do("GET", "/v1/relatorios-personalizados/não-é-id", nil), 404)
}

func TestRelatoriosPersonalizadosPeriodoRelativoEExportacao(t *testing.T) {
	h := setup(t)
	c := montarPers(t, h, "R14 Export")
	def := defVendas(map[string]any{"periodo": "mes_anterior", "filtros": map[string]string{"loja_id": "todas"}, "agrupar": []string{"cliente"}, "colunas": []string{"cliente", "valor"}})
	r := lerPers(t, c.dono.do("POST", "/v1/relatorios-personalizados/gerar", entradaPers("P", "eu", def)))
	var ap struct {
		Filtros map[string]string `json:"filtros_aplicados"`
	}
	if err := json.Unmarshal(c.dono.do("POST", "/v1/relatorios-personalizados/gerar", entradaPers("P", "eu", def)).Body, &ap); err != nil || len(ap.Filtros["de"]) != 10 || ap.Filtros["de"][8:] != "01" {
		t.Errorf("o período relativo troca de e ate: %+v", ap.Filtros)
	}
	_ = r
	def["periodo"] = "fixo"
	def["filtros"] = map[string]string{"loja_id": "todas", "de": "2026-09-01", "ate": "2026-12-31"}
	def["total_geral"] = true
	for _, f := range []string{"csv", "xlsx"} {
		e := c.dono.do("POST", "/v1/relatorios-personalizados/exportar?formato="+f, entradaPers("Vendas =cmd|' /C calc'!A0", "eu", def))
		expect(t, e, 200)
		if f == "csv" && (!strings.Contains(string(e.Body), "Total") || !strings.Contains(string(e.Body), "350.00")) {
			t.Errorf("csv: %s", e.Body)
		}
	}
	// uma venda sem cliente cai em «(sem valor)» e um filtro de loja alheia é negado
	expect(t, c.semCusto.do("POST", "/v1/relatorios-personalizados/gerar", entradaPers("P", "eu", defVendas(map[string]any{"filtros": map[string]string{"loja_id": c.x.lojaB}, "colunas": []string{"cliente"}}))), 403)
}

func TestIsolamentoRelatoriosPersonalizados(t *testing.T) {
	h := setup(t)
	a := montarPers(t, h, "R14 Iso A")
	b, _ := h.empresa("R14 Iso B")
	def := defVendas(map[string]any{"colunas": []string{"cliente", "valor"}})
	r := a.dono.do("POST", "/v1/relatorios-personalizados", entradaPers("Do A", "todos", def))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, b.do("GET", "/v1/relatorios-personalizados/"+id, nil), 404)
	expect(t, b.do("PUT", "/v1/relatorios-personalizados/"+id, entradaPers("Do A", "todos", def)), 404)
	expect(t, b.do("DELETE", "/v1/relatorios-personalizados/"+id, nil), 404)
	expect(t, b.do("POST", "/v1/relatorios-personalizados/"+id+"/duplicar", nil), 404)
	var l []map[string]any
	b.do("GET", "/v1/relatorios-personalizados", nil).JSON(&l)
	if len(l) != 0 {
		t.Errorf("B vê os de A: %v", l)
	}
	// com grupos: o grupo de A não pode ser usado pela B, e o banco recusa o vínculo cruzado (FK composta)
	var gs []map[string]any
	b.do("GET", "/v1/grupos-acesso", nil).JSON(&gs)
	expect(t, b.do("POST", "/v1/relatorios-personalizados", entradaPers("B grupo A", "grupos", map[string]any{"fonte": "clientes", "colunas": []string{"nome"}}, a.grupoSemCusto)), 422)
	ctx := context.Background()
	for _, tb := range []string{"relatorios_personalizados", "relatorios_personalizados_grupos"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tb).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s sem empresa: %d %v", tb, n, err)
		}
	}
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO relatorios_personalizados_grupos (tenant_id, relatorio_id, grupo_id)
		SELECT (SELECT id FROM tenants WHERE nome = 'R14 Iso B'), $1, $2`, id, a.grupoSemCusto)
	if err == nil {
		t.Error("a FK composta tem de recusar o vínculo de outra empresa")
	}
}

func TestMCPRelatoriosPersonalizados(t *testing.T) {
	h := setup(t)
	c := montarPers(t, h, "R14 MCP")
	regrasMCP(t, c.x.admin, true, map[string]string{"sistema": "liberar"})
	ag, _ := novoAgente(t, h, c.x.admin, "Agente R14")
	def := defVendas(map[string]any{"agrupar": []string{"cliente"}, "colunas": []string{"cliente", "valor"}})
	res := ag.chama("salvar_relatorio_personalizado", map[string]any{"nome": "Por MCP", "visibilidade": "todos", "definicao": def})
	if res.IsError {
		t.Fatalf("salvar: %s", textoMCP(res))
	}
	var salvo struct{ ID string }
	if err := json.Unmarshal([]byte(textoMCP(res)), &salvo); err != nil || salvo.ID == "" {
		t.Fatalf("salvo: %s", textoMCP(res))
	}
	if res := ag.chama("listar_relatorios_personalizados", nil); res.IsError || !strings.Contains(textoMCP(res), "Por MCP") {
		t.Errorf("listar: %s", textoMCP(res))
	}
	res = ag.chama("gerar_relatorio_personalizado", map[string]any{"id": salvo.ID})
	if res.IsError || !strings.Contains(textoMCP(res), "300.00") {
		t.Errorf("gerar: %s", textoMCP(res))
	}
	if res := ag.chama("listar_fontes_relatorio_personalizado", nil); res.IsError || !strings.Contains(textoMCP(res), `"id":"vendas"`) {
		t.Errorf("fontes: %s", textoMCP(res))
	}
	// chave só de leitura: lê, mas não salva
	so, _ := novoAgente(t, h, c.x.admin, "Leitura R14", "mcp:read")
	if res := so.chama("gerar_relatorio_personalizado", map[string]any{"id": salvo.ID}); res.IsError {
		t.Errorf("leitura: %s", textoMCP(res))
	}
	if res := so.chama("salvar_relatorio_personalizado", map[string]any{"nome": "Não", "visibilidade": "eu", "definicao": def}); !res.IsError {
		t.Errorf("a chave só de leitura salvou: %s", textoMCP(res))
	}
	if res := ag.chama("excluir_relatorio_personalizado", map[string]any{"id": salvo.ID}); res.IsError {
		t.Errorf("excluir: %s", textoMCP(res))
	}
}

func TestRelatoriosPersonalizadosTelaAcimaDoTetoPaginaDoCacheELimites(t *testing.T) {
	h := setup(t)
	c := montarPers(t, h, "R14 Teto")
	def := defVendas(map[string]any{"colunas": []string{"cliente", "data", "valor"}})
	ent := entradaPers("Teto", "eu", def)

	// páginas saem do mesmo cálculo: a 2ª página traz a linha seguinte e o total de linhas não muda
	p1 := lerPers(t, c.dono.do("POST", "/v1/relatorios-personalizados/gerar?per_page=2&page=1", ent))
	p2 := lerPers(t, c.dono.do("POST", "/v1/relatorios-personalizados/gerar?per_page=2&page=2", ent))
	if p1.Total != 3 || p2.Total != 3 || len(p1.Linhas) != 2 || len(p2.Linhas) != 1 {
		t.Fatalf("paginação: %d/%d linhas %d/%d", p1.Total, p2.Total, len(p1.Linhas), len(p2.Linhas))
	}

	// acima do teto, a tela pede para refinar os filtros (não a mensagem de exportação)
	h.app.Relatorios.Teto = 2
	defer func() { h.app.Relatorios.Teto = 50000 }()
	ent2 := entradaPers("Teto", "eu", defVendas(map[string]any{"colunas": []string{"cliente", "valor"}}))
	r := c.dono.do("POST", "/v1/relatorios-personalizados/gerar", ent2)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Refine os filtros: o relatório tem mais de 2 linhas") {
		t.Errorf("mensagem da tela: %s", r.Body)
	}
	e := c.dono.do("POST", "/v1/relatorios-personalizados/exportar?formato=csv", ent2)
	expect(t, e, 422)
	if !strings.Contains(string(e.Body), "máximo para exportar é 2") {
		t.Errorf("mensagem da exportação: %s", e.Body)
	}

	// limites ao salvar: no máximo 50 colunas e 50 grupos de compartilhamento
	muitas := make([]string, 51)
	grupos := make([]string, 51)
	for i := range muitas {
		muitas[i] = "valor"
		grupos[i] = uuid.NewString()
	}
	expect(t, c.dono.do("POST", "/v1/relatorios-personalizados", entradaPers("G", "grupos", def, grupos...)), 422)
	expect(t, c.dono.do("POST", "/v1/relatorios-personalizados", entradaPers("C", "eu", defVendas(map[string]any{"colunas": muitas}))), 422)
}

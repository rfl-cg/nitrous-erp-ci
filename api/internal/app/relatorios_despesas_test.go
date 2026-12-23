package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"
)

// LX-14e: Pareto, despesas recorrentes e fora do padrão, sobre os fatos da DRE.

type despesasCenario struct {
	cenarioLojas
	b finBase
}

func montarDespesas(t *testing.T, h *harness) despesasCenario {
	t.Helper()
	x := novoCenarioLojas(t, h, "Despesas LX14e")
	b := montarFin(t, x.admin)
	// a conta bancária passa a valer também na loja B (regra conta × loja)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO conta_bancaria_lojas(tenant_id,conta_id,loja_id) SELECT tenant_id,id,$2 FROM contas_bancarias WHERE id=$1 ON CONFLICT DO NOTHING`, b.conta, x.lojaB); err != nil {
		t.Fatal(err)
	}
	forn := func(nome string) string {
		r := x.admin.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": nome})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	imob, energia, papel, material := forn("Imobiliaria"), forn("Energia SA"), forn("Papelaria"), forn("Material Ltda")
	lanca := func(c *client, f, plano, data, valor string, extra map[string]any) string {
		m := map[string]any{"descricao": "Despesa " + data, "competencia": data, "vencimento": data, "valor": valor, "plano_conta_id": plano, "pessoa_id": f}
		for k, v := range extra {
			m[k] = v
		}
		r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(m))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	var aluguelDez, energiaDez string
	for _, m := range []string{"07", "08", "09", "10", "11", "12"} {
		v := "1.000,00"
		if m == "10" {
			v = "1.050,00"
		}
		id := lanca(x.admin, imob, b.despesa, "2026-"+m+"-05", v, nil)
		if m == "12" {
			aluguelDez = id
		}
	}
	for _, m := range []string{"10", "11", "12"} {
		id := lanca(x.admin, energia, b.despesa, "2026-"+m+"-10", "300,00", map[string]any{"centro_custo_id": b.centro})
		if m == "12" {
			energiaDez = id
		}
	}
	var papelDez string
	for _, m := range []string{"11", "12"} {
		id := lanca(x.admin, papel, b.despesa, "2026-"+m+"-15", "80,00", nil)
		if m == "12" {
			papelDez = id
		}
	}
	for _, m := range []string{"02", "03", "04", "05", "06", "07", "08", "09", "10", "11", "12"} {
		lanca(x.admin, material, b.despesa2, "2026-"+m+"-20", "100,00", nil)
	}
	lanca(x.admin, material, b.despesa2, "2026-12-22", "1.500,00", nil)
	// baixas de dezembro, para a base caixa: aluguel inteiro e 100 da energia
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-pagar/"+aluguelDez+"/baixas", map[string]any{"data": "2026-12-07"}), 200)
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-pagar/"+energiaDez+"/baixas", map[string]any{"data": "2026-12-11", "valor": "100,00"}), 200)
	// fora dos números: pagamento estornado (a despesa de competência fica, o caixa não), lançamento cancelado e transferência entre contas
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-pagar/"+papelDez+"/baixas", map[string]any{"data": "2026-12-16"}), 200)
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-pagar/"+papelDez+"/cancelar-confirmacao", map[string]any{}), 200)
	cancelada := lanca(x.admin, imob, b.despesa, "2026-12-12", "700,00", nil)
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-pagar/"+cancelada+"/cancelar", map[string]any{}), 200)
	expect(t, x.admin.do("POST", "/v1/financeiro/transferencias", map[string]any{"conta_origem_id": b.conta2, "conta_destino_id": b.conta, "valor": "50,00", "forma_pagamento_id": b.din, "vencimento": "2026-12-09"}), 201)
	// uma despesa da loja B (o administrador logado na B), numa conta disponível nela: o lançamento só aceita conta da loja ativa
	lanca(x.adminB, material, b.despesa, "2026-12-03", "500,00", map[string]any{"conta_bancaria_id": contaNaLoja(t, x.adminB, "Banco Loja B")})
	return despesasCenario{x, b}
}

// montarDespesasPagas é uma empresa em que cada despesa é paga no dia em que vence: caixa e competência dão os mesmos números.
// Aluguel nos 6 meses (julho a dezembro, 1.050 em outubro), energia de outubro a dezembro e material de fevereiro a dezembro, mais a
// compra grande de material de 22/12 (fora do padrão).
func montarDespesasPagas(t *testing.T, h *harness) cenarioLojas {
	t.Helper()
	x := novoCenarioLojas(t, h, "Despesas Pagas LX14e")
	b := montarFin(t, x.admin)
	forn := func(nome string) string {
		r := x.admin.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": nome})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	imob, energia, material := forn("Imobiliaria"), forn("Energia SA"), forn("Material Ltda")
	paga := func(f, plano, data, valor string, extra map[string]any) {
		m := map[string]any{"descricao": "Despesa " + data, "competencia": data, "vencimento": data, "valor": valor, "plano_conta_id": plano, "pessoa_id": f}
		for k, v := range extra {
			m[k] = v
		}
		r := x.admin.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(m))
		expect(t, r, 201)
		expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-pagar/"+r.M()["id"].(string)+"/baixas", map[string]any{"data": data}), 200)
	}
	for _, m := range []string{"07", "08", "09", "10", "11", "12"} {
		v := "1.000,00"
		if m == "10" {
			v = "1.050,00"
		}
		paga(imob, b.despesa, "2026-"+m+"-05", v, nil)
	}
	for _, m := range []string{"10", "11", "12"} {
		paga(energia, b.despesa, "2026-"+m+"-10", "300,00", map[string]any{"centro_custo_id": b.centro})
	}
	for _, m := range []string{"02", "03", "04", "05", "06", "07", "08", "09", "10", "11", "12"} {
		paga(material, b.despesa2, "2026-"+m+"-20", "100,00", nil)
	}
	paga(material, b.despesa2, "2026-12-22", "1.500,00", nil)
	return x
}

type paretoResp struct {
	relResp
	Grafico struct {
		Pontos []struct{ Rotulo, Valor, Acumulado, Classe string } `json:"pontos"`
	} `json:"grafico"`
}

func gerarPareto(t *testing.T, c *client, q string) paretoResp {
	t.Helper()
	r := c.do("GET", "/v1/relatorios/despesas-pareto"+q, nil)
	expect(t, r, 200)
	var out paretoResp
	r.JSON(&out)
	return out
}

func TestRelatoriosDespesas(t *testing.T) {
	h := setup(t)
	x := montarDespesas(t, h)
	c := x.admin
	dez := "?de=2026-12-01&ate=2026-12-31&base=competencia&loja_id=" + x.lojaA

	// Pareto por plano: 1.1.2 = 1.600 (53,69%), 1.1.1 = 1.380; total 2.980
	p := gerarPareto(t, c, dez)
	m := p.mapas()
	if p.Total != 2 || m[0]["valor"] != "1600.00" || m[0]["classe"] != "A" || m[0]["porcentagem"] != "53.69" || m[1]["valor"] != "1380.00" || m[1]["classe"] != "C" || m[1]["acumulada"] != "100.00" {
		t.Fatalf("pareto plano: %+v", m)
	}
	if valorCartao(t, p.relResp, "Total de despesas") != "2980.00" || len(p.Grafico.Pontos) != 2 || p.Grafico.Pontos[0].Classe != "A" {
		t.Fatalf("cartões/gráfico: %+v %+v", p.Cartoes, p.Grafico)
	}
	// por fornecedor: Material 1.600 (A), Imobiliaria 1.000 (B), Energia 300 e Papelaria 80 (C)
	f := gerarPareto(t, c, dez+"&agrupar=fornecedor").mapas()
	if len(f) != 4 || f[0]["item"] != "Material Ltda" || f[0]["classe"] != "A" || f[1]["item"] != "Imobiliaria" || f[1]["classe"] != "B" || f[3]["classe"] != "C" {
		t.Fatalf("pareto fornecedor: %+v", f)
	}
	// por centro de custo
	ce := gerarPareto(t, c, dez+"&agrupar=centro").mapas()
	if len(ce) != 2 || ce[0]["item"] != "(sem centro de custo)" || ce[0]["valor"] != "2680.00" || ce[1]["item"] != "Loja principal" || ce[1]["valor"] != "300.00" {
		t.Fatalf("pareto centro: %+v", ce)
	}
	// ordenação pedida e página
	if o := gerarPareto(t, c, dez+"&sort=valor&order=asc").mapas(); o[0]["valor"] != "1380.00" {
		t.Fatalf("ordem: %+v", o)
	}
	// caixa (padrão): só as baixas de dezembro: 1.000 do aluguel + 100 da energia
	cx := gerarPareto(t, c, "?de=2026-12-01&ate=2026-12-31&loja_id="+x.lojaA)
	if valorCartao(t, cx.relResp, "Total de despesas") != "1100.00" || cx.Total != 1 {
		t.Fatalf("caixa: %+v %+v", cx.Cartoes, cx.mapas())
	}
	// loja B só com «todas»
	if valorCartao(t, gerarPareto(t, c, "?de=2026-12-01&ate=2026-12-31&base=competencia&loja_id=todas").relResp, "Total de despesas") != "3480.00" {
		t.Fatal("todas as lojas")
	}
	expect(t, c.do("GET", "/v1/relatorios/despesas-pareto?agrupar=banana", nil), 422)
	expect(t, c.do("GET", "/v1/relatorios/despesas-pareto?base=banana", nil), 422)
	expect(t, c.do("GET", "/v1/relatorios/despesas-pareto?de=2020-01-01&ate=2026-12-31", nil), 422)

	// recorrentes: aluguel (6 meses, média 1.008,33), energia (3) e material (6 de 100); papelaria (2 meses) não entra
	r := gerarRel(t, c, "/v1/relatorios/despesas-recorrentes?ate=2026-12-31&base=competencia&loja_id="+x.lojaA)
	rm := r.mapas()
	if r.Total != 3 || rm[0]["fornecedor"] != "Imobiliaria" || rm[0]["media_mensal"] != "1008.33" || rm[0]["meses"] != "6" || rm[0]["proxima_data"] != "2027-01-05" ||
		rm[1]["fornecedor"] != "Energia SA" || rm[1]["meses"] != "3" || rm[2]["fornecedor"] != "Material Ltda" || rm[2]["media_mensal"] != "100.00" {
		t.Fatalf("recorrentes: %+v", rm)
	}
	// histórico curto: referência em outubro (aluguel só jul-out = 4 meses; energia só outubro)
	cur := gerarRel(t, c, "/v1/relatorios/despesas-recorrentes?ate=2026-10-31&base=competencia&loja_id="+x.lojaA).mapas()
	for _, l := range cur {
		if l["fornecedor"] == "Energia SA" {
			t.Fatalf("energia com 1 mês não é recorrente: %+v", cur)
		}
	}

	// fora do padrão: só os 1.500 de material em dezembro
	fp := gerarRel(t, c, "/v1/relatorios/despesas-fora-do-padrao?de=2026-12-01&ate=2026-12-31&base=competencia&loja_id="+x.lojaA)
	fm := fp.mapas()
	if fp.Total != 1 || fm[0]["valor"] != "1500.00" || fm[0]["fornecedor"] != "Material Ltda" || !strings.HasPrefix(fm[0]["plano"], "1.1.2") {
		t.Fatalf("fora do padrão: %+v", fm)
	}
	if n := gerarRel(t, c, "/v1/relatorios/despesas-fora-do-padrao?de=2026-11-01&ate=2026-11-30&base=competencia&loja_id="+x.lojaA).Total; n != 0 {
		t.Fatalf("novembro: %d", n)
	}

	// exportar
	csv := c.do("GET", "/v1/relatorios/despesas-pareto/exportar"+dez+"&formato=csv", nil)
	expect(t, csv, 200)
	if !strings.Contains(string(csv.Body), "Material Ltda") && !strings.Contains(string(csv.Body), "1.1.2") {
		t.Fatalf("CSV: %s", csv.Body)
	}
}

func TestRelatoriosDespesasPermissoesELojas(t *testing.T) {
	h := setup(t)
	x := montarDespesas(t, h)
	ids := []string{"despesas-pareto", "despesas-recorrentes", "despesas-fora-do-padrao"}
	q := "?de=2026-12-01&ate=2026-12-31&base=competencia&loja_id=" + x.lojaA
	// as duas permissões são exigidas
	for _, perms := range [][]string{{"relatorios.financeiro.ver"}, {"financeiro.pagar.ver"}, {"relatorios.financeiro.ver", "financeiro.receber.ver"}} {
		u := usuarioComLojas(t, h, x.admin, "Sem "+strings.Join(perms, "+"), perms, []string{x.lojaA})
		for _, id := range ids {
			expect(t, u.do("GET", "/v1/relatorios/"+id+q, nil), 403)
			for _, got := range idsCatalogo(t, u) {
				if got == id {
					t.Errorf("%s aparece no catálogo sem as duas permissões", id)
				}
			}
		}
	}
	both := []string{"relatorios.financeiro.ver", "financeiro.pagar.ver"}
	soA := usuarioComLojas(t, h, x.admin, "Despesas So A", both, []string{x.lojaA})
	for _, id := range ids {
		qid := q
		if id == "despesas-recorrentes" { // a janela dele é só o «até» (últimos 6 meses): o relatório recusa o filtro «de»
			qid = strings.Replace(q, "de=2026-12-01&", "", 1)
		}
		expect(t, soA.do("GET", "/v1/relatorios/"+id+qid, nil), 200)
		expect(t, soA.do("GET", "/v1/relatorios/"+id+strings.Replace(qid, x.lojaA, x.lojaB, 1), nil), 403)
	}
	// «todas» vale só as lojas do usuário: a despesa de 500 da loja B não entra
	if got := valorCartao(t, gerarPareto(t, soA, "?de=2026-12-01&ate=2026-12-31&base=competencia&loja_id=todas").relResp, "Total de despesas"); got != "2980.00" {
		t.Fatalf("lojas permitidas: %s", got)
	}
	ambas := usuarioComLojas(t, h, x.admin, "Despesas Ambas", both, []string{x.lojaA, x.lojaB})
	if got := valorCartao(t, gerarPareto(t, ambas, "?de=2026-12-01&ate=2026-12-31&base=competencia&loja_id=todas").relResp, "Total de despesas"); got != "3480.00" {
		t.Fatalf("duas lojas: %s", got)
	}
	// outra empresa não vê nada
	outra, _ := h.empresa("Despesas Outra")
	if n := gerarPareto(t, outra, "?de=2026-12-01&ate=2026-12-31&base=competencia&loja_id=todas").Total; n != 0 {
		t.Fatal("vazamento entre empresas")
	}
}

func TestRelatoriosDespesasMCPEPainel(t *testing.T) {
	h := setup(t)
	x := montarDespesas(t, h)
	c := x.admin
	sess := h.sessaoMCPNome(t, c, "Despesas")
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "analise_despesas", Arguments: map[string]any{"de": "2026-12-01", "ate": "2026-12-31", "base": "competencia", "loja_id": x.lojaA, "agrupar": "fornecedor"}})
	if err != nil || res.IsError {
		t.Fatalf("MCP: %v %v", err, res)
	}
	var got struct {
		Base, Agrupar, Total string
		Pareto               []map[string]any
		Recorrentes          []map[string]any
		ForaDoPadrao         []map[string]any `json:"fora_do_padrao"`
	}
	if err := json.Unmarshal([]byte(textoMCP(res)), &got); err != nil {
		t.Fatal(err)
	}
	if got.Base != "competencia" || got.Agrupar != "fornecedor" || got.Total != "2980.00" || len(got.Pareto) != 4 || len(got.Recorrentes) != 3 || len(got.ForaDoPadrao) != 1 {
		t.Fatalf("MCP: %+v", got)
	}
	// o MCP não passa por cima das permissões
	u := usuarioComLojas(t, h, c, "Despesas MCP sem", []string{"relatorios.financeiro.ver"}, []string{x.lojaA})
	rk := u.do("POST", "/v1/chaves-api", map[string]any{"nome": "sem", "escopos": []string{"mcp:read"}})
	if rk.Status == 201 {
		s2, err := mcpSession(t, h, rk.M()["chave"].(string)) // mcp-sessao:ok a chave do usuário sem permissão pode ser recusada (só abre a sessão se a criação passar)
		if err == nil {
			defer s2.Close()
			res, err := s2.CallTool(context.Background(), &mcp.CallToolParams{Name: "analise_despesas", Arguments: map[string]any{"loja_id": x.lojaA}})
			if err == nil && !res.IsError {
				t.Fatalf("MCP sem permissão devolveu dados: %s", textoMCP(res))
			}
		}
	}

	// widget do painel: o padrão (como nos relatórios) é a base caixa, pela data da baixa; por isso uma empresa só com despesas pagas
	pg := montarDespesasPagas(t, h)
	w := painelDados(t, pg.admin, map[string]any{"de": "2026-12-01", "ate": "2026-12-31", "lojas": []string{pg.lojaA}, "widgets": []any{widget("dr", "despesas_recorrentes", "topo", "5")}})["dr"]
	if w.Status != "ok" {
		t.Fatalf("widget: %+v", w)
	}
	itens, _ := w.Dados["itens"].([]any)
	if len(itens) != 3 || w.Dados["aviso"] != "1 despesa fora do padrão no período" {
		t.Fatalf("widget dados: %+v", w.Dados)
	}
	primeiro := itens[0].(map[string]any)
	if primeiro["rotulo"] != "Imobiliaria" || primeiro["valor"] != "1008.33" || primeiro["secundario"] != "6/6 meses · próxima 05/01" {
		t.Fatalf("widget item: %+v", primeiro)
	}
	if w := painelDados(t, u, map[string]any{"widgets": []any{widget("dr", "despesas_recorrentes")}})["dr"]; w.Status != "proibido" {
		t.Fatalf("widget sem permissão: %+v", w)
	}
}

// O total do Pareto fecha com a DRE nas duas bases: resultado + «fora da DRE» = -(despesas), sem as transferências.
func TestRelatoriosDespesasFechaComADRE(t *testing.T) {
	h := setup(t)
	x := montarDespesas(t, h)
	for _, c := range []struct{ base, buscar, total string }{{"caixa", "movimentacao", "1100.00"}, {"competencia", "competencia", "2980.00"}} {
		p := gerarPareto(t, x.admin, "?de=2026-12-01&ate=2026-12-31&base="+c.base+"&loja_id="+x.lojaA)
		if got := valorCartao(t, p.relResp, "Total de despesas"); got != c.total {
			t.Fatalf("%s: pareto %s, esperado %s", c.base, got, c.total)
		}
		dre := x.admin.do("GET", "/v1/financeiro/dre?de=2026-12&ate=2026-12&exibir_transferencias=false&loja_id="+x.lojaA+"&buscar_por="+c.buscar, nil)
		expect(t, dre, 200)
		m := dre.M()
		resultado, _ := decimal.NewFromString(m["resultado"].(string))
		fora, _ := decimal.NewFromString(m["fora_dre_total"].(string))
		if got := resultado.Add(fora).Neg(); got.StringFixed(2) != c.total {
			t.Fatalf("%s: DRE %s (resultado %s, fora %s), Pareto %s", c.base, got, resultado, fora, c.total)
		}
	}
}

// FIN-04 × LX-14e: a compra no cartão entra como despesa de competência pelo item; a conta a pagar
// da fatura fechada (origem fatura_cartao) não conta de novo.
func TestRelatoriosDespesasCartaoSemDuplicar(t *testing.T) {
	h := setup(t)
	x := montarDespesas(t, h)
	total := func() string {
		return valorCartao(t, gerarPareto(t, x.admin, "?de=2026-12-01&ate=2026-12-31&base=competencia&loja_id=todas").relResp, "Total de despesas")
	}
	if got := total(); got != "3480.00" {
		t.Fatalf("base sem cartão: %s", got)
	}
	r := x.admin.do("POST", "/v1/financeiro/cartoes", map[string]any{"nome": "Visa Despesas", "dia_fechamento": 10, "dia_vencimento": 20, "limite": "5.000,00"})
	expect(t, r, 201)
	cartao := r.M()["id"].(string)
	expect(t, x.admin.do("POST", "/v1/financeiro/cartoes/"+cartao+"/itens", map[string]any{"data": "2026-12-05", "valor": "200,00", "descricao": "Compra", "plano_conta_id": x.b.despesa}), 201)
	if got := total(); got != "3680.00" {
		t.Fatalf("a compra do cartão entra pelo item: %s", got)
	}
	fat := faturaDoMes(t, x.admin, cartao, "2026-12-01")["id"].(string)
	expect(t, x.admin.do("POST", "/v1/financeiro/cartoes/faturas/"+fat+"/fechar", nil), 200)
	if got := total(); got != "3680.00" {
		t.Fatalf("a conta a pagar da fatura não conta de novo: %s", got)
	}
}

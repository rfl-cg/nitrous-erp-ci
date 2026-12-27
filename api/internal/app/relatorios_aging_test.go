package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/relatorios"
)

// LX-14b: aging a receber e a pagar (relatório, widget do Painel e ferramenta MCP).

func diasAntes(n int) string {
	h, _ := time.Parse("2006-01-02", br.Hoje())
	return h.AddDate(0, 0, -n).Format("2006-01-02")
}

func TestRelatorioAging(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "LX14B")
	c := x.admin
	b := montarFin(t, c)
	ctx := context.Background()
	dec := decimal.RequireFromString

	cliente := func(nome, cpf string) string {
		t.Helper()
		r := c.do("POST", "/v1/clientes", clientePF(cpf, nome, "Salvador"))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	ana, bruno, carla := cliente("Ana Aging", "52998224725"), cliente("Bruno Aging", "11144477735"), cliente("Carla Aging", "39053344705")
	r := c.do("POST", "/v1/fornecedores", clientePJ("11222333000181", "Fornecedor Aging"))
	expect(t, r, 201)
	forn := r.M()["id"].(string)

	mk := func(cl *client, tipo string, extra map[string]any) string {
		t.Helper()
		var base map[string]any
		if tipo == "receber" {
			base = b.receber(extra)
		} else {
			base = b.pagar(extra)
		}
		r := cl.do("POST", "/v1/financeiro/contas-a-"+tipo, base)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	baixa := func(tipo, id, valor, data string) {
		t.Helper()
		expect(t, c.do("POST", "/v1/financeiro/contas-a-"+tipo+"/"+id+"/baixas", map[string]any{"valor": valor, "data": data}), 200)
	}
	// Ana: um título em cada fronteira das faixas (dias de atraso → valor): -5→512, 0→1, 30→2, 31→4, 60→8, 61→16, 90→32, 91→64, 120→128, 121→256.
	for _, caso := range []struct {
		dias  int
		valor string
	}{{-5, "512,00"}, {0, "1,00"}, {30, "2,00"}, {31, "4,00"}, {60, "8,00"}, {61, "16,00"}, {90, "32,00"}, {91, "64,00"}, {120, "128,00"}, {121, "256,00"}} {
		mk(c, "receber", map[string]any{"pessoa_id": ana, "vencimento": diasAntes(caso.dias), "valor": caso.valor})
	}
	// Bruno: baixa parcial (só o saldo em aberto conta) e um título quitado (fora).
	mk(c, "receber", map[string]any{"pessoa_id": bruno, "vencimento": diasAntes(10), "valor": "100,00"})
	parcial := mk(c, "receber", map[string]any{"pessoa_id": bruno, "vencimento": diasAntes(10), "valor": "100,00"})
	baixa("receber", parcial, "30,00", br.Hoje())
	quitado := mk(c, "receber", map[string]any{"pessoa_id": bruno, "vencimento": diasAntes(10), "valor": "999,00"})
	baixa("receber", quitado, "999,00", br.Hoje())
	// Carla: emissão e vencimento em faixas diferentes.
	mk(c, "receber", map[string]any{"pessoa_id": carla, "competencia": diasAntes(100), "vencimento": diasAntes(5), "valor": "40,00"})
	// Atraso histórico da Ana: 100 pagos com 20 dias de atraso e 300 com 10 (média ponderada 12,5); a baixa de 400 dias atrás fica fora.
	for _, p := range []struct {
		atraso int
		valor  string
		data   string
	}{{20, "100,00", br.Hoje()}, {10, "300,00", br.Hoje()}, {420, "1.000,00", diasAntes(400)}} {
		baixa("receber", mk(c, "receber", map[string]any{"pessoa_id": ana, "vencimento": diasAntes(p.atraso), "valor": p.valor}), p.valor, p.data)
	}
	// A pagar: um fornecedor com 200 vencidos há 45 dias.
	mk(c, "pagar", map[string]any{"pessoa_id": forn, "vencimento": diasAntes(45), "valor": "200,00"})
	// Loja B (fora da loja A).
	mk(x.adminB, "receber", map[string]any{"pessoa_id": ana, "vencimento": diasAntes(5), "valor": "999,00", "conta_bancaria_id": contaNaLoja(t, x.adminB, "Banco Loja B")})

	const rec = "/v1/relatorios/aging-a-receber"
	lojaA := "?loja_id=" + x.lojaA
	g := gerarRel(t, c, rec+lojaA)
	cart := func(rel relResp, rotulo string) string {
		t.Helper()
		return valorCartao(t, rel, rotulo)
	}
	for rotulo, esperado := range map[string]string{"A vencer": "512.00", "0–30 dias": "213.00", "31–60 dias": "12.00", "61–90 dias": "48.00", "91–120 dias": "192.00", ">120 dias": "256.00", "Total em aberto": "1233.00"} {
		if !dec(cart(g, rotulo)).Equal(dec(esperado)) {
			t.Errorf("%s: esperava %s, veio %s", rotulo, esperado, cart(g, rotulo))
		}
	}
	if g.Total != 3 {
		t.Errorf("clientes: esperava 3, veio %d", g.Total)
	}
	if !strings.Contains(cart(g, "Atraso médio histórico"), "dias") {
		t.Errorf("atraso médio: %s", cart(g, "Atraso médio histórico"))
	}
	linha := map[string]map[string]string{}
	for _, l := range g.linhas() {
		linha[l[0]] = map[string]string{"total": l[7], "pct": l[8], "titulos": l[9], "maior": l[10], "atraso": l[11]}
	}
	if len(g.Blocos[0].Colunas) != 12 {
		t.Fatalf("colunas: %+v", g.Blocos[0].Colunas)
	}
	if a := linha["Ana Aging"]; a["atraso"] != "12.5" || !dec(a["total"]).Equal(dec("1023.00")) {
		t.Errorf("Ana: %+v", a)
	}
	if bru := linha["Bruno Aging"]; !dec(bru["total"]).Equal(dec("170.00")) || bru["atraso"] != "10.0" {
		t.Errorf("Bruno (baixa parcial): %+v", bru)
	}
	if len(g.linhas()) > 0 && g.linhas()[0][0] != "Ana Aging" {
		t.Errorf("ordem padrão: maior saldo primeiro, veio %v", g.coluna(0))
	}
	// o total de cada faixa e a soma das porcentagens fecham
	// FIN-09: maior atraso por cliente e da empresa; ranking dos maiores devedores (posição, ordem, id do cliente para as ações)
	if linha["Ana Aging"]["maior"] != "121" || linha["Bruno Aging"]["maior"] != "10" || linha["Carla Aging"]["maior"] != "5" {
		t.Errorf("maior atraso por cliente: %+v", linha)
	}
	if cart(g, "Maior atraso") != "121 dias" {
		t.Errorf("maior atraso da empresa: %s", cart(g, "Maior atraso"))
	}
	if len(g.Blocos) != 3 || g.Blocos[2].Titulo != "Maiores devedores" || len(g.Blocos[2].Linhas) != 3 {
		t.Fatalf("ranking: %+v", g.Blocos)
	}
	if rk := g.Blocos[2].Linhas[0]; rk[0] != "1" || rk[1] != "Ana Aging" || rk[10] != "121" || rk[12] != ana || rk[13] != "pessoa" {
		t.Errorf("ranking, primeira linha: %v", rk)
	}
	if len(g.Blocos) != 3 || len(g.Blocos[1].Linhas) != 6 {
		t.Fatalf("totais por faixa: %+v", g.Blocos)
	}
	soma := decimal.Zero
	for _, l := range g.Blocos[1].Linhas {
		soma = soma.Add(dec(l[3]))
	}
	if soma.Sub(dec("100")).Abs().GreaterThan(dec("0.05")) {
		t.Errorf("porcentagens somam %s", soma)
	}

	// faixas próprias (10,20,30,40): o título de 30 dias cai em 21–30 e o de 31 em 31–40
	g = gerarRel(t, c, rec+lojaA+"&faixas=10,20,30,40&cliente_id="+ana)
	for rotulo, esperado := range map[string]string{"0–10 dias": "1.00", "11–20 dias": "0.00", "21–30 dias": "2.00", "31–40 dias": "4.00", ">40 dias": "504.00"} {
		if !dec(cart(g, rotulo)).Equal(dec(esperado)) {
			t.Errorf("faixas próprias, %s: esperava %s, veio %+v", rotulo, esperado, g.Cartoes)
		}
	}
	for _, ruim := range []string{"10,20,30", "30,20,10,5", "a,b,c,d", "0,10,20,30"} {
		expect(t, c.do("GET", rec+lojaA+"&faixas="+ruim, nil), 422)
	}

	// por emissão: a Carla (competência há 100 dias) vai para 91–120; a data-base no passado refaz o saldo pelas baixas
	g = gerarRel(t, c, rec+lojaA+"&criterio=emissao&cliente_id="+carla)
	if cart(g, "91–120 dias") != "40.00" {
		t.Errorf("emissão: %+v", g.Cartoes)
	}
	// filtro de categoria
	g = gerarRel(t, c, rec+lojaA+"&plano_conta_id="+b.receita)
	if g.Total != 3 {
		t.Errorf("categoria: %d", g.Total)
	}
	g = gerarRel(t, c, rec+lojaA+"&plano_conta_id="+b.despesa)
	if g.Total != 0 {
		t.Errorf("categoria sem lançamentos: %d", g.Total)
	}
	// rateio: só a parte da categoria filtrada entra (60% de 100)
	fabio := cliente("Fabio Aging", "86288366757")
	outroPlano := ""
	for _, pc := range lista(t, c, "/v1/financeiro/plano-contas") {
		if pc["nivel"].(float64) == 3 && pc["movimentacao"] == "recebimento" && pc["id"] != b.receita {
			outroPlano = pc["id"].(string)
			break
		}
	}
	rat := mk(c, "receber", map[string]any{"pessoa_id": fabio, "vencimento": diasAntes(5), "valor": "100,00"})
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO lancamento_rateios(tenant_id,lancamento_id,ordem,plano_conta_id,percentual,valor) SELECT tenant_id,id,1,$2::uuid,60,60 FROM lancamentos WHERE id=$1 UNION ALL SELECT tenant_id,id,2,$3::uuid,40,40 FROM lancamentos WHERE id=$1`, rat, b.receita, outroPlano); err != nil {
		t.Fatal(err)
	}
	g = gerarRel(t, c, rec+lojaA+"&cliente_id="+fabio+"&plano_conta_id="+b.receita)
	if cart(g, "Total em aberto") != "60.00" {
		t.Errorf("rateio 60%%: %+v", g.Cartoes)
	}
	g = gerarRel(t, c, rec+lojaA+"&cliente_id="+fabio+"&plano_conta_id="+outroPlano)
	if cart(g, "Total em aberto") != "40.00" {
		t.Errorf("rateio 40%%: %+v", g.Cartoes)
	}
	// data-base no passado: só entra o que já existia (criado antes) e ainda não estava cancelado; as baixas de hoje ainda não existiam
	eva, dora := cliente("Eva Aging", "15350946056"), cliente("Dora Aging", "71428793860")
	evaT := mk(c, "receber", map[string]any{"pessoa_id": eva, "vencimento": diasAntes(10), "valor": "77,00"})
	doraT := mk(c, "receber", map[string]any{"pessoa_id": dora, "vencimento": diasAntes(10), "valor": "55,00"})
	if _, err := h.db.Sys.Exec(ctx, `UPDATE lancamentos SET created_at=created_at-interval '30 days' WHERE pessoa_id=ANY($1::uuid[]) OR id=$2`, []string{bruno, eva}, evaT); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE lancamentos SET cancelado_em=now() WHERE id=ANY($1::uuid[]) OR id=$2`, []string{evaT, doraT}, rat); err != nil {
		t.Fatal(err)
	}
	passado := "&data_base=" + diasAntes(3)
	g = gerarRel(t, c, rec+lojaA+passado+"&cliente_id="+bruno)
	if cart(g, "Total em aberto") != "1199.00" {
		t.Errorf("data-base no passado: %+v", g.Cartoes)
	}
	if g = gerarRel(t, c, rec+lojaA+passado+"&cliente_id="+eva); cart(g, "Total em aberto") != "77.00" {
		t.Errorf("cancelado depois da data-base ainda estava em aberto: %+v", g.Cartoes)
	}
	if g = gerarRel(t, c, rec+lojaA+"&cliente_id="+eva); cart(g, "Total em aberto") != "0.00" {
		t.Errorf("cancelado hoje não conta: %+v", g.Cartoes)
	}
	if g = gerarRel(t, c, rec+lojaA+passado+"&cliente_id="+dora); cart(g, "Total em aberto") != "0.00" {
		t.Errorf("criado depois da data-base não conta: %+v", g.Cartoes)
	}
	// todas as lojas incluem a B; a loja A não
	todas := gerarRel(t, c, rec+"?loja_id=todas")
	if cart(todas, "Total em aberto") != "2232.00" {
		t.Errorf("todas as lojas: %+v", todas.Cartoes)
	}
	// exportação CSV usa os títulos das faixas pedidas
	csv := c.do("GET", rec+"/exportar"+lojaA+"&formato=csv&faixas=15,30,45,60", nil)
	expect(t, csv, 200)
	if !strings.Contains(string(csv.Body), "46–60") {
		t.Errorf("CSV sem os rótulos das faixas pedidas: %s", csv.Body)
	}

	// a pagar
	p := gerarRel(t, c, "/v1/relatorios/aging-a-pagar"+lojaA)
	if cart(p, "31–60 dias") != "200.00" || cart(p, "Total em aberto") != "200.00" || len(p.linhas()) != 1 || len(p.Blocos[0].Colunas) != 11 {
		t.Errorf("a pagar: %+v %+v", p.Cartoes, p.linhas())
	}
	if cart(p, "Maior atraso") != "45 dias" || len(p.Blocos) != 3 || p.Blocos[2].Titulo != "Maiores saldos a pagar" || p.Blocos[2].Linhas[0][12] != forn {
		t.Errorf("a pagar, maior atraso e ranking: %+v %+v", p.Cartoes, p.Blocos)
	}

	// permissões: cada lado exige a sua permissão de origem, e relatorios.financeiro.ver
	soReceber := usuarioComLojas(t, h, c, "Aging Receber", []string{"relatorios.financeiro.ver", "financeiro.receber.ver"}, []string{x.lojaA})
	expect(t, soReceber.do("GET", rec+lojaA, nil), 200)
	expect(t, soReceber.do("GET", "/v1/relatorios/aging-a-pagar"+lojaA, nil), 403)
	soPagar := usuarioComLojas(t, h, c, "Aging Pagar", []string{"relatorios.financeiro.ver", "financeiro.pagar.ver"}, []string{x.lojaA})
	expect(t, soPagar.do("GET", "/v1/relatorios/aging-a-pagar"+lojaA, nil), 200)
	expect(t, soPagar.do("GET", rec+lojaA, nil), 403)
	semRel := usuarioComLojas(t, h, c, "Aging Sem Relatorio", []string{"financeiro.*"}, []string{x.lojaA})
	expect(t, semRel.do("GET", rec+lojaA, nil), 403)
	var cat []map[string]any
	soReceber.do("GET", "/v1/relatorios", nil).JSON(&cat)
	ids := ""
	for _, r := range cat {
		ids += r["id"].(string) + ","
	}
	if !strings.Contains(ids, "aging-a-receber") || strings.Contains(ids, "aging-a-pagar") {
		t.Errorf("catálogo do usuário só do receber: %s", ids)
	}
	// restrição de loja: quem só tem a loja A não vê a B nem pede a B; sem loja_id, só a dele
	expect(t, soReceber.do("GET", rec+"?loja_id="+x.lojaB, nil), 403)
	sem := gerarRel(t, soReceber, rec)
	if cart(sem, "Total em aberto") != "1233.00" {
		t.Errorf("usuário só da loja A sem loja_id: %+v", sem.Cartoes)
	}
	sem = gerarRel(t, soReceber, rec+"?loja_id=todas")
	if cart(sem, "Total em aberto") != "1233.00" {
		t.Errorf("«todas» respeita as lojas do usuário: %+v", sem.Cartoes)
	}
	// outra empresa não enxerga nada
	outra, _ := h.empresa("LX14B Outra")
	if o := gerarRel(t, outra, rec); o.Total != 0 || cart(o, "Total em aberto") != "0.00" {
		t.Errorf("vazamento entre empresas: %+v", o.Cartoes)
	}
	expect(t, outra.do("GET", rec+"?cliente_id="+ana, nil), 422)

	// widget do Painel: as mesmas faixas
	res := painelDados(t, c, map[string]any{"de": diasAntes(30), "ate": br.Hoje(), "lojas": []string{x.lojaA}, "widgets": []any{
		widget("a", "aging_financeiro"), widget("p", "aging_financeiro", "lado", "pagar"), widget("e", "aging_financeiro", "criterio", "emissao")}})
	itens := func(k string) []any { return res[k].Dados["itens"].([]any) }
	if len(itens("a")) != 6 || res["a"].Dados["total"] != "1233.00" || itens("a")[0].(map[string]any)["valor"] != "512.00" {
		t.Errorf("widget a receber: %+v", res["a"].Dados)
	}
	if res["p"].Dados["total"] != "200.00" {
		t.Errorf("widget a pagar: %+v", res["p"].Dados)
	}
	if res["e"].Dados["total"] != "1233.00" {
		t.Errorf("widget por emissão: %+v", res["e"].Dados)
	}
	pw := painelDados(t, soReceber, map[string]any{"de": diasAntes(30), "ate": br.Hoje(), "widgets": []any{widget("p", "aging_financeiro", "lado", "pagar")}})
	if pw["p"].Status == "ok" {
		t.Errorf("widget do lado sem permissão devolveu dados: %+v", pw["p"])
	}

	// MCP: a mesma conta
	s := h.sessaoMCP(t, c)
	chamar := func(args map[string]any) (relatorios.AgingResultado, *mcp.CallToolResult) {
		t.Helper()
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "aging_financeiro", Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		var out relatorios.AgingResultado
		if !res.IsError {
			if err := json.Unmarshal([]byte(textoMCP(res)), &out); err != nil {
				t.Fatalf("%v: %s", err, textoMCP(res))
			}
		}
		return out, res
	}
	m, _ := chamar(map[string]any{"lado": "receber", "loja_id": x.lojaA, "limite": 2})
	if m.Total != "1233.00" || len(m.Faixas) != 6 || len(m.Linhas) != 2 || m.Entidades != 3 || m.Linhas[0].Entidade != "Ana Aging" || m.Linhas[0].AtrasoMedioDias != "12.5" {
		t.Errorf("MCP receber: %+v", m)
	}
	m, _ = chamar(map[string]any{"lado": "pagar", "loja_id": x.lojaA})
	if m.Total != "200.00" || m.Faixas[2].Valor != "200.00" || m.Linhas[0].AtrasoMedioDias != "" {
		t.Errorf("MCP pagar: %+v", m)
	}
	if _, res := chamar(map[string]any{"lado": "outro"}); !res.IsError {
		t.Error("MCP aceitou lado inválido")
	}
	if _, res := chamar(map[string]any{"lado": "receber", "faixas": "1,2"}); !res.IsError {
		t.Error("MCP aceitou faixas inválidas")
	}
	agente := usuarioComLojas(t, h, c, "Aging MCP", []string{"relatorios.financeiro.ver", "financeiro.receber.ver", "config.chaves_api"}, []string{x.lojaA})
	sl := h.sessaoMCP(t, agente)
	if res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "aging_financeiro", Arguments: map[string]any{"lado": "pagar"}}); err == nil && !res.IsError {
		t.Errorf("MCP sem permissão do lado devolveu dados: %s", textoMCP(res))
	}
	if res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "aging_financeiro", Arguments: map[string]any{"lado": "receber"}}); err != nil || res.IsError {
		t.Errorf("MCP do lado permitido: %v %v", err, textoMCP(res))
	}

	// FIN-09: título de funcionário aparece no ranking marcado como «funcionario» (a tela filtra por funcionario_id)
	rf := c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Func Aging", "email": "func.aging@nitrous.test", "lojas": []string{x.lojaA}, "acesso": map[string]any{"permitir": false}})
	expect(t, rf, 201)
	func1 := rf.M()["id"].(string)
	mk(c, "receber", map[string]any{"funcionario_id": func1, "vencimento": diasAntes(7), "valor": "3.000,00"})
	g = gerarRel(t, c, rec+lojaA)
	achou := false
	for _, l := range g.Blocos[2].Linhas {
		if l[1] == "Func Aging" {
			achou = true
			if l[12] != func1 || l[13] != "funcionario" {
				t.Errorf("funcionário no ranking: %v", l)
			}
		} else if l[13] != "pessoa" {
			t.Errorf("pessoa no ranking: %v", l)
		}
	}
	if !achou {
		t.Errorf("funcionário fora do ranking: %+v", g.Blocos[2].Linhas)
	}
}

// Muitas linhas: uma consulta agregada continua rápida e fecha com a soma.
func TestRelatorioAgingMuitasLinhas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "LX14BM")
	c := x.admin
	b := montarFin(t, c)
	r := c.do("POST", "/v1/clientes", clientePF("52998224725", "Cliente Massa", "Salvador"))
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pessoa_id": cli, "vencimento": diasAntes(10), "valor": "10,00"}))
	expect(t, r, 201)
	semente := r.M()["id"].(string)
	const n = 30000
	// 300 clientes, 100 títulos cada, vencidos de 0 a 399 dias
	if _, err := h.db.Sys.Exec(context.Background(), `
		INSERT INTO pessoas(id,tenant_id,papel,tipo_pessoa,nome,codigo)
		SELECT gen_random_uuid(),p.tenant_id,'cliente','PF','Massa '||g,100000+g FROM pessoas p, generate_series(1,300) g WHERE p.id=$1`, cli); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `
		WITH cs AS (SELECT id,row_number() OVER (ORDER BY id) rn FROM pessoas WHERE nome LIKE 'Massa %')
		INSERT INTO lancamentos(id,tenant_id,loja_id,numero,tipo,descricao,competencia,vencimento,valor,pessoa_id,plano_conta_id,forma_pagamento_id,conta_bancaria_id,situacao_id)
		SELECT gen_random_uuid(),l.tenant_id,l.loja_id,1000+g,'receber','Massa',l.competencia,$2::date-(g%400),10,cs.id,l.plano_conta_id,l.forma_pagamento_id,l.conta_bancaria_id,l.situacao_id
		FROM lancamentos l CROSS JOIN generate_series(1,$3::int) g JOIN cs ON cs.rn=1+(g%300) WHERE l.id=$1`, semente, br.Hoje(), n); err != nil {
		t.Fatal(err)
	}
	inicio := time.Now()
	g := gerarRel(t, c, "/v1/relatorios/aging-a-receber?loja_id="+x.lojaA+"&per_page=50")
	if d := time.Since(inicio); d > 5*time.Second {
		t.Errorf("aging com %d títulos levou %s", n, d)
	}
	if total := valorCartao(t, g, "Total em aberto"); total != "300010.00" {
		t.Errorf("total: %s", total)
	}
	if g.Total != 301 || len(g.linhas()) != 50 {
		t.Errorf("clientes %d, linhas %d", g.Total, len(g.linhas()))
	}
}

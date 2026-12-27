package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"
)

// R-04: Contas a pagar, Contas a receber e Extrato.

type blocoRel struct {
	Titulo  string `json:"titulo"`
	Colunas []struct{ ID string }
	Linhas  [][]string `json:"linhas"`
}

func gerarBlocos(t *testing.T, c *client, path string) []blocoRel {
	t.Helper()
	r := c.do("GET", path, nil)
	expect(t, r, 200)
	var out struct {
		Blocos []blocoRel `json:"blocos"`
	}
	r.JSON(&out)
	return out.Blocos
}

func valorCartao(t *testing.T, r relResp, rotulo string) string {
	t.Helper()
	c := cartao(r, rotulo)
	if c == nil {
		t.Fatalf("sem o cartão %q: %+v", rotulo, r.Cartoes)
	}
	return c["valor"].(string)
}

func TestRelatoriosContasEExtrato(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R04")
	c := x.admin
	b := montarFin(t, c)
	hoje := relogioFixo(t).Format("2006-01-02")
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `UPDATE formas_pagamento SET taxa_banco=1.50,taxa_operadora=2 WHERE id=$1`, b.boleto); err != nil {
		t.Fatal(err)
	}
	r := c.do("POST", "/v1/clientes", clientePF("52998224725", "Ana Souza", "Salvador"))
	expect(t, r, 201)
	ana := r.M()["id"].(string)

	mk := func(cl *client, tipo string, base map[string]any) string {
		t.Helper()
		r := cl.do("POST", "/v1/financeiro/contas-a-"+tipo, base)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	baixar := func(tipo, id string, extra map[string]any) {
		t.Helper()
		expect(t, c.do("POST", "/v1/financeiro/contas-a-"+tipo+"/"+id+"/baixas", extra), 200)
	}
	// A receber: atrasada (Ana), quitada (Ana), baixa parcial, com juros e desconto e a que vence hoje.
	mk(c, "receber", b.receber(map[string]any{"descricao": "Venda atrasada", "vencimento": "2020-01-10", "valor": "100,00", "pessoa_id": ana}))
	quitada := mk(c, "receber", b.receber(map[string]any{"descricao": "Venda quitada", "vencimento": "2099-02-10", "valor": "400,00", "pessoa_id": ana}))
	parcial := mk(c, "receber", b.receber(map[string]any{"descricao": "Venda parcial", "vencimento": "2099-03-10", "valor": "50,00"}))
	mk(c, "receber", b.receber(map[string]any{"descricao": "Venda com ajuste", "vencimento": "2099-04-10", "valor": "200,00", "juros": "10,00", "desconto": "5,00"}))
	mk(c, "receber", b.receber(map[string]any{"descricao": "Venda de hoje", "vencimento": hoje, "valor": "70,00"}))
	baixar("receber", quitada, map[string]any{})
	baixar("receber", parcial, map[string]any{"valor": "20,00"})
	// A pagar: aluguel atrasado (com centro de custo) e luz quitada.
	mk(c, "pagar", b.pagar(map[string]any{"descricao": "Aluguel atrasado", "vencimento": "2020-02-10", "valor": "1.000,00", "centro_custo_id": b.centro}))
	luz := mk(c, "pagar", b.pagar(map[string]any{"descricao": "Conta de luz", "vencimento": "2099-05-10", "valor": "300,00", "plano_conta_id": b.despesa2}))
	baixar("pagar", luz, map[string]any{})
	// Transferência entre contas: dois lançamentos quitados que só aparecem com «Exibir transferências».
	expect(t, c.do("POST", "/v1/financeiro/transferencias", map[string]any{"conta_origem_id": b.conta2, "conta_destino_id": b.conta, "valor": "250,00", "forma_pagamento_id": b.din, "vencimento": "2026-11-08"}), 201)
	// Uma conta a receber na loja B (a conta bancária passa a valer nas duas lojas).
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO conta_bancaria_lojas(tenant_id,conta_id,loja_id) SELECT tenant_id,id,$2 FROM contas_bancarias WHERE id=$1 ON CONFLICT DO NOTHING`, b.conta, x.lojaB); err != nil {
		t.Fatal(err)
	}
	mk(x.adminB, "receber", b.receber(map[string]any{"descricao": "Venda da filial B", "vencimento": "2099-06-10", "valor": "90,00"}))

	periodo := "de=2000-01-01&ate=2100-01-01&loja_id=" + x.lojaA
	rec := "/v1/relatorios/contas-a-receber?" + periodo
	pag := "/v1/relatorios/contas-a-pagar?" + periodo
	ext := "/v1/relatorios/extrato?" + periodo

	// Contas a receber: total 100 + 400 + 50 + 205 + 70 = 825; já recebido 400 + 20; em aberto 100 + 30 + 205 + 70 = 405.
	g := gerarRel(t, c, rec)
	if g.Total != 5 || valorCartao(t, g, "A receber") != "405.00" || valorCartao(t, g, "Confirmado") != "420.00" || valorCartao(t, g, "Total") != "825.00" {
		t.Fatalf("receber: total %d %+v", g.Total, g.Cartoes)
	}
	if d := cartao(g, "A receber")["detalhe"].(string); d != "Receber hoje R$ 70,00 · Atrasados R$ 100,00" {
		t.Fatalf("detalhe do A receber: %q", d)
	}
	// Taxas: banco 1,50 × 5; operadora 2% de cada total (2,00 + 8,00 + 1,00 + 4,10 + 1,40).
	if d := cartao(g, "Total")["detalhe"].(string); d != "5 cobranças no período · Taxas banco R$ 7,50 · Taxas operadora R$ 16,50" {
		t.Fatalf("detalhe do Total: %q", d)
	}
	m := g.mapas()
	// ordem padrão: vencimento crescente
	if len(m) != 5 || m[0]["vencimento"] != "2020-01-10" || m[1]["vencimento"] != hoje || m[4]["vencimento"] != "2099-04-10" {
		t.Fatalf("ordem: %+v", m)
	}
	for _, l := range m {
		switch l["descricao"] {
		case "Venda atrasada":
			if l["situacao"] != "Atrasado" || l["valor"] != "100.00" || l["entidade"] != "Ana Souza" || l["cpf"] != "52998224725" && l["cpf"] != "529.982.247-25" || l["cnpj"] != "" {
				t.Fatalf("atrasada: %+v", l)
			}
		case "Venda quitada":
			if l["situacao"] != "Confirmado" {
				t.Fatalf("quitada: %+v", l)
			}
		case "Venda parcial":
			if l["situacao"] != "Em aberto" || l["valor_total"] != "50.00" {
				t.Fatalf("parcial: %+v", l)
			}
		case "Venda com ajuste":
			if l["valor"] != "200.00" || l["valor_total"] != "205.00" {
				t.Fatalf("ajuste: %+v", l)
			}
		}
	}
	// colunas opcionais, só as do receber
	g = gerarRel(t, c, rec+"&colunas=descricao,taxa_banco,taxa_operadora,juros,desconto,nfse,loja&detalhado=sim")
	if g.Total != 5 {
		t.Fatal("colunas opcionais")
	}
	expect(t, c.do("GET", pag+"&colunas=taxa_banco", nil), 422)

	// Contas a pagar: total −1000 − 300; pago −300; em aberto −1000, todo atrasado (a pagar sai negativo e vermelho).
	g = gerarRel(t, c, pag)
	if g.Total != 2 || valorCartao(t, g, "A pagar") != "-1000.00" || valorCartao(t, g, "Confirmado") != "-300.00" || valorCartao(t, g, "Total") != "-1300.00" {
		t.Fatalf("pagar: %d %+v", g.Total, g.Cartoes)
	}
	if d := cartao(g, "A pagar")["detalhe"].(string); d != "Pagar hoje R$ 0,00 · Atrasados R$ 1.000,00" {
		t.Fatalf("detalhe do A pagar: %q", d)
	}
	if m = g.mapas(); m[0]["descricao"] != "Aluguel atrasado" || m[1]["descricao"] != "Conta de luz" || m[1]["situacao"] != "Confirmado" {
		t.Fatalf("pagar linhas: %+v", m)
	}
	if m[0]["valor"] != "-1000.00" || m[0]["valor_total"] != "-1000.00" || m[1]["valor"] != "-300.00" || m[1]["valor_total"] != "-300.00" {
		t.Fatalf("pagar: valores das linhas devem sair negativos: %+v", m)
	}
	if csv := string(c.do("GET", "/v1/relatorios/contas-a-pagar/exportar?formato=csv&"+periodo, nil).Body); !strings.Contains(csv, "-1000.00") {
		t.Errorf("csv do contas a pagar: %q", csv)
	}
	// só o necessário: sem o filtro de loja, o padrão é a loja ativa; a venda da filial B nunca entra aqui
	if gerarRel(t, c, "/v1/relatorios/contas-a-receber?de=2000-01-01&ate=2100-01-01").Total != 5 {
		t.Error("loja ativa")
	}
	// transferências: escondidas por padrão, visíveis com a caixa marcada
	if g = gerarRel(t, c, pag+"&exibir_transferencias=sim"); g.Total != 3 {
		t.Errorf("pagar com transferências: %d", g.Total)
	}
	// detalhado=nao: só os cartões
	if g = gerarRel(t, c, pag+"&detalhado=nao"); len(g.Cartoes) != 3 || len(g.linhas()) != 0 {
		t.Errorf("sem detalhe: %+v", g)
	}

	// Extrato: Entradas e Saídas são as baixas do período (420 recebido, 300 pago); Saldo = 120; previsto = 120 + o que está
	// em aberto no período (30 + 100 + 205 + 70 − 1000 = −595) = −475.
	g = gerarRel(t, c, ext)
	if g.Total != 7 || valorCartao(t, g, "Quantidade") != "7" || valorCartao(t, g, "Entradas") != "420.00" || valorCartao(t, g, "Saídas") != "-300.00" ||
		valorCartao(t, g, "Saldo") != "120.00" || valorCartao(t, g, "Saldo previsto") != "-475.00" {
		t.Fatalf("extrato: %d %+v", g.Total, g.Cartoes)
	}
	if len(g.Cartoes) != 6 {
		t.Fatalf("o extrato tem seis cartões: %+v", g.Cartoes)
	}
	// Saldo anterior só entra no Saldo e no previsto com a caixa marcada.
	anterior := valorCartao(t, g, "Saldo anterior")
	gs := gerarRel(t, c, ext+"&saldo_anterior=sim")
	ant := decimal.RequireFromString(anterior)
	if valorCartao(t, gs, "Saldo anterior") != anterior || !decimal.RequireFromString(valorCartao(t, gs, "Saldo")).Equal(ant.Add(decimal.NewFromInt(120))) ||
		!decimal.RequireFromString(valorCartao(t, gs, "Saldo previsto")).Equal(ant.Add(decimal.NewFromInt(-475))) {
		t.Fatalf("saldo anterior %s: %+v", anterior, gs.Cartoes)
	}
	m = g.mapas()
	for _, l := range m {
		switch l["descricao"] {
		case "Aluguel atrasado":
			if l["valor"] != "-1000.00" || l["situacao"] != "Atrasado" || l["data"] != "2020-02-10" {
				t.Fatalf("aluguel: %+v", l)
			}
		case "Venda quitada":
			// quitado: a data é a da baixa
			if l["valor"] != "400.00" || l["situacao"] != "Confirmado" || l["data"] != hoje {
				t.Fatalf("quitada: %+v", l)
			}
		}
	}
	if m[0]["data"] != "2020-01-10" {
		t.Fatalf("ordem do extrato: %+v", m[0])
	}
	// Abas: Lançamentos e Totais por entidade (maior valor absoluto primeiro; «(sem entidade)» por último).
	bl := gerarBlocos(t, c, ext)
	if len(bl) != 2 || bl[0].Titulo != "Lançamentos" || bl[1].Titulo != "Totais por entidade" || len(bl[1].Linhas) != 2 {
		t.Fatalf("blocos: %+v", bl)
	}
	if l := bl[1].Linhas; l[0][0] != "Ana Souza" || l[0][1] != "2" || l[0][2] != "500.00" || l[1][0] != "(sem entidade)" || l[1][1] != "5" || l[1][2] != "-975.00" {
		t.Fatalf("totais por entidade: %+v", l)
	}
	// Transferências no extrato: entram os dois lados e o Saldo não muda (+250 − 250).
	g = gerarRel(t, c, ext+"&exibir_transferencias=sim")
	if g.Total != 9 || valorCartao(t, g, "Entradas") != "670.00" || valorCartao(t, g, "Saídas") != "-550.00" || valorCartao(t, g, "Saldo") != "120.00" || valorCartao(t, g, "Saldo previsto") != "-475.00" {
		t.Fatalf("extrato com transferências: %d %+v", g.Total, g.Cartoes)
	}

	// Filtros do Extrato.
	conta := func(q string) int { return gerarRel(t, c, ext+q).Total }
	for q, n := range map[string]int{
		"&movimentacao=pagamentos": 2, "&movimentacao=recebimentos": 5, "&situacao=atrasado": 2, "&situacao=confirmado": 2, "&situacao=aberto": 3,
		"&entidade=cliente": 2, "&entidade=outros": 5, "&entidade=fornecedor": 0, "&nome=ana": 2, "&descricao=alug": 1, "&valor_de=300": 3, "&valor_ate=70,00": 2,
		"&centro_custo_id=" + b.centro: 1, "&plano_conta_id=" + b.despesa2: 1, "&conta_bancaria_id=" + b.conta2: 0, "&forma_id=" + b.din: 0, "&forma_id=" + b.boleto: 7,
		"&competencia_de=2027-01-01": 0, "&competencia_ate=2026-12-31": 7,
	} {
		if got := conta(q); got != n {
			t.Errorf("extrato %s: esperava %d, veio %d", q, n, got)
		}
	}
	// O período do extrato usa a data do movimento: quitado = a da baixa; em aberto = o vencimento.
	if n := gerarRel(t, c, "/v1/relatorios/extrato?loja_id="+x.lojaA+"&de=2099-01-01&ate=2099-12-31").Total; n != 2 {
		t.Errorf("extrato de 2099: %d", n)
	}
	// Mesmos filtros nos dois relatórios de contas.
	if gerarRel(t, c, rec+"&situacao=atrasado").Total != 1 || gerarRel(t, c, pag+"&centro_custo_id="+b.centro).Total != 1 || gerarRel(t, c, rec+"&entidade=cliente").Total != 2 {
		t.Error("filtros de contas")
	}
	expect(t, c.do("GET", ext+"&valor_de=abc", nil), 422)
	expect(t, c.do("GET", ext+"&movimentacao=xyz", nil), 422)
	expect(t, c.do("GET", rec+"&movimentacao=pagamentos", nil), 422) // só o extrato tem
	expect(t, c.do("GET", ext+"&conta_bancaria_id=00000000-0000-4000-8000-000000000001", nil), 422)

	// Exportação: as mesmas linhas e colunas.
	csv := string(c.do("GET", "/v1/relatorios/extrato/exportar?formato=csv&"+periodo, nil).Body)
	if !strings.Contains(csv, "Aluguel atrasado") || !strings.Contains(csv, "-1000.00") || strings.Contains(csv, "filial B") {
		t.Errorf("csv do extrato: %q", csv)
	}

	// Loja: quem só tem a A não vê a B e leva 403 se pedir; «todas» vale só para as dele; o admin soma as duas.
	soFin := []string{"relatorios.financeiro.ver", "financeiro.pagar.ver", "financeiro.receber.ver"}
	u := usuarioComLojas(t, h, c, "R04 Loja A", soFin, []string{x.lojaA})
	ehProblema403(t, u.do("GET", "/v1/relatorios/contas-a-receber?loja_id="+x.lojaB, nil), "receber na loja B")
	ehProblema403(t, u.do("GET", "/v1/relatorios/extrato/exportar?formato=csv&loja_id="+x.lojaB, nil), "extrato da loja B")
	if n := gerarRel(t, u, "/v1/relatorios/contas-a-receber?de=2000-01-01&ate=2100-01-01&loja_id=todas").Total; n != 5 {
		t.Errorf("todas para quem só tem a A: %d", n)
	}
	if n := gerarRel(t, c, "/v1/relatorios/contas-a-receber?de=2000-01-01&ate=2100-01-01&loja_id=todas").Total; n != 6 {
		t.Errorf("todas para o administrador: %d", n)
	}
	if n := gerarRel(t, x.adminB, "/v1/relatorios/contas-a-receber?de=2000-01-01&ate=2100-01-01").Total; n != 1 {
		t.Errorf("loja B: %d", n)
	}

	// Permissões: com só a de pagar, o catálogo mostra Contas a pagar; receber e extrato dão 403.
	p := usuarioComLojas(t, h, c, "R04 So Pagar", []string{"relatorios.financeiro.ver", "financeiro.pagar.ver"}, []string{x.lojaA})
	ids := strings.Join(idsCatalogo(t, p), ",")
	if !strings.Contains(ids, "contas-a-pagar") || strings.Contains(ids, "contas-a-receber") || strings.Contains(ids, "extrato") {
		t.Errorf("catálogo de quem só vê pagar: %s", ids)
	}
	expect(t, p.do("GET", "/v1/relatorios/contas-a-pagar", nil), 200)
	expect(t, p.do("GET", "/v1/relatorios/contas-a-receber", nil), 403)
	expect(t, p.do("GET", "/v1/relatorios/extrato", nil), 403)
	// sem a permissão de relatórios financeiros não basta a do módulo
	q := usuarioComLojas(t, h, c, "R04 Sem Relatorios", []string{"financeiro.pagar.ver", "financeiro.receber.ver"}, []string{x.lojaA})
	expect(t, q.do("GET", "/v1/relatorios/extrato", nil), 403)

	// Outra empresa não enxerga nada disto, nem por id de filtro.
	o, _ := h.empresa("R04 Outra")
	for _, id := range []string{"contas-a-pagar", "contas-a-receber", "extrato"} {
		if n := gerarRel(t, o, "/v1/relatorios/"+id+"?de=2000-01-01&ate=2100-01-01").Total; n != 0 {
			t.Errorf("%s da outra empresa: %d", id, n)
		}
	}
	expect(t, o.do("GET", "/v1/relatorios/extrato?conta_bancaria_id="+b.conta, nil), 422)
	expect(t, o.do("GET", "/v1/relatorios/contas-a-pagar?plano_conta_id="+b.despesa, nil), 422)

	// MCP: o mesmo service, pelo gerar_relatorio.
	s := h.sessaoMCP(t, c)
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "gerar_relatorio", Arguments: map[string]any{"id": "extrato", "filtros": map[string]string{"de": "2000-01-01", "ate": "2100-01-01", "loja_id": x.lojaA}}})
	if err != nil || res.IsError {
		t.Fatalf("gerar_relatorio extrato: %v %v", err, textoMCP(res))
	}
	var viaMCP relResp
	if err := json.Unmarshal([]byte(textoMCP(res)), &viaMCP); err != nil {
		t.Fatal(err)
	}
	if viaMCP.Total != 7 || valorCartao(t, viaMCP, "Saldo") != "120.00" {
		t.Errorf("extrato pelo MCP: %v", textoMCP(res))
	}
}

// R-04: o Extrato fecha com o saldo anterior: Entradas, Saídas e Saldo vêm das baixas do período (por data e pela conta da baixa).
func TestRelatoriosExtratoBaixas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R04B")
	c := x.admin
	b := montarFin(t, c)
	ext := "/v1/relatorios/extrato?loja_id=" + x.lojaA + "&de=2026-06-01&ate=2026-06-30"
	dec := decimal.RequireFromString
	cartoes := func(q string) relResp { return gerarRel(t, c, ext+q) }
	confere := func(rot, q string, g relResp, esperado string) {
		t.Helper()
		if v := valorCartao(t, g, rot); !dec(v).Equal(dec(esperado)) {
			t.Errorf("%s (%s): esperava %s, veio %s: %+v", rot, q, esperado, v, g.Cartoes)
		}
	}
	// saldo anterior antes de qualquer lançamento = só os saldos iniciais
	qc1, qc2 := "&conta_bancaria_id="+b.conta, "&conta_bancaria_id="+b.conta2
	ant0 := map[string]decimal.Decimal{}
	for _, q := range []string{"", qc1, qc2} {
		ant0[q] = dec(valorCartao(t, cartoes(q), "Saldo anterior"))
	}

	mk := func(tipo string, base map[string]any) string {
		t.Helper()
		var r resp
		if tipo == "receber" {
			r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(base))
		} else {
			r = c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(base))
		}
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	baixa := func(tipo, id string, extra map[string]any) {
		t.Helper()
		expect(t, c.do("POST", "/v1/financeiro/contas-a-"+tipo+"/"+id+"/baixas", extra), 200)
	}
	// A: 100 a receber, 40 antes do período e 60 dentro.
	a := mk("receber", map[string]any{"descricao": "A duas baixas", "vencimento": "2026-05-10", "valor": "100,00"})
	baixa("receber", a, map[string]any{"data": "2026-05-20", "valor": "40,00"})
	baixa("receber", a, map[string]any{"data": "2026-06-10", "valor": "60,00"})
	// B: vence antes do período e leva uma baixa parcial dentro dele; o resto fica em aberto (vencimento fora: sem projeção).
	bb := mk("receber", map[string]any{"descricao": "B parcial", "vencimento": "2026-05-15", "valor": "200,00"})
	baixa("receber", bb, map[string]any{"data": "2026-06-05", "valor": "50,00"})
	// C: a pagar em aberto no período (projeção −80). D: baixada e estornada (volta a ser projeção −30, sem realizado).
	mk("pagar", map[string]any{"descricao": "C aberta", "vencimento": "2026-06-20", "valor": "80,00"})
	d := mk("pagar", map[string]any{"descricao": "D estornada", "vencimento": "2026-06-12", "valor": "30,00"})
	baixa("pagar", d, map[string]any{"data": "2026-06-12"})
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+d+"/cancelar-confirmacao", map[string]any{}), 200)
	// E: lançamento na conta 1, mas a baixa entrou na conta 2.
	e := mk("receber", map[string]any{"descricao": "E outra conta", "vencimento": "2026-06-15", "valor": "500,00"})
	baixa("receber", e, map[string]any{"data": "2026-06-15", "conta_bancaria_id": b.conta2})
	// F: pagamento quitado dentro do período.
	f := mk("pagar", map[string]any{"descricao": "F paga", "vencimento": "2026-06-02", "valor": "20,00"})
	baixa("pagar", f, map[string]any{"data": "2026-06-03"})

	// Todas as contas: entradas 60 + 50 + 500; saídas 20; saldo 590; em aberto no período −110; anterior + 40 da baixa de A.
	g := cartoes("")
	confere("Entradas", "", g, "610")
	confere("Saídas", "", g, "-20")
	confere("Saldo", "", g, "590")
	confere("Saldo anterior", "", g, ant0[""].Add(dec("40")).String())
	confere("Saldo previsto", "", g, "480")
	if g.Total != 6 {
		t.Errorf("linhas: %d", g.Total)
	}
	for _, l := range g.mapas() {
		switch l["descricao"] {
		case "A duas baixas":
			if l["valor"] != "60.00" || l["data"] != "2026-06-10" {
				t.Errorf("A: %+v", l)
			}
		case "B parcial":
			if l["valor"] != "50.00" || l["data"] != "2026-06-05" {
				t.Errorf("B: %+v", l)
			}
		case "D estornada":
			if l["valor"] != "-30.00" || l["situacao"] != "Atrasado" {
				t.Errorf("D: %+v", l)
			}
		}
	}
	// Com o saldo anterior: Saldo = anterior + saldo do período; nada é contado duas vezes.
	ant := ant0[""].Add(dec("40"))
	q := "&saldo_anterior=sim"
	g = cartoes(q)
	confere("Saldo", q, g, ant.Add(dec("590")).String())
	confere("Saldo previsto", q, g, ant.Add(dec("480")).String())
	confere("Entradas", q, g, "610")

	// Conta 2: só a baixa de E entrou nela; o lançamento é da conta 1, então não há projeção aqui.
	q = qc2 + "&saldo_anterior=sim"
	g = cartoes(q)
	confere("Entradas", q, g, "500")
	confere("Saldo", q, g, ant0[qc2].Add(dec("500")).String())
	confere("Saldo previsto", q, g, ant0[qc2].Add(dec("500")).String())
	if g.Total != 1 {
		t.Errorf("conta 2: %d linhas", g.Total)
	}
	// Conta 1: A (60), B (50) e a saída F; E não entra; em aberto −110.
	g = cartoes(qc1)
	confere("Entradas", qc1, g, "110")
	confere("Saídas", qc1, g, "-20")
	confere("Saldo", qc1, g, "90")
	confere("Saldo anterior", qc1, g, ant0[qc1].Add(dec("40")).String())
	confere("Saldo previsto", qc1, g, "-20")
	if g.Total != 5 {
		t.Errorf("conta 1: %d linhas", g.Total)
	}
	// Julho: nada realizado; o saldo anterior já soma todas as baixas até 30/06 e o Saldo é só ele.
	g = gerarRel(t, c, "/v1/relatorios/extrato?loja_id="+x.lojaA+"&de=2026-07-01&ate=2026-07-31&saldo_anterior=sim")
	confere("Entradas", "julho", g, "0")
	confere("Saldo anterior", "julho", g, ant0[""].Add(dec("630")).String())
	confere("Saldo", "julho", g, valorCartao(t, g, "Saldo anterior"))
}

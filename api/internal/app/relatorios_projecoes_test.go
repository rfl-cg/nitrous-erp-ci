package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/relatorios"
)

// LX-14f: Projeções (fechamento do mês, caixa em 90 dias em 3 cenários, ponto de equilíbrio e «E se»), sobre o fluxo, o aging e as
// despesas recorrentes. As datas são fixas (2099-03-10 como data de partida): o resultado não depende do dia em que o teste roda.

const projecoesBase = "?data_base=2099-03-10&loja_id=todas"

type projecoesCenario struct {
	cenarioLojas
	b finBase
}

func montarProjecoes(t *testing.T, h *harness) projecoesCenario {
	t.Helper()
	x := novoCenarioLojas(t, h, "Projeções LX14f")
	b := montarFin(t, x.admin)
	// a conta bancária passa a valer também na loja B (regra conta × loja)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO conta_bancaria_lojas(tenant_id,conta_id,loja_id) SELECT tenant_id,id,$2 FROM contas_bancarias WHERE id=$1 ON CONFLICT DO NOTHING`, b.conta, x.lojaB); err != nil {
		t.Fatal(err)
	}
	r := x.admin.do("POST", "/v1/clientes", clientePF("52998224725", "Cliente Projecoes", "Salvador"))
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	receber := func(c *client, venc, valor string) string {
		r := c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"competencia": "2099-03-01", "vencimento": venc, "valor": valor, "pessoa_id": cli}))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	pagar := func(c *client, venc, valor string) string {
		r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"competencia": "2099-03-01", "vencimento": venc, "valor": valor}))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	receber(x.admin, "2099-03-05", "1.000,00") // vencido na data de partida
	receber(x.admin, "2099-03-20", "2.000,00")
	pagar(x.admin, "2099-03-12", "800,00")
	// o que já entrou e saiu no mês; o cliente pagou com 1 dia de atraso: o atraso médio do aging é 1
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-receber/"+receber(x.admin, "2099-03-02", "400,00")+"/baixas", map[string]any{"data": "2099-03-03"}), 200)
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-pagar/"+pagar(x.admin, "2099-03-04", "150,00")+"/baixas", map[string]any{"data": "2099-03-04"}), 200)
	// uma despesa da loja B (o administrador logado na B)
	pagar(x.adminB, "2099-03-12", "5.000,00")
	return projecoesCenario{x, b}
}

// blocoProj devolve as linhas de um bloco do resultado pelo título, cada uma por id de coluna.
func blocoProj(t *testing.T, r relResp, titulo string) []map[string]string {
	t.Helper()
	for _, b := range r.Blocos {
		if b.Titulo == titulo || strings.HasPrefix(b.Titulo, titulo) {
			var out []map[string]string
			for _, l := range b.Linhas {
				m := map[string]string{}
				for i, c := range b.Colunas {
					m[c.ID] = l[i]
				}
				out = append(out, m)
			}
			return out
		}
	}
	t.Fatalf("sem o bloco %q em %+v", titulo, r.Blocos)
	return nil
}

func TestRelatorioProjecoes(t *testing.T) {
	h := setup(t)
	x := montarProjecoes(t, h)
	c := x.admin
	soA := "?data_base=2099-03-10&loja_id=" + x.lojaA

	// fechamento do mês, só a loja A: recebeu 400 e pagou 150; falta o que está lançado até o dia 31 (o cenário esperado atrasa 1 dia:
	// o vencido entra no dia 11 e o de 20/03, no dia 21)
	r := gerarRel(t, c, "/v1/relatorios/projecoes"+soA)
	m := r.mapas()
	if len(m) != 3 || m[0]["linha"] != "Receitas" || m[0]["ate_hoje"] != "400.00" || m[0]["falta"] != "3000.00" || m[0]["projetado"] != "3400.00" ||
		m[1]["linha"] != "Despesas" || m[1]["ate_hoje"] != "150.00" || m[1]["falta"] != "800.00" || m[1]["projetado"] != "950.00" ||
		m[2]["linha"] != "Resultado" || m[2]["ate_hoje"] != "250.00" || m[2]["falta"] != "2200.00" || m[2]["projetado"] != "2450.00" {
		t.Fatalf("fechamento: %+v", m)
	}
	if valorCartao(t, r, "Resultado do mês, projetado") != "2450.00" || valorCartao(t, r, "Atraso médio de pagamento") != "1" {
		t.Fatalf("cartões: %+v", r.Cartoes)
	}

	// caixa em 90 dias: 13 pontos (as semanas e o último dia), de 16/03 a 07/06
	sem := blocoProj(t, r, "Caixa em 90 dias")
	if len(sem) != 13 || sem[0]["ate"] != "2099-03-16" || sem[12]["ate"] != "2099-06-07" {
		t.Fatalf("semanas: %+v", sem)
	}
	// três cenários: o otimista e o esperado recebem tudo no horizonte; o pessimista perde 5% dos 3.000
	cen := blocoProj(t, r, "Cenários")
	if len(cen) != 3 || cen[0]["cenario"] != "Pessimista" || cen[1]["cenario"] != "Esperado" || cen[2]["cenario"] != "Otimista" {
		t.Fatalf("cenários: %+v", cen)
	}
	final := func(i int) decimal.Decimal { return decimal.RequireFromString(cen[i]["final"]) }
	if !final(1).Equal(final(2)) || !final(1).Sub(final(0)).Equal(decimal.RequireFromString("150")) {
		t.Fatalf("saldos finais: %s %s %s", final(0), final(1), final(2))
	}
	if !strings.Contains(cen[1]["premissa"], "1 dias") {
		t.Fatalf("premissa do esperado: %s", cen[1]["premissa"])
	}

	// as lojas: «todas» soma a despesa de 5.000 da loja B; o usuário só da A não a vê
	todas := gerarRel(t, c, "/v1/relatorios/projecoes"+projecoesBase)
	if tm := todas.mapas(); tm[1]["projetado"] != "5950.00" {
		t.Fatalf("todas as lojas: %+v", tm)
	}

	// «E se»: vendas −50% e despesas +10% mudam só o que falta
	se := gerarRel(t, c, "/v1/relatorios/projecoes"+soA+"&vendas_pct=-50&despesas_pct=10")
	linhas := blocoProj(t, se, "E se")
	if len(linhas) < 5 || !strings.Contains(linhas[1]["base"], "3.400,00") || !strings.Contains(linhas[1]["hipotese"], "1.900,00") ||
		!strings.Contains(linhas[2]["hipotese"], "1.030,00") || !strings.Contains(linhas[0]["hipotese"], "870,00") {
		t.Fatalf("E se: %+v", linhas)
	}
	// o fechamento da tela é o de sempre; a hipótese fica no bloco «E se»
	if se.mapas()[0]["projetado"] != "3400.00" {
		t.Fatalf("a tabela principal não muda com a hipótese: %+v", se.mapas())
	}

	// ponto de equilíbrio: sem vendas no histórico não há margem; com custos fixos informados continua indisponível
	eq := blocoProj(t, gerarRel(t, c, "/v1/relatorios/projecoes"+soA+"&custos_fixos=10.000,00"), "Ponto de equilíbrio")
	if len(eq) != 1 || eq[0]["valor"] != "indisponível" || !strings.Contains(eq[0]["detalhe"], "Sem vendas") {
		t.Fatalf("equilíbrio: %+v", eq)
	}

	// filtros inválidos
	// soA já traz data_base: repetir o parâmetro valeria o primeiro, então a data inválida troca a de soA
	for _, q := range []string{soA + "&vendas_pct=abc", soA + "&vendas_pct=600", soA + "&despesas_pct=-101", soA + "&custos_fixos=-1", "?data_base=amanha&loja_id=" + x.lojaA} {
		if r := c.do("GET", "/v1/relatorios/projecoes"+q, nil); r.Status != 422 {
			t.Errorf("filtro inválido %q: esperava 422, veio %d", q, r.Status)
		}
	}
}

func TestRelatorioProjecoesPermissoesELojas(t *testing.T) {
	h := setup(t)
	x := montarProjecoes(t, h)
	todas := []string{"relatorios.financeiro.ver", "financeiro.relatorios.ver", "financeiro.receber.ver", "financeiro.pagar.ver"}
	q := "/v1/relatorios/projecoes?data_base=2099-03-10&loja_id=" + x.lojaA
	// as quatro permissões são exigidas (antes de validar o filtro)
	for i := range todas {
		sem := append(append([]string{}, todas[:i]...), todas[i+1:]...)
		u := usuarioComLojas(t, h, x.admin, "Sem "+todas[i], sem, []string{x.lojaA})
		expect(t, u.do("GET", q, nil), 403)
		expect(t, u.do("GET", q+"&vendas_pct=abc", nil), 403)
		for _, id := range idsCatalogo(t, u) {
			if id == "projecoes" {
				t.Errorf("projecoes aparece no catálogo sem %s", todas[i])
			}
		}
	}
	soA := usuarioComLojas(t, h, x.admin, "Projeções So A", todas, []string{x.lojaA})
	expect(t, soA.do("GET", q, nil), 200)
	expect(t, soA.do("GET", strings.Replace(q, x.lojaA, x.lojaB, 1), nil), 403)
	// «todas» vale só as lojas do usuário: a despesa de 5.000 da loja B não entra, e sem permissão de custos não há ponto de equilíbrio
	r := gerarRel(t, soA, "/v1/relatorios/projecoes?data_base=2099-03-10&loja_id=todas")
	if r.mapas()[1]["projetado"] != "950.00" {
		t.Fatalf("lojas permitidas: %+v", r.mapas())
	}
	for _, b := range r.Blocos {
		if strings.HasPrefix(b.Titulo, "Ponto de equilíbrio") {
			t.Fatalf("o ponto de equilíbrio aparece sem a permissão de custos")
		}
	}
	for _, ct := range r.Cartoes {
		if strings.HasPrefix(ct["rotulo"].(string), "Ponto de equilíbrio") {
			t.Fatalf("o cartão do equilíbrio aparece sem a permissão de custos")
		}
	}
	// outra empresa não vê nada
	outra, _ := h.empresa("Projeções Outra")
	if m := gerarRel(t, outra, "/v1/relatorios/projecoes?data_base=2099-03-10&loja_id=todas").mapas(); m[0]["projetado"] != "0.00" || m[1]["projetado"] != "0.00" {
		t.Fatalf("vazamento entre empresas: %+v", m)
	}
}

func TestRelatorioProjecoesMCP(t *testing.T) {
	h := setup(t)
	x := montarProjecoes(t, h)
	sess := h.sessaoMCPNome(t, x.admin, "Projeções")
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "projecao_financeira", Arguments: map[string]any{"data_base": "2099-03-10", "loja_id": x.lojaA}})
	if err != nil || res.IsError {
		t.Fatalf("MCP: %v %v", err, res)
	}
	var got relatorios.RelatorioResultado
	if err := json.Unmarshal([]byte(textoMCP(res)), &got); err != nil {
		t.Fatal(err)
	}
	var resultado string
	for _, ct := range got.Cartoes {
		if ct.Rotulo == "Resultado do mês, projetado" {
			resultado = ct.Valor
		}
	}
	if got.ID != "projecoes" || resultado != "2450.00" || len(got.Blocos) < 4 {
		t.Fatalf("MCP: id %s, resultado %s, %d blocos", got.ID, resultado, len(got.Blocos))
	}
	// o mesmo cálculo da API HTTP
	http := gerarRel(t, x.admin, "/v1/relatorios/projecoes?data_base=2099-03-10&loja_id="+x.lojaA)
	if valorCartao(t, http, "Resultado do mês, projetado") != resultado {
		t.Fatalf("HTTP e MCP divergem: %s x %s", valorCartao(t, http, "Resultado do mês, projetado"), resultado)
	}
}

// financeiro-55: os próximos 3 meses são a média dos 3 últimos meses fechados, com o erro da mesma conta no passado.
func TestRelatorioProjecoesProximosMeses(t *testing.T) {
	h := setup(t)
	x := montarProjecoes(t, h) // só tem movimento no mês da data de partida
	c := x.admin
	q := "/v1/relatorios/projecoes?data_base=2025-03-10&loja_id=" + x.lojaA
	if l := blocoProj(t, gerarRel(t, c, q), "Próximos 3 meses"); len(l) != 1 || !strings.Contains(l[0]["aviso"], "Sem histórico") {
		t.Fatalf("sem histórico: %+v", l)
	}
	// recebimentos de agosto/2024 a fevereiro/2025: 100, 200, … 700; um pagamento de 10 em cada mês
	for i, mes := range []string{"2024-08", "2024-09", "2024-10", "2024-11", "2024-12", "2025-01", "2025-02"} {
		r := c.do("POST", "/v1/financeiro/contas-a-receber", x.b.receber(map[string]any{"competencia": mes + "-01", "vencimento": mes + "-15", "valor": decimal.NewFromInt(int64(100 * (i + 1))).String()}))
		expect(t, r, 201)
		expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+r.M()["id"].(string)+"/baixas", map[string]any{"data": mes + "-15"}), 200)
		r = c.do("POST", "/v1/financeiro/contas-a-pagar", x.b.pagar(map[string]any{"competencia": mes + "-01", "vencimento": mes + "-20", "valor": "10"}))
		expect(t, r, 201)
		expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+r.M()["id"].(string)+"/baixas", map[string]any{"data": mes + "-20"}), 200)
	}
	rel := gerarRel(t, c, q)
	l := blocoProj(t, rel, "Próximos 3 meses")
	if len(l) != 3 || l[0]["mes"] != "04/2025" || l[2]["mes"] != "06/2025" || l[0]["receitas"] != "600.00" || l[0]["despesas"] != "10.00" || l[0]["resultado"] != "590.00" ||
		l[0]["testes"] != "3" || l[2]["testes"] != "1" || !strings.Contains(l[0]["erro_receitas"], "300,00 (50%)") || !strings.Contains(l[2]["erro_receitas"], "500,00 (71%)") {
		t.Fatalf("próximos meses: %+v", l)
	}
	if r := c.do("GET", q, nil); !strings.Contains(string(r.Body), "são uma estimativa") {
		t.Fatalf("aviso: %s", r.Body)
	}
	// partida no futuro: o mês em curso e os que ainda vêm não entram como meses fechados de zero; a distância fica grande
	// demais para conferir o erro. A história anda com o relógio: os 3 meses fechados antes de hoje e um valor no mês em curso.
	hoje := relogioFixo(t)
	for k := range 4 {
		dia := time.Date(hoje.Year(), hoje.Month()-time.Month(k), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
		valor := "300"
		if k == 0 {
			valor = "9000" // mês em curso: não pode entrar
		}
		r := c.do("POST", "/v1/financeiro/contas-a-receber", x.b.receber(map[string]any{"competencia": dia, "vencimento": dia, "valor": valor}))
		expect(t, r, 201)
		expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+r.M()["id"].(string)+"/baixas", map[string]any{"data": dia}), 200)
	}
	l = blocoProj(t, gerarRel(t, c, "/v1/relatorios/projecoes?data_base=2099-03-10&loja_id="+x.lojaA), "Próximos 3 meses")
	if len(l) != 3 || l[0]["mes"] != "04/2099" || l[0]["receitas"] != "300.00" || l[0]["testes"] != "0" || l[0]["erro_receitas"] != "ainda sem meses suficientes para medição" {
		t.Fatalf("partida no futuro: %+v", l)
	}
}

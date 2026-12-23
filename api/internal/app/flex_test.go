package app_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/eventos"
)

// CRM-G11: saldo flex do vendedor (livro-razão imutável, % do faturado, crédito acima da tabela, consumo pelo desconto além do
// teto, ajuste do gestor, zeragem mensal, concorrência e isolamento).

type cenarioFlex struct {
	k        cenarioCampo
	admin    *client
	vendedor *client
	vendId   string // funcionário do vendedor
	tenant   string
	grupo    string // grupo de acesso «Vendedor flex»
}

func montarFlex(t *testing.T, h *harness, nome string, ligar bool, verbaPct string) cenarioFlex {
	t.Helper()
	k := montarCampo(t, h, nome)
	c := k.dono
	g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Vendedor flex", "permissoes": []string{"vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.orcamentos.editar", "vendas.orcamentos.excluir",
		"vendas.vendas.ver", "vendas.vendas.criar", "vendas.vendas.editar", "vendas.vendas.excluir", "itens.produtos.ver", "cadastros.clientes.ver"}})
	expect(t, g, 201)
	vend := g.M()["id"].(string)
	slug := strings.ToLower(strings.ReplaceAll(nome, " ", ""))
	r := c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Paulo Flex", "email": "paulo@" + slug + ".nitrous.test", "lojas": []string{k.loja},
		"desconto_max_pct": "10", "acesso": map[string]any{"permitir": true, "grupo_id": vend, "senha": "vendedor-123"}})
	expect(t, r, 201)
	x := cenarioFlex{k: k, admin: c, vendId: r.M()["id"].(string), grupo: vend}
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Marta Gerente", "email": "marta@" + slug + ".nitrous.test", "lojas": []string{k.loja}, "codigo_gerente": "7070", "acesso": map[string]any{"permitir": false}}), 201)
	x.vendedor = login(t, h, "paulo@"+slug+".nitrous.test", "vendedor-123")
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT t.id::text FROM tenants t WHERE t.nome = $1`, nome).Scan(&x.tenant); err != nil {
		t.Fatal(err)
	}
	if ligar {
		expect(t, c.do("PUT", "/v1/vendas-flex/config", map[string]any{"ativo": true, "verba_pct": verbaPct, "credita_acima_tabela": true}), 200)
	}
	return x
}

func (x cenarioFlex) ajustar(t *testing.T, valor, motivo string) {
	t.Helper()
	expect(t, x.admin.do("POST", "/v1/vendas-flex/ajustes", map[string]any{"funcionario_id": x.vendId, "valor": valor, "motivo": motivo}), 201)
}

func (x cenarioFlex) saldo(t *testing.T) string {
	t.Helper()
	r := x.vendedor.do("GET", "/v1/vendas-flex/saldo", nil)
	expect(t, r, 200)
	return r.M()["saldo"].(string)
}

// pedido: 2 × Arroz (tabela 15,60) com o desconto percentual pedido; teto do vendedor = 10%.
func (x cenarioFlex) corpo(desc string) map[string]any {
	return map[string]any{"cliente_id": x.k.x.cliente, "data": "2026-11-08", "condicao": "avista",
		"itens": []map[string]any{{"item_id": x.k.x.arroz, "quantidade": "2", "desconto": desc, "desconto_tipo": "percentual"}}}
}

func TestFlexDesligadoPorPadraoPedeCodigoDeGerente(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Desligado", false, "0")
	r := x.vendedor.do("GET", "/v1/vendas-flex/saldo", nil)
	expect(t, r, 200)
	if r.M()["ativo"] != false {
		t.Fatalf("flex deveria nascer desligado: %s", r.Body)
	}
	// com saldo no livro, mas o flex desligado, o desconto acima do teto continua pedindo o código. O ajuste exige o flex ligado:
	// liga, lança a verba e desliga de novo (o saldo fica no livro).
	flex := func(ativo bool) {
		expect(t, x.admin.do("PUT", "/v1/vendas-flex/config", map[string]any{"ativo": ativo, "verba_pct": "0", "credita_acima_tabela": true}), 200)
	}
	flex(true)
	x.ajustar(t, "100", "Verba de teste")
	flex(false)
	r = x.vendedor.do("POST", "/v1/orcamentos", x.corpo("20"))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "código de gerente") || strings.Contains(string(r.Body), "saldo flex") {
		t.Fatalf("flex desligado muda a mensagem: %s", r.Body)
	}
	r = x.vendedor.do("GET", "/v1/campo/regras", nil)
	expect(t, r, 200)
	if r.M()["saldo_flex"] != nil {
		t.Fatalf("o campo não mostra saldo com o flex desligado: %s", r.Body)
	}
}

func TestFlexSaldoCobreODescontoSemCodigoERegistraNoExtrato(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Consumo", true, "0")
	x.ajustar(t, "5,00", "Verba inicial")

	// 20% sobre R$ 31,20 = R$ 6,24; o teto de 10% cobre 3,12; o excesso (3,12) sai do saldo, sem código de gerente
	r := x.vendedor.do("POST", "/v1/orcamentos", x.corpo("20"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if f, _ := r.M()["flex"].(map[string]any); f == nil || f["consumo"] != "3.12" || f["saldo_apos"] != "1.88" {
		t.Fatalf("efeito do flex no pedido: %s", r.Body)
	}
	if s := x.saldo(t); s != "1.88" {
		t.Fatalf("saldo depois do consumo: %s", s)
	}

	// o saldo (1,88) não cobre outro excesso de 3,12: recusa e diz o saldo; o código de gerente libera sem gastar o saldo
	r = x.vendedor.do("POST", "/v1/orcamentos", x.corpo("20"))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "saldo flex é de R$ 1,88") {
		t.Fatalf("a recusa deveria dizer o saldo: %s", r.Body)
	}
	c := x.corpo("20")
	c["codigo_gerente"] = "7070"
	expect(t, x.vendedor.do("POST", "/v1/orcamentos", c), 201)
	if s := x.saldo(t); s != "1.88" {
		t.Fatalf("o código de gerente não gasta saldo: %s", s)
	}

	// reduzir o desconto devolve o saldo (15% = excesso de 1,56)
	expect(t, x.vendedor.do("PUT", "/v1/orcamentos/"+id, x.corpo("15")), 200)
	if s := x.saldo(t); s != "3.44" {
		t.Fatalf("saldo depois de reduzir o desconto: %s", s)
	}

	// excluir o orçamento devolve o que ele consumiu
	expect(t, x.vendedor.do("POST", "/v1/orcamentos/excluir", map[string]any{"ids": []string{id}}), 200)
	if s := x.saldo(t); s != "5.00" {
		t.Fatalf("saldo depois de excluir: %s", s)
	}

	// extrato: cada movimento com quem lançou, e o gestor aparece no ajuste
	r = x.vendedor.do("GET", "/v1/vendas-flex/extrato", nil)
	expect(t, r, 200)
	var ex struct {
		Resumo map[string]any   `json:"resumo"`
		Items  []map[string]any `json:"items"`
	}
	r.JSON(&ex)
	tipos := map[string]int{}
	for _, m := range ex.Items {
		tipos[m["tipo"].(string)]++
	}
	if ex.Resumo["saldo"] != "5.00" || tipos["ajuste_gestor"] != 1 || tipos["consumo_desconto"] < 2 {
		t.Fatalf("extrato: %s", r.Body)
	}
	for _, m := range ex.Items {
		if m["tipo"] == "ajuste_gestor" && (!strings.Contains(m["descricao"].(string), "Verba inicial") || m["por"] == "") {
			t.Fatalf("o ajuste precisa do motivo e de quem fez: %v", m)
		}
	}
}

func TestFlexVerbaDoFaturadoECreditoAcimaDaTabela(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Verba", true, "10")
	// venda de 2 × Arroz a R$ 20,00 (tabela 15,60): total 40,00 → verba 10% = 4,00 e crédito (20,00 − 15,60) × 2 = 8,80
	// «Em aberto» não lança estoque nem financeiro: a venda segue editável. Na «Concretizada» (padrão) os itens ficam travados e o preço
	// não muda por edição, como na referência.
	venda := func(valor string) map[string]any {
		return map[string]any{"cliente_id": x.k.x.cliente, "data": "2026-11-08", "condicao": "avista", "situacao_id": x.k.x.sitVen["Em aberto"],
			"itens": []map[string]any{{"item_id": x.k.x.arroz, "quantidade": "2", "valor_unit": valor}}}
	}
	r := x.vendedor.do("POST", "/v1/vendas", venda("20,00"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if s := x.saldo(t); s != "12.80" {
		t.Fatalf("saldo depois da venda: %s (%s)", s, r.Body)
	}
	// regravar a mesma venda não duplica: o livro só recebe a diferença
	expect(t, x.vendedor.do("PUT", "/v1/vendas/"+id, venda("20,00")), 200)
	if s := x.saldo(t); s != "12.80" {
		t.Fatalf("regravar duplicou o saldo: %s", s)
	}
	// baixar o preço para a tabela tira o crédito e deixa só a verba (10% de 31,20 = 3,12)
	expect(t, x.vendedor.do("PUT", "/v1/vendas/"+id, venda("15,60")), 200)
	if s := x.saldo(t); s != "3.12" {
		t.Fatalf("saldo com o preço da tabela: %s", s)
	}
	expect(t, x.vendedor.do("PUT", "/v1/vendas/"+id, venda("20,00")), 200)
	// excluir a venda devolve tudo
	expect(t, x.vendedor.do("POST", "/v1/vendas/excluir", map[string]any{"ids": []string{id}}), 200)
	if s := x.saldo(t); s != "0.00" {
		t.Fatalf("saldo depois de excluir a venda: %s", s)
	}
}

func TestFlexOrcamentoViraVendaLancaAVerba(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Gerar Venda", true, "10")
	// o vendedor orça 2 × Arroz a R$ 20,00; a verba e o crédito só entram quando o orçamento vira venda
	r := x.vendedor.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.k.x.cliente, "data": "2026-11-08", "condicao": "avista",
		"itens": []map[string]any{{"item_id": x.k.x.arroz, "quantidade": "2", "valor_unit": "20,00"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if s := x.saldo(t); s != "0.00" {
		t.Fatalf("orçamento não gera verba: %s", s)
	}
	expect(t, x.vendedor.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{}), 200)
	if s := x.saldo(t); s != "12.80" {
		t.Fatalf("saldo depois de gerar a venda: %s", s)
	}
	// excluir a venda que veio de orçamento volta a orçamento e tira a verba
	expect(t, x.vendedor.do("POST", "/v1/vendas/excluir", map[string]any{"ids": []string{id}}), 200)
	if s := x.saldo(t); s != "0.00" {
		t.Fatalf("saldo depois de desfazer a venda: %s", s)
	}
}

// Dois pedidos gastando o mesmo saldo: um passa, o outro é recusado (a trava do vendedor serializa a avaliação).
func TestFlexConcorrenciaDoisPedidosGastandoOMesmoSaldo(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Concorrencia", true, "0")
	x.ajustar(t, "4,00", "Só cobre um desconto")
	var wg sync.WaitGroup
	status := make([]int, 6)
	for i := range status {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			status[i] = x.vendedor.do("POST", "/v1/orcamentos", x.corpo("20")).Status // cada um pede 3,12
		}(i)
	}
	wg.Wait()
	ok, recusados := 0, 0
	for _, s := range status {
		switch s {
		case 201:
			ok++
		case 422:
			recusados++
		default:
			t.Fatalf("status inesperado: %v", status)
		}
	}
	if ok != 1 || recusados != len(status)-1 {
		t.Fatalf("só um pedido cabe no saldo: %v", status)
	}
	if s := x.saldo(t); s != "0.88" {
		t.Fatalf("saldo final: %s", s)
	}
}

// Conferência do campo (o que roda ao enviar o pedido que foi feito offline): lê o saldo e mostra o que o pedido gastaria, sem gravar.
func TestFlexCampoConfereNoEnvioSemGravar(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Campo", true, "0")
	x.ajustar(t, "5,00", "Verba")
	r := x.vendedor.do("GET", "/v1/campo/regras", nil)
	expect(t, r, 200)
	if r.M()["saldo_flex"] != "5.00" {
		t.Fatalf("regras do campo: %s", r.Body)
	}
	r = x.vendedor.do("POST", "/v1/campo/conferir", x.corpo("20"))
	expect(t, r, 200)
	if f, _ := r.M()["flex"].(map[string]any); f == nil || f["consumo"] != "3.12" || f["saldo_apos"] != "1.88" {
		t.Fatalf("conferência: %s", r.Body)
	}
	if s := x.saldo(t); s != "5.00" {
		t.Fatalf("a conferência gastou saldo: %s", s)
	}
	// outro pedido gasta o saldo antes do envio: a conferência do envio recusa
	expect(t, x.vendedor.do("POST", "/v1/orcamentos", x.corpo("20")), 201)
	expect(t, x.vendedor.do("POST", "/v1/campo/conferir", x.corpo("20")), 422)
}

func TestFlexConfigEAjusteSoComPermissaoEAuditados(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Perm", false, "0")
	// o vendedor não liga o flex nem ajusta o saldo, nem vê o saldo de outra pessoa
	expect(t, x.vendedor.do("PUT", "/v1/vendas-flex/config", map[string]any{"ativo": true, "verba_pct": "5", "credita_acima_tabela": true}), 403)
	expect(t, x.vendedor.do("POST", "/v1/vendas-flex/ajustes", map[string]any{"funcionario_id": x.vendId, "valor": "10", "motivo": "tentativa"}), 403)
	expect(t, x.vendedor.do("GET", "/v1/vendas-flex/saldos", nil), 403)
	expect(t, x.vendedor.do("GET", "/v1/vendas-flex/saldo?funcionario_id=00000000-0000-4000-8000-000000000001", nil), 403)

	// validações do gestor: % fora da faixa, ajuste sem motivo ou zerado
	expect(t, x.admin.do("PUT", "/v1/vendas-flex/config", map[string]any{"ativo": true, "verba_pct": "101", "credita_acima_tabela": true}), 422)
	expect(t, x.admin.do("PUT", "/v1/vendas-flex/config", map[string]any{"ativo": true, "verba_pct": "7,5", "credita_acima_tabela": false}), 200)
	expect(t, x.admin.do("POST", "/v1/vendas-flex/ajustes", map[string]any{"funcionario_id": x.vendId, "valor": "10", "motivo": " "}), 422)
	expect(t, x.admin.do("POST", "/v1/vendas-flex/ajustes", map[string]any{"funcionario_id": x.vendId, "valor": "0", "motivo": "nada"}), 422)
	expect(t, x.admin.do("POST", "/v1/vendas-flex/ajustes", map[string]any{"funcionario_id": x.vendId, "valor": "10,005", "motivo": "centavos"}), 422)
	x.ajustar(t, "-3,50", "Correção de lançamento")
	if s := x.saldo(t); s != "-3.50" {
		t.Fatalf("ajuste negativo: %s", s)
	}
	// auditoria: configuração e ajuste
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade = 'flex' AND acao IN ('config_alterada', 'ajustado')`, x.tenant).Scan(&n); err != nil || n != 2 {
		t.Fatalf("auditoria do flex: %d %v", n, err)
	}
}

// A virada do mês é a de Brasília (UTC-3), o saldo recomeça do zero e a varredura diária avisa o que foi zerado, uma vez.
func TestFlexZeraNaViradaDoMesEmBrasilia(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	for _, c := range []struct{ instante, mes string }{
		{"2026-12-01 02:59:59+00", "2026-11-01"}, // 23:59:59 de 30/11 em Brasília
		{"2026-12-01 03:00:00+00", "2026-12-01"}, // meia-noite de 01/12 em Brasília
		{"2026-01-01 02:00:00+00", "2025-12-01"},
	} {
		var mes string
		if err := h.db.Sys.QueryRow(ctx, `SELECT flex_periodo($1::timestamptz)::text`, c.instante).Scan(&mes); err != nil || mes != c.mes {
			t.Fatalf("flex_periodo(%s) = %s (%v), esperado %s", c.instante, mes, err, c.mes)
		}
	}

	x := montarFlex(t, h, "Flex Virada", true, "0")
	x.ajustar(t, "10,00", "Mês corrente")
	// um movimento do mês passado não entra no saldo de agora (mas continua no extrato daquele mês)
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO flex_movimentos (tenant_id, funcionario_id, periodo, tipo, valor, motivo, ator_nome)
		VALUES ($1, $2, date_trunc('month', flex_periodo() - 1)::date, 'ajuste_gestor', 25, 'Sobra do mês passado', 'Teste')`, x.tenant, x.vendId); err != nil {
		t.Fatal(err)
	}
	if s := x.saldo(t); s != "10.00" {
		t.Fatalf("o saldo do mês passado não zerou: %s", s)
	}
	var mesPassado string
	h.db.Sys.QueryRow(ctx, `SELECT to_char(flex_periodo() - 1, 'YYYY-MM')`).Scan(&mesPassado)
	r := x.vendedor.do("GET", "/v1/vendas-flex/extrato?periodo="+mesPassado, nil)
	expect(t, r, 200)
	if rs := r.M()["resumo"].(map[string]any); rs["saldo"] != "25.00" {
		t.Fatalf("extrato do mês passado: %s", r.Body)
	}

	// a varredura do primeiro dia do mês seguinte avisa o saldo que sobrou do mês que fechou, uma vez por vendedor e mês
	var proximo time.Time
	h.db.Sys.QueryRow(ctx, `SELECT (date_trunc('month', now() AT TIME ZONE 'America/Sao_Paulo') + interval '1 month' + interval '12 hours') AT TIME ZONE 'America/Sao_Paulo'`).Scan(&proximo)
	preparaTempo(t, h)
	rodaTempo(t, h, proximo)
	ev := eventosDe(t, h, uuid.MustParse(x.tenant), eventos.FlexMesFechado)
	if len(ev) != 1 || ev[0].Carga["saldo"] != "10.00" {
		t.Fatalf("eventos flex.mes_fechado: %+v", ev)
	}
	novaRodada(t, h)
	rodaTempo(t, h, proximo)
	if n := len(eventosDe(t, h, uuid.MustParse(x.tenant), eventos.FlexMesFechado)); n != 1 {
		t.Fatalf("a varredura repetiu o aviso: %d eventos", n)
	}
}

func TestFlexLivroImutavelEIsolamento(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a := montarFlex(t, h, "Flex Isolamento A", true, "0")
	b := montarFlex(t, h, "Flex Isolamento B", true, "0")
	a.ajustar(t, "10", "Da A")

	// a B não vê o saldo, o extrato nem o vendedor da A
	var lista []map[string]any
	b.admin.do("GET", "/v1/vendas-flex/saldos", nil).JSON(&lista)
	for _, s := range lista {
		if s["funcionario_id"] == a.vendId {
			t.Fatalf("a B viu o funcionário da A: %v", s)
		}
	}
	expect(t, b.admin.do("GET", "/v1/vendas-flex/extrato?funcionario_id="+a.vendId, nil), 404)
	expect(t, b.admin.do("POST", "/v1/vendas-flex/ajustes", map[string]any{"funcionario_id": a.vendId, "valor": "5", "motivo": "invasão"}), 404)

	// RLS: sem empresa, as tabelas novas não mostram linhas
	for _, tabela := range []string{"flex_config", "flex_movimentos"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil || n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant (%v)", tabela, n, err)
		}
	}
	// FK composta: um movimento da B não aponta para o funcionário da A
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO flex_movimentos (tenant_id, funcionario_id, tipo, valor, motivo) VALUES ($1, $2, 'ajuste_gestor', 1, 'x')`, b.tenant, a.vendId)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar funcionário de outra empresa: %v", err)
	}
	// imutável: o papel da aplicação só acrescenta
	for _, cmd := range []string{`UPDATE flex_movimentos SET valor = 999`, `DELETE FROM flex_movimentos`} {
		txEmpresa(t, h, uuid.MustParse(a.tenant), false, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, cmd); err == nil || !strings.Contains(err.Error(), "permission denied") {
				t.Errorf("a aplicação não pode mexer no livro (%s): %v", cmd, err)
			}
			return nil
		})
	}
}

func TestMCPSaldoFlexSoLeitura(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex MCP", true, "0")
	x.ajustar(t, "12,34", "Para o agente")
	s := h.sessaoMCP(t, x.admin)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "saldo_flex", Arguments: map[string]any{"funcionario_id": x.vendId}})
	if err != nil || res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "12.34") {
		t.Fatalf("saldo_flex: %v %+v", err, res)
	}
	tools, _ := s.ListTools(context.Background(), nil)
	for _, tl := range tools.Tools {
		if strings.Contains(tl.Name, "flex") && tl.Name != "saldo_flex" {
			t.Fatalf("o MCP do flex é só leitura, mas expõe %s", tl.Name)
		}
	}
}

func (x cenarioFlex) corpoQtd(qtd, desc string) map[string]any {
	c := x.corpo(desc)
	c["itens"].([]map[string]any)[0]["quantidade"] = qtd
	return c
}

// H1: o saldo paga todo aumento do excesso, inclusive o que vem de quantidade ou preço, e não só o aumento do percentual.
func TestFlexCrescimentoPorQuantidadeCobraOExcesso(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Crescimento", true, "0")
	x.ajustar(t, "5,00", "Verba inicial")
	r := x.vendedor.do("POST", "/v1/orcamentos", x.corpoQtd("1", "20")) // excesso 1,56
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if s := x.saldo(t); s != "3.44" {
		t.Fatalf("saldo depois de 1 unidade: %s", s)
	}
	// o mesmo 20%, mas 1000 unidades: o excesso passa do saldo e o pedido é recusado sem gastar nada
	expect(t, x.vendedor.do("PUT", "/v1/orcamentos/"+id, x.corpoQtd("1000", "20")), 422)
	if s := x.saldo(t); s != "3.44" {
		t.Fatalf("a recusa não pode mexer no saldo: %s", s)
	}
	// 2 unidades cabem no saldo: o livro cobra só a diferença
	expect(t, x.vendedor.do("PUT", "/v1/orcamentos/"+id, x.corpoQtd("2", "20")), 200)
	if s := x.saldo(t); s != "1.88" {
		t.Fatalf("saldo depois de 2 unidades: %s", s)
	}
}

// H3: o teto e o saldo cobrados são os de quem fez o orçamento; outra pessoa, mesmo gestora, precisa do código de gerente
// para aumentar o excesso, e reduzir devolve ao dono.
func TestFlexSoODonoGastaOSaldoEGerenteExigeCodigo(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Dono", true, "0")
	x.ajustar(t, "5,00", "Verba inicial")
	r := x.vendedor.do("POST", "/v1/orcamentos", x.corpoQtd("2", "20")) // excesso 3,12
	expect(t, r, 201)
	id := r.M()["id"].(string)
	r = x.admin.do("PUT", "/v1/orcamentos/"+id, x.corpoQtd("3", "20"))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "código de gerente") {
		t.Fatalf("aumento por outra pessoa pede o código: %s", r.Body)
	}
	c := x.corpoQtd("3", "20")
	c["codigo_gerente"] = "7070"
	expect(t, x.admin.do("PUT", "/v1/orcamentos/"+id, c), 200)
	if s := x.saldo(t); s != "1.88" {
		t.Fatalf("o código não gasta o saldo do dono: %s", s)
	}
	// reduzir (por qualquer pessoa) devolve ao dono do orçamento
	expect(t, x.admin.do("PUT", "/v1/orcamentos/"+id, x.corpoQtd("2", "10")), 200)
	if s := x.saldo(t); s != "5.00" {
		t.Fatalf("a devolução vai para o dono: %s", s)
	}
}

// Orçamento perdido devolve o consumo; tirar a perda cobra de novo (só com saldo).
func TestFlexPerdaDevolveEReabrirCobra(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Perda", true, "0")
	x.ajustar(t, "5,00", "Verba inicial")
	r := x.vendedor.do("POST", "/v1/orcamentos", x.corpoQtd("2", "20"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	m := x.admin.do("POST", "/v1/motivos-perda", map[string]any{"nome": "Preço"})
	expect(t, m, 201)
	motivo := m.M()["id"].(string)
	expect(t, x.vendedor.do("PUT", "/v1/orcamentos/"+id+"/motivo-perda", map[string]any{"motivo_id": motivo}), 200)
	if s := x.saldo(t); s != "5.00" {
		t.Fatalf("a perda devolve o saldo: %s", s)
	}
	expect(t, x.vendedor.do("PUT", "/v1/orcamentos/"+id+"/motivo-perda", map[string]any{}), 200)
	if s := x.saldo(t); s != "1.88" {
		t.Fatalf("reabrir cobra de novo: %s", s)
	}
}

// Orçamento vencido devolve o consumo na varredura diária, uma vez; mês já encerrado não devolve.
func TestFlexOrcamentoVencidoDevolveNaVarredura(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := montarFlex(t, h, "Flex Vencido", true, "0")
	x.ajustar(t, "5,00", "Verba inicial")
	r := x.vendedor.do("POST", "/v1/orcamentos", x.corpoQtd("2", "20"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pedidos SET validade_ate = (now() AT TIME ZONE 'America/Sao_Paulo')::date - 3 WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	preparaTempo(t, h)
	rodaTempo(t, h, time.Now())
	if s := x.saldo(t); s != "5.00" {
		t.Fatalf("o vencimento devolve o saldo: %s", s)
	}
	if n := len(eventosDe(t, h, uuid.MustParse(x.tenant), eventos.FlexOrcamentoExpirado)); n != 1 {
		t.Fatalf("eventos flex.orcamento_expirado: %d", n)
	}
	novaRodada(t, h)
	rodaTempo(t, h, time.Now())
	if s := x.saldo(t); s != "5.00" {
		t.Fatalf("a varredura não pode devolver duas vezes: %s", s)
	}
}

// M3: ninguém ajusta o próprio saldo; o ajuste tem teto configurável e só vale com o flex ligado e funcionário ativo.
func TestFlexAjusteBloqueiaOProprioSaldoETeto(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Ajuste", false, "0")
	expect(t, x.admin.do("POST", "/v1/vendas-flex/ajustes", map[string]any{"funcionario_id": x.vendId, "valor": "1", "motivo": "flex desligado"}), 409)
	expect(t, x.admin.do("PUT", "/v1/vendas-flex/config", map[string]any{"ativo": true, "verba_pct": "0", "credita_acima_tabela": true, "ajuste_max": "50"}), 200)
	expect(t, x.admin.do("POST", "/v1/vendas-flex/ajustes", map[string]any{"funcionario_id": x.vendId, "valor": "50,01", "motivo": "passa do teto"}), 422)
	x.ajustar(t, "50", "no teto")

	g := x.admin.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Gestor flex", "permissoes": []string{"vendas.flex.ver", "vendas.flex.gerir"}})
	expect(t, g, 201)
	r := x.admin.do("POST", "/v1/funcionarios", map[string]any{"nome": "Gil Gestor", "email": "gil@flexajuste.nitrous.test", "lojas": []string{x.k.loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"].(string), "senha": "gestor-12345"}})
	expect(t, r, 201)
	gil := login(t, h, "gil@flexajuste.nitrous.test", "gestor-12345")
	expect(t, gil.do("POST", "/v1/vendas-flex/ajustes", map[string]any{"funcionario_id": r.M()["id"].(string), "valor": "5", "motivo": "meu saldo"}), 403)
	expect(t, gil.do("POST", "/v1/vendas-flex/ajustes", map[string]any{"funcionario_id": x.vendId, "valor": "5", "motivo": "do vendedor"}), 201)
}

// outroVendedor cadastra mais um vendedor do mesmo grupo (teto de 10%) e devolve o login e o id do funcionário.
func (x cenarioFlex) outroVendedor(t *testing.T, h *harness, nome, email string) (*client, string) {
	t.Helper()
	r := x.admin.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []string{x.k.loja}, "desconto_max_pct": "10",
		"acesso": map[string]any{"permitir": true, "grupo_id": x.grupo, "senha": "vendedor-123"}})
	expect(t, r, 201)
	return login(t, h, email, "vendedor-123"), r.M()["id"].(string)
}

func (x cenarioFlex) vendaDe(valor string) map[string]any {
	return map[string]any{"cliente_id": x.k.x.cliente, "data": "2026-11-08", "condicao": "avista",
		"itens": []map[string]any{{"item_id": x.k.x.arroz, "quantidade": "2", "valor_unit": valor}}}
}

// M2: a devolução tira verba e crédito na proporção devolvida; a situação que cancela tira tudo; voltar a faturar devolve.
func TestFlexDevolucaoEmProporcaoECancelamentoPorInteiro(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Devolucao", true, "10")
	r := x.vendedor.do("POST", "/v1/vendas", x.vendaDe("20,00")) // verba 4,00 + crédito 8,80
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if s := x.saldo(t); s != "12.80" {
		t.Fatalf("saldo da venda: %s", s)
	}
	// devolve 1 das 2 unidades (metade do valor): verba e crédito caem pela metade
	expect(t, x.admin.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": id, "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 201)
	if s := x.saldo(t); s != "6.40" {
		t.Fatalf("saldo depois de devolver metade: %s", s)
	}
	// cancelar tira o que restava; voltar a faturar devolve na proporção que ainda vale (a devolução continua registrada).
	// Com devolução registrada o estoque da venda não pode mais ser estornado nem refeito (semDevolucao): a situação que cancela o flex
	// mantém o estoque e o financeiro lançados, como a «Concretizada» de onde a venda sai.
	// a «Cancelada» padrão estorna o estoque: com devolução registrada a venda não cancela por ela (409 de semDevolucao), e nada muda
	r = x.admin.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.k.x.sitVen["Cancelada"]})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "já tem devolução registrada") {
		t.Fatalf("a recusa deveria dizer que a venda tem devolução: %s", r.Body)
	}
	if s := x.saldo(t); s != "6.40" {
		t.Fatalf("a recusa mexeu no saldo flex: %s", s)
	}
	cancelaFlex := x.admin.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Cancela flex", "cor": "vermelho", "exibir_listagem": false,
		"cancela": true, "lanca_estoque": true, "lanca_financeiro": true})
	expect(t, cancelaFlex, 201)
	expect(t, x.admin.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": cancelaFlex.M()["id"]}), 200)
	if s := x.saldo(t); s != "0.00" {
		t.Fatalf("saldo depois de cancelar: %s", s)
	}
	expect(t, x.admin.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.k.x.sitVen["Concretizada"]}), 200)
	if s := x.saldo(t); s != "6.40" {
		t.Fatalf("saldo depois de voltar a faturar: %s", s)
	}
}

// devolverNoLivro simula a devolução do consumo de um orçamento (como a de um vencimento): o app só acrescenta, o teste usa o superusuário.
func devolverNoLivro(t *testing.T, h *harness, x cenarioFlex, pedido, valor string) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO flex_movimentos (tenant_id, funcionario_id, tipo, valor, pedido_id, motivo, ator_nome)
		VALUES ($1, $2, 'consumo_desconto', $3::numeric, $4, 'Devolvido', 'Teste')`, x.tenant, x.vendId, valor, pedido); err != nil {
		t.Fatal(err)
	}
	// e a perda ou o vencimento zera a marca de autorização
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO flex_movimentos (tenant_id, funcionario_id, tipo, valor, excesso_autorizado, pedido_id, motivo, ator_nome, criado_em)
		VALUES ($1, $2, 'autorizacao_gerente', 0, 0, $3, 'Zerada', 'Teste', clock_timestamp())`, x.tenant, x.vendId, pedido); err != nil {
		t.Fatal(err)
	}
}

// H2: ao gerar a venda o excesso é recalculado das linhas: o saldo do dono paga, sem saldo recusa, o código de gerente libera.
func TestFlexGerarVendaRecalculaOExcesso(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Gerar Excesso", true, "0")
	x.ajustar(t, "5,00", "Saldo")
	novo := func() string {
		r := x.vendedor.do("POST", "/v1/orcamentos", x.corpoQtd("2", "20")) // excesso 3,12, pago pelo saldo
		expect(t, r, 201)
		id := r.M()["id"].(string)
		devolverNoLivro(t, h, x, id, "3.12") // o consumo foi devolvido: o excesso volta a estar sem pagamento
		return id
	}
	a := novo()
	x.ajustar(t, "-4,00", "Saldo curto")
	if s := x.saldo(t); s != "1.00" {
		t.Fatalf("saldo antes de gerar: %s", s)
	}
	// faltam 3,12 e o saldo é 1,00: recusa sem gastar nada
	expect(t, x.vendedor.do("POST", "/v1/orcamentos/"+a+"/gerar-venda", map[string]any{}), 422)
	if s := x.saldo(t); s != "1.00" {
		t.Fatalf("a recusa não gasta saldo: %s", s)
	}
	// com o código de gerente a venda sai e o saldo fica como estava
	expect(t, x.vendedor.do("POST", "/v1/orcamentos/"+a+"/gerar-venda", map[string]any{"codigo_gerente": "7070"}), 200)
	if s := x.saldo(t); s != "1.00" {
		t.Fatalf("o código não gasta saldo: %s", s)
	}
	// com saldo, o dono paga o excesso (3,12)
	x.ajustar(t, "10,00", "Reforço")
	b := novo()
	if s := x.saldo(t); s != "11.00" {
		t.Fatalf("saldo do segundo orçamento: %s", s)
	}
	expect(t, x.vendedor.do("POST", "/v1/orcamentos/"+b+"/gerar-venda", map[string]any{}), 200)
	if s := x.saldo(t); s != "7.88" {
		t.Fatalf("a venda cobra o excesso: %s", s)
	}
}

// L2: exclusões em lote que cruzam dois vendedores, em ordens opostas e ao mesmo tempo, não travam um ao outro e devolvem tudo.
func TestFlexExclusaoEmLoteDeDoisVendedoresSemTravar(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Lote", true, "0")
	v2, v2id := x.outroVendedor(t, h, "Rita Flex", "rita@flexlote.nitrous.test")
	x.ajustar(t, "5,00", "Verba do Paulo")
	expect(t, x.admin.do("POST", "/v1/vendas-flex/ajustes", map[string]any{"funcionario_id": v2id, "valor": "5,00", "motivo": "Verba da Rita"}), 201)
	cria := func(c *client) string {
		r := c.do("POST", "/v1/orcamentos", x.corpoQtd("1", "20"))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	p1, p2, r1, r2 := cria(x.vendedor), cria(x.vendedor), cria(v2), cria(v2)
	var wg sync.WaitGroup
	status := make([]int, 2)
	for i, ids := range [][]string{{p1, r1}, {r2, p2}} {
		wg.Add(1)
		go func(i int, ids []string) {
			defer wg.Done()
			status[i] = x.admin.do("POST", "/v1/orcamentos/excluir", map[string]any{"ids": ids}).Status
		}(i, ids)
	}
	wg.Wait()
	if status[0] != 200 || status[1] != 200 {
		t.Fatalf("exclusões em lote: %v", status)
	}
	if s := x.saldo(t); s != "5.00" {
		t.Fatalf("saldo do Paulo: %s", s)
	}
	r := v2.do("GET", "/v1/vendas-flex/saldo", nil)
	expect(t, r, 200)
	if r.M()["saldo"] != "5.00" {
		t.Fatalf("saldo da Rita: %s", r.Body)
	}
}

// moverParaMesPassado leva os lançamentos do pedido para o mês anterior (o app só acrescenta; o teste usa o superusuário).
func moverParaMesPassado(t *testing.T, h *harness, pedido string) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE flex_movimentos SET periodo = (flex_periodo() - interval '1 month')::date WHERE pedido_id = $1`, pedido); err != nil {
		t.Fatal(err)
	}
}

// H-new1: consumo lançado e devolvido dentro de um mês antigo soma zero e não congela: reabrir ou vender no mês novo cobra de novo.
func TestFlexConsumoDevolvidoEmMesAntigoCobraDeNovoAoReabrirEAoGerarVenda(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Mes Antigo", true, "0")
	x.ajustar(t, "5,00", "Verba inicial")
	m := x.admin.do("POST", "/v1/motivos-perda", map[string]any{"nome": "Preço"})
	expect(t, m, 201)
	motivo := m.M()["id"].(string)

	// perdido no mesmo mês em que consumiu; só depois o mês vira: reabrir no mês novo cobra o consumo
	r := x.vendedor.do("POST", "/v1/orcamentos", x.corpoQtd("2", "20")) // consumo 3,12
	expect(t, r, 201)
	a := r.M()["id"].(string)
	expect(t, x.vendedor.do("PUT", "/v1/orcamentos/"+a+"/motivo-perda", map[string]any{"motivo_id": motivo}), 200)
	moverParaMesPassado(t, h, a)
	if s := x.saldo(t); s != "5.00" {
		t.Fatalf("saldo antes de reabrir: %s", s)
	}
	expect(t, x.vendedor.do("PUT", "/v1/orcamentos/"+a+"/motivo-perda", map[string]any{}), 200)
	if s := x.saldo(t); s != "1.88" {
		t.Fatalf("reabrir no mês novo cobra de novo: %s", s)
	}

	// o mesmo na hora de gerar a venda: consumo e devolução do mês antigo se anulam, a venda paga o excesso inteiro
	x.ajustar(t, "10,00", "Reforço")
	r = x.vendedor.do("POST", "/v1/orcamentos", x.corpoQtd("2", "20"))
	expect(t, r, 201)
	b := r.M()["id"].(string)
	devolverNoLivro(t, h, x, b, "3.12") // a devolução do mês antigo (como a de um vencimento) entra no livro direto
	moverParaMesPassado(t, h, b)
	if s := x.saldo(t); s != "11.88" {
		t.Fatalf("saldo antes de gerar a venda: %s", s)
	}
	expect(t, x.vendedor.do("POST", "/v1/orcamentos/"+b+"/gerar-venda", map[string]any{}), 200)
	if s := x.saldo(t); s != "8.76" {
		t.Fatalf("a venda cobra o excesso do mês novo: %s", s)
	}
}

// H-new2: devolução e mudança de situação numa venda sem histórico no livro (de antes do flex) não lançam nada para quem mexe.
func TestFlexVendaDeAntesDoFlexNaoGanhaDonoNaSituacao(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Antes", false, "10")
	r := x.vendedor.do("POST", "/v1/vendas", x.vendaDe("20,00"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, x.admin.do("PUT", "/v1/vendas-flex/config", map[string]any{"ativo": true, "verba_pct": "10", "credita_acima_tabela": true}), 200)
	expect(t, x.vendedor.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.k.x.sitVen["Cancelada"]}), 200)
	expect(t, x.vendedor.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.k.x.sitVen["Em aberto"]}), 200)
	if s := x.saldo(t); s != "0.00" {
		t.Fatalf("venda de antes do flex não gera verba ao mudar de situação: %s", s)
	}
	// nem ao ser regravada por quem edita
	expect(t, x.vendedor.do("PUT", "/v1/vendas/"+id, x.vendaDe("20,00")), 200)
	if s := x.saldo(t); s != "0.00" {
		t.Fatalf("venda de antes do flex não gera verba ao ser editada: %s", s)
	}
}

func (x cenarioFlex) gerente(t *testing.T, h *harness, email string) *client {
	t.Helper()
	// sem limite de desconto (NULL): o teto de quem grava nunca barra
	expect(t, x.admin.do("POST", "/v1/funcionarios", map[string]any{"nome": "Gerente Livre", "email": email, "lojas": []string{x.k.loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": x.grupo, "senha": "gerente-123"}}), 201)
	return login(t, h, email, "gerente-123")
}

// H3: outra pessoa, mesmo sem limite de desconto, precisa do código para aumentar o excesso do orçamento de quem o fez.
func TestFlexOutraPessoaSemLimiteTambemPedeOCodigo(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Sem Limite", true, "0")
	x.ajustar(t, "5,00", "Verba inicial")
	g := x.gerente(t, h, "livre@flexsemlimite.nitrous.test")
	r := x.vendedor.do("POST", "/v1/orcamentos", x.corpoQtd("1", "20"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, g.do("PUT", "/v1/orcamentos/"+id, x.corpoQtd("3", "20")), 422)
	c := x.corpoQtd("3", "20")
	c["codigo_gerente"] = "0000"
	expect(t, g.do("PUT", "/v1/orcamentos/"+id, c), 422) // código errado
	c["codigo_gerente"] = "7070"
	expect(t, g.do("PUT", "/v1/orcamentos/"+id, c), 200)
	if s := x.saldo(t); s != "3.44" {
		t.Fatalf("o código não gasta o saldo do dono: %s", s)
	}
}

// H1: o excesso que um código de gerente autorizou fica no livro e não é cobrado do dono numa edição seguinte; só o que passa dele.
func TestFlexExcessoAutorizadoPorCodigoNaoVoltaACobrar(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Autorizado", true, "0")
	c := x.corpoQtd("2", "20") // excesso 3,12, sem saldo: só com o código
	c["codigo_gerente"] = "7070"
	r := x.vendedor.do("POST", "/v1/orcamentos", c)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	x.ajustar(t, "10,00", "Reforço")
	// edição sem relação com o desconto, sem código: não cobra
	expect(t, x.vendedor.do("PUT", "/v1/orcamentos/"+id, x.corpoQtd("2", "20")), 200)
	if s := x.saldo(t); s != "10.00" {
		t.Fatalf("o excesso autorizado não é cobrado: %s", s)
	}
	// passar do autorizado cobra só a diferença (4,68 − 3,12)
	expect(t, x.vendedor.do("PUT", "/v1/orcamentos/"+id, x.corpoQtd("3", "20")), 200)
	if s := x.saldo(t); s != "8.44" {
		t.Fatalf("cobra só o que passa do autorizado: %s", s)
	}
}

// Marcador explícito «cancela» (o da situação, OE-22b): a situação que cancela estorna verba e crédito; a oculta sem o marcador não.
func TestFlexSituacaoCancelaPeloMarcador(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Marcador", true, "10")
	mk := func(nome string, cancela bool) string {
		r := x.admin.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": nome, "cor": "cinza", "exibir_listagem": false, "cancela": cancela})
		expect(t, r, 201)
		if r.M()["cancela"] != cancela {
			t.Fatalf("o marcador não voltou: %s", r.Body)
		}
		return r.M()["id"].(string)
	}
	arquivada, estornada := mk("Arquivada", false), mk("Estornada", true)
	r := x.vendedor.do("POST", "/v1/vendas", x.vendaDe("20,00"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, x.admin.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": arquivada}), 200)
	if s := x.saldo(t); s != "12.80" {
		t.Fatalf("sem o marcador a venda continua gerando verba: %s", s)
	}
	expect(t, x.admin.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": estornada}), 200)
	if s := x.saldo(t); s != "0.00" {
		t.Fatalf("com o marcador estorna: %s", s)
	}
	// o marcador é o «cancela» da situação (OE-22b, migration 1120): o PUT substitui tudo, como nos outros campos; informado, ele fica
	r = x.admin.do("PUT", "/v1/situacoes-pedido/venda/"+estornada, map[string]any{"nome": "Estornada", "cor": "cinza", "exibir_listagem": false, "cancela": true})
	expect(t, r, 200)
	if r.M()["cancela"] != true {
		t.Fatalf("o marcador some ao regravar com ele: %s", r.Body)
	}
	var de string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT cancela::text FROM situacoes_pedido WHERE tenant_id = $1 AND etapa = 'venda' AND nome = 'Cancelada'`, x.tenant).Scan(&de); err != nil || de != "true" {
		t.Fatalf("a «Cancelada» de fábrica vem marcada: %q %v", de, err)
	}
}

// Orçamento vencido cujo consumo é de mês já encerrado não devolve na varredura.
func TestFlexOrcamentoVencidoDeMesEncerradoNaoDevolve(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := montarFlex(t, h, "Flex Vencido Antigo", true, "0")
	x.ajustar(t, "5,00", "Verba inicial")
	r := x.vendedor.do("POST", "/v1/orcamentos", x.corpoQtd("2", "20"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	moverParaMesPassado(t, h, id)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pedidos SET validade_ate = (now() AT TIME ZONE 'America/Sao_Paulo')::date - 3 WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	preparaTempo(t, h)
	rodaTempo(t, h, time.Now())
	if s := x.saldo(t); s != "5.00" {
		t.Fatalf("mês encerrado não devolve: %s", s)
	}
	if n := len(eventosDe(t, h, uuid.MustParse(x.tenant), eventos.FlexOrcamentoExpirado)); n != 0 {
		t.Fatalf("eventos flex.orcamento_expirado: %d", n)
	}
}

// H-A: a marca é o TOTAL autorizado (código ou saldo que pagou): a cobertura é max(pago, marca) e só o que passa dela é cobrado.
// Perda devolve só o que foi pago e zera a marca; reabrir cobra o excesso inteiro de novo.
func TestFlexMarcaEhOTotalAutorizadoEPerdaZeraAMarca(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Marca Total", true, "0")
	x.ajustar(t, "100,00", "Verba")
	c := x.corpoQtd("10", "20") // excesso 15,60 autorizado por código
	c["codigo_gerente"] = "7070"
	r := x.vendedor.do("POST", "/v1/orcamentos", c)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if s := x.saldo(t); s != "100.00" {
		t.Fatalf("o código não gasta saldo: %s", s)
	}
	expect(t, x.vendedor.do("PUT", "/v1/orcamentos/"+id, x.corpoQtd("20", "20")), 200) // 31,20: paga 15,60
	if s := x.saldo(t); s != "84.40" {
		t.Fatalf("saldo no segundo nível: %s", s)
	}
	expect(t, x.vendedor.do("PUT", "/v1/orcamentos/"+id, x.corpoQtd("30", "20")), 200) // 46,80: paga mais 15,60
	if s := x.saldo(t); s != "68.80" {
		t.Fatalf("saldo no terceiro nível (cobrança em dobro?): %s", s)
	}
	m := x.admin.do("POST", "/v1/motivos-perda", map[string]any{"nome": "Preço"})
	expect(t, m, 201)
	motivo := m.M()["id"].(string)
	expect(t, x.vendedor.do("PUT", "/v1/orcamentos/"+id+"/motivo-perda", map[string]any{"motivo_id": motivo}), 200)
	if s := x.saldo(t); s != "100.00" {
		t.Fatalf("a perda devolve só o que foi pago: %s", s)
	}
	expect(t, x.vendedor.do("PUT", "/v1/orcamentos/"+id+"/motivo-perda", map[string]any{}), 200)
	if s := x.saldo(t); s != "53.20" {
		t.Fatalf("reabrir cobra o excesso inteiro (a marca foi zerada): %s", s)
	}
}

// M-B: a venda que passou com o código de gerente deixa a marca no livro; editar a venda depois não cobra o dono.
func TestFlexGerarVendaComCodigoGravaAMarca(t *testing.T) {
	h := setup(t)
	x := montarFlex(t, h, "Flex Gerar Marca", true, "0")
	x.ajustar(t, "5,00", "Saldo")
	r := x.vendedor.do("POST", "/v1/orcamentos", x.corpoQtd("2", "20"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	devolverNoLivro(t, h, x, id, "3.12")
	x.ajustar(t, "-4,00", "Saldo curto") // saldo 1,00
	expect(t, x.vendedor.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{"codigo_gerente": "7070"}), 200)
	expect(t, x.vendedor.do("PUT", "/v1/vendas/"+id, x.corpoQtd("2", "20")), 200)
	if s := x.saldo(t); s != "1.00" {
		t.Fatalf("editar a venda autorizada não cobra o dono: %s", s)
	}
}

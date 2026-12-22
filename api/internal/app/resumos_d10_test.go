package app_test

import (
	"context"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"testing"

	"github.com/shopspring/decimal"
)

// D-10: resumos do painel (vendas por dia, financeiro por vencimento) e saldo materializado das contas. Os gatilhos mantêm as
// tabelas na mesma transação da escrita; estes testes provam que resumo == soma direta depois de sequências aleatórias de
// operações, que o painel mostra os mesmos números de antes, o isolamento por empresa e a escrita concorrente no mesmo dia.
// A leitura pelos resumos é por empresa e começa DESLIGADA (resumo_estado; migration 1533): montarD10 liga a empresa do teste com
// resumo_ativar, e os testes da chave (TestResumosD10Chave, TestResumosD10LigadoIgualDesligado) provam que desligado os números
// saem das consultas de antes e que ligado são os mesmos.

type cenarioD10 struct {
	t      *testing.T
	h      *harness
	c      *client
	x      cenarioVenda
	f      finBase
	tenant string
	granel string
	rnd    *rand.Rand
	vendas []string
}

func montarD10(t *testing.T, h *harness, nome string, semente int64) *cenarioD10 {
	t.Helper()
	c, _ := h.empresa(nome)
	s := &cenarioD10{t: t, h: h, c: c, rnd: rand.New(rand.NewSource(semente))}
	s.x = montarVendas(t, c)
	s.f = montarFin(t, c)
	r := c.do("POST", "/v1/produtos", produto(s.x.b, "Granel", map[string]any{"lojas": []map[string]any{{"loja_id": s.x.b.loja, "minimo": "0", "maximo": "1000000", "atual": "100000"}}}))
	expect(t, r, 201)
	s.granel = r.M()["id"].(string)
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM tenants WHERE nome = $1`, nome).Scan(&s.tenant); err != nil {
		t.Fatal(err)
	}
	s.ativar() // a empresa nova começa desligada; os testes leem pelos resumos, como em produção depois do comando `resumos ativar`
	return s
}

// ativar liga a leitura pelos resumos (recusa se algum divergir); desativar volta às consultas de antes.
func (s *cenarioD10) ativar() {
	s.t.Helper()
	if _, err := s.h.db.Sys.Exec(context.Background(), `SELECT resumo_ativar($1::uuid)`, s.tenant); err != nil {
		s.t.Fatal(err)
	}
}

func (s *cenarioD10) desativar() {
	s.t.Helper()
	if _, err := s.h.db.Sys.Exec(context.Background(), `SELECT resumo_desativar($1::uuid)`, s.tenant); err != nil {
		s.t.Fatal(err)
	}
}

// saldoDireto é o saldo da conta pela soma das baixas (a fórmula de antes dos resumos; baixa «sem caixa» não move dinheiro).
func (s *cenarioD10) saldoDireto(conta string) string {
	s.t.Helper()
	var v string
	err := s.h.db.Sys.QueryRow(context.Background(), `SELECT (c.saldo_inicial + coalesce((SELECT sum(CASE WHEN b.sem_caixa THEN 0 WHEN l.tipo = 'receber' THEN b.valor + b.juros + b.multa - b.desconto - b.tarifa
		ELSE -(b.valor + b.juros + b.multa - b.desconto + b.tarifa) END) FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id
		WHERE b.conta_id = c.id AND b.estornada_em IS NULL AND l.deleted_at IS NULL AND l.cancelado_em IS NULL), 0))::numeric(14,2)::text FROM contas_bancarias c WHERE c.id = $1`, conta).Scan(&v)
	if err != nil {
		s.t.Fatal(err)
	}
	return v
}

// financeiroDireto é o resumo financeiro de um lado pela soma dos lançamentos (consulta de antes dos resumos): aberto, total e pago
// (o pago não conta o que foi quitado com crédito do cliente).
func (s *cenarioD10) financeiroDireto(tipo string) (aberto, total, pago string) {
	s.t.Helper()
	const saldo = `greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0)`
	err := s.h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(sum(`+saldo+`) FILTER (WHERE NOT s.quitado),0)::numeric(14,2)::text,
		coalesce(sum(l.valor + l.juros - l.desconto),0)::numeric(14,2)::text,
		coalesce(sum(l.valor_pago - coalesce((SELECT sum(b.valor) FROM lancamento_baixas b WHERE b.lancamento_id = l.id AND b.credito_id IS NOT NULL AND b.estornada_em IS NULL), 0)),0)::numeric(14,2)::text
		FROM lancamentos l JOIN situacoes_financeiro s ON s.id = l.situacao_id WHERE l.tenant_id = $1 AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND l.tipo = $2`, s.tenant, tipo).Scan(&aberto, &total, &pago)
	if err != nil {
		s.t.Fatal(err)
	}
	return
}

// divergencias roda resumo_divergencias (soma direta contra resumo) como dono do banco.
func (s *cenarioD10) divergencias() []string {
	s.t.Helper()
	rows, err := s.h.db.Sys.Query(context.Background(), `SELECT tabela, chave, esperado, atual FROM resumo_divergencias($1::uuid)`, s.tenant)
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a, b, c, d string
		if err := rows.Scan(&a, &b, &c, &d); err != nil {
			s.t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%s [%s] esperado=%s atual=%s", a, b, c, d))
	}
	return out
}

func (s *cenarioD10) confere(depois string) {
	s.t.Helper()
	if d := s.divergencias(); len(d) > 0 {
		if len(d) > 8 {
			d = d[:8]
		}
		s.t.Fatalf("resumo diverge da soma direta depois de %s:\n%s", depois, strings.Join(d, "\n"))
	}
}

func cents(c int64) string { return fmt.Sprintf("%d,%02d", c/100, c%100) }

// corpoVenda monta uma venda de serviços e granel (sem travar no estoque) com 0, 1 ou 2 parcelas e formas variadas.
func (s *cenarioD10) corpoVenda(dia string, extra map[string]any) map[string]any {
	qs, qg := int64(s.rnd.Intn(3)+1), int64(s.rnd.Intn(4))
	itens := []map[string]any{{"item_id": s.x.servico, "quantidade": fmt.Sprint(qs)}}
	total := 25000 * qs
	if qg > 0 {
		itens = append(itens, map[string]any{"item_id": s.granel, "quantidade": fmt.Sprint(qg)})
		total += 1560 * qg
	}
	formas := []string{s.x.formaDinheiro, s.f.boleto, s.f.din}
	body := map[string]any{"cliente_id": s.x.cliente, "data": dia, "itens": itens}
	switch s.rnd.Intn(3) {
	case 1:
		body["parcelas"] = []map[string]any{{"vencimento": dia, "valor": cents(total), "forma_id": formas[s.rnd.Intn(len(formas))]}}
	case 2:
		p1 := total / 2
		body["parcelas"] = []map[string]any{
			{"vencimento": dia, "valor": cents(p1), "forma_id": formas[s.rnd.Intn(len(formas))]},
			{"vencimento": "2026-12-15", "valor": cents(total - p1), "forma_id": formas[s.rnd.Intn(len(formas))]},
		}
	}
	for k, v := range extra {
		body[k] = v
	}
	return body
}

func (s *cenarioD10) dia() string { return fmt.Sprintf("2026-11-%02d", s.rnd.Intn(6)+3) }

func (s *cenarioD10) naoFalha(r resp, op string) resp {
	s.t.Helper()
	if r.Status >= 500 {
		s.t.Fatalf("%s: %d %s", op, r.Status, r.Body)
	}
	return r
}

func (s *cenarioD10) lancamentos(tipo string) []map[string]any {
	var l struct {
		Items []map[string]any `json:"items"`
	}
	r := s.c.do("GET", "/v1/financeiro/contas-a-"+tipo+"?per_page=100", nil)
	expect(s.t, r, 200)
	r.JSON(&l)
	return l.Items
}

func (s *cenarioD10) umLancamento(tipo string) string {
	l := s.lancamentos(tipo)
	if len(l) == 0 {
		return ""
	}
	return l[s.rnd.Intn(len(l))]["id"].(string)
}

func (s *cenarioD10) operar(i int) string {
	n := s.rnd.Intn(100)
	contas := []string{s.f.conta, s.f.conta2}
	switch {
	case n < 26: // venda nova
		extra := map[string]any{}
		if s.rnd.Intn(5) == 0 {
			extra["situacao_id"] = s.x.sitVen["Cancelada"]
		}
		r := s.naoFalha(s.c.do("POST", "/v1/vendas", s.corpoVenda(s.dia(), extra)), "criar venda")
		if r.Status == 201 {
			s.vendas = append(s.vendas, r.M()["id"].(string))
		}
		return "criar venda"
	case n < 36 && len(s.vendas) > 0: // editar: nova data, itens, parcelas
		id := s.vendas[s.rnd.Intn(len(s.vendas))]
		s.naoFalha(s.c.do("PUT", "/v1/vendas/"+id, s.corpoVenda(s.dia(), nil)), "editar venda")
		return "editar venda"
	case n < 46 && len(s.vendas) > 0: // trocar situação
		id := s.vendas[s.rnd.Intn(len(s.vendas))]
		nomes := []string{"Cancelada", "Em aberto"}
		s.naoFalha(s.c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": s.x.sitVen[nomes[s.rnd.Intn(2)]]}), "trocar situação")
		return "trocar situação"
	case n < 50 && len(s.vendas) > 0: // excluir
		k := s.rnd.Intn(len(s.vendas))
		s.naoFalha(s.c.do("POST", "/v1/vendas/excluir", map[string]any{"ids": []string{s.vendas[k]}}), "excluir venda")
		s.vendas = append(s.vendas[:k], s.vendas[k+1:]...)
		return "excluir venda"
	case n < 64: // lançamento novo
		tipo, mk := "pagar", s.f.pagar
		if s.rnd.Intn(2) == 0 {
			tipo, mk = "receber", s.f.receber
		}
		s.naoFalha(s.c.do("POST", "/v1/financeiro/contas-a-"+tipo, mk(map[string]any{
			"valor": cents(int64(s.rnd.Intn(90000) + 1000)), "vencimento": fmt.Sprintf("2026-%02d-%02d", s.rnd.Intn(3)+10, s.rnd.Intn(27)+1),
			"conta_bancaria_id": contas[s.rnd.Intn(2)]})), "criar lançamento")
		return "criar lançamento"
	case n < 78: // baixa parcial ou total, em conta qualquer
		tipo := []string{"pagar", "receber"}[s.rnd.Intn(2)]
		if id := s.umLancamento(tipo); id != "" {
			body := map[string]any{"data": "2026-11-20", "conta_bancaria_id": contas[s.rnd.Intn(2)]}
			if s.rnd.Intn(2) == 0 {
				body["valor"] = cents(int64(s.rnd.Intn(500) + 100))
				body["tarifa"] = "1,50"
			}
			s.naoFalha(s.c.do("POST", "/v1/financeiro/contas-a-"+tipo+"/"+id+"/baixas", body), "baixar")
		}
		return "baixar"
	case n < 86: // estorno
		tipo := []string{"pagar", "receber"}[s.rnd.Intn(2)]
		if id := s.umLancamento(tipo); id != "" {
			s.naoFalha(s.c.do("POST", "/v1/financeiro/contas-a-"+tipo+"/"+id+"/cancelar-confirmacao", map[string]any{}), "estornar")
		}
		return "estornar"
	case n < 91: // cancelar lançamento
		tipo := []string{"pagar", "receber"}[s.rnd.Intn(2)]
		if id := s.umLancamento(tipo); id != "" {
			s.naoFalha(s.c.do("POST", "/v1/financeiro/contas-a-"+tipo+"/"+id+"/cancelar", nil), "cancelar lançamento")
		}
		return "cancelar lançamento"
	case n < 94: // excluir lançamento
		tipo := []string{"pagar", "receber"}[s.rnd.Intn(2)]
		if id := s.umLancamento(tipo); id != "" {
			s.naoFalha(s.c.do("POST", "/v1/financeiro/contas-a-"+tipo+"/excluir", map[string]any{"ids": []string{id}}), "excluir lançamento")
		}
		return "excluir lançamento"
	default: // transferência, às vezes desfeita
		r := s.naoFalha(s.c.do("POST", "/v1/financeiro/transferencias", map[string]any{"conta_origem_id": contas[i%2], "conta_destino_id": contas[(i+1)%2],
			"valor": cents(int64(s.rnd.Intn(20000) + 100)), "forma_pagamento_id": s.f.din, "vencimento": "2026-11-09"}), "transferir")
		if r.Status == 201 && s.rnd.Intn(2) == 0 {
			s.naoFalha(s.c.do("DELETE", "/v1/financeiro/transferencias/"+r.M()["id"].(string), nil), "desfazer transferência")
		}
		return "transferir"
	}
}

// Depois de uma sequência aleatória de vendas, edições, cancelamentos, exclusões, lançamentos, baixas, estornos e transferências,
// os resumos são exatamente a soma direta das tabelas de origem, e o saldo da API é o da conta como antes (fórmula antiga).
func TestResumosD10ConsistenciaAleatoria(t *testing.T) {
	h := setup(t)
	s := montarD10(t, h, "Resumos Aleatorio", 20261202)
	for i := 0; i < 160; i++ {
		op := s.operar(i)
		if i%10 == 9 {
			s.confere(fmt.Sprintf("%d operações (última: %s)", i+1, op))
		}
	}
	s.confere("a sequência inteira")
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM resumo_vendas_pedido WHERE tenant_id = $1`, s.tenant).Scan(&n)
	var l int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lancamento_baixas WHERE tenant_id = $1`, s.tenant).Scan(&l)
	if n == 0 || l == 0 {
		t.Fatalf("a sequência não exercitou os dois lados: %d vendas no resumo, %d baixas", n, l)
	}
	// o saldo que a API mostra é o saldo inicial mais a soma das baixas, pela fórmula antiga
	for _, conta := range []string{s.f.conta, s.f.conta2} {
		if got, esperado := contaSaldo(t, s.c, conta), s.saldoDireto(conta); got != esperado {
			t.Fatalf("saldo da conta %s: API %s, soma direta %s", conta, got, esperado)
		}
	}
}

// A reconstrução por empresa conserta qualquer divergência (e o comando de verificação a enxerga antes).
func TestResumosD10Reconstrucao(t *testing.T) {
	h := setup(t)
	s := montarD10(t, h, "Resumos Reconstroi", 7)
	for i := 0; i < 40; i++ {
		s.operar(i)
	}
	s.confere("o preparo")
	ctx := context.Background()
	for _, q := range []string{
		`UPDATE resumo_vendas_dia SET total = total + 1 WHERE tenant_id = $1`,
		`DELETE FROM resumo_financeiro_dia WHERE tenant_id = $1`,
		`UPDATE saldo_conta SET movimento = movimento + 5 WHERE tenant_id = $1`,
		`DELETE FROM resumo_vendas_dia_forma WHERE tenant_id = $1`,
	} {
		if _, err := h.db.Sys.Exec(ctx, q, s.tenant); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.divergencias()) == 0 {
		t.Fatal("a corrupção deveria aparecer em resumo_divergencias")
	}
	if _, err := h.db.Sys.Exec(ctx, `SELECT resumo_reconstruir($1::uuid)`, s.tenant); err != nil {
		t.Fatal(err)
	}
	s.confere("a reconstrução")
	// quem não é o dono do banco não chama as funções (SECURITY DEFINER: leria ou mexeria em outra empresa)
	if _, err := h.db.App.Exec(ctx, `SELECT resumo_reconstruir($1::uuid)`, s.tenant); err == nil {
		t.Fatal("o papel da aplicação não pode reconstruir resumos")
	}
	// QueryRow+Scan: o erro de permissão de um SELECT só chega ao ler a linha (Query devolve err nulo), e o Scan devolve a conexão ao pool
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM resumo_divergencias($1::uuid)`, s.tenant).Scan(&n); err == nil {
		t.Fatal("o papel da aplicação não pode ler divergências")
	}
}

// O painel mostra os mesmos números de antes: vendas, formas, custos e lucro contra o relatório de vendas (que segue somando
// os pedidos), e o financeiro e o saldo das contas contra a consulta antiga.
func TestResumosD10EquivalenciaPainel(t *testing.T) {
	h := setup(t)
	s := montarD10(t, h, "Resumos Equivale", 99)
	for i := 0; i < 90; i++ {
		s.operar(i)
	}
	s.confere("o preparo")
	for _, per := range [][2]string{{"2026-11-01", "2026-11-30"}, {"2026-11-04", "2026-11-06"}, {"2026-11-08", "2026-11-08"}, {"2026-01-01", "2026-12-31"}} {
		de, ate := per[0], per[1]
		res := painelDados(t, s.c, map[string]any{"de": de, "ate": ate, "widgets": []any{
			widget("fat", "kpi_faturamento"), widget("qtd", "kpi_vendas"), widget("luc", "kpi_lucro"), widget("tik", "kpi_ticket"),
			widget("formas", "formas_pagamento"), widget("tempo", "vendas_tempo"), widget("lojas", "faturamento_loja"), widget("dow", "vendas_dia_semana"),
		}})
		rel := gerarRel(t, s.c, "/v1/relatorios/vendas?loja_id=todas&de="+de+"&ate="+ate)
		if rel.Total == 0 {
			continue
		}
		if v := valorDe(t, res["fat"], "valor"); v != rel.Cartoes[0]["valor"] {
			t.Errorf("%s..%s faturamento %s != relatório %v", de, ate, v, rel.Cartoes[0]["valor"])
		}
		if v := valorDe(t, res["qtd"], "valor"); v != fmt.Sprint(rel.Total) {
			t.Errorf("%s..%s vendas %s != relatório %d", de, ate, v, rel.Total)
		}
		if v := valorDe(t, res["luc"], "valor"); v != fmt.Sprint(rel.Cartoes[2]["valor"]) {
			t.Errorf("%s..%s lucro %s != relatório %v", de, ate, v, rel.Cartoes[2]["valor"])
		}
		if v := valorDe(t, res["luc"], "custo"); v != fmt.Sprint(rel.Cartoes[1]["valor"]) {
			t.Errorf("%s..%s custo %s != relatório %v", de, ate, v, rel.Cartoes[1]["valor"])
		}
		if d := valorDe(t, res["luc"], "detalhe"); d != rel.Cartoes[2]["detalhe"] {
			t.Errorf("%s..%s indicadores %q != relatório %q", de, ate, d, rel.Cartoes[2]["detalhe"])
		}
		// formas: mesmos rótulos e valores; a ordem do relatório é a do hash do banco, então compara como mapa (as sobras de
		// arredondamento do rateio caem na última forma de cada ordem: até 2 centavos de diferença por forma)
		esperado := map[string]decimal.Decimal{}
		for _, p := range rel.Pagamentos {
			esperado[fmt.Sprint(p["rotulo"])] = decimal.RequireFromString(fmt.Sprint(p["valor"]))
		}
		formas := res["formas"].Dados["itens"].([]any)
		if len(formas) != len(esperado) {
			t.Errorf("%s..%s formas: %v vs %v", de, ate, formas, rel.Pagamentos)
		}
		somaF := decimal.Zero
		for _, f := range formas {
			m := f.(map[string]any)
			v := decimal.RequireFromString(m["valor"].(string))
			somaF = somaF.Add(v)
			if e, ok := esperado[m["rotulo"].(string)]; !ok || e.Sub(v).Abs().GreaterThan(decimal.RequireFromString("0.02")) {
				t.Errorf("%s..%s forma %v: painel %s, relatório %v", de, ate, m["rotulo"], v, e)
			}
		}
		if !somaF.Equal(decimal.RequireFromString(rel.Cartoes[0]["valor"].(string))) {
			t.Errorf("%s..%s as formas somam %s, o total é %v", de, ate, somaF, rel.Cartoes[0]["valor"])
		}
		// série por dia e total do período
		soma := decimal.Zero
		for _, p := range res["tempo"].Dados["pontos"].([]any) {
			soma = soma.Add(decimal.RequireFromString(p.(map[string]any)["valor"].(string)))
		}
		if !soma.Equal(decimal.RequireFromString(rel.Cartoes[0]["valor"].(string))) {
			t.Errorf("%s..%s série soma %s", de, ate, soma)
		}
	}

	// financeiro: consulta antiga (lançamentos) contra o painel e a API
	ctx := context.Background()
	h2 := h.db.Sys
	const base = `FROM lancamentos l JOIN situacoes_financeiro s ON s.id = l.situacao_id WHERE l.tenant_id = $1 AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND l.tipo = $2`
	const saldo = `greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0)`
	for _, tipo := range []string{"receber", "pagar"} {
		var aberto, vencido, total, pago string
		err := h2.QueryRow(ctx, `SELECT coalesce(sum(`+saldo+`) FILTER (WHERE NOT s.quitado),0)::numeric(14,2)::text,
			coalesce(sum(`+saldo+`) FILTER (WHERE NOT s.quitado AND l.vencimento < CURRENT_DATE),0)::numeric(14,2)::text,
			coalesce(sum(l.valor + l.juros - l.desconto),0)::numeric(14,2)::text, coalesce(sum(l.valor_pago),0)::numeric(14,2)::text `+base, s.tenant, tipo).Scan(&aberto, &vencido, &total, &pago)
		if err != nil {
			t.Fatal(err)
		}
		r := s.c.do("GET", "/v1/financeiro/resumo?de=2000-01-01&ate=2099-12-31", nil)
		expect(t, r, 200)
		lado := r.M()[tipo].(map[string]any)
		if lado["aberto"] != aberto || lado["total"] != total || lado["quitado"] != pago {
			t.Errorf("resumo %s: API %v, soma direta aberto=%s total=%s pago=%s", tipo, lado, aberto, total, pago)
		}
		_ = vencido
	}
	var nContas int
	var somaContas decimal.Decimal
	rowsC, err := h2.Query(ctx, `SELECT c.id::text FROM contas_bancarias c WHERE c.tenant_id = $1 AND c.ativo`, s.tenant)
	if err != nil {
		t.Fatal(err)
	}
	for rowsC.Next() {
		var id string
		rowsC.Scan(&id)
		somaContas = somaContas.Add(decimal.RequireFromString(contaSaldo(t, s.c, id)))
		nContas++
	}
	rowsC.Close()
	res := painelDados(t, s.c, map[string]any{"widgets": []any{widget("saldo", "saldo_conta")}})
	if v := valorDe(t, res["saldo"], "total"); v != somaContas.StringFixed(2) || nContas < 2 {
		t.Errorf("widget de saldo %s, soma das contas %s (%d contas)", v, somaContas, nContas)
	}
}

// Cada empresa só vê os próprios resumos, e quem não passou o tenant não vê nada.
func TestIsolamentoResumosD10(t *testing.T) {
	h := setup(t)
	a := montarD10(t, h, "Resumos Isola A", 1)
	b := montarD10(t, h, "Resumos Isola B", 2)
	for i := 0; i < 25; i++ {
		a.operar(i)
	}
	a.operar(0)
	// A troca de situação sorteada só escolhe «Em aberto» ou «Cancelada» (nenhuma lança financeiro): conforme a sequência, nenhuma venda
	// sobra contando. Uma venda na situação padrão (Concretizada) garante as linhas dos resumos de vendas, qualquer que seja o sorteio.
	a.naoFalha(a.c.do("POST", "/v1/vendas", a.corpoVenda(a.dia(), nil)), "venda que conta")
	a.confere("o preparo da A")
	ctx := context.Background()
	for _, tabela := range []string{"resumo_vendas_pedido", "resumo_vendas_dia", "resumo_vendas_dia_forma", "resumo_financeiro_dia", "saldo_conta", "resumo_estado"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
		var nA, nB int
		h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id = $1`, a.tenant).Scan(&nA)
		h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id = $1`, b.tenant).Scan(&nB)
		if nA == 0 {
			var vendas, contam, calc int
			h.db.Sys.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE s.lanca_financeiro), (SELECT count(*) FROM resumo_vendas_calcular(NULL, $1)) FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id WHERE p.tenant_id = $1 AND p.etapa = 'venda' AND p.deleted_at IS NULL`, a.tenant).Scan(&vendas, &contam, &calc)
			t.Fatalf("%s: a empresa A deveria ter linhas (vendas %d, que lançam financeiro %d, pelo cálculo %d, vendas criadas pelo teste %d)", tabela, vendas, contam, calc, len(a.vendas))
		}
		if nB != 0 && tabela != "saldo_conta" && tabela != "resumo_estado" { // a B foi ligada pelo montarD10: só a linha da chave e as contas dela
			t.Fatalf("%s: a empresa B (sem vendas) tem %d linhas", tabela, nB)
		}
	}
	// a empresa B não enxerga nada da A no painel, e o resumo dela continua batendo
	res := painelDados(t, b.c, map[string]any{"de": "2026-01-01", "ate": "2026-12-31", "widgets": []any{widget("fat", "kpi_faturamento"), widget("qtd", "kpi_vendas")}})
	if valorDe(t, res["qtd"], "valor") != "0" || valorDe(t, res["fat"], "valor") != "0.00" {
		t.Fatalf("a B viu vendas da A: %+v", res)
	}
	b.confere("o isolamento")
	// a escrita de uma empresa em nome de outra é barrada pela policy (WITH CHECK)
	tx, err := h.db.App.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, b.tenant)
	if _, err := tx.Exec(ctx, `INSERT INTO resumo_vendas_dia (tenant_id, loja_id, vendedor_id, dia) VALUES ($1, gen_random_uuid(), gen_random_uuid(), '2026-11-01')`, a.tenant); err == nil {
		t.Fatal("a policy deveria barrar a escrita em nome de outra empresa")
	}
}

// Várias escritas ao mesmo tempo no mesmo dia e na mesma conta não perdem soma (ON CONFLICT ... DO UPDATE SET x = x + EXCLUDED.x).
func TestResumosD10Concorrencia(t *testing.T) {
	h := setup(t)
	s := montarD10(t, h, "Resumos Concorre", 3)
	const n = 10
	var wg sync.WaitGroup
	var mu sync.Mutex
	var erros []string
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r := s.c.do("POST", "/v1/vendas", map[string]any{"cliente_id": s.x.cliente, "data": "2026-11-10",
				"itens": []map[string]any{{"item_id": s.x.servico, "quantidade": "1"}}, "parcelas": []map[string]any{{"vencimento": "2026-11-10", "valor": "250,00", "forma_id": s.x.formaDinheiro}}})
			mu.Lock()
			defer mu.Unlock()
			if r.Status != 201 {
				erros = append(erros, fmt.Sprintf("venda %d: %d %s", i, r.Status, r.Body))
			}
		}(i)
	}
	wg.Wait()
	if len(erros) > 0 {
		t.Fatal(strings.Join(erros, "\n"))
	}
	var qtd int
	var total string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT qtd, total::text FROM resumo_vendas_dia WHERE tenant_id = $1 AND dia = '2026-11-10'`, s.tenant).Scan(&qtd, &total); err != nil {
		t.Fatal(err)
	}
	if qtd != n || total != "2500.00" {
		t.Fatalf("no dia 10 deveriam ser %d vendas e 2500.00; resumo tem %d e %s", n, qtd, total)
	}
	s.confere("as vendas simultâneas")

	// baixas simultâneas na mesma conta
	var ids []string
	for i := 0; i < 6; i++ {
		r := s.c.do("POST", "/v1/financeiro/contas-a-receber", s.f.receber(map[string]any{"valor": "100,00"}))
		expect(t, r, 201)
		ids = append(ids, r.M()["id"].(string))
	}
	before := contaSaldo(t, s.c, s.f.conta)
	erros = nil
	for _, id := range ids {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			r := s.c.do("POST", "/v1/financeiro/contas-a-receber/"+id+"/baixas", map[string]any{"data": "2026-11-20"})
			mu.Lock()
			defer mu.Unlock()
			if r.Status != 200 {
				erros = append(erros, fmt.Sprintf("baixa %s: %d %s", id, r.Status, r.Body))
			}
		}(id)
	}
	wg.Wait()
	if len(erros) > 0 {
		t.Fatal(strings.Join(erros, "\n"))
	}
	ini, _ := decimal.NewFromString(before)
	if got := contaSaldo(t, s.c, s.f.conta); got != ini.Add(decimal.NewFromInt(600)).StringFixed(2) {
		t.Fatalf("saldo depois de 6 baixas simultâneas de 100: %s (antes %s)", got, before)
	}
	s.confere("as baixas simultâneas")
}

// Mudar a situação (que lança financeiro ou não) e o «quitado» da situação financeira move os resumos sem perder nada.
func TestResumosD10MudancaDeConfiguracao(t *testing.T) {
	h := setup(t)
	s := montarD10(t, h, "Resumos Config", 5)
	for i := 0; i < 20; i++ {
		s.operar(i)
	}
	s.confere("o preparo")
	ctx := context.Background()
	// a situação «Cancelada» passa a lançar financeiro e depois volta: os pedidos entram e saem do resumo
	if _, err := h.db.Sys.Exec(ctx, `UPDATE situacoes_pedido SET lanca_financeiro = NOT lanca_financeiro WHERE tenant_id = $1 AND etapa = 'venda'`, s.tenant); err != nil {
		t.Fatal(err)
	}
	s.confere("inverter lanca_financeiro")
	if _, err := h.db.Sys.Exec(ctx, `UPDATE situacoes_financeiro SET quitado = NOT quitado WHERE tenant_id = $1`, s.tenant); err != nil {
		t.Fatal(err)
	}
	s.confere("inverter quitado")
}

// Transferências simultâneas em sentidos opostos entre as mesmas contas não travam uma na outra (deadlock em saldo_conta) e os
// saldos finais batem: 8 de A para B e 8 de B para A, ao mesmo tempo, cada uma de 10,00 e 25,00.
func TestResumosD10TransferenciasOpostasSimultaneas(t *testing.T) {
	h := setup(t)
	s := montarD10(t, h, "Resumos Transf Opostas", 11)
	antesA, antesB := contaSaldo(t, s.c, s.f.conta), contaSaldo(t, s.c, s.f.conta2)
	const n = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	var erros []string
	for i := 0; i < 2*n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			o, d, v := s.f.conta, s.f.conta2, "10,00" // A para B
			if i%2 == 1 {
				o, d, v = s.f.conta2, s.f.conta, "25,00" // B para A
			}
			r := s.c.do("POST", "/v1/financeiro/transferencias", map[string]any{"conta_origem_id": o, "conta_destino_id": d, "valor": v, "forma_pagamento_id": s.f.din, "vencimento": "2026-11-09"})
			mu.Lock()
			defer mu.Unlock()
			if r.Status != 201 {
				erros = append(erros, fmt.Sprintf("transferência %d: %d %s", i, r.Status, r.Body))
			}
		}(i)
	}
	wg.Wait()
	if len(erros) > 0 {
		t.Fatal(strings.Join(erros, "\n"))
	}
	a0, _ := decimal.NewFromString(antesA)
	b0, _ := decimal.NewFromString(antesB)
	// A perde 8x10 e ganha 8x25 (+120); B o contrário (-120)
	if got := contaSaldo(t, s.c, s.f.conta); got != a0.Add(decimal.NewFromInt(120)).StringFixed(2) {
		t.Fatalf("saldo A %s, esperava %s", got, a0.Add(decimal.NewFromInt(120)).StringFixed(2))
	}
	if got := contaSaldo(t, s.c, s.f.conta2); got != b0.Sub(decimal.NewFromInt(120)).StringFixed(2) {
		t.Fatalf("saldo B %s, esperava %s", got, b0.Sub(decimal.NewFromInt(120)).StringFixed(2))
	}
	s.confere("as transferências opostas")
}

// A chave por empresa: desligado (o padrão) o painel e o saldo das contas saem das consultas de antes, mesmo com o resumo errado;
// ligado leem o resumo; e a empresa só liga quando nenhum resumo diverge da soma direta.
func TestResumosD10Chave(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	// empresa nova: sem linha em resumo_estado, ou seja, desligada
	c0, _ := h.empresa("Resumos Chave Nova")
	var t0 string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Resumos Chave Nova'`).Scan(&t0); err != nil {
		t.Fatal(err)
	}
	var n0 int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM resumo_estado WHERE tenant_id = $1 AND ativo`, t0).Scan(&n0)
	if n0 != 0 {
		t.Fatalf("empresa nova nasce com a leitura pelos resumos ligada (%d)", n0)
	}
	_ = c0

	s := montarD10(t, h, "Resumos Chave", 41)
	for i := 0; i < 40; i++ {
		s.operar(i)
	}
	s.confere("o preparo")
	for _, q := range []string{
		`UPDATE saldo_conta SET movimento = movimento + 777 WHERE tenant_id = $1`,
		`DELETE FROM resumo_financeiro_dia WHERE tenant_id = $1`,
		`UPDATE resumo_vendas_dia SET total = total + 1000, qtd = qtd + 1 WHERE tenant_id = $1`,
	} {
		if _, err := h.db.Sys.Exec(ctx, q, s.tenant); err != nil {
			t.Fatal(err)
		}
	}
	fatDireto := func() string {
		var v string
		h.db.Sys.QueryRow(ctx, `SELECT coalesce(sum(p.total),0)::numeric(14,2)::text FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id
			WHERE p.tenant_id = $1 AND p.deleted_at IS NULL AND p.etapa = 'venda' AND s.lanca_financeiro AND p.data_venda BETWEEN '2026-01-01' AND '2026-12-31'`, s.tenant).Scan(&v)
		return v
	}
	painel := func() (fat, receber string) {
		res := painelDados(t, s.c, map[string]any{"de": "2026-01-01", "ate": "2026-12-31", "widgets": []any{widget("fat", "kpi_faturamento")}})
		r := s.c.do("GET", "/v1/financeiro/resumo?de=2000-01-01&ate=2099-12-31", nil)
		expect(t, r, 200)
		return valorDe(t, res["fat"], "valor"), r.M()["receber"].(map[string]any)["total"].(string)
	}
	_, totalR, _ := s.financeiroDireto("receber")

	// ligado: lê o resumo corrompido
	fat, rec := painel()
	if fat == fatDireto() || rec == totalR {
		t.Fatalf("ligado deveria ler o resumo (corrompido): faturamento %s (direto %s), a receber %s (direto %s)", fat, fatDireto(), rec, totalR)
	}
	diferiu := false
	for _, conta := range []string{s.f.conta, s.f.conta2} {
		diferiu = diferiu || contaSaldo(t, s.c, conta) != s.saldoDireto(conta)
	}
	if !diferiu {
		t.Fatal("ligado, o saldo das contas deveria sair de saldo_conta (corrompido)")
	}

	// desligado: tudo igual à soma direta, mesmo com o resumo corrompido
	s.desativar()
	fat, rec = painel()
	if fat != fatDireto() || rec != totalR {
		t.Fatalf("desligado deveria ler as tabelas de origem: faturamento %s (direto %s), a receber %s (direto %s)", fat, fatDireto(), rec, totalR)
	}
	for _, conta := range []string{s.f.conta, s.f.conta2} {
		if got, esperado := contaSaldo(t, s.c, conta), s.saldoDireto(conta); got != esperado {
			t.Fatalf("desligado, saldo da conta %s: API %s, soma direta %s", conta, got, esperado)
		}
	}

	// não liga com resumo divergente; reconstruir conserta e então liga
	if _, err := h.db.Sys.Exec(ctx, `SELECT resumo_ativar($1::uuid)`, s.tenant); err == nil {
		t.Fatal("resumo_ativar deveria recusar enquanto houver divergência")
	}
	var ativo bool
	h.db.Sys.QueryRow(ctx, `SELECT coalesce((SELECT ativo FROM resumo_estado WHERE tenant_id = $1), false)`, s.tenant).Scan(&ativo)
	if ativo {
		t.Fatal("a recusa não pode deixar a chave ligada")
	}
	if _, err := h.db.Sys.Exec(ctx, `SELECT resumo_reconstruir($1::uuid)`, s.tenant); err != nil {
		t.Fatal(err)
	}
	s.ativar()
	fat, rec = painel()
	if fat != fatDireto() || rec != totalR {
		t.Fatalf("ligado depois de reconstruir: faturamento %s (direto %s), a receber %s (direto %s)", fat, fatDireto(), rec, totalR)
	}
	for _, conta := range []string{s.f.conta, s.f.conta2} {
		if got, esperado := contaSaldo(t, s.c, conta), s.saldoDireto(conta); got != esperado {
			t.Fatalf("ligado e reconstruído, saldo da conta %s: API %s, soma direta %s", conta, got, esperado)
		}
	}

	// a aplicação (papel nitrous_app) não mexe na chave, nem a da empresa vizinha
	for _, q := range []string{`SELECT resumo_ativar($1::uuid)`, `SELECT resumo_desativar($1::uuid)`} {
		if _, err := h.db.App.Exec(ctx, q, s.tenant); err == nil {
			t.Fatalf("o papel da aplicação não pode executar %s", q)
		}
	}
}

// Caminhos de escrita que o painel não faz sozinho: venda a prazo com devolução em vale, adiantamento e uso de crédito do cliente,
// adiantamento a fornecedor e abatimento (baixas «sem caixa»), fatura do cartão da empresa, e SQL em massa fora da API. Depois de cada
// um, resumo == soma direta, o saldo da conta é o de antes, e ligado = desligado nos números que a tela mostra.
func TestResumosD10CaminhosDeEscrita(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	s := montarD10(t, h, "Resumos Caminhos", 31)
	c, b, x := s.c, s.f, s.x
	conferirSaldos := func(depois string) {
		t.Helper()
		s.confere(depois)
		for _, conta := range []string{b.conta, b.conta2} {
			if got, esperado := contaSaldo(t, c, conta), s.saldoDireto(conta); got != esperado {
				t.Fatalf("depois de %s, saldo da conta %s: API %s, soma direta %s", depois, conta, got, esperado)
			}
		}
	}

	// venda a prazo e devolução em vale (abate as parcelas; vale não move dinheiro)
	venda := vendaAPrazo(t, c, x, "2", "20,00", "11,20")
	conferirSaldos("a venda a prazo")
	expect(t, devolverItem(c, venda, "1", "vale"), 201)
	conferirSaldos("a devolução em vale")

	// crédito do cliente (OE-29b): o adiantamento entra na conta; o uso é baixa sem caixa; estornar devolve o crédito
	r := c.do("POST", "/v1/clientes", clientePJ("42407426000104", "Mercado Credito D10"))
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/creditos-cliente", map[string]any{"cliente_id": cli, "valor": "300,00", "data": "2026-11-10", "conta_bancaria_id": b.conta, "forma_pagamento_id": b.din}), 201)
	conferirSaldos("o adiantamento do cliente")
	r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"valor": "500,00", "competencia": "2026-11-05", "vencimento": "2026-11-20", "pessoa_id": cli}))
	expect(t, r, 201)
	rec := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+rec+"/baixas", map[string]any{"usar_credito": true, "valor": "200,00", "data": "2026-11-12"}), 200)
	conferirSaldos("o uso do crédito do cliente")
	var semCaixa int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM lancamento_baixas WHERE tenant_id = $1 AND sem_caixa AND credito_id IS NOT NULL`, s.tenant).Scan(&semCaixa)
	if semCaixa != 1 {
		t.Fatalf("o uso do crédito deveria ser 1 baixa sem caixa: %d", semCaixa)
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+rec+"/baixas", map[string]any{"valor": "100,00", "data": "2026-11-13", "conta_bancaria_id": b.conta}), 200)
	conferirSaldos("uma baixa em dinheiro depois do crédito")
	s.naoFalha(c.do("POST", "/v1/financeiro/contas-a-receber/"+rec+"/cancelar-confirmacao", map[string]any{}), "estornar baixa")
	conferirSaldos("o estorno da baixa")

	// adiantamento a fornecedor (FIN-10) e abatimento na conta a pagar (baixa sem caixa)
	forn := fornecedor(t, c, "11444777000161", "Fornecedor Adiantado D10")
	adiantar(t, c, b, forn, "300,00")
	conferirSaldos("o adiantamento ao fornecedor")
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"pessoa_id": forn, "valor": "1.000,00", "conta_bancaria_id": b.conta2}))
	expect(t, r, 201)
	lid := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/abater-adiantamento", map[string]any{"valor": "100,00", "data": "2026-12-02"}), 200)
	conferirSaldos("o abatimento do adiantamento")

	// cartão da empresa (FIN-04): fechar a fatura cria a conta a pagar; pagar baixa com tarifa
	cartao, _ := montarCartao(t, c, b)
	f03 := faturaDoMes(t, c, cartao, "2020-03-01")
	conferirSaldos("as compras no cartão")
	expect(t, c.do("POST", "/v1/financeiro/cartoes/faturas/"+f03["id"].(string)+"/fechar", nil), 200)
	conferirSaldos("o fechamento da fatura")
	s.naoFalha(c.do("POST", "/v1/financeiro/cartoes/faturas/"+f03["id"].(string)+"/pagar", map[string]any{"data": "2020-03-20", "tarifa": "2,00"}), "pagar fatura")
	conferirSaldos("o pagamento da fatura")

	// SQL em massa fora da API (migração de dados, correção manual): instruções de várias linhas e de um só lançamento
	for _, q := range []string{
		`UPDATE pedidos SET data_venda = data_venda + 1 WHERE tenant_id = $1 AND etapa = 'venda' AND data_venda IS NOT NULL`,
		`UPDATE pedido_itens SET custo_unit = custo_unit + 1 WHERE tenant_id = $1`,
		`UPDATE lancamentos SET vencimento = vencimento + 3 WHERE tenant_id = $1`,
		`UPDATE lancamento_baixas SET tarifa = tarifa + 1 WHERE tenant_id = $1 AND estornada_em IS NULL AND conta_id IS NOT NULL AND NOT sem_caixa`,
		`UPDATE lancamento_baixas SET conta_id = (SELECT conta_id FROM lancamento_baixas x WHERE x.tenant_id = $1 AND x.conta_id IS NOT NULL LIMIT 1) WHERE tenant_id = $1 AND conta_id IS NOT NULL AND NOT sem_caixa`,
		`UPDATE lancamentos SET cancelado_em = now() WHERE id = (SELECT id FROM lancamentos WHERE tenant_id = $1 AND tipo = 'pagar' AND origem <> 'fatura_cartao' ORDER BY created_at LIMIT 1)`,
	} {
		if _, err := h.db.Sys.Exec(ctx, q, s.tenant); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		conferirSaldos(q)
	}
}

// Ligado = desligado: os números que a tela mostra (resumo financeiro, contas bancárias, contas a vencer, KPIs e séries de vendas)
// são os mesmos pelos resumos e pelas consultas de antes. Só a ordem das formas de pagamento pode mudar (o relatório devolvia na ordem do hash).
func TestResumosD10LigadoIgualDesligado(t *testing.T) {
	h := setup(t)
	s := montarD10(t, h, "Resumos Liga Desliga", 77)
	for i := 0; i < 90; i++ {
		s.operar(i)
	}
	// crédito do cliente: o resumo guarda valor_pago inteiro e a tela desconta a parte paga com crédito
	r := s.c.do("POST", "/v1/clientes", clientePJ("42407426000104", "Mercado Credito LD"))
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	expect(t, s.c.do("POST", "/v1/financeiro/creditos-cliente", map[string]any{"cliente_id": cli, "valor": "300,00", "data": "2026-11-10", "conta_bancaria_id": s.f.conta, "forma_pagamento_id": s.f.din}), 201)
	r = s.c.do("POST", "/v1/financeiro/contas-a-receber", s.f.receber(map[string]any{"valor": "500,00", "competencia": "2026-11-05", "vencimento": "2026-11-20", "pessoa_id": cli}))
	expect(t, r, 201)
	expect(t, s.c.do("POST", "/v1/financeiro/contas-a-receber/"+r.M()["id"].(string)+"/baixas", map[string]any{"usar_credito": true, "valor": "200,00", "data": "2026-11-12"}), 200)
	s.confere("o preparo")

	foto := func() map[string]string {
		out := map[string]string{}
		for _, caminho := range []string{
			"/v1/financeiro/resumo?de=2000-01-01&ate=2099-12-31", "/v1/financeiro/resumo?de=2026-11-01&ate=2026-11-30", "/v1/financeiro/resumo",
			"/v1/financeiro/contas-bancarias",
		} {
			r := s.c.do("GET", caminho, nil)
			expect(t, r, 200)
			out[caminho] = string(r.Body)
		}
		res := painelDados(t, s.c, map[string]any{"de": "2026-01-01", "ate": "2026-12-31", "widgets": []any{
			widget("fat", "kpi_faturamento"), widget("qtd", "kpi_vendas"), widget("luc", "kpi_lucro"), widget("tik", "kpi_ticket"),
			widget("tempo", "vendas_tempo"), widget("lojas", "faturamento_loja"), widget("dow", "vendas_dia_semana"),
			widget("rec", "kpi_receber"), widget("pag", "kpi_pagar"), widget("atr", "kpi_atraso"), widget("sal", "kpi_saldo_contas"), widget("sc", "saldo_conta"),
			widget("v1", "contas_vencer", "lado", "receber", "aba", "vencidas"), widget("v2", "contas_vencer", "lado", "pagar", "aba", "proximos"),
			widget("v3", "contas_vencer", "lado", "receber", "aba", "hoje"),
		}})
		for k, v := range res {
			out["painel/"+k] = fmt.Sprint(v.Status, v.Dados)
		}
		return out
	}
	ligado := foto()
	s.desativar()
	desligado := foto()
	for k, v := range desligado {
		if ligado[k] != v {
			t.Errorf("%s difere:\n ligado:    %.600s\n desligado: %.600s", k, ligado[k], v)
		}
	}
	// o resumo financeiro desligado é a soma direta (conferência da própria soma direta com o crédito descontado)
	for _, tipo := range []string{"receber", "pagar"} {
		aberto, total, pago := s.financeiroDireto(tipo)
		lado := s.c.do("GET", "/v1/financeiro/resumo?de=2000-01-01&ate=2099-12-31", nil).M()[tipo].(map[string]any)
		if lado["aberto"] != aberto || lado["total"] != total || lado["quitado"] != pago {
			t.Errorf("resumo %s: API %v, soma direta aberto=%s total=%s pago=%s", tipo, lado, aberto, total, pago)
		}
	}
}

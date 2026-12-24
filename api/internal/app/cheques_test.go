package app_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/eventos"
)

// CHQ-01: cheques recebidos (pré-datados). A baixa da parcela, o estorno e o pagamento da conta do fornecedor passam pelo caminho de
// sempre do Financeiro (financeiro/baixas.go); aqui se prova que cada cheque baixa uma vez, que a devolução reabre sem apagar a trilha
// e que nada vaza entre empresas.

type chequeCen struct {
	cobrancaCen
}

func novoChequeCen(t *testing.T, h *harness, nome string) chequeCen {
	return chequeCen{novaCobranca(t, h, nome)}
}

// parcela cria uma conta a receber do cliente (vencimento em 30 dias) e devolve o id.
func (x chequeCen) parcela(t *testing.T, valor string) string {
	t.Helper()
	r := x.c.do("POST", "/v1/financeiro/contas-a-receber", x.fin.receber(map[string]any{"pessoa_id": x.cliente, "valor": valor, "vencimento": diaRelogio(30)}))
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func (x chequeCen) cheque(over map[string]any) map[string]any {
	m := map[string]any{"cliente_id": x.cliente, "numero": "000123", "banco": "341", "agencia": "0712", "conta": "45678-9", "emitente": "Mercado Silva LTDA", "valor": "400,00", "bom_para": diaRelogio(30)}
	for k, v := range over {
		m[k] = v
	}
	return m
}

func (x chequeCen) criar(t *testing.T, lanc string, over map[string]any) string {
	t.Helper()
	m := x.cheque(over)
	m["lancamento_id"] = lanc
	r := x.c.do("POST", "/v1/financeiro/cheques", m)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func (x chequeCen) acao(t *testing.T, id, acao string, corpo map[string]any, status int) map[string]any {
	t.Helper()
	if corpo == nil {
		corpo = map[string]any{}
	}
	r := x.c.do("POST", "/v1/financeiro/cheques/"+id+"/"+acao, corpo)
	expect(t, r, status)
	return r.M()
}

func (x chequeCen) lancamento(t *testing.T, id, tipo string) map[string]any {
	t.Helper()
	r := x.c.do("GET", "/v1/financeiro/contas-a-"+tipo+"/"+id, nil)
	expect(t, r, 200)
	return r.M()
}

// saldosDasContas devolve o saldo de cada conta bancária da empresa (o mesmo que o fluxo de caixa por conta soma).
func (x chequeCen) saldosDasContas(t *testing.T) map[string]string {
	t.Helper()
	var pg struct{ Items []map[string]any }
	r := x.c.do("GET", "/v1/financeiro/contas-bancarias", nil)
	expect(t, r, 200)
	r.JSON(&pg)
	out := map[string]string{}
	for _, c := range pg.Items {
		out[c["id"].(string)] = fmt.Sprint(c["saldo"])
	}
	return out
}

func (x chequeCen) depositado(t *testing.T, id string) {
	t.Helper()
	x.acao(t, id, "depositar", map[string]any{"conta_bancaria_id": x.fin.conta, "confirmar_antecipado": true}, 200)
}

func baixasDoCheque(t *testing.T, h *harness, lanc string) int {
	t.Helper()
	return contar(t, h, `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NULL`, lanc)
}

func TestChequeCompensadoBaixaAParcelaUmaVez(t *testing.T) {
	h := setup(t)
	x := novoChequeCen(t, h, "Cheque Compensa")
	lanc := x.parcela(t, "1.000,00")
	id := x.criar(t, lanc, nil)

	// o mesmo cheque duas vezes é recusado
	m := x.cheque(nil)
	m["lancamento_id"] = lanc
	expect(t, x.c.do("POST", "/v1/financeiro/cheques", m), 422)
	// valor acima do saldo (o cheque de 400 já está comprometido)
	expect(t, x.c.do("POST", "/v1/financeiro/cheques", x.cheque(map[string]any{"lancamento_id": lanc, "numero": "000124", "valor": "700,00"})), 422)

	// compensar sem depositar não vale
	x.acao(t, id, "compensar", nil, 409)
	// depositar antes do bom para pede confirmação (409 com o código próprio)
	r := x.c.do("POST", "/v1/financeiro/cheques/"+id+"/depositar", map[string]any{"conta_bancaria_id": x.fin.conta})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "cheque_antes_do_bom_para") {
		t.Fatalf("falta o código da confirmação: %s", r.Body)
	}
	if x.lancamento(t, lanc, "receber")["valor_pago"] != "0.00" {
		t.Fatal("depositar não baixa a parcela")
	}
	dep := x.acao(t, id, "depositar", map[string]any{"conta_bancaria_id": x.fin.conta, "confirmar_antecipado": true}, 200)
	if dep["status"] != "depositado" || dep["conta_financeira_nome"] == "" {
		t.Fatalf("depositado: %v", dep)
	}
	if x.lancamento(t, lanc, "receber")["valor_pago"] != "0.00" {
		t.Fatal("a parcela só baixa na compensação")
	}

	// duas compensações ao mesmo tempo: uma vale, a outra é recusada, e a parcela baixa uma vez só
	var wg sync.WaitGroup
	codigos := make([]int, 2)
	for i := range codigos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codigos[i] = x.c.do("POST", "/v1/financeiro/cheques/"+id+"/compensar", map[string]any{}).Status
		}()
	}
	wg.Wait()
	if !(codigos[0] == 200 && codigos[1] == 409) && !(codigos[0] == 409 && codigos[1] == 200) {
		t.Fatalf("compensações simultâneas: %v", codigos)
	}
	l := x.lancamento(t, lanc, "receber")
	if l["valor_pago"] != "400.00" || l["saldo"] != "600.00" || baixasDoCheque(t, h, lanc) != 1 {
		t.Fatalf("a parcela deve ter uma baixa de 400: %v (baixas ativas %d)", l["valor_pago"], baixasDoCheque(t, h, lanc))
	}
	x.acao(t, id, "compensar", nil, 409)
	got := x.c.do("GET", "/v1/financeiro/cheques/"+id, nil)
	expect(t, got, 200)
	if got.M()["status"] != "compensado" || got.M()["baixa_id"] == nil {
		t.Fatalf("cheque compensado: %v", got.M())
	}
	// só o que ainda está na carteira se exclui
	expect(t, x.c.do("DELETE", "/v1/financeiro/cheques/"+id, nil), 409)
}

func TestChequeDevolvidoReabreSemApagarATrilha(t *testing.T) {
	h := setup(t)
	x := novoChequeCen(t, h, "Cheque Devolve")
	lanc := x.parcela(t, "500,00")
	id := x.criar(t, lanc, map[string]any{"valor": "500,00"})
	x.acao(t, id, "devolver", map[string]any{"motivo": "11 sem fundos"}, 409) // ainda na carteira
	x.depositado(t, id)
	x.acao(t, id, "compensar", nil, 200)
	if l := x.lancamento(t, lanc, "receber"); l["saldo"] != "0.00" {
		t.Fatalf("parcela quitada: %v", l["saldo"])
	}
	x.acao(t, id, "devolver", map[string]any{"motivo": ""}, 422)
	dev := x.acao(t, id, "devolver", map[string]any{"motivo": "11 sem fundos"}, 200)
	if dev["status"] != "devolvido" || dev["devolvido_motivo"] != "11 sem fundos" {
		t.Fatalf("devolvido: %v", dev)
	}
	l := x.lancamento(t, lanc, "receber")
	if l["saldo"] != "500.00" || l["valor_pago"] != "0.00" {
		t.Fatalf("a parcela deve reabrir: saldo %v pago %v", l["saldo"], l["valor_pago"])
	}
	// a baixa antiga continua na trilha, marcada como estornada
	if n := contar(t, h, `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NOT NULL`, lanc); n != 1 {
		t.Fatalf("a baixa estornada tem de ficar na trilha: %d", n)
	}
	if baixasDoCheque(t, h, lanc) != 0 {
		t.Fatal("não pode sobrar baixa ativa")
	}
	// o cliente fica com o aviso que a venda mostra
	var aviso string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(aviso_venda, '') FROM pessoas WHERE id = $1`, x.cliente).Scan(&aviso); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(aviso, "Cheque nº 000123 devolvido") || !strings.Contains(aviso, "11 sem fundos") {
		t.Fatalf("aviso do cliente: %q", aviso)
	}
	// devolvido não volta a ser compensado nem devolvido de novo
	x.acao(t, id, "compensar", nil, 409)
	x.acao(t, id, "devolver", map[string]any{"motivo": "de novo"}, 409)
	// e o cheque devolvido não conta como comprometido: um novo cheque pode cobrir a parcela
	x.criar(t, lanc, map[string]any{"numero": "000200", "valor": "500,00"})
}

func TestChequeRepassadoPagaAContaDoFornecedor(t *testing.T) {
	h := setup(t)
	x := novoChequeCen(t, h, "Cheque Repassa")
	lanc := x.parcela(t, "1.000,00")
	id := x.criar(t, lanc, map[string]any{"valor": "250,00"})

	pagar := func(valor string) string {
		r := x.c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(map[string]any{"valor": valor, "vencimento": diaRelogio(30)}))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	pequena := pagar("100,00")
	grande := pagar("300,00")
	// repassar acima do valor da conta é recusado
	x.acao(t, id, "repassar", map[string]any{"lancamento_id": pequena}, 422)
	if x.lancamento(t, pequena, "pagar")["valor_pago"] != "0.00" || x.lancamento(t, lanc, "receber")["valor_pago"] != "0.00" {
		t.Fatal("repasse recusado não pode baixar nada")
	}
	saldosAntes := x.saldosDasContas(t)
	rep := x.acao(t, id, "repassar", map[string]any{"lancamento_id": grande}, 200)
	if rep["status"] != "repassado" || rep["repassado_lancamento_id"] != grande {
		t.Fatalf("repassado: %v", rep)
	}
	if p := x.lancamento(t, grande, "pagar"); p["valor_pago"] != "250.00" || p["saldo"] != "50.00" {
		t.Fatalf("conta a pagar: %v %v", p["valor_pago"], p["saldo"])
	}
	if r := x.lancamento(t, lanc, "receber"); r["valor_pago"] != "250.00" || r["saldo"] != "750.00" {
		t.Fatalf("a parcela do cliente abate o cheque: pago %v saldo %v", r["valor_pago"], r["saldo"])
	}
	// o repasse não move dinheiro no banco: as duas baixas ficam sem conta bancária e nenhum saldo de conta muda
	if n := contar(t, h, `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id IN ($1, $2) AND estornada_em IS NULL AND conta_id IS NULL`, lanc, grande); n != 2 {
		t.Fatalf("as duas baixas do repasse devem ficar sem conta bancária: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id IN ($1, $2) AND conta_id IS NOT NULL`, lanc, grande); n != 0 {
		t.Fatalf("nenhuma baixa pode apontar para conta bancária: %d", n)
	}
	if depois := x.saldosDasContas(t); fmt.Sprint(depois) != fmt.Sprint(saldosAntes) {
		t.Fatalf("o saldo das contas bancárias não pode mudar: antes %v, depois %v", saldosAntes, depois)
	}
	x.acao(t, id, "repassar", map[string]any{"lancamento_id": grande}, 409) // uma vez só

	// o fornecedor devolveu: as duas baixas são estornadas, com trilha
	x.acao(t, id, "devolver", map[string]any{"motivo": "21 sustado"}, 200)
	if p := x.lancamento(t, grande, "pagar"); p["valor_pago"] != "0.00" {
		t.Fatalf("conta a pagar reaberta: %v", p["valor_pago"])
	}
	if r := x.lancamento(t, lanc, "receber"); r["valor_pago"] != "0.00" {
		t.Fatalf("parcela reaberta: %v", r["valor_pago"])
	}
	if n := contar(t, h, `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id IN ($1, $2) AND estornada_em IS NOT NULL`, lanc, grande); n != 2 {
		t.Fatalf("trilha das baixas estornadas: %d", n)
	}
	if depois := x.saldosDasContas(t); fmt.Sprint(depois) != fmt.Sprint(saldosAntes) {
		t.Fatalf("a devolução do repasse também não mexe no banco: antes %v, depois %v", saldosAntes, depois)
	}
}

func TestChequeListaFiltrosCarteiraEExclusao(t *testing.T) {
	h := setup(t)
	x := novoChequeCen(t, h, "Cheque Lista")
	lanc := x.parcela(t, "1.000,00")
	a := x.criar(t, lanc, map[string]any{"numero": "100", "valor": "100,00", "bom_para": diaRelogio(10), "emitente": "Joana Souza"})
	x.criar(t, lanc, map[string]any{"numero": "101", "valor": "200,00", "bom_para": diaRelogio(10)})
	x.criar(t, lanc, map[string]any{"numero": "102", "valor": "300,00", "bom_para": diaRelogio(40)})
	x.depositado(t, a)

	var pg struct {
		Total  int
		Soma   string
		Items  []map[string]any
		Resumo []map[string]any
	}
	r := x.c.do("GET", "/v1/financeiro/cheques?status=em_carteira&sort=valor&order=desc", nil)
	expect(t, r, 200)
	r.JSON(&pg)
	if pg.Total != 2 || pg.Soma != "500.00" || pg.Items[0]["numero"] != "102" {
		t.Fatalf("lista em carteira: %+v", pg)
	}
	if len(pg.Resumo) != 2 { // o resumo ignora o filtro de estado
		t.Fatalf("resumo por estado: %v", pg.Resumo)
	}
	r = x.c.do("GET", "/v1/financeiro/cheques?q=joana", nil)
	r.JSON(&pg)
	if pg.Total != 1 || pg.Items[0]["id"] != a {
		t.Fatalf("busca por emitente: %+v", pg)
	}
	r = x.c.do("GET", "/v1/financeiro/cheques?de="+diaRelogio(35)+"&ate="+diaRelogio(45), nil)
	r.JSON(&pg)
	if pg.Total != 1 || pg.Items[0]["numero"] != "102" {
		t.Fatalf("filtro por bom para: %+v", pg)
	}

	// relatório «Cheques em carteira por data»: só o que não foi depositado, por dia
	var cart struct {
		Dias       []map[string]any
		Quantidade int
		Valor      string
	}
	r = x.c.do("GET", "/v1/financeiro/cheques/carteira", nil)
	expect(t, r, 200)
	r.JSON(&cart)
	if cart.Quantidade != 2 || cart.Valor != "500.00" || len(cart.Dias) != 2 || cart.Dias[0]["bom_para"] != diaRelogio(10) {
		t.Fatalf("carteira por data: %+v", cart)
	}

	// excluir só o que está na carteira
	id := x.criar(t, lanc, map[string]any{"numero": "103", "valor": "50,00"})
	expect(t, x.c.do("DELETE", "/v1/financeiro/cheques/"+id, nil), 204)
	expect(t, x.c.do("GET", "/v1/financeiro/cheques/"+id, nil), 404)
}

func TestChequeAgendaESinoNoBomPara(t *testing.T) {
	h := setup(t)
	x := novoChequeCen(t, h, "Cheque Agenda")
	lanc := x.parcela(t, "1.000,00")
	hoje := x.criar(t, lanc, map[string]any{"numero": "300", "bom_para": diaRelogio(0), "valor": "100,00"})
	x.criar(t, lanc, map[string]any{"numero": "301", "bom_para": diaRelogio(3), "valor": "100,00"})

	// camada da Agenda «Cheques a depositar»: um item por dia
	v := agendaDe(t, x.c, fmt.Sprintf("de=%s&ate=%s", diaRelogio(0), diaRelogio(5)))
	if n, titulo, d := v.tipo("cheque_bom_para"); n != 2 || !strings.Contains(titulo, "cheque nº 301") || d != diaRelogio(3) {
		t.Fatalf("camada de cheques: %d %q %s %+v", n, titulo, d, v.Itens)
	}
	if v.estado("cheques") != "ok" {
		t.Fatalf("estado da camada: %s", v.estado("cheques"))
	}

	// no dia do bom para, um aviso por cheque (uma vez só, mesmo repetindo a rodada)
	preparaTempo(t, h)
	rodaTempo(t, h, time.Now())
	novaRodada(t, h)
	rodaTempo(t, h, time.Now())
	ev := eventosDe(t, h, x.tenant, eventos.ChequeBomPara)
	if len(ev) != 1 || ev[0].Agregado.String() != hoje || ev[0].Carga["numero"] != "300" {
		t.Fatalf("eventos do bom para: %+v", ev)
	}
	// cheque já depositado não avisa
	preparaTempo(t, h)
	x.depositado(t, hoje)
	rodaTempo(t, h, time.Now())
	if n := len(eventosDe(t, h, x.tenant, eventos.ChequeBomPara)); n != 0 {
		t.Fatalf("depositado não avisa: %d", n)
	}
}

func TestChequeValidacoesECliente(t *testing.T) {
	h := setup(t)
	a := novoChequeCen(t, h, "Cheque Valida A")
	b := novoChequeCen(t, h, "Cheque Valida B")
	lancA := a.parcela(t, "1.000,00")
	// campos obrigatórios e valor
	expect(t, a.c.do("POST", "/v1/financeiro/cheques", a.cheque(map[string]any{"lancamento_id": lancA, "numero": " "})), 422)
	expect(t, a.c.do("POST", "/v1/financeiro/cheques", a.cheque(map[string]any{"lancamento_id": lancA, "bom_para": ""})), 422)
	expect(t, a.c.do("POST", "/v1/financeiro/cheques", a.cheque(map[string]any{"lancamento_id": lancA, "valor": "0"})), 422)
	// cliente de outra empresa é recusado; parcela de outra empresa não existe
	expect(t, a.c.do("POST", "/v1/financeiro/cheques", a.cheque(map[string]any{"lancamento_id": lancA, "cliente_id": b.cliente})), 422)
	expect(t, b.c.do("POST", "/v1/financeiro/cheques", b.cheque(map[string]any{"lancamento_id": lancA})), 404)
	// um fornecedor não é cliente
	forn := a.c.do("POST", "/v1/fornecedores", clientePJ("11.222.333/0001-81", "Fornecedor Chq"))
	expect(t, forn, 201)
	expect(t, a.c.do("POST", "/v1/financeiro/cheques", a.cheque(map[string]any{"lancamento_id": lancA, "cliente_id": forn.M()["id"]})), 422)
	// parcela já quitada não recebe cheque
	expect(t, a.c.do("POST", "/v1/financeiro/contas-a-receber/"+lancA+"/baixas", map[string]any{}), 200)
	expect(t, a.c.do("POST", "/v1/financeiro/cheques", a.cheque(map[string]any{"lancamento_id": lancA})), 422)
}

func TestIsolamentoCheques(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a := novoChequeCen(t, h, "Cheque Iso A")
	b := novoChequeCen(t, h, "Cheque Iso B")
	lancA := a.parcela(t, "1.000,00")
	id := a.criar(t, lancA, nil)
	lancB := b.parcela(t, "1.000,00")
	b.criar(t, lancB, nil) // o mesmo banco, agência, conta e número em outra empresa não conflita

	expect(t, b.c.do("GET", "/v1/financeiro/cheques/"+id, nil), 404)
	expect(t, b.c.do("DELETE", "/v1/financeiro/cheques/"+id, nil), 404)
	b.acao(t, id, "depositar", map[string]any{"conta_bancaria_id": b.fin.conta, "confirmar_antecipado": true}, 404)
	b.acao(t, id, "devolver", map[string]any{"motivo": "x"}, 404)
	var pg struct{ Total int }
	b.c.do("GET", "/v1/financeiro/cheques?loja_id=todas", nil).JSON(&pg)
	if pg.Total != 1 {
		t.Fatalf("a empresa B só vê o próprio cheque: %d", pg.Total)
	}

	// RLS e FK composta
	txEmpresa(t, h, b.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		var outras int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM cheques WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
			return err
		}
		if outras != 0 {
			return fmt.Errorf("a empresa B enxerga %d cheque(s) da A", outras)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO cheques (id, tenant_id, loja_id, cliente_id, lancamento_id, numero, banco, emitente, valor, bom_para)
			VALUES ($1, $2, $3, $4, $5, 'x', 'x', 'x', 1, current_date)`, uuid.New(), a.tenant, a.loja, a.cliente, lancA); err == nil {
			return fmt.Errorf("B gravou cheque em nome da A")
		}
		return nil
	})
	for _, c := range []struct{ nome, cliente, lanc, loja string }{
		{"cliente", a.cliente, lancB, b.loja}, {"parcela", b.cliente, lancA, b.loja}, {"loja", b.cliente, lancB, a.loja},
	} {
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO cheques (id, tenant_id, loja_id, cliente_id, lancamento_id, numero, banco, emitente, valor, bom_para)
			VALUES ($1, $2, $3, $4, $5, 'y', 'y', 'y', 1, current_date)`, uuid.New(), b.tenant, c.loja, c.cliente, c.lanc); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
			t.Fatalf("FK composta deveria barrar %s de outra empresa: %v", c.nome, err)
		}
	}
}

func TestChequeDevolvidoDoDepositoEReapresentacao(t *testing.T) {
	h := setup(t)
	x := novoChequeCen(t, h, "Cheque Reapresenta")
	lanc := x.parcela(t, "500,00")
	id := x.criar(t, lanc, map[string]any{"valor": "500,00"})
	x.acao(t, id, "reapresentar", nil, 409) // só o devolvido volta
	x.depositado(t, id)
	// devolvido direto do depósito: não havia baixa, a parcela segue aberta e o cliente ganha o aviso
	dev := x.acao(t, id, "devolver", map[string]any{"motivo": "11 sem fundos"}, 200)
	if dev["status"] != "devolvido" || dev["devolucoes"] != float64(1) {
		t.Fatalf("devolvido do depósito: %v", dev)
	}
	if l := x.lancamento(t, lanc, "receber"); l["saldo"] != "500.00" || baixasDoCheque(t, h, lanc) != 0 {
		t.Fatalf("a parcela segue aberta, sem baixa: %v", l["saldo"])
	}
	var aviso string
	h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(aviso_venda, '') FROM pessoas WHERE id = $1`, x.cliente).Scan(&aviso)
	if !strings.Contains(aviso, "Cheque nº 000123 devolvido") {
		t.Fatalf("aviso do cliente: %q", aviso)
	}

	// reapresentar: volta à carteira, com o contador e a trilha
	re := x.acao(t, id, "reapresentar", nil, 200)
	if re["status"] != "em_carteira" || re["devolucoes"] != float64(1) || re["baixa_id"] != nil || re["conta_financeira_id"] != nil {
		t.Fatalf("reapresentado: %v", re)
	}
	// a trilha do cheque (devolvido e reapresentado) fica na auditoria
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE entidade = 'cheque' AND entidade_id = $1 AND acao IN ('devolvido', 'reapresentado')`, uuid.MustParse(id)); n != 2 {
		t.Fatalf("trilha do cheque: %d", n)
	}
	x.depositado(t, id)
	x.acao(t, id, "compensar", nil, 200)
	if l := x.lancamento(t, lanc, "receber"); l["saldo"] != "0.00" {
		t.Fatalf("compensado depois de reapresentar: %v", l["saldo"])
	}
	// a segunda devolução é definitiva: volta a devolvido, com contador 2, e não reapresenta de novo
	dev = x.acao(t, id, "devolver", map[string]any{"motivo": "12 sem fundos na reapresentação"}, 200)
	if dev["status"] != "devolvido" || dev["devolucoes"] != float64(2) {
		t.Fatalf("segunda devolução: %v", dev)
	}
	x.acao(t, id, "reapresentar", nil, 409)
	if l := x.lancamento(t, lanc, "receber"); l["saldo"] != "500.00" {
		t.Fatalf("a parcela reabre de novo: %v", l["saldo"])
	}
	// as duas baixas (a do primeiro depósito não houve; só a da compensação) ficam na trilha como estornadas
	if n := contar(t, h, `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NOT NULL`, lanc); n != 1 {
		t.Fatalf("trilha de baixas estornadas: %d", n)
	}
}

func TestChequeAvisoDoClienteGuardaOMaisNovo(t *testing.T) {
	h := setup(t)
	x := novoChequeCen(t, h, "Cheque Aviso")
	lanc := x.parcela(t, "900,00")
	longo := strings.Repeat("motivo comprido ", 14) // ~224 caracteres: dois avisos passam de 300
	for i, n := range []string{"000501", "000502"} {
		id := x.criar(t, lanc, map[string]any{"numero": n, "valor": "100,00"})
		x.depositado(t, id)
		x.acao(t, id, "devolver", map[string]any{"motivo": strings.TrimSpace(longo) + fmt.Sprint(i)}, 200)
	}
	var aviso string
	h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(aviso_venda, '') FROM pessoas WHERE id = $1`, x.cliente).Scan(&aviso)
	if len([]rune(aviso)) > 300 {
		t.Fatalf("o aviso passa de 300 caracteres: %d", len([]rune(aviso)))
	}
	if !strings.HasPrefix(aviso, "Cheque nº 000502 devolvido") {
		t.Fatalf("o aviso mais novo vem na frente: %q", aviso)
	}
}

func TestChequeRepasseAcimaDaAlcadaEBloqueado(t *testing.T) {
	h := setup(t)
	x := novoChequeCen(t, h, "Cheque Alcada")
	lanc := x.parcela(t, "1.000,00")
	id := x.criar(t, lanc, map[string]any{"valor": "250,00"})
	r := x.c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(map[string]any{"valor": "900,00", "vencimento": diaRelogio(30)}))
	expect(t, r, 201)
	pagar := r.M()["id"].(string)
	definirAlcada(t, x.c, "pagamento", "200,00", true, nil)
	// a alçada de pagamento vale no repasse: sem aprovação, nada é baixado e o cheque continua na carteira
	x.acao(t, id, "repassar", map[string]any{"lancamento_id": pagar}, 409)
	got := x.c.do("GET", "/v1/financeiro/cheques/"+id, nil)
	if got.M()["status"] != "em_carteira" {
		t.Fatalf("o cheque deve seguir na carteira: %v", got.M()["status"])
	}
	if x.lancamento(t, pagar, "pagar")["valor_pago"] != "0.00" || x.lancamento(t, lanc, "receber")["valor_pago"] != "0.00" {
		t.Fatal("nada pode ser baixado sem a aprovação")
	}
}

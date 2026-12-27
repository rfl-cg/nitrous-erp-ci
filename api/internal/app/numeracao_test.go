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

	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// CF-06: numerações numa tela, com os modos loja, único e por CNPJ.

// numTx roda fn numa transação da empresa, como se o usuário estivesse na loja indicada.
func numTx(t *testing.T, h *harness, tenant string, loja uuid.UUID, fn func(ctx context.Context, tx pgx.Tx) error) error {
	t.Helper()
	var tid uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM tenants WHERE nome = $1`, tenant).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	ctx := authctx.With(context.Background(), authctx.Principal{TenantID: tid, LojaID: loja, Nome: "Teste", Tipo: "usuario", Perms: []string{"*"}})
	return h.db.Tx(ctx, func(tx pgx.Tx) error { return fn(ctx, tx) })
}

func reservar(t *testing.T, h *harness, tenant string, loja uuid.UUID, tipo numeracao.Tipo) int64 {
	t.Helper()
	var n int64
	err := numTx(t, h, tenant, loja, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		n, err = numeracao.Proximo(ctx, tx, tipo, loja)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func registroNum(t *testing.T, c *client, tipo string) map[string]any {
	t.Helper()
	var g struct{ Registros []map[string]any }
	expect(t, c.do("GET", "/v1/config/numeracoes", nil), 200)
	c.do("GET", "/v1/config/numeracoes", nil).JSON(&g)
	for _, r := range g.Registros {
		if r["tipo"] == tipo {
			return r
		}
	}
	t.Fatalf("registro %s ausente", tipo)
	return nil
}

func ultimosNum(t *testing.T, c *client, tipo string, v int) resp {
	t.Helper()
	return c.do("PUT", "/v1/config/numeracoes", map[string]any{"ultimos": []map[string]any{{"tipo": tipo, "ultimo": v}}})
}

func TestNumeracaoTelaUnica(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Numeracao Tela")

	var g map[string]any
	c.do("GET", "/v1/config/numeracoes", nil).JSON(&g)
	if g["modo"] != "loja" || g["modo_travado"] != false || g["pode_trocar_modo"] != true || len(g["registros"].([]any)) != 11 {
		t.Fatalf("estado inicial: %v", g)
	}
	r0 := g["registros"].([]any)[0].(map[string]any)
	if r0["tipo"] != "cliente" || r0["ultimo"].(float64) != 0 || r0["proximo"].(float64) != 1 || r0["escopo"] != "empresa" || r0["editavel"] != true {
		t.Fatalf("primeiro registro: %v", r0)
	}

	// código de cadastro: o próximo cliente sai a partir do último ajustado
	expect(t, ultimosNum(t, c, "cliente", 50), 200)
	r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Primeiro Cliente"})
	expect(t, r, 201)
	if r.M()["codigo"].(float64) != 51 {
		t.Fatalf("código do cliente: %v", r.M()["codigo"])
	}
	if reg := registroNum(t, c, "cliente"); reg["ultimo"].(float64) != 51 || reg["proximo"].(float64) != 52 {
		t.Fatalf("cliente: %v", reg)
	}
	// não pode ficar menor que o último código existente (o 51)
	r = ultimosNum(t, c, "cliente", 10)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Já existe o nº 51") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	// funcionário (o administrador já tem o código 1), fornecedor e transportadora são independentes
	expect(t, ultimosNum(t, c, "funcionario", 0), 422)
	expect(t, ultimosNum(t, c, "fornecedor", 7), 200)
	if reg := registroNum(t, c, "fornecedor"); reg["proximo"].(float64) != 8 {
		t.Fatalf("fornecedor: %v", reg)
	}
	if reg := registroNum(t, c, "transportadora"); reg["proximo"].(float64) != 1 {
		t.Fatalf("transportadora: %v", reg)
	}

	// tudo ou nada: um valor inválido derruba o conjunto
	r = c.do("PUT", "/v1/config/numeracoes", map[string]any{"ultimos": []map[string]any{{"tipo": "transportadora", "ultimo": 30}, {"tipo": "cliente", "ultimo": 1}}})
	expect(t, r, 422)
	if reg := registroNum(t, c, "transportadora"); reg["ultimo"].(float64) != 0 {
		t.Fatalf("PUT parcial gravou: %v", reg)
	}

	// documentos: o mesmo número que as telas antigas mostram
	expect(t, ultimosNum(t, c, "orcamento", 99), 200)
	expect(t, ultimosNum(t, c, "lancamento", 400), 200)
	expect(t, ultimosNum(t, c, "compra", 12), 200)
	var vn map[string]any
	c.do("GET", "/v1/vendas-numeracao", nil).JSON(&vn)
	if vn["orcamentos"].(float64) != 99 {
		t.Fatalf("tela antiga de vendas: %v", vn)
	}
	var fn map[string]any
	c.do("GET", "/v1/financeiro/numeracao", nil).JSON(&fn)
	if fn["lancamentos"].(float64) != 400 {
		t.Fatalf("tela antiga do financeiro: %v", fn)
	}
	var en map[string]any
	c.do("GET", "/v1/estoque/numeracao", nil).JSON(&en)
	if en["compras"].(float64) != 12 {
		t.Fatalf("tela antiga do estoque: %v", en)
	}
	// e o contrário: o que a tela antiga grava aparece na tela nova
	expect(t, c.do("PUT", "/v1/estoque/numeracao", map[string]any{"cotacoes": 5, "compras": 12, "ajustes": 0, "transferencias": 0}), 200)
	if reg := registroNum(t, c, "cotacao"); reg["ultimo"].(float64) != 5 {
		t.Fatalf("cotação: %v", reg)
	}
	// a auditoria registra o avanço
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log a JOIN tenants t ON t.id = a.tenant_id WHERE t.nome = 'Numeracao Tela' AND a.entidade = 'numeracao' AND a.acao = 'ajustada'`).Scan(&n); err != nil || n < 5 {
		t.Fatalf("auditoria de ajuste: %d (%v)", n, err)
	}

	// sem permissão: não vê, não ajusta, não troca o modo
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	lojaAtual := me["loja_atual"].(map[string]any)["id"].(string)
	sem := usuarioComLojas(t, h, c, "Sem Numeracao", []string{"cadastros.clientes.ver"}, []string{lojaAtual})
	expect(t, sem.do("GET", "/v1/config/numeracoes", nil), 403)
	soVendas := usuarioComLojas(t, h, c, "So Vendas Ver", []string{"vendas.auxiliares.ver"}, []string{lojaAtual})
	var gv struct{ Registros []map[string]any }
	soVendas.do("GET", "/v1/config/numeracoes", nil).JSON(&gv)
	if len(gv.Registros) != 2 || gv.Registros[0]["editavel"] != false {
		t.Fatalf("só vendas (ver): %v", gv.Registros)
	}
	expect(t, ultimosNum(t, soVendas, "orcamento", 200), 403)
	expect(t, soVendas.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "unico"}), 403)
	// valor fora do enum do modo é recusado antes do service
	expect(t, c.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "xyz"}), 422)
}

func TestNumeracaoModoTravaNaPrimeiraReserva(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Numeracao Trava")
	expect(t, c.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "unico"}), 200)
	var g map[string]any
	c.do("GET", "/v1/config/numeracoes", nil).JSON(&g)
	if g["modo"] != "unico" || g["modo_travado"] != false {
		t.Fatalf("modo: %v", g)
	}
	expect(t, c.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "cnpj"}), 200)
	expect(t, c.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "loja"}), 200)

	// a primeira reserva de documento trava (um ajuste de estoque, via serviço, já conta)
	var loja uuid.UUID
	h.db.Sys.QueryRow(context.Background(), `SELECT l.id FROM lojas l JOIN tenants t ON t.id = l.tenant_id WHERE t.nome = 'Numeracao Trava'`).Scan(&loja)
	if n := reservar(t, h, "Numeracao Trava", loja, numeracao.Ajuste); n != 1 {
		t.Fatalf("primeiro ajuste: %d", n)
	}
	r := c.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "unico"})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Já existem documentos numerados") {
		t.Fatalf("motivo: %s", r.Body)
	}
	c.do("GET", "/v1/config/numeracoes", nil).JSON(&g)
	if g["modo"] != "loja" || g["modo_travado"] != true || g["pode_trocar_modo"] != false || g["modo_motivo"] == "" {
		t.Fatalf("travado: %v", g)
	}
	// repetir o modo atual não é troca
	expect(t, c.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "loja"}), 200)

	// só ajustar o último número (sem documento) também conta: o contador passa de zero
	c2, _ := h.empresa("Numeracao Trava Ajuste")
	expect(t, ultimosNum(t, c2, "venda", 10), 200)
	expect(t, c2.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "unico"}), 409)
	// mas ajustar só cadastros não trava
	c3, _ := h.empresa("Numeracao Trava Cadastro")
	expect(t, ultimosNum(t, c3, "cliente", 10), 200)
	expect(t, c3.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "unico"}), 200)

	// auditoria da troca de modo
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log a JOIN tenants t ON t.id = a.tenant_id WHERE t.nome = 'Numeracao Trava' AND a.entidade = 'numeracao' AND a.acao = 'modo_alterado'`).Scan(&n)
	if n != 3 {
		t.Fatalf("auditoria de modo: %d", n)
	}
}

func TestNumeracaoModosCompartilham(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Numeracao Modos")
	lojaA, lojaB := uuid.MustParse(x.lojaA), uuid.MustParse(x.lojaB)
	rC := x.admin.do("POST", "/v1/lojas", map[string]any{"nome": "Filial C"})
	expect(t, rC, 201)
	lojaC := uuid.MustParse(rC.M()["id"].(string)) // sem CNPJ
	const emp = "Numeracao Modos"

	// padrão: uma sequência por loja (sem mudar nada do que existe)
	if a, b, c := reservar(t, h, emp, lojaA, numeracao.Venda), reservar(t, h, emp, lojaB, numeracao.Venda), reservar(t, h, emp, lojaC, numeracao.Venda); a != 1 || b != 1 || c != 1 {
		t.Fatalf("por loja: %d %d %d", a, b, c)
	}
	if a, b := reservar(t, h, emp, lojaA, numeracao.Venda), reservar(t, h, emp, lojaB, numeracao.Venda); a != 2 || b != 2 {
		t.Fatalf("por loja, segunda: %d %d", a, b)
	}
	// a tela mostra só a loja atual
	if reg := registroNum(t, x.admin, "venda"); reg["ultimo"].(float64) != 2 || reg["escopo"] != "loja" {
		t.Fatalf("tela por loja: %v", reg)
	}
	// a chave por loja continua a de sempre
	var v int64
	h.db.Sys.QueryRow(context.Background(), `SELECT valor FROM contadores WHERE entidade = $1`, "venda:"+x.lojaB).Scan(&v)
	if v != 2 {
		t.Fatalf("contador por loja: %d", v)
	}

	// modo único, empresa nova de contadores
	e2 := novoCenarioLojas(t, h, "Numeracao Unico")
	a2, b2 := uuid.MustParse(e2.lojaA), uuid.MustParse(e2.lojaB)
	expect(t, e2.admin.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "unico"}), 200)
	if a, b, a3 := reservar(t, h, "Numeracao Unico", a2, numeracao.Orcamento), reservar(t, h, "Numeracao Unico", b2, numeracao.Orcamento), reservar(t, h, "Numeracao Unico", a2, numeracao.Orcamento); a != 1 || b != 2 || a3 != 3 {
		t.Fatalf("único: %d %d %d", a, b, a3)
	}
	// as duas lojas enxergam o mesmo último número; ajustar numa vale para a outra
	if reg := registroNum(t, e2.adminB, "orcamento"); reg["ultimo"].(float64) != 3 || reg["escopo"] != "compartilhado" {
		t.Fatalf("tela única na loja B: %v", reg)
	}
	expect(t, ultimosNum(t, e2.adminB, "orcamento", 20), 200)
	if a := reservar(t, h, "Numeracao Unico", a2, numeracao.Orcamento); a != 21 {
		t.Fatalf("depois do ajuste: %d", a)
	}
	// cadastros não seguem o modo
	if reg := registroNum(t, e2.admin, "cliente"); reg["escopo"] != "empresa" {
		t.Fatalf("cliente: %v", reg)
	}

	// modo por CNPJ: A e B com o mesmo CNPJ dividem; C (sem CNPJ) fica sozinha
	e3 := novoCenarioLojas(t, h, "Numeracao Cnpj")
	a3, b3 := uuid.MustParse(e3.lojaA), uuid.MustParse(e3.lojaB)
	rc := e3.admin.do("POST", "/v1/lojas", map[string]any{"nome": "Filial C"})
	expect(t, rc, 201)
	c3 := uuid.MustParse(rc.M()["id"].(string))
	rd := e3.admin.do("POST", "/v1/lojas", map[string]any{"nome": "Filial D"})
	expect(t, rd, 201)
	d3 := uuid.MustParse(rd.M()["id"].(string))
	// loja A recebe o mesmo CNPJ da B (11.222.333/0001-81), com máscara diferente
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lojas SET cnpj = '11.222.333/0001-81' WHERE id = $1`, a3); err != nil {
		t.Fatal(err)
	}
	expect(t, e3.admin.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "cnpj"}), 200)
	const e3n = "Numeracao Cnpj"
	got := []int64{
		reservar(t, h, e3n, a3, numeracao.Cotacao), reservar(t, h, e3n, b3, numeracao.Cotacao), reservar(t, h, e3n, a3, numeracao.Cotacao),
		reservar(t, h, e3n, c3, numeracao.Cotacao), reservar(t, h, e3n, d3, numeracao.Cotacao), // C e D sem CNPJ: cada uma na sua
	}
	if got[0] != 1 || got[1] != 2 || got[2] != 3 || got[3] != 1 || got[4] != 1 {
		t.Fatalf("por CNPJ: %v", got)
	}
	// com documentos na loja e outra loja no grupo, mudar o CNPJ moveria a loja de sequência
	expect(t, e3.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Cnpj"}), 201)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pedidos (id, tenant_id, loja_id, etapa, numero_venda, cliente_id, token)
		SELECT gen_random_uuid(), l.tenant_id, l.id, 'venda', 1, (SELECT id FROM pessoas WHERE tenant_id = l.tenant_id LIMIT 1), gen_random_uuid()::text FROM lojas l WHERE l.id = $1`, b3); err != nil {
		t.Fatal(err)
	}
	err := numTx(t, h, e3n, b3, func(ctx context.Context, tx pgx.Tx) error {
		return numeracao.ValidarCNPJLoja(ctx, tx, b3, "55.444.333/0001-11")
	})
	if ae, ok := apperr.As(err); !ok || ae.Kind != apperr.KindInvalid || ae.Fields["cnpj"] == "" {
		t.Fatalf("troca de CNPJ deveria ser barrada: %v", err)
	}
	// o mesmo CNPJ (só a máscara muda) passa
	if err := numTx(t, h, e3n, b3, func(ctx context.Context, tx pgx.Tx) error {
		return numeracao.ValidarCNPJLoja(ctx, tx, b3, "11222333000181")
	}); err != nil {
		t.Fatalf("mesmo CNPJ: %v", err)
	}
	// em outro modo, o CNPJ da loja é livre
	if err := numTx(t, h, "Numeracao Unico", b2, func(ctx context.Context, tx pgx.Tx) error {
		return numeracao.ValidarCNPJLoja(ctx, tx, b2, "55.444.333/0001-11")
	}); err != nil {
		t.Fatalf("CNPJ no modo único: %v", err)
	}
}

func TestNumeracaoCnpjSemUsoPermiteTrocarCNPJ(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Numeracao Cnpj Livre")
	expect(t, x.admin.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "cnpj"}), 200)
	b := uuid.MustParse(x.lojaB)
	if err := numTx(t, h, "Numeracao Cnpj Livre", b, func(ctx context.Context, tx pgx.Tx) error {
		return numeracao.ValidarCNPJLoja(ctx, tx, b, "55.444.333/0001-11")
	}); err != nil {
		t.Fatalf("antes de qualquer documento o CNPJ é livre: %v", err)
	}
}

func TestNumeracaoNumeroManualUsaAsMesmasTravas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Numeracao Manual")
	const emp = "Numeracao Manual"
	lojaA, lojaB := uuid.MustParse(x.lojaA), uuid.MustParse(x.lojaB)
	manual := func(loja uuid.UUID, tipo numeracao.Tipo, n int64) (int64, error) {
		var out int64
		err := numTx(t, h, emp, loja, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			out, err = numeracao.ReservarManual(ctx, tx, tipo, loja, n, uuid.Nil)
			return err
		})
		return out, err
	}
	pedidoNaLojaB := func(num int64) {
		_, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pedidos (id, tenant_id, loja_id, etapa, numero_venda, cliente_id, token)
			SELECT gen_random_uuid(), l.tenant_id, l.id, 'venda', $2::bigint, (SELECT id FROM pessoas WHERE tenant_id = l.tenant_id LIMIT 1), 'tok-' || $2::bigint::text FROM lojas l WHERE l.id = $1`, lojaB, num)
		if err != nil {
			t.Fatal(err)
		}
	}
	// precisa de uma pessoa para o pedido
	expect(t, x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Manual"}), 201)

	// por loja (padrão): o mesmo número em lojas diferentes é permitido; na mesma loja não
	pedidoNaLojaB(77)
	if n, err := manual(lojaA, numeracao.Venda, 77); err != nil || n != 77 {
		t.Fatalf("por loja, outra loja: %d %v", n, err)
	}
	if got := reservar(t, h, emp, lojaA, numeracao.Venda); got != 78 {
		t.Fatalf("o contador avança com o manual: %d", got)
	}
	_, err := manual(lojaB, numeracao.Venda, 77)
	if ae, ok := apperr.As(err); !ok || !strings.Contains(ae.Fields["numero"], "nesta loja") {
		t.Fatalf("duplicado na loja: %v", err)
	}

	// compartilhado: o número já usado por outra loja do escopo é recusado
	u := novoCenarioLojas(t, h, "Numeracao Manual Unico")
	expect(t, u.admin.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "unico"}), 200)
	expect(t, u.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Manual 2"}), 201)
	ua, ub := uuid.MustParse(u.lojaA), uuid.MustParse(u.lojaB)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pedidos (id, tenant_id, loja_id, etapa, numero_venda, cliente_id, token)
		SELECT gen_random_uuid(), l.tenant_id, l.id, 'venda', 500, (SELECT id FROM pessoas WHERE tenant_id = l.tenant_id LIMIT 1), 'tok-500' FROM lojas l WHERE l.id = $1`, ub); err != nil {
		t.Fatal(err)
	}
	err = numTx(t, h, "Numeracao Manual Unico", ua, func(ctx context.Context, tx pgx.Tx) error {
		_, err := numeracao.ReservarManual(ctx, tx, numeracao.Venda, ua, 500, uuid.Nil)
		return err
	})
	if ae, ok := apperr.As(err); !ok || !strings.Contains(ae.Fields["numero"], "compartilhada") {
		t.Fatalf("duplicado entre lojas: %v", err)
	}
	// o documento que está sendo editado pode manter o próprio número
	var pid uuid.UUID
	h.db.Sys.QueryRow(context.Background(), `SELECT id FROM pedidos WHERE numero_venda = 500`).Scan(&pid)
	if err := numTx(t, h, "Numeracao Manual Unico", ua, func(ctx context.Context, tx pgx.Tx) error {
		_, err := numeracao.ReservarManual(ctx, tx, numeracao.Venda, ua, 500, pid)
		return err
	}); err != nil {
		t.Fatalf("manter o próprio número: %v", err)
	}
	// e o próximo automático, de qualquer loja, passa do manual
	if got := reservar(t, h, "Numeracao Manual Unico", ub, numeracao.Venda); got != 501 {
		t.Fatalf("automático após manual: %d", got)
	}
}

// Pela API: venda e compra com número informado seguem as mesmas travas (modo único, duas lojas).
func TestNumeracaoNumeroManualPelaAPI(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Numeracao Manual API")
	x := montarVendas(t, c)
	venda := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "numero": 300, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}
	r := c.do("POST", "/v1/vendas", venda)
	expect(t, r, 201)
	if r.M()["numero_venda"].(float64) != 300 {
		t.Fatalf("número manual: %v", r.M())
	}
	r = c.do("POST", "/v1/vendas", venda)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Já existe a venda nº 300 nesta loja.") {
		t.Fatalf("duplicado: %s", r.Body)
	}
	delete(venda, "numero")
	r = c.do("POST", "/v1/vendas", venda)
	expect(t, r, 201)
	if r.M()["numero_venda"].(float64) != 301 {
		t.Fatalf("automático depois do manual: %v", r.M())
	}
	// a venda travou o modo
	expect(t, c.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "unico"}), 409)
}

func TestNumeracaoConcorrenciaSemRepetir(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Numeracao Concorre")
	const emp = "Numeracao Concorre"
	lojaA, lojaB := uuid.MustParse(x.lojaA), uuid.MustParse(x.lojaB)
	expect(t, x.admin.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "unico"}), 200)
	expect(t, x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Corrida"}), 201)

	// 30 vendas ao mesmo tempo, nas duas lojas: automáticas e algumas com número digitado que cai no meio da faixa.
	// Cada uma grava o pedido na mesma transação em que reserva o número, como o service faz.
	const n = 30
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			loja := lojaA
			if i%2 == 1 {
				loja = lojaB
			}
			err := numTx(t, h, emp, loja, func(ctx context.Context, tx pgx.Tx) error {
				var num int64
				var err error
				if i%5 == 4 {
					num, err = numeracao.ReservarManual(ctx, tx, numeracao.Venda, loja, int64(i/2+3), uuid.Nil)
				} else {
					num, err = numeracao.Proximo(ctx, tx, numeracao.Venda, loja)
				}
				if err != nil {
					return err
				}
				_, err = tx.Exec(ctx, `INSERT INTO pedidos (id, tenant_id, loja_id, etapa, numero_venda, cliente_id, token)
					VALUES (gen_random_uuid(), app_tenant(), $1, 'venda', $2, (SELECT id FROM pessoas LIMIT 1), gen_random_uuid()::text)`, loja, num)
				return err
			})
			if err != nil {
				// número digitado que já existe é recusado com o erro do campo; qualquer outra falha é defeito
				if ae, ok := apperr.As(err); !ok || ae.Fields["numero"] == "" {
					t.Errorf("reserva %d: %v", i, err)
				}
			}
		}(i)
	}
	wg.Wait()
	var total, distintos int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*), count(DISTINCT numero_venda) FROM pedidos p JOIN tenants t ON t.id = p.tenant_id WHERE t.nome = $1`, emp).Scan(&total, &distintos); err != nil {
		t.Fatal(err)
	}
	if total < 24 || total != distintos {
		t.Fatalf("pedidos: %d, números distintos: %d", total, distintos)
	}
}

// A troca de modo espera a reserva em andamento e, no fim, não passa: o contador já saiu de zero.
func TestNumeracaoTrocaDeModoEsperaReservas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Numeracao Corrida")
	var loja, tid uuid.UUID
	h.db.Sys.QueryRow(context.Background(), `SELECT t.id, l.id FROM lojas l JOIN tenants t ON t.id = l.tenant_id WHERE t.nome = 'Numeracao Corrida'`).Scan(&tid, &loja)
	ctx := authctx.With(context.Background(), authctx.Principal{TenantID: tid, LojaID: loja, Nome: "Teste", Tipo: "usuario", Perms: []string{"*"}})

	reservado := make(chan struct{})
	solta := make(chan struct{})
	feito := make(chan error, 1)
	go func() {
		feito <- h.db.Tx(ctx, func(tx pgx.Tx) error {
			if _, err := numeracao.Proximo(ctx, tx, numeracao.Lancamento, loja); err != nil {
				return err
			}
			close(reservado)
			<-solta
			return nil
		})
	}()
	<-reservado
	res := make(chan resp, 1)
	go func() {
		res <- c.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "unico"})
	}()
	select {
	case r := <-res:
		t.Fatalf("a troca de modo não esperou a reserva em andamento: %d %s", r.Status, r.Body)
	case <-time.After(400 * time.Millisecond):
	}
	close(solta)
	if err := <-feito; err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-res:
		expect(t, r, 409)
	case <-time.After(10 * time.Second):
		t.Fatal("a troca de modo não terminou")
	}
	if reg := registroNum(t, c, "lancamento"); reg["ultimo"].(float64) != 1 || reg["escopo"] != "loja" {
		t.Fatalf("depois da corrida: %v", reg)
	}
}

func TestNumeracaoAjusteConcorrenteNaoPassaAbaixoDoUsado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Numeracao Ajuste Corrida")
	// duas telas ajustando ao mesmo tempo: nenhuma pode deixar o último abaixo de um número existente
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ultimosNum(t, c, "fornecedor", 10+i)
		}(i)
	}
	wg.Wait()
	reg := registroNum(t, c, "fornecedor")
	if u := reg["ultimo"].(float64); u < 10 || u > 15 {
		t.Fatalf("último: %v", reg)
	}
}

func TestIsolamentoNumeracao(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Numeracao Iso A")
	b, _ := h.empresa("Numeracao Iso B")
	expect(t, a.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "unico"}), 200)
	expect(t, ultimosNum(t, a, "cliente", 70), 200)
	// a empresa B continua no padrão e no zero
	var g map[string]any
	b.do("GET", "/v1/config/numeracoes", nil).JSON(&g)
	if g["modo"] != "loja" {
		t.Fatalf("modo da B: %v", g["modo"])
	}
	if reg := registroNum(t, b, "cliente"); reg["ultimo"].(float64) != 0 {
		t.Fatalf("cliente da B: %v", reg)
	}
	// B escolhe outro modo sem mexer na A
	expect(t, b.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "cnpj"}), 200)
	a.do("GET", "/v1/config/numeracoes", nil).JSON(&g)
	if g["modo"] != "unico" {
		t.Fatalf("modo da A: %v", g["modo"])
	}

	ctx := context.Background()
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM numeracao_config`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS falhou: o papel da aplicação sem tenant viu %d linhas (%v)", n, err)
	}
	var tenantA, tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Numeracao Iso A'`).Scan(&tenantA)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Numeracao Iso B'`).Scan(&tenantB)
	tx, err := h.db.App.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantA); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM numeracao_config`).Scan(&n); err != nil || n != 1 {
		t.Errorf("a empresa A deveria ver 1 linha, viu %d (%v)", n, err)
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM numeracao_config WHERE tenant_id <> $1::uuid`, tenantA).Scan(&n); err != nil || n != 0 {
		t.Errorf("a empresa A viu %d linha(s) da B (%v)", n, err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO numeracao_config (tenant_id, modo) VALUES ($1, 'unico')`, tenantB); err == nil {
		t.Error("RLS deveria barrar a gravação no tenant da B")
	}
}

func TestNumeracaoMCP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Numeracao MCP")
	expect(t, ultimosNum(t, c, "cliente", 41), 200)
	s := h.sessaoMCP(t, c)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "obter_numeracoes", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("obter_numeracoes: %v %v", err, res)
	}
	txt := textoMCP(res)
	if !strings.Contains(txt, `"modo":"loja"`) || !strings.Contains(txt, `"proximo":42`) {
		t.Fatalf("saída: %s", txt)
	}
}

func validarCNPJ(t *testing.T, h *harness, emp string, loja uuid.UUID, cnpj string) error {
	t.Helper()
	return numTx(t, h, emp, loja, func(ctx context.Context, tx pgx.Tx) error {
		if err := numeracao.ValidarCNPJLoja(ctx, tx, loja, cnpj); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE lojas SET cnpj = NULLIF($2, '') WHERE id = $1`, loja, cnpj)
		return err
	})
}

func contadorDe(t *testing.T, h *harness, emp, chave string) int64 {
	t.Helper()
	var v int64
	h.db.Sys.QueryRow(context.Background(), `SELECT coalesce((SELECT valor FROM contadores c JOIN tenants t ON t.id = c.tenant_id WHERE t.nome = $1 AND c.entidade = $2), 0)`, emp, chave).Scan(&v)
	return v
}

// Modo por CNPJ já em uso: o CNPJ da loja muda quando a loja não tem número, ou quando está sozinha nos dois grupos
// (os contadores vão junto); só é recusado se a loja entra ou sai de um grupo com outras lojas numeradas.
func TestNumeracaoCnpjTrocaDeCnpjDaLoja(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Numeracao Troca Cnpj") // loja A sem CNPJ, loja B com 11222333000181
	const emp = "Numeracao Troca Cnpj"
	a, b := uuid.MustParse(x.lojaA), uuid.MustParse(x.lojaB)
	expect(t, x.admin.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "cnpj"}), 200)
	expect(t, x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Troca Cnpj"}), 201)
	for i := 0; i < 2; i++ { // B numerada, com documentos (sozinha no grupo do CNPJ dela)
		n := reservar(t, h, emp, b, numeracao.Venda)
		if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pedidos (id, tenant_id, loja_id, etapa, numero_venda, cliente_id, token)
			SELECT gen_random_uuid(), l.tenant_id, l.id, 'venda', $2::bigint, (SELECT id FROM pessoas WHERE tenant_id = l.tenant_id LIMIT 1), gen_random_uuid()::text FROM lojas l WHERE l.id = $1`, b, n); err != nil {
			t.Fatal(err)
		}
	}

	// 1. A não tem número nenhum: recebe um CNPJ livremente
	if err := validarCNPJ(t, h, emp, a, "44555666000177"); err != nil {
		t.Fatalf("loja sem número: %v", err)
	}
	// 2. B está sozinha na origem e no destino: troca o CNPJ e leva o contador
	if err := validarCNPJ(t, h, emp, b, "55444333000111"); err != nil {
		t.Fatalf("loja sozinha: %v", err)
	}
	if v := contadorDe(t, h, emp, "venda:cnpj:55444333000111"); v != 2 {
		t.Fatalf("contador levado: %d", v)
	}
	if n := reservar(t, h, emp, b, numeracao.Venda); n != 3 {
		t.Fatalf("próximo da loja que mudou de CNPJ: %d", n)
	}
	// 3. B (numerada) tentaria entrar no grupo da A, que tem outra loja? A está sozinha no dela, mas é destino com
	// outra loja: recusa
	err := validarCNPJ(t, h, emp, b, "44555666000177")
	if ae, ok := apperr.As(err); !ok || ae.Fields["cnpj"] == "" {
		t.Fatalf("entrar em grupo de outra loja deveria ser recusado: %v", err)
	}
	// e uma loja numerada que sai de um grupo com outras lojas também é recusada
	if err := validarCNPJ(t, h, emp, a, "55444333000111"); err != nil { // A (sem número) entra no grupo da B: livre
		t.Fatalf("loja sem número entrando em grupo: %v", err)
	}
	err = validarCNPJ(t, h, emp, b, "66777888000199") // B numerada, no grupo com A
	if ae, ok := apperr.As(err); !ok || ae.Fields["cnpj"] == "" {
		t.Fatalf("sair de grupo com outra loja deveria ser recusado: %v", err)
	}
}

// Empresa cadastrada sem CNPJ escolhe "Por CNPJ", vende e depois precisa informar o CNPJ em Fiscal › Configurações.
func TestNumeracaoCnpjLojaSemCnpjConfiguraFiscal(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rev Cnpj Sem")
	expect(t, c.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "cnpj"}), 200)
	var loja uuid.UUID
	h.db.Sys.QueryRow(context.Background(), `SELECT l.id FROM lojas l JOIN tenants t ON t.id = l.tenant_id WHERE t.nome = 'Rev Cnpj Sem'`).Scan(&loja)
	reservar(t, h, "Rev Cnpj Sem", loja, numeracao.Venda) // primeira venda
	expect(t, c.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "loja"}), 409)
	r := c.do("PUT", "/v1/fiscal/config", configBody(nil))
	if r.Status != 200 {
		t.Fatalf("loja sem CNPJ e sem outra loja no grupo deveria poder informar o CNPJ: %d %s", r.Status, r.Body)
	}
}

// Achado 2: salvar várias numerações na tela nova trava os contadores em ordem alfabética (lancamento antes de venda);
// criar uma venda com financeiro trava venda e depois lancamento. As duas ao mesmo tempo = deadlock (40P01).

// Salvar várias numerações trava os contadores na ordem dos fluxos reais (lançamento por último); uma venda com
// financeiro trava venda e depois lançamento. As duas ao mesmo tempo não podem dar impasse.
func TestNumeracaoSalvarSemImpasseComVendaComFinanceiro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rev Impasse")
	var loja, tid uuid.UUID
	h.db.Sys.QueryRow(context.Background(), `SELECT t.id, l.id FROM lojas l JOIN tenants t ON t.id = l.tenant_id WHERE t.nome = 'Rev Impasse'`).Scan(&tid, &loja)
	ctx := authctx.With(context.Background(), authctx.Principal{TenantID: tid, LojaID: loja, Nome: "Teste", Tipo: "usuario", Perms: []string{"*"}})

	venda := make(chan struct{})
	segue := make(chan struct{})
	feito := make(chan error, 1)
	// pidVenda é escrito antes de close(venda): quem espera `venda` já o enxerga
	var pidVenda int
	go func() { // como pedidos.go: numeroPara(venda) ... sincronizarFinanceiro -> número do lançamento
		feito <- h.db.Tx(ctx, func(tx pgx.Tx) error {
			if _, err := numeracao.Proximo(ctx, tx, numeracao.Venda, loja); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pidVenda); err != nil {
				return err
			}
			close(venda)
			<-segue
			_, err := numeracao.Proximo(ctx, tx, numeracao.Lancamento, loja)
			return err
		})
	}()
	<-venda
	res := make(chan resp, 1)
	go func() {
		res <- c.do("PUT", "/v1/config/numeracoes", map[string]any{"ultimos": []map[string]any{{"tipo": "venda", "ultimo": 50}, {"tipo": "lancamento", "ultimo": 50}}})
	}()
	esperarBloqueadosAte(t, h, pidVenda, 1) // a tela já travou o lançamento e espera a venda
	close(segue)
	errVenda := <-feito
	r := <-res
	if errVenda != nil || r.Status != 200 {
		t.Fatalf("impasse: venda=%v; tela=%d %s", errVenda, r.Status, r.Body)
	}
}

// R1: loja sozinha no grupo, sem documentos, com o último número ajustado: corrigir o CNPJ não zera a sequência.
func TestNumeracaoR1SozinhaSemDocsLevaContador(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Rerev R1")
	b := uuid.MustParse(x.lojaB)
	expect(t, x.admin.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "cnpj"}), 200)
	if err := numTx(t, h, "Rerev R1", b, func(ctx context.Context, tx pgx.Tx) error {
		msg, err := numeracao.Definir(ctx, tx, numeracao.Venda, b, 5000)
		if msg != "" {
			t.Fatal(msg)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := validarCNPJ(t, h, "Rerev R1", b, "55444333000111"); err != nil {
		t.Fatalf("troca: %v", err)
	}
	if n := reservar(t, h, "Rerev R1", b, numeracao.Venda); n != 5001 {
		t.Fatalf("o ajuste para 5000 se perdeu com a troca do CNPJ: próxima venda = %d", n)
	}
}

// R2: levar os contadores para uma chave mais alta (deixada por outra loja) não pode pular números sem registro.
func TestNumeracaoR2PuloSemRegistro(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Rerev R2")
	b := uuid.MustParse(x.lojaB)
	expect(t, x.admin.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "cnpj"}), 200)
	expect(t, x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente R2"}), 201)
	n := reservar(t, h, "Rerev R2", b, numeracao.Venda)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pedidos (id, tenant_id, loja_id, etapa, numero_venda, cliente_id, token)
		SELECT gen_random_uuid(), l.tenant_id, l.id, 'venda', $2::bigint, (SELECT id FROM pessoas WHERE tenant_id = l.tenant_id LIMIT 1), gen_random_uuid()::text FROM lojas l WHERE l.id = $1`, b, n); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO contadores (tenant_id, entidade, valor) SELECT tenant_id, 'venda:cnpj:66777888000199', 300 FROM lojas WHERE id = $1`, b); err != nil {
		t.Fatal(err)
	}
	var antes int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log a JOIN tenants t ON t.id = a.tenant_id WHERE t.nome = 'Rerev R2' AND a.entidade = 'numeracao'`).Scan(&antes)
	if err := validarCNPJ(t, h, "Rerev R2", b, "66777888000199"); err != nil {
		t.Fatalf("troca: %v", err)
	}
	prox := reservar(t, h, "Rerev R2", b, numeracao.Venda)
	var depois int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log a JOIN tenants t ON t.id = a.tenant_id WHERE t.nome = 'Rerev R2' AND a.entidade = 'numeracao'`).Scan(&depois)
	if prox == 301 && depois == antes {
		t.Fatalf("a venda pulou de %d para %d sem registro na auditoria", n, prox)
	}
}

// R3: trocar o modo entre a validação do CNPJ e o commit não pode fazer a loja repetir número.
func TestNumeracaoR3ModoLidoSemTrava(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Rerev R3")
	b := uuid.MustParse(x.lojaB)
	validou, segue, fim := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		fim <- numTx(t, h, "Rerev R3", b, func(ctx context.Context, tx pgx.Tx) error {
			if err := numeracao.ValidarCNPJLoja(ctx, tx, b, "55444333000111"); err != nil {
				return err
			}
			close(validou)
			<-segue
			_, err := tx.Exec(ctx, `UPDATE lojas SET cnpj = '55444333000111' WHERE id = $1`, b)
			return err
		})
	}()
	<-validou
	modo := make(chan error, 1)
	go func() {
		modo <- numTx(t, h, "Rerev R3", b, func(ctx context.Context, tx pgx.Tx) error { return numeracao.DefinirModo(ctx, tx, numeracao.ModoCNPJ) })
	}()
	select {
	case err := <-modo:
		if err != nil {
			t.Fatal(err)
		}
		n1 := reservar(t, h, "Rerev R3", b, numeracao.Venda)
		close(segue)
		if err := <-fim; err != nil {
			t.Fatal(err)
		}
		if n2 := reservar(t, h, "Rerev R3", b, numeracao.Venda); n2 == n1 {
			t.Fatalf("a loja repetiu o nº %d: o modo trocou entre a validação do CNPJ e o commit", n1)
		}
	case <-time.After(time.Second): // a troca do modo esperou o save fiscal: correto
		close(segue)
		if err := <-fim; err != nil {
			t.Fatal(err)
		}
		if err := <-modo; err != nil {
			t.Fatal(err)
		}
	}
}

// R4: Configurações de estoque e a tela de numerações travam os contadores na mesma ordem.
func TestNumeracaoR4EstoqueForaDaOrdem(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Rerev R4")
	a := uuid.MustParse(x.lojaA)
	travou, segue, fim := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	// pidCompra é escrito antes de close(travou)
	var pidCompra int
	go func() { // como numeracao.Service.Salvar: compra, depois ajuste
		fim <- numTx(t, h, "Rerev R4", a, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := numeracao.Definir(ctx, tx, numeracao.Compra, a, 0); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pidCompra); err != nil {
				return err
			}
			close(travou)
			<-segue
			_, err := numeracao.Definir(ctx, tx, numeracao.Ajuste, a, 0)
			return err
		})
	}()
	<-travou
	res := make(chan resp, 1)
	go func() {
		res <- x.admin.do("PUT", "/v1/estoque/numeracao", map[string]any{"cotacoes": 0, "compras": 0, "ajustes": 0, "transferencias": 0})
	}()
	esperarBloqueadosAte(t, h, pidCompra, 1) // a tela de estoque já está na fila da compra
	close(segue)
	err, r := <-fim, <-res
	if err != nil || r.Status != 200 {
		t.Fatalf("impasse: numerações=%v; estoque=%d %s", err, r.Status, r.Body)
	}
}

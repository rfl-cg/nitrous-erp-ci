package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// notaAvulsa monta uma nota sem venda, com os pagamentos dados (forma, valor e vencimento).
func notaAvulsa(x cenarioFiscal, natureza string, valor string, pagamentos ...map[string]any) map[string]any {
	m := notaBody(x, natureza, map[string]any{"pessoa_id": x.cliente}, "1", valor)
	m["pagamentos"] = pagamentos
	return m
}

func pagto(forma, valor, venc string) map[string]any {
	return map[string]any{"forma_id": forma, "valor": valor, "vencimento": venc}
}

// A nota avulsa gera as contas pelos pagamentos; editar ressincroniza; excluir estorna; baixa feita por uma pessoa bloqueia.
func TestNotaAvulsaGeraFinanceiro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Nota Financeiro")
	x := montarFiscal(t, c)
	forma := formasPorTipo(t, c)
	venc1, venc2 := diaRelogio(10), diaRelogio(40) // vencimentos a partir de hoje: conta vencida viraria «atrasado»

	r := c.do("POST", "/v1/fiscal/nfe", notaAvulsa(x, "Venda de mercadoria", "20", pagto(forma["boleto"], "12", venc1), pagto(forma["pix"], "8", venc2)))
	expect(t, r, 201)
	id, numero := r.M()["id"].(string), r.M()["numero"].(float64)

	var st map[string]any
	r = c.do("GET", "/v1/fiscal/nfe/"+id+"/financeiro", nil)
	expect(t, r, 200)
	st = r.M()
	if st["situacao"] != "nao_gerado" || st["tipo"] != "receber" || st["pode_gerar"] != true || st["lancamentos"].(float64) != 0 || st["origem"] != "nota" {
		t.Fatalf("antes de gerar: %v", st)
	}
	if n := len(contasDaOrigem(t, c, "receber", "nota", id)); n != 0 {
		t.Fatalf("criar a nota não gera contas: %d", n)
	}

	// Gerar financeiro: uma conta a receber por pagamento, na forma e no vencimento do pagamento
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/financeiro", nil)
	expect(t, r, 200)
	st = r.M()
	if st["situacao"] != "gerado" || st["lancamentos"].(float64) != 2 || st["origem_id"] != id || st["origem"] != "nota" {
		t.Fatalf("depois de gerar: %v", st)
	}
	cs := contasDaOrigem(t, c, "receber", "nota", id)
	if len(cs) != 2 {
		t.Fatalf("contas da nota: %v", cs)
	}
	a, b := cs[0], cs[1]
	if a["valor"] != "12.00" || a["vencimento"] != venc1 || a["forma_nome"] != "Boleto bancário" || a["plano_conta_codigo"] != "2.1.1" || a["origem"] != "nota" ||
		a["parcela"].(float64) != 1 || a["parcelas"].(float64) != 2 || a["status"] != "em_aberto" || a["entidade_id"] != x.cliente || a["nfe"] == "" {
		t.Fatalf("primeira conta: %v", a)
	}
	if b["valor"] != "8.00" || b["forma_nome"] != "Pix" || b["vencimento"] != venc2 || !strings.Contains(a["descricao"].(string), "NF-e nº") {
		t.Fatalf("segunda conta: %v", b)
	}
	// a lista de notas e o filtro ?origem=nota (sem depender da loja) enxergam o vínculo
	var l struct{ Items []map[string]any }
	c.do("GET", "/v1/fiscal/nfe", nil).JSON(&l)
	if l.Items[0]["financeiro"] != "receber" {
		t.Fatalf("a lista deveria marcar o financeiro gerado: %v", l.Items[0])
	}
	// gerar de novo não duplica: só ajusta o que mudou
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/financeiro", nil), 200)
	cs2 := contasDaOrigem(t, c, "receber", "nota", id)
	if len(cs2) != 2 || cs2[0]["id"] != a["id"] || cs2[1]["id"] != b["id"] {
		t.Fatalf("repetir não pode recriar nem duplicar: %v", cs2)
	}
	// a conta da nota não se edita nem se exclui pelo financeiro
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/excluir", map[string]any{"ids": []string{b["id"].(string)}}), 409)
	det := c.do("GET", "/v1/financeiro/contas-a-receber/"+b["id"].(string), nil).M()
	r = c.do("PUT", "/v1/financeiro/contas-a-receber/"+b["id"].(string), map[string]any{"descricao": "outra", "valor": "8", "vencimento": venc2, "competencia": "2026-11-10",
		"plano_conta_id": det["plano_conta_id"], "forma_pagamento_id": forma["pix"], "conta_bancaria_id": det["conta_bancaria_id"]})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "nota fiscal") {
		t.Fatalf("mensagem: %s", r.Body)
	}

	// editar a nota ressincroniza: um pagamento só, no Pix
	expect(t, c.do("PUT", "/v1/fiscal/nfe/"+id, notaAvulsa(x, "Venda de mercadoria", "20", pagto(forma["pix"], "20", "2026-11-30"))), 200)
	cs = contasDaOrigem(t, c, "receber", "nota", id)
	if len(cs) != 1 || cs[0]["valor"] != "20.00" || cs[0]["vencimento"] != "2026-11-30" || cs[0]["forma_nome"] != "Pix" {
		t.Fatalf("editar a nota ajusta as contas: %v", cs)
	}
	// o lado da nota muda (saída → entrada): as contas a receber saem e entram contas a pagar (plano de Compras)
	expect(t, c.do("PUT", "/v1/fiscal/nfe/"+id, notaAvulsa(x, "Compra para comercialização", "20", pagto(forma["pix"], "20", "2026-11-30"))), 200)
	if n := len(contasDaOrigem(t, c, "receber", "nota", id)); n != 0 {
		t.Fatalf("nota de entrada não deixa conta a receber: %d", n)
	}
	cp := contasDaOrigem(t, c, "pagar", "nota", id)
	if len(cp) != 1 || cp[0]["plano_conta_codigo"] != "1.2.2" || cp[0]["valor"] != "20.00" {
		t.Fatalf("nota de entrada gera conta a pagar: %v", cp)
	}
	r = c.do("GET", "/v1/fiscal/nfe/"+id+"/financeiro", nil)
	if r.M()["tipo"] != "pagar" || r.M()["situacao"] != "gerado" {
		t.Fatalf("situação da nota de entrada: %s", r.Body)
	}
	// volta a ser nota de saída: as contas a pagar saem e a conta a receber volta
	expect(t, c.do("PUT", "/v1/fiscal/nfe/"+id, notaAvulsa(x, "Venda de mercadoria", "20", pagto(forma["pix"], "20", "2026-11-30"))), 200)
	idConta := contasDaOrigem(t, c, "receber", "nota", id)[0]["id"].(string)

	// recebimento feito por uma pessoa trava a nota: editar e excluir voltam o bloqueio do financeiro, sem mexer nas contas
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+idConta+"/baixas", map[string]any{}), 200)
	r = c.do("PUT", "/v1/fiscal/nfe/"+id, notaAvulsa(x, "Venda de mercadoria", "20", pagto(forma["pix"], "20", "2026-12-15")))
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "já baixado no financeiro") || !strings.Contains(string(r.Body), "NF-e nº") {
		t.Fatalf("mensagem do bloqueio: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfe/excluir", map[string]any{"ids": []string{id}})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "já baixado no financeiro") {
		t.Fatalf("mensagem do bloqueio ao excluir: %s", r.Body)
	}
	if cs = contasDaOrigem(t, c, "receber", "nota", id); len(cs) != 1 || cs[0]["vencimento"] != "2026-11-30" {
		t.Fatalf("o bloqueio não pode mexer nas contas: %v", cs)
	}
	// o cancelamento (X-05) usa EstornarFinanceiro na transação da nota: com baixa, bloqueia do mesmo jeito
	err := h.comTenant(t, "Mercado Nota Financeiro", func(ctx context.Context, tx pgx.Tx) error {
		return notas.EstornarFinanceiro(ctx, tx, notas.NFe, int64(numero), uuid.MustParse(id))
	})
	if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindConflict {
		t.Fatalf("estorno com baixa deveria bloquear: %v", err)
	}

	// desfeita a confirmação, estornar (cancelar) e excluir voltam a valer
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+idConta+"/cancelar-confirmacao", map[string]any{}), 200)
	err = h.comTenant(t, "Mercado Nota Financeiro", func(ctx context.Context, tx pgx.Tx) error {
		return notas.EstornarFinanceiro(ctx, tx, notas.NFe, int64(numero), uuid.MustParse(id))
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(contasDaOrigem(t, c, "receber", "nota", id)); n != 0 {
		t.Fatalf("cancelar estorna as contas: %d", n)
	}
	// gerar de novo e depois excluir o rascunho: as contas somem junto
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/financeiro", nil), 200)
	if n := len(contasDaOrigem(t, c, "receber", "nota", id)); n != 1 {
		t.Fatalf("gerou de novo: %d", n)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/excluir", map[string]any{"ids": []string{id}}), 200)
	if n := len(contasDaOrigem(t, c, "receber", "nota", id)); n != 0 {
		t.Fatalf("excluir a nota estorna as contas: %d", n)
	}
}

// Sem pagamento não há o que lançar; a confirmação automática da forma vale como na venda; NFC-e usa o mesmo caminho.
func TestNotaFinanceiroPagamentosEFormas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Nota Formas")
	x := montarFiscal(t, c)
	forma := formasPorTipo(t, c)
	expect(t, c.do("PUT", "/v1/financeiro/formas-pagamento/"+forma["transferencia"], map[string]any{"nome": "Transferência", "tipo": "transferencia", "confirmacao_automatica": "sempre"}), 200)

	r := c.do("POST", "/v1/fiscal/nfce", notaBody(x, "Venda balcão", nil, "1", "30"))
	expect(t, r, 201)
	semPag := r.M()["id"].(string)
	st := c.do("GET", "/v1/fiscal/nfce/"+semPag+"/financeiro", nil).M()
	if st["pode_gerar"] != false || !strings.Contains(st["motivo"].(string), "forma de pagamento") {
		t.Fatalf("sem pagamento não dá para gerar: %v", st)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+semPag+"/financeiro", nil), 422)

	// com troco: vale o valor menos o troco; forma de confirmação automática nasce confirmada (vencendo hoje ou antes)
	body := notaBody(x, "Venda balcão", nil, "1", "30")
	body["pagamentos"] = []map[string]any{{"forma_id": forma["transferencia"], "valor": "50", "troco": "20", "vencimento": "2020-01-10"}}
	r = c.do("POST", "/v1/fiscal/nfce", body)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+id+"/financeiro", nil), 200)
	cs := contasDaOrigem(t, c, "receber", "nota", id)
	if len(cs) != 1 || cs[0]["valor"] != "30.00" || cs[0]["status"] != "confirmado" || !strings.Contains(cs[0]["descricao"].(string), "NFC-e nº") {
		t.Fatalf("NFC-e: %v", cs)
	}
	// a baixa do sistema não trava a nota: excluir estorna junto
	expect(t, c.do("POST", "/v1/fiscal/nfce/excluir", map[string]any{"ids": []string{id}}), 200)
	if n := len(contasDaOrigem(t, c, "receber", "nota", id)); n != 0 {
		t.Fatalf("estorno da baixa automática: %d", n)
	}
	// vencimento inválido é recusado ao salvar
	body["pagamentos"] = []map[string]any{{"forma_id": forma["pix"], "valor": "30", "vencimento": "10/01/2027"}}
	expect(t, c.do("POST", "/v1/fiscal/nfce", body), 422)
}

// A nota que foi gerada por uma venda não lança em dobro: o financeiro dela é o da venda.
func TestNotaDeVendaNaoDuplicaFinanceiro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Nota Venda")
	x := montarFiscal(t, c)
	forma := formasPorTipo(t, c)
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-pedido", nil).JSON(&sits)
	sit := map[string]string{}
	for _, s := range sits {
		if s["etapa"] == "venda" {
			sit[s["nome"].(string)] = s["id"].(string)
		}
	}
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": sit["Concretizada"],
		"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "2", "valor_unit": "20,00"}},
		"parcelas": []map[string]any{{"vencimento": "2026-12-10", "valor": "40", "forma_id": forma["boleto"]}}})
	expect(t, r, 201)
	venda := r.M()["id"].(string)
	r = c.do("POST", "/v1/fiscal/nfe/de-venda", map[string]any{"pedido_id": venda})
	expect(t, r, 201)
	nota := r.M()["id"].(string)

	st := c.do("GET", "/v1/fiscal/nfe/"+nota+"/financeiro", nil).M()
	if st["situacao"] != "da_venda" || st["origem"] != "venda" || st["origem_id"] != venda || st["lancamentos"].(float64) != 1 || st["pode_gerar"] != false {
		t.Fatalf("a nota da venda aponta para as contas da venda: %v", st)
	}
	r = c.do("POST", "/v1/fiscal/nfe/"+nota+"/financeiro", nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "foi gerada por uma venda") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	if n := len(contasDaOrigem(t, c, "receber", "nota", nota)); n != 0 {
		t.Fatalf("a nota da venda não pode criar conta própria: %d", n)
	}
	if n := len(contasDaOrigem(t, c, "receber", "venda", venda)); n != 1 {
		t.Fatalf("as contas da venda continuam: %d", n)
	}
	// editar a nota da venda também não lança nada
	var l struct{ Items []map[string]any }
	c.do("GET", "/v1/fiscal/nfe", nil).JSON(&l)
	if l.Items[0]["financeiro"] != "venda" {
		t.Fatalf("a lista aponta a venda: %v", l.Items[0])
	}
	// NFC-e da venda: mesma regra
	r = c.do("POST", "/v1/fiscal/nfce/de-venda", map[string]any{"pedido_id": venda})
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+r.M()["id"].(string)+"/financeiro", nil), 409)
	if n := len(contasDaOrigem(t, c, "receber", "nota", r.M()["id"].(string))); n != 0 {
		t.Fatalf("NFC-e da venda: %d", n)
	}
}

// Gerar exige ver a nota e criar contas do tipo; outra empresa não enxerga nem gera.
func TestNotaFinanceiroPermissaoEIsolamento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fiscal Fin A")
	b, _ := h.empresa("Fiscal Fin B")
	x := montarFiscal(t, c)
	montarFiscal(t, b)
	forma := formasPorTipo(t, c)
	r := c.do("POST", "/v1/fiscal/nfe", notaAvulsa(x, "Venda de mercadoria", "20", pagto(forma["pix"], "20", "2026-12-10")))
	expect(t, r, 201)
	id := r.M()["id"].(string)

	me := c.do("GET", "/v1/auth/me", nil).M()
	loja := me["loja_atual"].(map[string]any)["id"]
	usuario := func(nome string, perms ...string) *client {
		r := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Grupo " + nome, "permissoes": perms})
		expect(t, r, 201)
		email := strings.ToLower(nome) + "@nitrous.test"
		expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []any{loja}, "acesso": map[string]any{"permitir": true, "grupo_id": r.M()["id"], "senha": "senha-" + nome + "-123"}}), 201)
		l := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-" + nome + "-123"})
		expect(t, l, 200)
		return &client{h: h, token: l.M()["access_token"].(string)}
	}
	soNota := usuario("Fiscal", "fiscal.notas.ver")
	soPagar := usuario("Pagadora", "fiscal.notas.ver", "financeiro.pagar.criar", "financeiro.pagar.ver")
	completo := usuario("Gerente", "fiscal.notas.ver", "financeiro.receber.criar", "financeiro.receber.ver")
	semNota := usuario("Caixa", "financeiro.receber.criar", "financeiro.receber.ver")

	expect(t, soNota.do("GET", "/v1/fiscal/nfe/"+id+"/financeiro", nil), 200)   // ver o estado só pede ver a nota
	expect(t, soNota.do("POST", "/v1/fiscal/nfe/"+id+"/financeiro", nil), 403)  // gerar pede criar contas
	expect(t, soPagar.do("POST", "/v1/fiscal/nfe/"+id+"/financeiro", nil), 403) // nota de saída é a receber
	expect(t, semNota.do("POST", "/v1/fiscal/nfe/"+id+"/financeiro", nil), 403) // e é preciso poder ver a nota
	expect(t, semNota.do("GET", "/v1/fiscal/nfe/"+id+"/financeiro", nil), 403)
	if n := len(contasDaOrigem(t, c, "receber", "nota", id)); n != 0 {
		t.Fatalf("as recusas não podem gerar nada: %d", n)
	}
	expect(t, completo.do("POST", "/v1/fiscal/nfe/"+id+"/financeiro", nil), 200)
	if n := len(contasDaOrigem(t, c, "receber", "nota", id)); n != 1 {
		t.Fatalf("gerou: %d", n)
	}

	// outra empresa: nota inexistente, nada de contas
	expect(t, b.do("GET", "/v1/fiscal/nfe/"+id+"/financeiro", nil), 404)
	expect(t, b.do("POST", "/v1/fiscal/nfe/"+id+"/financeiro", nil), 404)
	if n := len(contasDaOrigem(t, b, "receber", "nota", id)); n != 0 {
		t.Fatalf("B viu contas da nota da A: %d", n)
	}
	var tenantA, tenantB string
	ctx := context.Background()
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Fiscal Fin A'`).Scan(&tenantA)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Fiscal Fin B'`).Scan(&tenantB)
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM lancamentos WHERE origem = 'nota'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS: conexão sem tenant vê %d contas de nota (%v)", n, err)
	}
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM lancamentos WHERE origem = 'nota' AND tenant_id = $1`, tenantB).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a empresa B não tem contas de nota: %d (%v)", n, err)
	}
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM lancamentos WHERE origem = 'nota' AND tenant_id = $1`, tenantA).Scan(&n); err != nil || n != 1 {
		t.Fatalf("a empresa A tem 1 conta de nota: %d (%v)", n, err)
	}
	// a origem 'nota' foi aceita pelo CHECK e uma origem qualquer não
	if _, err := h.db.Sys.Exec(ctx, `UPDATE lancamentos SET origem = 'outra' WHERE tenant_id = $1`, tenantA); err == nil {
		t.Fatal("origem fora da lista deveria ser barrada")
	}
}

func TestMCPFinanceiroDaNota(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fiscal Fin MCP")
	x := montarFiscal(t, c)
	forma := formasPorTipo(t, c)
	r := c.do("POST", "/v1/fiscal/nfe", notaAvulsa(x, "Venda de mercadoria", "20", pagto(forma["pix"], "20", "2026-12-10")))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/financeiro", nil), 200)

	s := h.sessaoMCP(t, c)
	res, _ := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "ver_financeiro_da_nota", Arguments: map[string]any{"id": id}})
	texto := textoMCP(res)
	if res.IsError || !strings.Contains(texto, `"situacao":"gerado"`) || !strings.Contains(texto, `"origem":"nota"`) || !strings.Contains(texto, `"lancamentos":1`) {
		t.Fatalf("ver_financeiro_da_nota: %s", texto)
	}
	// o MCP só consulta: gerar fica na tela
	if _, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "gerar_financeiro_da_nota", Arguments: map[string]any{"id": id}}); err == nil {
		t.Fatal("gerar_financeiro_da_nota não deveria existir")
	}
}

// comTenant roda fn numa transação da empresa (como o service faz), para exercitar funções que o HTTP ainda não expõe.
func (h *harness) comTenant(t *testing.T, empresa string, fn func(ctx context.Context, tx pgx.Tx) error) error {
	t.Helper()
	ctx := context.Background()
	var tenant, loja uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM tenants WHERE nome = $1`, empresa).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM lojas WHERE tenant_id = $1 LIMIT 1`, tenant).Scan(&loja); err != nil {
		t.Fatal(err)
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: tenant, LojaID: loja, Nome: "Teste", Tipo: "usuario", Perms: []string{"*"}})
	return h.db.Tx(ctx, func(tx pgx.Tx) error { return fn(ctx, tx) })
}

// Pagamentos inconsistentes não podem criar contas nem alterar uma integração existente.
func TestNotaFinanceiroExigeTotalExato(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Nota Total Exato")
	x := montarFiscal(t, c)
	forma := formasPorTipo(t, c)["boleto"]
	for _, valor := range []string{"19.99", "20.01"} {
		r := c.do("POST", "/v1/fiscal/nfe", notaAvulsa(x, "Venda de mercadoria", "20", pagto(forma, valor, "2026-12-10")))
		expect(t, r, 201)
		id := r.M()["id"].(string)
		expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/financeiro", nil), 422)
		if len(contasDaOrigem(t, c, "receber", "nota", id)) != 0 {
			t.Fatal("total divergente gerou contas")
		}
	}
	body := notaAvulsa(x, "Venda de mercadoria", "20", pagto(forma, "20", "2026-12-10"))
	r := c.do("POST", "/v1/fiscal/nfe", body)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/financeiro", nil), 200)
	conta := contasDaOrigem(t, c, "receber", "nota", id)[0]["id"]
	expect(t, c.do("PUT", "/v1/fiscal/nfe/"+id, notaAvulsa(x, "Venda de mercadoria", "20", pagto(forma, "19.99", "2026-12-10"))), 422)
	// Um pagamento válido não pode esconder outro com troco maior que o valor.
	body["pagamentos"] = []map[string]any{pagto(forma, "20", "2026-12-10"), {"forma_id": forma, "valor": "1", "troco": "2"}}
	expect(t, c.do("PUT", "/v1/fiscal/nfe/"+id, body), 422)
	cs := contasDaOrigem(t, c, "receber", "nota", id)
	if len(cs) != 1 || cs[0]["id"] != conta || cs[0]["valor"] != "20.00" {
		t.Fatalf("recusa alterou contas: %v", cs)
	}
}

func TestNotaFinanceiroEditarExigePermissoesDosDoisTipos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Nota Permissao Editar")
	x := montarFiscal(t, c)
	forma := formasPorTipo(t, c)["boleto"]
	r := c.do("POST", "/v1/fiscal/nfe", notaAvulsa(x, "Venda de mercadoria", "20", pagto(forma, "20", "2026-12-10")))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/financeiro", nil), 200)
	conta := contasDaOrigem(t, c, "receber", "nota", id)[0]["id"]
	me := c.do("GET", "/v1/auth/me", nil).M()
	loja := me["loja_atual"].(map[string]any)["id"]
	for i, extras := range [][]string{nil, {"financeiro.receber.criar"}, {"financeiro.pagar.criar"}, {"financeiro.receber.criar", "financeiro.pagar.criar"}} {
		ps := append([]string{"fiscal.notas.ver", "fiscal.notas.editar"}, extras...)
		nome := []string{"Fiscal", "Recebedora", "Pagadora", "Gerente"}[i]
		g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": nome, "permissoes": ps})
		expect(t, g, 201)
		email := strings.ToLower(nome) + "@nitrous.test"
		expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []any{loja}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-teste-123"}}), 201)
		login := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-teste-123"})
		expect(t, login, 200)
		u := &client{h: h, token: login.M()["access_token"].(string)}
		status := 403
		if i == 3 {
			status = 200
		}
		expect(t, u.do("PUT", "/v1/fiscal/nfe/"+id, notaAvulsa(x, "Compra para comercialização", "20", pagto(forma, "20", "2026-12-10"))), status)
		if i < 3 {
			cs := contasDaOrigem(t, c, "receber", "nota", id)
			if len(cs) != 1 || cs[0]["id"] != conta || len(contasDaOrigem(t, c, "pagar", "nota", id)) != 0 {
				t.Fatal("recusa mudou o financeiro")
			}
			n := c.do("GET", "/v1/fiscal/nfe/"+id, nil).M()
			if n["tipo_operacao"].(float64) != 1 {
				t.Fatal("recusa mudou a nota")
			}
		}
	}
	if len(contasDaOrigem(t, c, "pagar", "nota", id)) != 1 {
		t.Fatal("usuário autorizado não gerou conta a pagar")
	}
}

func TestNotaFinanceiroCancelamentoAntesDaSEFAZ(t *testing.T) {
	for _, caso := range []string{"em_aberto", "baixada", "recusada"} {
		t.Run(caso, func(t *testing.T) {
			f := &sefazFalsa{}
			_, c, x := cenarioEmissao(t, "Nota Cancelar "+caso, comFalsa(f), false)
			forma := formasPorTipo(t, c)["boleto"]
			body := notaAvulsa(x, "Venda de mercadoria", "20", pagto(forma, "20", "2026-12-10"))
			body["destinatario"] = destCompleto
			r := c.do("POST", "/v1/fiscal/nfe", body)
			expect(t, r, 201)
			id := r.M()["id"].(string)
			expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/financeiro", nil), 200)
			expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
			conta := contasDaOrigem(t, c, "receber", "nota", id)[0]["id"].(string)
			if caso == "baixada" {
				expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+conta+"/baixas", map[string]any{}), 200)
			}
			if caso == "recusada" {
				f.eventoCStat.Store(999)
			}
			r = c.do("POST", "/v1/fiscal/nfe/"+id+"/cancelar", map[string]any{"justificativa": "Cancelamento solicitado pelo cliente"})
			status := 200
			if caso == "baixada" {
				status = 409
			}
			if caso == "recusada" {
				status = 422
			}
			expect(t, r, status)
			cs := contasDaOrigem(t, c, "receber", "nota", id)
			n := c.do("GET", "/v1/fiscal/nfe/"+id, nil).M()
			if caso == "em_aberto" {
				if len(cs) != 0 || n["status"] != "cancelada" || f.cancelar.Load() != 1 {
					t.Fatalf("não estornou: contas=%v nota=%v chamadas=%d", cs, n, f.cancelar.Load())
				}
			} else {
				if len(cs) != 1 || cs[0]["id"] != conta || n["status"] != "autorizada" || n["transmitindo"] != false {
					t.Fatalf("recusa alterou a nota ou contas: %v %v", cs, n)
				}
				if caso == "baixada" && (f.cancelar.Load() != 0 || !strings.Contains(string(r.Body), "já baixado no financeiro")) {
					t.Fatalf("baixa não bloqueou antes da SEFAZ: %d %s", f.cancelar.Load(), r.Body)
				}
			}
		})
	}
}

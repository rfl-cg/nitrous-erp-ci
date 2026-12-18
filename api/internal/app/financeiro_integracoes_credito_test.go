package app_test

import (
	"context"
	"testing"
	"time"
)

func TestFinanceiroRegressaoLimiteVendasConcorrentes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Reg Credito Concorrente")
	x := montarVendas(t, c)
	// Somente financeiro: a trava de estoque não pode serializar as vendas pelo teste.
	r := c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "A receber", "cor": "azul", "lanca_financeiro": true})
	expect(t, r, 201)
	situacao := r.M()["id"]
	ficha := c.do("GET", "/v1/clientes/"+x.cliente, nil).M()
	for _, campo := range []string{"id", "codigo", "papel", "criado_em", "criado_por", "atualizado_em", "documento_formatado", "situacao", "limite_em_uso", "em_aberto", "comprado_12_meses", "limite_comprometido"} {
		delete(ficha, campo)
	}
	ficha["limite_credito"], ficha["permite_exceder_limite"] = "100", false
	expect(t, c.do("PUT", "/v1/clientes/"+x.cliente, ficha), 200)
	ids := []string{}
	for range 2 {
		r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": x.sitVen["Em aberto"],
			"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "60"}},
			"parcelas": []map[string]any{{"vencimento": "2099-01-01", "valor": "60", "forma_id": x.formaDinheiro}}})
		expect(t, r, 201)
		ids = append(ids, r.M()["id"].(string))
	}
	// Garante um contador financeiro existente, sem consumir crédito deste cliente.
	b := montarFin(t, c)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(nil)), 201)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	var pid int
	if err := tx.QueryRow(ctx, `SELECT pg_backend_pid() FROM pessoas WHERE id = $1 FOR NO KEY UPDATE`, x.cliente).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM contadores WHERE tenant_id = (SELECT tenant_id FROM pessoas WHERE id = $1) AND entidade LIKE 'lancamento:%' FOR UPDATE`, x.cliente); err != nil {
		t.Fatal(err)
	}
	respostas := make(chan resp, 2)
	for _, id := range ids {
		go func() {
			respostas <- c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": situacao})
		}()
	}
	// Antes da correção, ambas leem saldo zero e esperam o contador. Com a correção, esperam o cliente.
	esperarBloqueados(t, h, ctx, pid, 2)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	status := map[int]int{}
	for range 2 {
		r := respostaConcorrente(t, ctx, respostas)
		status[r.Status]++
	}
	if status[200] != 1 || status[409] != 1 {
		t.Fatalf("uma venda de 60 deve passar e a outra exceder o limite 100: %v", status)
	}
	if m := c.do("GET", "/v1/clientes/"+x.cliente, nil).M(); m["limite_em_uso"] != "60.00" {
		t.Fatalf("vendas ultrapassaram o limite: %v", m)
	}
	n := 0
	for _, id := range ids {
		n += len(contasDaOrigem(t, c, "receber", "venda", id))
	}
	if n != 1 {
		t.Fatalf("a venda recusada deixou lançamento: %d", n)
	}
}

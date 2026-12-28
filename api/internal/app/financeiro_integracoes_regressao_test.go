package app_test

import (
	"context"
	"testing"
	"time"
)

// esperarBloqueados usa a barreira do Postgres, sem presumir quanto uma requisição demora.
func esperarBloqueados(t *testing.T, h *harness, ctx context.Context, pid, quantidade int) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var n int
		if err := h.db.Sys.QueryRow(ctx, `WITH RECURSIVE bloqueados(pid) AS (
			SELECT $1::int UNION SELECT a.pid FROM pg_stat_activity a JOIN bloqueados b ON b.pid = ANY(pg_blocking_pids(a.pid))
		) SELECT count(*) - 1 FROM bloqueados`, pid).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n >= quantidade {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("faltaram requisições bloqueadas: %d de %d", n, quantidade)
		case <-ticker.C:
		}
	}
}

// esperarBloqueadosAte é o esperarBloqueados com o limite de 15 s, para o teste que não tem contexto próprio (TEST-86).
func esperarBloqueadosAte(t *testing.T, h *harness, pid, quantidade int) {
	t.Helper()
	ctx, cancela := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancela()
	esperarBloqueados(t, h, ctx, pid, quantidade)
}

func respostaConcorrente(t *testing.T, ctx context.Context, respostas <-chan resp) resp {
	t.Helper()
	select {
	case r := <-respostas:
		return r
	case <-ctx.Done():
		t.Fatal("requisição não terminou depois de liberar a trava")
		return resp{}
	}
}

func TestFinanceiroRegressaoEstornoBaixaConcorrente(t *testing.T) {
	for _, origem := range []string{"venda", "compra"} {
		t.Run(origem, func(t *testing.T) {
			h := setup(t)
			c, _ := h.empresa("Reg Estorno Concorrente")
			x := montarVendas(t, c)
			path, tipo, situacao := "/v1/vendas", "receber", x.sitVen["Em aberto"]
			body := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": x.sitVen["Concretizada"],
				"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}
			if origem == "compra" {
				path, tipo = "/v1/compras-produtos", "pagar"
				forn := fornecedor(t, c, "04221987000125", "Fornecedor Regressao")
				sits := lista(t, c, "/v1/situacoes-compra")
				situacao = sits[0]["id"].(string)
				body = map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-08", "situacao_id": sits[2]["id"], "forma_pagamento": "avista",
					"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "custo_unit": "15.60"}}}
			}
			r := c.do("POST", path, body)
			expect(t, r, 201)
			id := r.M()["id"].(string)
			cs := contasDaOrigem(t, c, tipo, origem, id)
			if len(cs) != 1 {
				t.Fatalf("esperava um lançamento: %v", cs)
			}
			lancamento := cs[0]["id"].(string)
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			tx, err := h.db.Sys.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(context.Background())
			var pid int
			if err := tx.QueryRow(ctx, `SELECT pg_backend_pid() FROM lancamentos WHERE id = $1 FOR UPDATE`, lancamento).Scan(&pid); err != nil {
				t.Fatal(err)
			}
			respostas := make(chan resp, 1)
			go func() { respostas <- c.do("PUT", path+"/"+id+"/situacao", map[string]any{"situacao_id": situacao}) }()
			esperarBloqueados(t, h, ctx, pid, 1)
			// A baixa manual só fica visível depois que o estorno iniciou o SELECT e aguardou a trava.
			if _, err := tx.Exec(ctx, `INSERT INTO lancamento_baixas (id, tenant_id, lancamento_id, data, valor, forma_id, conta_id, ator_nome)
				SELECT gen_random_uuid(), tenant_id, id, current_date, 5, forma_pagamento_id, conta_bancaria_id, 'Operador concorrente' FROM lancamentos WHERE id = $1`, lancamento); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, `UPDATE lancamentos SET valor_pago = 5 WHERE id = $1`, lancamento); err != nil {
				t.Fatal(err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			expect(t, respostaConcorrente(t, ctx, respostas), 409)
			r = c.do("GET", "/v1/financeiro/contas-a-"+tipo+"/"+lancamento, nil)
			expect(t, r, 200)
			m := r.M()
			if m["valor_pago"] != "5.00" || len(m["baixas"].([]any)) != 1 || m["baixas"].([]any)[0].(map[string]any)["estornada_em"] != nil {
				t.Fatalf("estorno alterou a baixa manual: %s", r.Body)
			}
			if n := len(contasDaOrigem(t, c, tipo, origem, id)); n != 1 {
				t.Fatalf("estorno removeu o lançamento: %d", n)
			}
		})
	}
}

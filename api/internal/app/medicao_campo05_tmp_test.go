package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/vendas"
)

// CAMPO-05, medição temporária com EXPLAIN (não vai para a main): catálogo de campo com 10 mil produtos, visão completa × vendedor restrito.
func TestMedicaoCampo05Tmp(t *testing.T) {
	cont := &contadorConsultas{}
	h := setupTracer(t, 0, cont, nil)
	c, _ := h.empresa("Medida Campo")
	tenant := tenantUnico(t, h)
	semearMassa(t, h, tenant, 100, 10000, 100, 100)
	ctx := context.Background()
	exec := func(sql string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, tenant); err != nil {
			t.Fatal(err)
		}
	}
	// 20% sem saldo; 3 mil vínculos de alternativo; 2 mil produtos que bloqueiam vencido, cada um com um lote (metade vencido)
	exec(`UPDATE item_lojas l SET atual = 0 FROM itens i WHERE i.id = l.item_id AND i.tenant_id = $1 AND abs(hashtext(i.codigo)) % 5 = 0`)
	exec(`WITH n AS (SELECT id, row_number() OVER (ORDER BY codigo) rn FROM itens WHERE tenant_id = $1 AND codigo LIKE 'PERF%')
		INSERT INTO item_alternativos (id, tenant_id, item_id, alternativo_id, bidirecional)
		SELECT gen_random_uuid(), $1, a.id, b.id, true FROM n a JOIN n b ON b.rn = a.rn + 3000 WHERE a.rn <= 3000`)
	exec(`UPDATE itens SET controla_lote = true, lote_vencido = 'bloquear' WHERE tenant_id = $1 AND codigo LIKE 'PERF%' AND abs(hashtext(codigo)) % 5 < 2 AND abs(hashtext(nome)) % 2 = 0`)
	exec(`WITH l AS (INSERT INTO item_lotes (id, tenant_id, item_id, codigo, validade)
			SELECT gen_random_uuid(), tenant_id, id, 'L1', CASE WHEN abs(hashtext(codigo)) % 2 = 0 THEN date '2020-01-01' ELSE date '2035-01-01' END
			FROM itens WHERE tenant_id = $1 AND controla_lote RETURNING id, item_id, tenant_id)
		INSERT INTO item_lote_lojas (tenant_id, lote_id, loja_id, atual) SELECT l.tenant_id, l.id, il.loja_id, il.atual FROM l JOIN item_lojas il ON il.item_id = l.item_id WHERE il.atual > 0`)
	exec(`INSERT INTO campo_config (tenant_id, filtrar_estoque) VALUES ($1, true) ON CONFLICT (tenant_id) DO UPDATE SET filtrar_estoque = true`)
	for _, tb := range []string{"itens", "item_lojas", "item_precos", "item_alternativos", "item_lotes", "item_lote_lojas"} {
		if _, err := h.db.Sys.Exec(ctx, "ANALYZE "+tb); err != nil {
			t.Fatal(err)
		}
	}
	agora := func() string {
		t.Helper()
		var d time.Time
		if err := h.db.Sys.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&d); err != nil {
			t.Fatal(err)
		}
		return d.UTC().Format(time.RFC3339Nano)
	}
	versoes := []struct {
		nome   string
		antigo bool
	}{{"antigo", true}, {"novo", false}}
	visoes := []struct{ nome, q string }{{"completa", ""}, {"restrita", "&como_vendedor=true"}}
	medir := func(nome, q string) {
		for _, visao := range visoes {
			tempos := map[string][]float64{}
			achou := map[string]string{}
			for range 7 { // alterna as versões na mesma massa e na mesma máquina
				for _, v := range versoes {
					vendas.MedicaoDeltaAntigo = v.antigo
					t0 := time.Now()
					r := c.do("GET", "/v1/campo/catalogo?"+q+visao.q, nil)
					tempos[v.nome] = append(tempos[v.nome], float64(time.Since(t0).Microseconds())/1000)
					expect(t, r, 200)
					var out struct {
						Total     int   `json:"total"`
						Items     []any `json:"items"`
						Removidos []any `json:"removidos"`
					}
					r.JSON(&out)
					achou[v.nome] = fmt.Sprintf("total=%d itens=%d removidos=%d", out.Total, len(out.Items), len(out.Removidos))
				}
			}
			for _, v := range versoes {
				ms := tempos[v.nome]
				slices.Sort(ms)
				fmt.Printf("MEDIDA campo %-9s %-9s %-6s mediana=%.0fms min=%.0fms max=%.0fms %s\n", nome, visao.nome, v.nome, ms[3], ms[0], ms[6], achou[v.nome])
			}
		}
	}
	planos := func(caso, desde string) {
		for _, visao := range visoes {
			for _, v := range versoes {
				vendas.MedicaoDeltaAntigo = v.antigo
				cont.take()
				expect(t, c.do("GET", "/v1/campo/catalogo?sincronizar=true&per_page=500&desde="+desde+visao.q, nil), 200)
				for i, q := range cont.take() {
					if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(q.SQL)), "with b as") {
						continue
					}
					tx, err := h.db.App.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
					if err != nil {
						t.Fatal(err)
					}
					if _, err := tx.Exec(ctx, "select set_config('app.tenant_id',$1,true)", tenant); err != nil {
						t.Fatal(err)
					}
					rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS) "+q.SQL, q.Args...)
					if err != nil {
						t.Fatal(err)
					}
					linhas, err := pgx.CollectRows(rows, pgx.RowTo[string])
					if err != nil {
						t.Fatal(err)
					}
					fmt.Printf("PLANO %s %s %s q%d ...%s\n%s\n", caso, visao.nome, v.nome, i, q.SQL[len(q.SQL)-120:], strings.Join(linhas, "\n"))
					_ = tx.Rollback(ctx)
				}
			}
		}
	}
	time.Sleep(2 * time.Second)
	desde := agora()
	medir("sync500", "sincronizar=true&per_page=500")
	medir("delta0", "sincronizar=true&per_page=500&desde="+desde)
	planos("delta0", desde)
	// delta com mudanças de verdade: 200 saldos e 50 preços depois do cursor
	time.Sleep(2 * time.Second)
	desde = agora()
	exec(`UPDATE item_lojas SET updated_at = clock_timestamp() WHERE tenant_id = $1 AND item_id IN (SELECT id FROM itens WHERE tenant_id = $1 AND codigo LIKE 'PERF%' ORDER BY codigo LIMIT 200)`)
	exec(`UPDATE item_precos SET updated_at = clock_timestamp() WHERE tenant_id = $1 AND item_id IN (SELECT id FROM itens WHERE tenant_id = $1 AND codigo LIKE 'PERF%' ORDER BY codigo DESC LIMIT 50)`)
	medir("delta250", "sincronizar=true&per_page=500&desde="+desde)
	planos("delta250", desde)
	// carga grande: 3 mil saldos mudados (um dia de vendas movimentado)
	time.Sleep(2 * time.Second)
	desde = agora()
	exec(`UPDATE item_lojas SET updated_at = clock_timestamp() WHERE tenant_id = $1 AND item_id IN (SELECT id FROM itens WHERE tenant_id = $1 AND codigo LIKE 'PERF%' ORDER BY codigo LIMIT 3000)`)
	medir("delta3000", "sincronizar=true&per_page=500&desde="+desde)
}

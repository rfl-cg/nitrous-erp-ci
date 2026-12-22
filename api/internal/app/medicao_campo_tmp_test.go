package app_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"
)

// CAMPO-03, medição temporária (sai no commit seguinte): catálogo de campo com 10 mil produtos, visão completa × vendedor restrito.
func TestMedicaoCampoCatalogoTmp(t *testing.T) {
	h := setup(t)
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
	desde := time.Now().Add(-time.Second).UTC().Format(time.RFC3339)
	for _, cs := range []struct{ nome, q string }{
		{"pagina", "per_page=100"}, {"busca", "per_page=100&q=produto+12"}, {"sync500", "sincronizar=true&per_page=500"},
		{"delta", "sincronizar=true&per_page=500&desde=" + desde},
	} {
		for _, visao := range []struct{ nome, q string }{{"completa", ""}, {"restrita", "&como_vendedor=true"}} {
			var ms []float64
			total, itens := 0, 0
			for range 5 {
				t0 := time.Now()
				r := c.do("GET", "/v1/campo/catalogo?"+cs.q+visao.q, nil)
				ms = append(ms, float64(time.Since(t0).Microseconds())/1000)
				expect(t, r, 200)
				var out struct {
					Total int   `json:"total"`
					Items []any `json:"items"`
				}
				r.JSON(&out)
				total, itens = out.Total, len(out.Items)
			}
			slices.Sort(ms)
			fmt.Printf("MEDIDA campo %-8s %-9s mediana=%.0fms max=%.0fms total=%d itens=%d\n", cs.nome, visao.nome, ms[2], ms[4], total, itens)
		}
	}
}

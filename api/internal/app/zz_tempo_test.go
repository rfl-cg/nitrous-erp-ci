package app_test

import (
	"slices"
	"testing"
	"time"
)

// Medida temporária (gestaoclick-63): tempo da lista e da busca de produtos numa empresa de uma tabela só.
func TestZZTempoListaProdutos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Tempo Lista")
	me := c.do("GET", "/v1/auth/me", nil)
	expect(t, me, 200)
	var tenant string
	if err := h.db.Sys.QueryRow(t.Context(), `SELECT tenant_id::text FROM lojas ORDER BY created_at DESC LIMIT 1`).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	execSys(t, h, `INSERT INTO itens (id, tenant_id, tipo, codigo, nome, valor_venda) SELECT gen_random_uuid(), $1, 'produto', 'T' || g, 'Produto Tempo ' || g, 10 FROM generate_series(1, 4000) g`, tenant)
	execSys(t, h, `INSERT INTO item_precos (tenant_id, item_id, tabela_id, valor) SELECT i.tenant_id, i.id, t.id, 11 FROM itens i JOIN tabelas_preco t ON t.tenant_id = i.tenant_id AND t.padrao WHERE i.tenant_id = $1`, tenant)
	execSys(t, h, `ANALYZE itens`)
	execSys(t, h, `ANALYZE item_precos`)
	for _, caminho := range []string{"/v1/produtos?per_page=100&sort=nome", "/v1/produtos?per_page=100&sort=valor", "/v1/itens/sugestoes?q=Produto+Tempo+12"} {
		var ms []float64
		for i := 0; i < 31; i++ {
			ini := time.Now()
			r := c.do("GET", caminho, nil)
			expect(t, r, 200)
			ms = append(ms, float64(time.Since(ini).Microseconds())/1000)
		}
		slices.Sort(ms)
		t.Logf("TEMPO %s mediana %.1f ms, p90 %.1f ms", caminho, ms[15], ms[27])
	}
}

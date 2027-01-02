package app_test

import (
	"context"
	"flag"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/busca"
)

// TestMedeBuscaListas (BUSCA-75: MOTOR-63A e 63B) mede as buscas das contas a receber e a pagar com 100 mil lançamentos de cada lado e da
// lista de produtos com 50 mil itens, e guarda o plano das consultas lentas. Só roda quando pedida pelo nome
// (-run TestMedeBuscaListas); os números vão para docs/notas-pacote/busca-75.md.
func TestMedeBuscaListas(t *testing.T) {
	if f := flag.Lookup("test.run"); f == nil || !strings.Contains(f.Value.String(), "TestMedeBuscaListas") {
		t.Skip("medição sob pedido: -run TestMedeBuscaListas")
	}
	cont := &contadorConsultas{}
	h := setupTracer(t, 0, cont, nil)
	c, email := h.empresa("Medida Listas")
	tenant := tenantDe(t, h, email)
	semearMassa(t, h, tenant.String(), 5000, 10, 10, 200000) // 100 mil a receber e 100 mil a pagar
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Molde", nil))
	expect(t, r, 201)
	semearItensBusca(t, h, r.M()["id"].(string), 50000)
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO item_lojas (tenant_id, item_id, loja_id, atual, minimo)
		SELECT i.tenant_id, i.id, (SELECT id FROM lojas WHERE tenant_id = i.tenant_id ORDER BY id LIMIT 1), length(i.nome) % 40, length(i.nome) % 10
		FROM itens i WHERE i.tenant_id = $1 AND i.codigo LIKE 'M%' ON CONFLICT DO NOTHING`, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `ANALYZE`); err != nil {
		t.Fatal(err)
	}

	explicar := func(nome string, consultas []pgx.TraceQueryStartData) {
		t.Helper()
		tx, err := h.db.App.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, "select set_config('pg_trgm.word_similarity_threshold',$1,true), set_config('app.tenant_id',$2,true), set_config('jit','off',true)", busca.LimiarBase, tenant.String()); err != nil {
			t.Fatal(err)
		}
		for i, q := range consultas {
			rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE,BUFFERS,TIMING OFF) "+q.SQL, q.Args...)
			if err != nil {
				t.Fatal(err)
			}
			linhas, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				t.Fatalf("%s: %v", nome, err)
			}
			t.Logf("MEDIDA plano %s consulta %d: %s", nome, i, linhas[len(linhas)-1])
			if strings.Contains(strings.Join(linhas, "\n"), "Execution Time") {
				t.Logf("PLANO %s %d\n%.600s\n%s", nome, i, q.SQL, strings.Join(linhas, "\n"))
			}
		}
	}
	medir := func(path string, plano bool) {
		t.Helper()
		var tempos []time.Duration
		var total any
		for range 3 {
			cont.take()
			de := time.Now()
			resp := c.do("GET", path, nil)
			tempos = append(tempos, time.Since(de))
			expect(t, resp, 200)
			total = resp.M()["total"]
		}
		slices.Sort(tempos)
		t.Logf("MEDIDA %s: %v total=%v", path, tempos[1].Round(time.Millisecond), total)
		if plano {
			explicar(path, cont.take())
		}
	}
	for _, lado := range []string{"contas-a-receber", "contas-a-pagar"} {
		base := "/v1/financeiro/" + lado
		medir(base, false)
		for _, q := range []string{"lancamento", "perf 777", "cliente perf 123", "lancamnto perf", "zzzz", "12345"} {
			medir(base+"?q="+url.QueryEscape(q), lado == "contas-a-receber" && (q == "cliente perf 123" || q == "zzzz"))
		}
	}
	// BUSCA-75B: o custo da sondagem por id na busca que acha quase tudo. Com o limite em zero ela para na primeira linha achada, então a
	// diferença para a medição de cima é o que a sondagem custa, na mesma máquina.
	limite := financeiro.MaxIDsDaBusca
	financeiro.MaxIDsDaBusca = 0
	for _, lado := range []string{"contas-a-receber", "contas-a-pagar"} {
		medir("/v1/financeiro/"+lado+"?q=lancamento&sem_sondagem=1", false)
	}
	financeiro.MaxIDsDaBusca = limite
	medir("/v1/produtos", false)
	for _, q := range []string{"ipe", "xampu", "queijo", "arroz tirolez", "cimento tigre azul", "zzzz", "m12345"} {
		medir("/v1/produtos?q="+url.QueryEscape(q), q == "queijo" || q == "zzzz")
	}
	for _, q := range []string{"lancamento", "cliente perf 123", "arroz"} {
		de := time.Now()
		resp := c.do("GET", "/v1/busca-global?q="+url.QueryEscape(q), nil)
		expect(t, resp, 200)
		t.Logf("MEDIDA busca geral q=%q: %v incompletos=%v", q, time.Since(de).Round(time.Millisecond), resp.M()["incompletos"])
	}
}

package app_test

import (
	"context"
	_ "embed"
	"fmt"
	"sync"

	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"nitrous/api/internal/platform/busca"
)

// PERF-01: reaproveita a massa de quatro itens por pedido de 3d6738488.
//
//go:embed testdata/perf_massa.sql
var perfMassaSQL string

// semearMassa roda perf_massa.sql na empresa dada, com as quantidades pedidas.
func semearMassa(t *testing.T, h *harness, tenant string, cli, itm, ped, lanc int) {
	t.Helper()
	sql := strings.NewReplacer("@TENANT@", tenant, "@CLI@", fmt.Sprint(cli), "@ITM@", fmt.Sprint(itm), "@PED@", fmt.Sprint(ped), "@LANC@", fmt.Sprint(lanc)).Replace(perfMassaSQL)
	ctx := context.Background()
	cfg := h.db.Sys.Config().ConnConfig.Copy()
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { t.Logf("DIAG-PLANO %.6000s", n.Message) }
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	for _, s := range []string{"LOAD 'auto_explain'", "SET LOCAL auto_explain.log_min_duration='8s'", "SET LOCAL auto_explain.log_analyze=on", "SET LOCAL auto_explain.log_timing=off",
		"SET LOCAL auto_explain.log_nested_statements=on", "SET LOCAL auto_explain.log_triggers=on", "SET LOCAL auto_explain.log_level='notice'", "SET LOCAL client_min_messages='notice'"} {
		if _, err := tx.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	for i, s := range strings.Split(sql, ";\n") {
		t0 := time.Now()
		if _, err := tx.Exec(ctx, s); err != nil {
			t.Fatalf("massa: %v", err)
		}
		if d := time.Since(t0); d > time.Second {
			t.Logf("DIAG-MASSA %d %v %.160s", i, d, strings.ReplaceAll(s, "\n", " "))
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func tenantUnico(t *testing.T, h *harness) string {
	t.Helper()
	var id string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM tenants LIMIT 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func idPorNome(t *testing.T, h *harness, tabela, nome string) string {
	t.Helper()
	var id string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM `+tabela+` WHERE nome = $1`, nome).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

type casoPerf struct {
	nome   string
	metodo string
	path   string
	corpo  any
}

func TestCargaBancoVolume(t *testing.T) {
	cont := &contadorConsultas{}
	h := setupTracer(t, 0, cont, nil)
	c, _ := h.empresa("Perf Volume")
	tenant := tenantUnico(t, h)
	t0 := time.Now()
	semearMassa(t, h, tenant, 5000, 20000, 50000, 100000)
	t.Logf("massa gerada em %s", time.Since(t0).Round(time.Second))

	cli, itm := idPorNome(t, h, "pessoas", "Cliente Perf 77"), idPorNome(t, h, "itens", "Produto Perf 123")
	casos := casosVolume(t, cli, itm)
	ctx := context.Background()
	tx, err := h.db.App.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var ok bool
	if _, err := tx.Exec(ctx, "select set_config('pg_trgm.word_similarity_threshold',$1,true)", busca.LimiarBase); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, "select current_user='nitrous_app' and row_security_active('pedidos'), set_config('app.tenant_id',$1,true)", tenant).Scan(&ok, nil); err != nil || !ok {
		t.Fatalf("RLS: %v", err)
	}
	for _, cs := range casos {
		cont.take()
		r := c.do(cs.metodo, cs.path, cs.corpo)
		if r.Status != 200 {
			t.Errorf("%s: %d %.200s", cs.nome, r.Status, r.Body)
			continue
		}
		queries := cont.take()
		if len(queries) == 0 {
			t.Errorf("%s: sem consultas", cs.nome)
		}
		for _, q := range queries {
			rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE,BUFFERS,TIMING OFF,COSTS OFF) "+q.SQL, q.Args...)
			if err != nil {
				t.Fatal(err)
			}
			var plan strings.Builder
			for rows.Next() {
				var line string
				if err := rows.Scan(&line); err != nil {
					t.Fatal(err)
				}
				plan.WriteString(line + "\n")
			}
			if err := rows.Err(); err != nil {
				t.Fatalf("%s: %v", cs.nome, err)
			}
			t.Logf("PLANO %s\n%s", cs.nome, plan.String())
		}
		for i := 0; i < 2; i++ {
			start := time.Now()
			resp := c.do(cs.metodo, cs.path, cs.corpo)
			elapsed := time.Since(start)
			expect(t, resp, 200)
			t.Logf("MEDIDA %s %d %v", cs.nome, i, elapsed)
		}
	}
}

type contadorConsultas struct {
	n       atomic.Int64
	mu      sync.Mutex
	queries []pgx.TraceQueryStartData
}

func (c *contadorConsultas) take() []pgx.TraceQueryStartData {
	c.mu.Lock()
	defer c.mu.Unlock()
	q := c.queries
	c.queries = nil
	return q
}
func (c *contadorConsultas) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	sql := strings.ToLower(strings.TrimSpace(d.SQL))
	if (strings.HasPrefix(sql, "select") || strings.HasPrefix(sql, "with")) && strings.Contains(sql, "from ") && !strings.Contains(sql, "set_config") {
		c.mu.Lock()
		d.Args = append([]any(nil), d.Args...)
		c.queries = append(c.queries, d)
		c.mu.Unlock()
	}
	c.n.Add(1)
	return ctx
}
func (c *contadorConsultas) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Orçamento de consultas: cada lista principal faz o mesmo número de consultas com 5 ou com 100 linhas (sem N+1),
// e esse número tem teto. O teto é folgado de propósito: pega consulta por linha, não ajuste fino.
func TestOrcamentoConsultasListas(t *testing.T) {
	cont := &contadorConsultas{}
	h := setupTracer(t, 0, cont, nil)
	c, _ := h.empresa("Orcamento Consultas")
	semearMassa(t, h, tenantUnico(t, h), 300, 400, 600, 600)
	outra, _ := h.empresa("Isolamento Perf")
	listas := []struct {
		nome, path string
		teto       int64
	}{
		{"vendas", "/v1/vendas", 12},
		{"orçamentos", "/v1/orcamentos", 12},
		{"contas a receber", "/v1/financeiro/contas-a-receber", 12},
		{"contas a pagar", "/v1/financeiro/contas-a-pagar", 12},
		{"produtos", "/v1/produtos", 12},
	}
	for _, l := range listas {
		var n [2]int64
		var pagina struct {
			Items []struct{ ID string }
			Total int
		}
		isolada := outra.do("GET", l.path, nil)
		expect(t, isolada, 200)
		isolada.JSON(&pagina)
		if pagina.Total != 0 || len(pagina.Items) != 0 {
			t.Fatalf("%s: dados de outra empresa", l.nome)
		}
		var ids []string
		for i, per := range []int{5, 100} {
			c.do("GET", fmt.Sprintf("%s?per_page=%d", l.path, per), nil) // aquece (catálogos em cache, plano de consulta)
			ant := cont.n.Load()
			r := c.do("GET", fmt.Sprintf("%s?per_page=%d", l.path, per), nil)
			expect(t, r, 200)
			n[i] = cont.n.Load() - ant
			r.JSON(&pagina)
			if len(pagina.Items) != per {
				t.Fatalf("%s: %d linhas, esperado %d", l.nome, len(pagina.Items), per)
			}
			for j, item := range pagina.Items[:5] {
				if item.ID == "" {
					t.Fatal(l.nome + ": sem id")
				}
				if i == 0 {
					ids = append(ids, item.ID)
				} else if ids[j] != item.ID {
					t.Errorf("%s: mudou linha %d", l.nome, j)
				}
			}
		}
		if n[0] != n[1] {
			t.Errorf("%s: %d consultas com 5 linhas e %d com 100 (N+1?)", l.nome, n[0], n[1])
		}
		if n[1] > l.teto {
			t.Errorf("%s: %d consultas, teto %d", l.nome, n[1], l.teto)
		}
		t.Logf("%s: %d consultas", l.nome, n[1])
	}
}

func casosVolume(t *testing.T, cli, itm string) []casoPerf {
	hoje := relogioFixo(t)
	d30, d365 := hoje.AddDate(0, 0, -30).Format("2006-01-02"), hoje.AddDate(0, 0, -365).Format("2006-01-02")
	ate := hoje.Format("2006-01-02")
	mes0, mes12 := hoje.AddDate(0, 0, 1-hoje.Day()).AddDate(0, -11, 0).Format("2006-01"), hoje.Format("2006-01")
	rel := func(id string) string {
		return "/v1/relatorios/" + id + "?de=" + d365 + "&ate=" + ate + "&per_page=50"
	}
	widgets := []any{widget("fat", "kpi_faturamento"), widget("cli", "clientes_top"), widget("prod", "produtos_top")}
	return []casoPerf{
		{"vendas: lista", "GET", "/v1/vendas?per_page=50", nil},
		{"vendas: período 30 dias", "GET", "/v1/vendas?de=" + d30 + "&ate=" + ate, nil},
		{"vendas: período 1 ano", "GET", "/v1/vendas?de=" + d365 + "&ate=" + ate, nil},
		{"vendas: busca por cliente", "GET", "/v1/vendas?q=cliente+perf+123", nil},
		{"vendas: por cliente", "GET", "/v1/vendas?cliente_id=" + cli, nil},
		{"vendas: por item", "GET", "/v1/vendas?item_id=" + itm, nil},
		{"vendas: página 300", "GET", "/v1/vendas?page=300&per_page=50", nil},
		{"orçamentos: lista", "GET", "/v1/orcamentos?per_page=50", nil},
		{"orçamentos: período 30 dias", "GET", "/v1/orcamentos?de=" + d30 + "&ate=" + ate, nil},
		{"orçamentos: por item", "GET", "/v1/orcamentos?item_id=" + itm, nil},
		{"lançamentos: a receber", "GET", "/v1/financeiro/contas-a-receber?per_page=50", nil},
		{"lançamentos: a receber, período", "GET", "/v1/financeiro/contas-a-receber?de=" + d30 + "&ate=" + ate, nil},
		{"lançamentos: a receber, por pessoa", "GET", "/v1/financeiro/contas-a-receber?pessoa_id=" + cli, nil},
		{"lançamentos: a receber, busca", "GET", "/v1/financeiro/contas-a-receber?q=perf+99", nil},
		{"lançamentos: a pagar", "GET", "/v1/financeiro/contas-a-pagar?per_page=50", nil},
		{"financeiro: resumo do período", "GET", "/v1/financeiro/resumo?de=" + d30 + "&ate=" + ate, nil},
		{"financeiro: DRE (12 meses)", "GET", "/v1/financeiro/dre?de=" + mes0 + "&ate=" + mes12, nil},
		{"financeiro: fluxo de caixa", "GET", "/v1/financeiro/fluxo-de-caixa?de=" + d30 + "&ate=" + ate, nil},
		{"financeiro: contas bancárias", "GET", "/v1/financeiro/contas-bancarias", nil},
		{"itens: produtos", "GET", "/v1/produtos?per_page=50", nil},
		{"itens: produtos, busca", "GET", "/v1/produtos?q=perf+123", nil},
		{"itens: produtos, resumo", "GET", "/v1/produtos/resumo", nil},
		{"relatório: extrato", "GET", rel("extrato"), nil},
		{"relatório: contas a receber", "GET", rel("contas-a-receber"), nil},
		{"relatório: contas a pagar", "GET", rel("contas-a-pagar"), nil},
		{"relatório: vendas", "GET", rel("vendas"), nil},
		{"relatório: curva ABC de produtos", "GET", "/v1/relatorios/curva-abc-produtos?de=" + d30 + "&ate=" + ate, nil},
		{"relatório: curva ABC de clientes", "GET", "/v1/relatorios/curva-abc-clientes?de=" + d30 + "&ate=" + ate, nil},
		{"relatório: estoque por loja", "GET", "/v1/relatorios/estoque?per_page=50", nil},
		{"painel: faturamento, clientes e produtos", "POST", "/v1/painel/dados", map[string]any{"de": d30, "ate": ate, "widgets": widgets}},
	}
}

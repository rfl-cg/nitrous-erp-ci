package app_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/sincronia"
)

// Revisão independente do Modo vendedor: a função do cursor não pode ser sequestrada, o cache não recebe custo, o saldo não trava o
// item entre lojas e o delta de clientes segue o mesmo protocolo do catálogo.

// C1: o nitrous_app não consegue fazer app_xact_mais_antiga() (SECURITY DEFINER) ler uma view temporária no lugar do pg_stat_activity.
func TestSincroniaFuncaoDoCursorNaoESequestravel(t *testing.T) {
	h := setup(t)
	ctx := context.Background()

	// dono: um papel sem login, sem superusuário, só com pg_read_all_stats
	var dono string
	var super, login, le bool
	if err := h.db.Sys.QueryRow(ctx, `SELECT r.rolname, r.rolsuper, r.rolcanlogin, pg_has_role(r.rolname, 'pg_read_all_stats', 'member')
		FROM pg_proc p JOIN pg_roles r ON r.oid = p.proowner WHERE p.proname = 'app_xact_mais_antiga'`).Scan(&dono, &super, &login, &le); err != nil {
		t.Fatal(err)
	}
	if dono != "nitrous_stats" || super || login || !le {
		t.Fatalf("dono da função: %s (superusuário %v, login %v, pg_read_all_stats %v)", dono, super, login, le)
	}
	var cfg []string
	if err := h.db.Sys.QueryRow(ctx, `SELECT proconfig FROM pg_proc WHERE proname = 'app_xact_mais_antiga'`).Scan(&cfg); err != nil || len(cfg) != 1 || cfg[0] != "search_path=pg_catalog, pg_temp" {
		t.Fatalf("search_path da função: %v (%v)", cfg, err)
	}

	// o ataque: a sessão do app cria uma view temporária com o nome da view do sistema e chama a função
	conn, err := h.api.App.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `CREATE TEMP VIEW pg_stat_activity AS SELECT current_database()::name AS datname, 'client backend'::text AS backend_type,
		'1999-01-01 00:00:00+00'::timestamptz AS xact_start, 0 AS pid`); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = conn.Exec(ctx, `DROP VIEW IF EXISTS pg_temp.pg_stat_activity`) }()
	var visto *time.Time
	if err := conn.QueryRow(ctx, `SELECT app_xact_mais_antiga()`).Scan(&visto); err != nil {
		t.Fatal(err)
	}
	if visto != nil && visto.Year() == 1999 {
		t.Fatalf("a função leu a view temporária do atacante: %v", visto)
	}
	// e a função continua enxergando as transações de outras sessões
	tx, err := h.api.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := conn.QueryRow(ctx, `SELECT app_xact_mais_antiga()`).Scan(&visto); err != nil || visto == nil || time.Since(*visto) > time.Minute {
		t.Fatalf("a função não enxerga a transação aberta de outra sessão: %v (%v)", visto, err)
	}
	// ninguém além do app executa
	var publico bool
	if err := h.db.Sys.QueryRow(ctx, `SELECT has_function_privilege('public', 'app_xact_mais_antiga()', 'EXECUTE')`).Scan(&publico); err != nil || publico {
		t.Fatalf("PUBLIC executa a função: %v (%v)", publico, err)
	}
}

// C1: se o dono da função não tem pg_read_all_stats, o servidor percebe (a leitura devolveria NULL = «ninguém com transação aberta») e
// o cursor usa a folga grande em vez de uma sem folga.
func TestSincroniaPercebeFuncaoCega(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	if ok, err := sincronia.ConferirLeitura(ctx, h.api, "app_xact_mais_antiga"); err != nil || !ok {
		t.Fatalf("a função de verdade enxerga as outras sessões: %v (%v)", ok, err)
	}
	for _, sql := range []string{
		`DROP FUNCTION IF EXISTS app_xact_cega()`,
		`CREATE FUNCTION app_xact_cega() RETURNS timestamptz LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS
			$$ SELECT pg_catalog.min(a.xact_start) FROM pg_catalog.pg_stat_activity a WHERE a.datname = pg_catalog.current_database() AND a.pid <> pg_catalog.pg_backend_pid() $$`,
		`ALTER FUNCTION app_xact_cega() OWNER TO nitrous_app`,
		`GRANT EXECUTE ON FUNCTION app_xact_cega() TO nitrous_app`,
	} {
		if _, err := h.db.Sys.Exec(ctx, sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	defer func() { _, _ = h.db.Sys.Exec(ctx, `DROP FUNCTION IF EXISTS app_xact_cega()`) }()
	if ok, err := sincronia.ConferirLeitura(ctx, h.api, "app_xact_cega"); err != nil || ok {
		t.Fatalf("uma função cujo dono não lê as outras sessões devia ser percebida como cega: %v (%v)", ok, err)
	}
	if _, err := sincronia.ConferirLeitura(ctx, h.api, "x; DROP TABLE itens"); err == nil {
		t.Fatal("nome de função com SQL devia ser recusado")
	}
}

// A1: o cache do aparelho nunca recebe custo, nem de quem tem relatorios.custos.ver; a listagem normal segue como era.
func TestCampoSincronizacaoNaoTrazCusto(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Sem Custo Offline")
	r := k.gerente.do("GET", "/v1/campo/catalogo?per_page=500", nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), `"custo"`) {
		t.Fatalf("a listagem normal do gerente devia trazer custo: %s", r.Body)
	}
	for _, c := range []*client{k.gerente, k.dono} {
		for _, q := range []string{"?sincronizar=true&per_page=500", "?sincronizar=true&desde=" + url.QueryEscape("2000-01-01T00:00:00Z")} {
			r = c.do("GET", "/v1/campo/catalogo"+q, nil)
			expect(t, r, 200)
			if len(r.M()["items"].([]any)) == 0 || strings.Contains(string(r.Body), `"custo"`) {
				t.Fatalf("a sincronização não pode levar custo: %s", r.Body)
			}
		}
	}
}

// M2: o saldo e o preço não atualizam `itens`: duas lojas vendendo o mesmo item não disputam a linha dele, e o delta enxerga a mudança
// pela própria linha do saldo (só da loja pedida).
func TestCampoSaldoNaoTocaOItemEntreLojas(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Saldo Sem Trava")
	ctx := context.Background()
	var tenant string
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id::text FROM lojas WHERE id = $1`, k.loja).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO item_lojas (tenant_id, item_id, loja_id, atual) VALUES ($1, $2, $3, 9)`, tenant, k.zerado, k.filial); err != nil {
		t.Fatal(err)
	}
	var antes time.Time
	if err := h.db.Sys.QueryRow(ctx, `SELECT catalogo_atualizado_em FROM itens WHERE id = $1`, k.zerado).Scan(&antes); err != nil {
		t.Fatal(err)
	}
	// duas vendas abertas ao mesmo tempo, uma em cada loja: a segunda não pode esperar a primeira
	baixa := func(loja string) pgx.Tx {
		t.Helper()
		tx, err := h.db.Sys.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '1500ms'`); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE item_lojas SET atual = atual - 1 WHERE item_id = $1 AND loja_id = $2`, k.zerado, loja); err != nil {
			t.Fatalf("a baixa em outra loja ficou esperando (trava de linha entre lojas): %v", err)
		}
		return tx
	}
	marca := time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano)
	a, b := baixa(k.x.b.loja), baixa(k.filial)
	if err := a.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var depois time.Time
	if err := h.db.Sys.QueryRow(ctx, `SELECT catalogo_atualizado_em FROM itens WHERE id = $1`, k.zerado).Scan(&depois); err != nil {
		t.Fatal(err)
	}
	if !depois.Equal(antes) {
		t.Fatalf("a baixa de saldo atualizou a linha do item (%v -> %v)", antes, depois)
	}
	var triggers int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM pg_trigger WHERE tgrelid IN ('item_lojas'::regclass, 'item_precos'::regclass) AND NOT tgisinternal AND tgname LIKE '%catalogo_%' AND tgname NOT LIKE '%_del'`).Scan(&triggers); err != nil || triggers != 0 {
		t.Fatalf("sobraram triggers de saldo/preço que atualizam o item: %d (%v)", triggers, err)
	}
	// o delta enxerga pela linha do saldo, e só na loja pedida
	time.Sleep(20 * time.Millisecond)
	ids := func(loja string) []string {
		r := k.dono.do("GET", "/v1/campo/catalogo?per_page=500&loja_id="+loja+"&desde="+url.QueryEscape(marca), nil)
		expect(t, r, 200)
		return idsItensCampo(r)
	}
	if !contemID(ids(k.x.b.loja), k.zerado) || !contemID(ids(k.filial), k.zerado) {
		t.Fatal("o delta não viu a baixa de saldo")
	}
	marca = time.Now().UTC().Add(-time.Millisecond).Format(time.RFC3339Nano)
	time.Sleep(30 * time.Millisecond)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE item_lojas SET atual = atual - 1 WHERE item_id = $1 AND loja_id = $2`, k.zerado, k.filial); err != nil {
		t.Fatal(err)
	}
	if contemID(ids(k.x.b.loja), k.zerado) {
		t.Fatal("o saldo de outra loja não devia marcar o item na loja pedida")
	}
	if !contemID(ids(k.filial), k.zerado) {
		t.Fatal("o saldo da loja pedida devia marcar o item")
	}
	// preço novo: também pelo `updated_at` da linha de preço
	marca = time.Now().UTC().Add(-time.Millisecond).Format(time.RFC3339Nano)
	time.Sleep(30 * time.Millisecond)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE item_precos SET valor = valor + 1 WHERE item_id = $1`, k.x.arroz); err != nil {
		t.Fatal(err)
	}
	if !contemID(ids(k.x.b.loja), k.x.arroz) {
		t.Fatal("o delta não viu a mudança de preço")
	}
}

// M3: o delta de clientes segue o protocolo do catálogo (corte `ate`, cursor `apos`, removidos só na primeira página), e UPDATE sem
// mudança de valor não marca o cliente.
func TestClientesCampoSincronizaPorCursor(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Clientes Cursor")
	ctx := context.Background()
	var ids []string
	for _, n := range []string{"Ana", "Bia", "Cris", "Dora", "Eva"} {
		r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": n + " Cursor"})
		expect(t, r, 201)
		ids = append(ids, r.M()["id"].(string))
	}
	r := c.do("GET", "/v1/campo/clientes?per_page=2", nil)
	expect(t, r, 200)
	ate, cursor, sinc := r.M()["ate"].(string), r.M()["proximo"].(string), r.M()["sincronizado_em"].(string)
	if ate == "" || cursor == "" || len(idsCampo(r, "items")) != 2 || r.M()["total"].(float64) != 5 {
		t.Fatalf("primeira página: %s", r.Body)
	}
	vistos := idsCampo(r, "items")
	// no meio da rodada: um cliente já entregue e um ainda não entregue mudam (passam do corte)
	time.Sleep(20 * time.Millisecond)
	entregue, pendente := vistos[0], ""
	for _, id := range ids {
		if !contemNome(vistos, id) {
			pendente = id
			break
		}
	}
	for _, id := range []string{entregue, pendente} {
		if _, err := h.db.Sys.Exec(ctx, `UPDATE pessoas SET nome = 'Renomeado ' || nome WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
	}
	for cursor != "" {
		r = c.do("GET", "/v1/campo/clientes?per_page=2&ate="+url.QueryEscape(ate)+"&apos="+url.QueryEscape(cursor), nil)
		expect(t, r, 200)
		if r.M()["total"].(float64) != 0 || len(idsCampo(r, "removidos")) != 0 {
			t.Fatalf("total e removidos só na primeira página: %s", r.Body)
		}
		vistos = append(vistos, idsCampo(r, "items")...)
		cursor, _ = r.M()["proximo"].(string)
	}
	for _, id := range ids {
		if id != pendente && !contemNome(vistos, id) {
			t.Fatalf("o cliente %s sumiu da sincronização (%d de %d)", id, len(vistos), len(ids))
		}
	}
	if contemNome(vistos, pendente) {
		t.Fatal("o cliente que mudou depois do corte não devia vir nesta rodada")
	}
	// o delta seguinte pega os dois
	d := c.do("GET", "/v1/campo/clientes?desde="+url.QueryEscape(sinc), nil)
	expect(t, d, 200)
	if v := idsCampo(d, "items"); !contemNome(v, entregue) || !contemNome(v, pendente) {
		t.Fatalf("delta: %v", v)
	}
	// o sincronizado_em respeita a transação aberta mais antiga
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var inicio time.Time
	if err := tx.QueryRow(ctx, `SELECT now()`).Scan(&inicio); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1200 * time.Millisecond) // espera:ok a idade da transação aberta é tempo real: o cursor tem de ficar mais de 1 s antes de agora para a janela de 9 a 11 s distinguir
	r = c.do("GET", "/v1/campo/clientes?per_page=1", nil)
	_ = tx.Rollback(ctx)
	preso, _ := time.Parse(time.RFC3339Nano, r.M()["sincronizado_em"].(string))
	if preso.After(inicio.Add(-9*time.Second)) || preso.Before(inicio.Add(-11*time.Second)) {
		t.Fatalf("o cursor dos clientes devia ficar 10 s antes da transação aberta (%v): %v", inicio, preso)
	}
	// parâmetros do cursor inválidos
	expect(t, c.do("GET", "/v1/campo/clientes?apos=lixo&ate="+url.QueryEscape(ate), nil), 422)
	// UPDATE que não muda nada não marca o cliente (trigger com WHEN)
	marca := time.Now().UTC().Format(time.RFC3339Nano)
	time.Sleep(30 * time.Millisecond)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pessoas SET nome = nome WHERE id = $1`, ids[0]); err != nil {
		t.Fatal(err)
	}
	if n := len(idsCampo(c.do("GET", "/v1/campo/clientes?desde="+url.QueryEscape(marca), nil), "items")); n != 0 {
		t.Fatalf("UPDATE sem mudança marcou %d cliente(s)", n)
	}
}

// Lows: o isolamento de campo_perfis_percentuais vale também para o dono da tabela (FORCE ROW LEVEL SECURITY).
func TestCampoPerfisPercentuaisForcaRLS(t *testing.T) {
	h := setup(t)
	var forca bool
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT relforcerowsecurity FROM pg_class WHERE relname = 'campo_perfis_percentuais'`).Scan(&forca); err != nil || !forca {
		t.Fatalf("FORCE ROW LEVEL SECURITY: %v (%v)", forca, err)
	}
}

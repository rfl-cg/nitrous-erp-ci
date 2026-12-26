package app_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// Sonda do revisor (motor-63): tempos com base grande e o pool da aplicação com 4 conexões (o padrão do pgx numa VPS pequena).
func TestRev63Perf2(t *testing.T) {
	h := setupPool(t, 4, nil)
	ctx := context.Background()
	c, _ := h.empresa("Rev Perf")
	x := montarVendas(t, c)
	b := x.b
	fin := montarFin(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Molde", nil))
	expect(t, r, 201)
	item := r.M()["id"].(string)
	rv := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, rv, 201)
	venda := rv.M()["id"].(string)
	lanc := novoLanc(t, c, "receber", fin.receber(map[string]any{"descricao": "Molde de conta", "pessoa_id": x.cliente}))

	carga := func(nome, sql string, args ...any) {
		t.Helper()
		de := time.Now()
		tx, err := h.db.Sys.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SET LOCAL statement_timeout = 0`); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Logf("REV carga %s FALHOU: %v", nome, err)
			return
		}
		if err := tx.Commit(ctx); err != nil {
			t.Logf("REV carga %s commit: %v", nome, err)
			return
		}
		t.Logf("REV carga %s em %v", nome, time.Since(de).Round(time.Millisecond))
	}
	const nomes = `WITH l AS (SELECT ARRAY['Maria','Joao','Jose','Ana','Carlos','Paulo','Pedro','Lucas','Marcos','Luiz','Rafael','Felipe','Bruno','Thiago','Juliana','Fernanda','Patricia','Aline','Camila','Amanda'] a,
		ARRAY['Silva','Santos','Oliveira','Souza','Rodrigues','Ferreira','Alves','Pereira','Lima','Gomes','Costa','Ribeiro','Martins','Carvalho','Almeida','Lopes','Soares','Vieira','Barbosa','Rocha','Dias','Moreira','Nunes'] b),
		g AS (SELECT n, a[1+n%20]||' '||b[1+(n/20)%23]||' '||b[1+(n/460)%23]||' '||n nome FROM generate_series(1,$2) n, l) `
	carga("clientes", nomes+`INSERT INTO pessoas SELECT (jsonb_populate_record(p, jsonb_build_object('id', gen_random_uuid(), 'codigo', 100000+g.n, 'documento', NULL, 'nome', g.nome, 'busca', app_norm(g.nome)||' '||(100000+g.n)))).* FROM pessoas p, g WHERE p.id = $1`, x.cliente, 50000)
	carga("itens", nomes+`INSERT INTO itens SELECT (jsonb_populate_record(i, jsonb_build_object('id', gen_random_uuid(), 'codigo', 'M'||g.n, 'codigo_barras', NULL, 'nome', 'Produto '||g.nome, 'busca', 'produto '||app_norm(g.nome)||' m'||g.n))).* FROM itens i, g WHERE i.id = $1`, item, 50000)
	carga("lancamentos", `INSERT INTO lancamentos SELECT (jsonb_populate_record(l, jsonb_build_object('id', gen_random_uuid(), 'numero', 100000+n, 'descricao', 'Parcela '||n||' do contrato'))).* FROM lancamentos l, generate_series(1,100000) n WHERE l.id = $1`, lanc)
	carga("pedidos", `INSERT INTO pedidos SELECT (jsonb_populate_record(p, jsonb_build_object('id', gen_random_uuid(), 'numero_venda', 100000+n, 'numero_orcamento', NULL, 'token', md5(n::text), 'busca', 'mercado serra '||n))).* FROM pedidos p, generate_series(1,40000) n WHERE p.id = $1`, venda)
	if _, err := h.db.Sys.Exec(ctx, `ANALYZE`); err != nil {
		t.Fatal(err)
	}

	um := func(rota string) (int, string, time.Duration) {
		req, _ := http.NewRequest("GET", h.srv.URL+rota, nil)
		req.Header.Set("Authorization", "Bearer "+c.token)
		de := time.Now()
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, err.Error(), time.Since(de)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body), time.Since(de)
	}
	mede := func(rota string) {
		s, _, d := um(rota)
		t.Logf("REV2 %s: %d %v", rota, s, d.Round(time.Millisecond))
	}
	for _, rota := range []string{"/v1/clientes?q=maria&per_page=5", "/v1/produtos?q=maria&per_page=5", "/v1/vendas?q=maria&per_page=20", "/v1/financeiro/contas-a-receber?q=maria&per_page=20", "/v1/financeiro/contas-a-receber?numero=123456&per_page=20"} {
		mede(rota)
		mede(rota)
	}
	for _, q := range []string{"maria", "zzzz", "ma"} {
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, body, d := um("/v1/busca-global?q=" + q)
			if i := strings.Index(body, `"incompletos"`); i >= 0 {
				body = body[i:]
			}
			t.Logf("REV2 uma busca geral q=%s: %d %v %s", q, s, d.Round(time.Millisecond), body)
		}()
		var piores []string
		for _, espera := range []time.Duration{150, 500, 900} {
			time.Sleep(espera * time.Millisecond) //x:ok sonda do revisor
			_, _, d := um("/v1/lojas")
			piores = append(piores, d.Round(time.Millisecond).String())
		}
		t.Logf("REV2 GET /v1/lojas durante UMA busca geral q=%s: %v (sozinho leva 1 ms)", q, piores)
		wg.Wait()
	}
}

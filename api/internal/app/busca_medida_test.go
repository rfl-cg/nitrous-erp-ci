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

	"nitrous/api/internal/platform/busca"
)

// Medição do som parecido com 50 mil itens (motor-63): ruído (quantos registros cada condição acha) e tempo. Só roda quando pedida
// pelo nome (-run TestMedeBuscaSom); os números vão para docs/notas-pacote/motor-63.md.
func TestMedeBuscaSom(t *testing.T) {
	if f := flag.Lookup("test.run"); f == nil || !strings.Contains(f.Value.String(), "TestMedeBuscaSom") {
		t.Skip("medição sob pedido: -run TestMedeBuscaSom")
	}
	const itens = 50000
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Medida Busca")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Molde", nil))
	expect(t, r, 201)
	tenant := tenantDe(t, h, email)
	inicio := time.Now()
	semearItensBusca(t, h, r.M()["id"].(string), itens)
	t.Logf("carga de %d itens (com o gatilho do som): %v", itens, time.Since(inicio).Round(time.Millisecond))
	if _, err := h.db.Sys.Exec(ctx, `ANALYZE itens, itens_som`); err != nil {
		t.Fatal(err)
	}
	inicio = time.Now() // o custo da carga inicial da migration 2330: calcular a forma falada de cada nome
	var letras int
	if err := h.db.Sys.QueryRow(ctx, `SELECT sum(length(app_som(concat_ws(' ', nome, busca)))) FROM itens WHERE tenant_id = $1`, tenant).Scan(&letras); err != nil {
		t.Fatal(err)
	}
	t.Logf("MEDIDA carga inicial: app_som de %d itens em %v", itens, time.Since(inicio).Round(time.Millisecond))

	// custo de gravar: a mesma atualização de 5 mil linhas numa coluna sem o gatilho do som e numa com ele
	for _, coluna := range []string{"ativo", "nome"} {
		de := time.Now()
		if _, err := h.db.Sys.Exec(ctx, `UPDATE itens SET `+coluna+` = `+coluna+` WHERE id IN (SELECT id FROM itens WHERE tenant_id = $1 ORDER BY id LIMIT 5000)`, tenant); err != nil {
			t.Fatal(err)
		}
		t.Logf("MEDIDA gravação de 5000 linhas em %s: %v", coluna, time.Since(de).Round(time.Millisecond))
	}

	medir := func(cond string, args []any) (n int, ms float64) {
		t.Helper()
		var tempos []float64
		for range 5 {
			txEmpresa(t, h, tenant, false, func(ctx context.Context, tx pgx.Tx) error {
				de := time.Now()
				err := tx.QueryRow(ctx, "SELECT count(*) FROM itens i WHERE i.deleted_at IS NULL AND "+cond, args...).Scan(&n)
				tempos = append(tempos, float64(time.Since(de).Microseconds())/1000)
				return err
			})
		}
		slices.Sort(tempos)
		return n, tempos[len(tempos)/2]
	}
	for _, q := range []string{"ipe", "hipe", "cocacola", "xampu", "assucar", "quibe", "serveja", "felipe", "queijo", "arroz tirolez", "cimento tigre azul", "zzzz"} {
		termos := busca.Termos(q)
		conta := func(fuzzy bool, outra busca.Outra) (int, float64) {
			cond, args := busca.TodasCom("i.busca", termos, fuzzy, false, outra, nil)
			return medir(cond, args)
		}
		antes, msAntes := conta(false, nil)
		fuzzy := busca.Tolera(termos) && busca.Poucos(antes)
		antesT, msAntesT := conta(fuzzy, nil)
		depois, msDepois := conta(fuzzy, busca.SomDoItem("i.id"))
		var msHTTP []float64
		for range 5 {
			de := time.Now()
			expect(t, c.do("GET", "/v1/produtos?q="+url.QueryEscape(q), nil), 200)
			msHTTP = append(msHTTP, float64(time.Since(de).Microseconds())/1000)
		}
		slices.Sort(msHTTP)
		t.Logf("MEDIDA q=%q texto=%d/%.0fms antes(tolerante=%v)=%d/%.0fms depois(som guardado)=%d/%.0fms lista HTTP=%.0fms",
			q, antes, msAntes, fuzzy, antesT, msAntesT, depois, msDepois, msHTTP[2])
	}
	for _, q := range []string{"ipe", "xampu", "arroz", "zzzz"} {
		de := time.Now()
		r := c.do("GET", "/v1/busca-global?q="+q, nil)
		expect(t, r, 200)
		t.Logf("MEDIDA busca geral q=%q: %v incompletos=%v", q, time.Since(de).Round(time.Millisecond), r.M()["incompletos"])
	}
}

// semearItensBusca clona o produto «molde» em n itens com nomes de 30 famílias (a base das medições de busca, motor-63). Roda como
// superusuário, numa transação só e sem o limite de tempo das requisições.
func semearItensBusca(t testing.TB, h *harness, molde string, n int) {
	t.Helper()
	ctx := context.Background()
	carga, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = carga.Rollback(ctx) }()
	if _, err := carga.Exec(ctx, `SET LOCAL statement_timeout = 0`); err != nil {
		t.Fatal(err)
	}
	if _, err := carga.Exec(ctx, `WITH l AS (SELECT
		ARRAY['Arroz','Feijão','Açúcar','Shampoo','Refrigerante Coca-Cola','Biscoito','Macarrão','Sabão','Chocolate','Queijo','Cerveja','Iogurte','Farinha','Leite','Café','Óleo','Vinagre','Detergente','Amaciante Ypê','Pipeta','Chave','Cabo','Parafuso','Lâmpada','Tinta','Cimento','Areia','Tubo','Luva','Kibe'] a,
		ARRAY['Integral','Light','Premium','Tradicional','Azul','Verde','Grande','Pequeno','Especial','Econômico','Extra'] q,
		ARRAY['Ipiranga','Walita','Tirolez','Itambé','Nestlé','Kibon','Phebo','Bombril','Suvinil','Tigre','Serra','Phelipe','Yoki'] m),
		g AS (SELECT n, a[1 + n % 30] || ' ' || q[1 + (n / 30) % 11] || ' ' || m[1 + (n / 7) % 13] || ' ' || (50 + n % 950) || 'g' nome FROM generate_series(1, $2) n, l)
		INSERT INTO itens SELECT (jsonb_populate_record(i, jsonb_build_object('id', gen_random_uuid(), 'codigo', 'M' || g.n, 'codigo_barras', NULL,
			'nome', g.nome, 'busca', app_norm(g.nome) || ' m' || g.n))).* FROM itens i, g WHERE i.id = $1`, molde, n); err != nil {
		t.Fatal(err)
	}
	if err := carga.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

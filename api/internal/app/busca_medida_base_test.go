package app_test

import (
	"context"
	"flag"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// Linha de base do motor-63 (não vai para o lote): a mesma carga e os mesmos pedidos HTTP, no código antes da mudança.
func TestMedeBuscaBase(t *testing.T) {
	if f := flag.Lookup("test.run"); f == nil || !strings.Contains(f.Value.String(), "TestMedeBuscaBase") {
		t.Skip("medição sob pedido")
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
	carga, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = carga.Rollback(ctx) }()
	if _, err := carga.Exec(ctx, `SET LOCAL statement_timeout = 0`); err != nil { // a carga passa do limite das requisições
		t.Fatal(err)
	}
	if _, err := carga.Exec(ctx, `WITH l AS (SELECT
		ARRAY['Arroz','Feijão','Açúcar','Shampoo','Refrigerante Coca-Cola','Biscoito','Macarrão','Sabão','Chocolate','Queijo','Cerveja','Iogurte','Farinha','Leite','Café','Óleo','Vinagre','Detergente','Amaciante Ypê','Pipeta','Chave','Cabo','Parafuso','Lâmpada','Tinta','Cimento','Areia','Tubo','Luva','Kibe'] a,
		ARRAY['Integral','Light','Premium','Tradicional','Azul','Verde','Grande','Pequeno','Especial','Econômico','Extra'] q,
		ARRAY['Ipiranga','Walita','Tirolez','Itambé','Nestlé','Kibon','Phebo','Bombril','Suvinil','Tigre','Serra','Phelipe','Yoki'] m),
		g AS (SELECT n, a[1 + n % 30] || ' ' || q[1 + (n / 30) % 11] || ' ' || m[1 + (n / 7) % 13] || ' ' || (50 + n % 950) || 'g' nome FROM generate_series(1, $2) n, l)
		INSERT INTO itens SELECT (jsonb_populate_record(i, jsonb_build_object('id', gen_random_uuid(), 'codigo', 'M' || g.n, 'codigo_barras', NULL,
			'nome', g.nome, 'busca', app_norm(g.nome) || ' m' || g.n))).* FROM itens i, g WHERE i.id = $1`, r.M()["id"], itens); err != nil {
		t.Fatal(err)
	}
	if err := carga.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	t.Logf("carga de %d itens (sem o gatilho): %v", itens, time.Since(inicio).Round(time.Millisecond))
	if _, err := h.db.Sys.Exec(ctx, `ANALYZE itens`); err != nil {
		t.Fatal(err)
	}
	_ = tenant
	for _, q := range []string{"", "ipe", "hipe", "cocacola", "xampu", "assucar", "quibe", "serveja", "felipe", "queijo", "arroz tirolez", "cimento tigre azul", "zzzz"} {
		var msHTTP []float64
		total := any(nil)
		for range 5 {
			de := time.Now()
			r := c.do("GET", "/v1/produtos?q="+url.QueryEscape(q), nil)
			expect(t, r, 200)
			msHTTP = append(msHTTP, float64(time.Since(de).Microseconds())/1000)
			total = r.M()["total"]
		}
		slices.Sort(msHTTP)
		t.Logf("MEDIDA base q=%q lista HTTP=%.0fms achados=%v", q, msHTTP[2], total)
	}
}

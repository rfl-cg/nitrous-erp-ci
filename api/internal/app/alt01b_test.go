package app_test

import (
	"context"
	"testing"
)

// ALT-01b: o catálogo de campo leva os alternativos e as validades; lote vencido que o produto bloqueia conta como falta de saldo.
func TestAlternativosNoCatalogoDoCampo(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Alt Campo")
	bs := carregarBase(t, a)
	loja := bs.loja
	produto := func(nome, saldo string) string { return prodComSaldo(t, a, bs, nome, saldo) }
	lavanda, rosas, limao := produto("Sabao Lavanda", "5"), produto("Sabao Rosas", "20"), produto("Sabao Limao", "0")
	expect(t, a.do("POST", "/v1/produtos/"+lavanda+"/alternativos", map[string]any{"alternativo_id": rosas, "observacao": "mesma linha"}), 201)

	type item struct {
		ID           string `json:"id"`
		Alternativas []struct {
			ItemID     string `json:"item_id"`
			Observacao string `json:"observacao"`
		} `json:"alternativas"`
		Validades []struct {
			Validade string `json:"validade"`
			Saldo    string `json:"saldo"`
		} `json:"validades"`
	}
	catalogo := func(consulta string) (map[string]item, string) {
		t.Helper()
		r := a.do("GET", "/v1/campo/catalogo?per_page=50"+consulta, nil)
		expect(t, r, 200)
		var c struct {
			Items          []item `json:"items"`
			SincronizadoEm string `json:"sincronizado_em"`
		}
		r.JSON(&c)
		m := map[string]item{}
		for _, i := range c.Items {
			m[i.ID] = i
		}
		return m, c.SincronizadoEm
	}
	m, _ := catalogo("")
	if al := m[lavanda].Alternativas; len(al) != 1 || al[0].ItemID != rosas || al[0].Observacao != "mesma linha" || len(m[rosas].Alternativas) != 0 || len(m[limao].Validades) != 0 {
		t.Fatalf("catálogo: %+v / %+v", m[lavanda], m[rosas])
	}

	// o vínculo novo marca os itens para o delta
	var antes string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT catalogo_atualizado_em::text FROM itens WHERE id = $1`, lavanda).Scan(&antes); err != nil {
		t.Fatal(err)
	}
	expect(t, a.do("POST", "/v1/produtos/"+lavanda+"/alternativos", map[string]any{"alternativo_id": limao}), 201)
	var mudou bool
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT catalogo_atualizado_em > $2::timestamptz FROM itens WHERE id = $1`, lavanda, antes).Scan(&mudou); err != nil {
		t.Fatal(err)
	}
	if !mudou {
		t.Fatal("o vínculo novo não entrou no delta")
	}

	// lote vencido num produto que bloqueia: os 5 existem, mas não podem ser vendidos
	saldoVisto := ""
	falta := func() (bool, int) {
		t.Helper()
		r := a.do("GET", "/v1/produtos/"+lavanda+"/alternativas-com-saldo?quantidade=1", nil)
		expect(t, r, 200)
		var s struct {
			Saldo        string           `json:"saldo"`
			Falta        bool             `json:"falta"`
			Alternativas []map[string]any `json:"alternativas"`
		}
		r.JSON(&s)
		saldoVisto = s.Saldo
		return s.Falta, len(s.Alternativas)
	}
	if f, _ := falta(); f {
		t.Fatal("com saldo e sem lote não falta")
	}
	lote := func(item, validade, atual string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), `WITH i AS (UPDATE itens SET controla_lote = true, lote_vencido = 'bloquear' WHERE id = $1 RETURNING id, tenant_id),
			l AS (INSERT INTO item_lotes (id, tenant_id, item_id, codigo, validade) SELECT gen_random_uuid(), tenant_id, id, 'L1', $2::date FROM i RETURNING id, tenant_id)
			INSERT INTO item_lote_lojas (tenant_id, lote_id, loja_id, atual) SELECT tenant_id, id, $3, $4::numeric FROM l`, item, validade, loja, atual); err != nil {
			t.Fatal(err)
		}
	}
	lote(lavanda, "2020-01-01", "5")
	if f, n := falta(); !f || n != 1 {
		t.Fatalf("lote vencido deveria contar como falta: falta=%v alternativas=%d", f, n)
	}
	if saldoVisto != "0.000" {
		t.Fatalf("o saldo devolvido é o vendável: %s", saldoVisto)
	}
	// produto que só avisa vende o vencido; vencido em parte desconta só a parte
	politica := func(v string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE itens SET lote_vencido = $2 WHERE id = $1`, lavanda, v); err != nil {
			t.Fatal(err)
		}
	}
	politica("avisar")
	if f, _ := falta(); f || saldoVisto != "5.000" {
		t.Fatalf("«avisar» não bloqueia: falta=%v saldo=%s", f, saldoVisto)
	}
	politica("bloquear")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE item_lote_lojas SET atual = 3 WHERE lote_id IN (SELECT id FROM item_lotes WHERE item_id = $1)`, lavanda); err != nil {
		t.Fatal(err)
	}
	if f, _ := falta(); f || saldoVisto != "2.000" {
		t.Fatalf("vencido em parte: falta=%v saldo=%s", f, saldoVisto)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE item_lote_lojas SET atual = 5 WHERE lote_id IN (SELECT id FROM item_lotes WHERE item_id = $1)`, lavanda); err != nil {
		t.Fatal(err)
	}
	m, _ = catalogo("")
	if v := m[lavanda].Validades; len(v) != 1 || v[0].Validade != "2020-01-01" || v[0].Saldo != "5" {
		t.Fatalf("validades: %+v", v)
	}
	// o alternativo todo vencido sai da sugestão
	lote(rosas, "2020-01-01", "20")
	if f, n := falta(); !f || n != 0 {
		t.Fatalf("alternativo vencido não pode ser oferecido: falta=%v alternativas=%d", f, n)
	}

	// sem permissão de ver alternativos, o catálogo não os leva
	semVer, _ := usuarioNoGrupo(t, h, a, "So Pedidos", []string{"vendas.orcamentos.ver"})
	r := semVer.do("GET", "/v1/campo/catalogo?per_page=50", nil)
	expect(t, r, 200)
	var c struct {
		Items []item `json:"items"`
	}
	r.JSON(&c)
	for _, i := range c.Items {
		if len(i.Alternativas) != 0 {
			t.Fatalf("alternativos sem permissão: %+v", i)
		}
	}
}

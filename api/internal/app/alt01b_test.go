package app_test

import (
	"context"
	"net/url"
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

// CAMPO-01: o «Com estoque» e o vendedor restrito usam o saldo vendável. O produto sem saldo com alternativo com saldo continua na lista do
// vendedor, sem mostrar quantidade, e sai quando o alternativo acaba.
func TestCampoVendedorRestritoSaldoVendavel(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Vendavel")
	bs := k.x.b
	produto := func(nome, saldo string) string { return prodComSaldo(t, k.dono, bs, nome, saldo) }
	vencido, semPar, substituto := produto("Iogurte vencido", "5"), produto("Leite vencido", "4"), produto("Iogurte bom", "9")
	expect(t, k.dono.do("POST", "/v1/produtos/"+vencido+"/alternativos", map[string]any{"alternativo_id": substituto}), 201)
	loja := bs.loja
	for item, q := range map[string]string{vencido: "5", semPar: "4"} {
		if _, err := h.db.Sys.Exec(context.Background(), `WITH i AS (UPDATE itens SET controla_lote = true, lote_vencido = 'bloquear' WHERE id = $1 RETURNING id, tenant_id),
			l AS (INSERT INTO item_lotes (id, tenant_id, item_id, codigo, validade) SELECT gen_random_uuid(), tenant_id, id, 'L1', '2020-01-01' FROM i RETURNING id, tenant_id)
			INSERT INTO item_lote_lojas (tenant_id, lote_id, loja_id, atual) SELECT tenant_id, id, $2, $3::numeric FROM l`, item, loja, q); err != nil {
			t.Fatal(err)
		}
	}
	ver := func(c *client, consulta string) map[string]map[string]any {
		t.Helper()
		r := c.do("GET", "/v1/campo/catalogo?per_page=100"+consulta, nil)
		expect(t, r, 200)
		m := map[string]map[string]any{}
		for _, x := range r.M()["items"].([]any) {
			i := x.(map[string]any)
			m[i["id"].(string)] = i
		}
		return m
	}
	m := ver(k.vendedor, "")
	if m[semPar] != nil || m[substituto] == nil || m[vencido] == nil {
		t.Fatalf("o vendedor vê o substituto e o vencido com alternativo, não o vencido sem par: %v", m)
	}
	if m[vencido]["estoque"] != "0.000" || m[vencido]["validades"] != nil {
		t.Fatalf("sem quantidade do que não se vende: %v", m[vencido])
	}
	for _, c := range []*client{k.vendedor, k.dono} {
		if m := ver(c, "&com_estoque=true"); m[vencido] != nil || m[semPar] != nil || m[substituto] == nil {
			t.Fatalf("«Com estoque» não conta vencido: %v", m)
		}
	}
	if m := ver(k.vendedor, "&para_cliente=true"); m[vencido] != nil || m[semPar] != nil {
		t.Fatalf("para o cliente não entra o sem saldo: %v", m)
	}
	// o alternativo acaba: o delta tira o produto do aparelho do vendedor
	r := k.vendedor.do("GET", "/v1/campo/catalogo?per_page=100", nil)
	expect(t, r, 200)
	desde := r.M()["sincronizado_em"].(string)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE item_lojas SET atual = 0, updated_at = clock_timestamp() WHERE item_id = $1 AND loja_id = $2`, substituto, loja); err != nil {
		t.Fatal(err)
	}
	r = k.vendedor.do("GET", "/v1/campo/catalogo?sincronizar=true&desde="+url.QueryEscape(desde), nil)
	expect(t, r, 200)
	fora := map[any]bool{}
	for _, id := range r.M()["removidos"].([]any) {
		fora[id] = true
	}
	if !fora[vencido] || !fora[substituto] {
		t.Fatalf("removidos: %v", r.M()["removidos"])
	}
}

// CAMPO-03: o vendedor restrito também vê o produto sem saldo quando o vínculo foi gravado do outro lado («nos dois sentidos») ou é de uma
// variação dele; vínculo de um sentido só, apontando para o produto, não conta.
func TestCampoVendedorRestritoVinculoInversoEDeVariacao(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Vinculos")
	ctx := context.Background()
	produto := func(nome, saldo string) string { return prodComSaldo(t, k.dono, k.x.b, nome, saldo) }
	inverso, umSentido, comSaldo := produto("Cafe do outro lado", "0"), produto("Cafe de um sentido", "0"), produto("Cafe com saldo", "9")
	expect(t, k.dono.do("POST", "/v1/produtos/"+comSaldo+"/alternativos", map[string]any{"alternativo_id": inverso, "bidirecional": true}), 201)
	expect(t, k.dono.do("POST", "/v1/produtos/"+comSaldo+"/alternativos", map[string]any{"alternativo_id": umSentido}), 201)
	// as variações do sabonete ficam sem saldo
	if _, err := h.db.Sys.Exec(ctx, `UPDATE item_lojas SET atual = 0, updated_at = clock_timestamp() WHERE item_id IN (SELECT id FROM itens WHERE pai_id IS NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	var sabonete, coco string
	if err := h.db.Sys.QueryRow(ctx, `SELECT pai_id::text, id::text FROM itens WHERE variacao = 'Coco' AND pai_id IS NOT NULL`).Scan(&sabonete, &coco); err != nil {
		t.Fatal(err)
	}
	ve := func() map[string]bool {
		t.Helper()
		r := k.vendedor.do("GET", "/v1/campo/catalogo?per_page=100", nil)
		expect(t, r, 200)
		m := map[string]bool{}
		for _, x := range r.M()["items"].([]any) {
			m[x.(map[string]any)["id"].(string)] = true
		}
		return m
	}
	if m := ve(); !m[inverso] || m[umSentido] || m[sabonete] || !m[comSaldo] {
		t.Fatalf("antes do alternativo da variação: inverso=%v umSentido=%v sabonete=%v", m[inverso], m[umSentido], m[sabonete])
	}
	expect(t, k.dono.do("POST", "/v1/produtos/"+coco+"/alternativos", map[string]any{"alternativo_id": comSaldo}), 201)
	if !ve()[sabonete] {
		t.Fatal("o produto cuja variação tem alternativo com saldo deve continuar na lista do vendedor")
	}
}

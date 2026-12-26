package app_test

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"testing"
	"time"
)

// CAMPO-05: o delta do vendedor restrito é exatamente o recorte do catálogo inteiro pelo que mudou: nenhum produto perdido nem a
// mais, com o mesmo conteúdo. Cobre os três caminhos de mudança (item, saldo, preço), o alternativo do outro lado e a variação.
func TestSobras53DeltaRestritoEquivaleAoInteiro(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Delta")
	ctx := context.Background()
	sql := func(q string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	produto := func(nome, saldo string) string { return prodComSaldo(t, k.dono, k.x.b, nome, saldo) }
	base, inverso := produto("Base com saldo", "9"), produto("Sem saldo, alternativo do outro lado", "0")
	preco, sai, parado := produto("Muda de preco", "4"), produto("Vai ser inativado", "4"), produto("Nao muda", "4")
	zera, volta := produto("Vai zerar", "4"), produto("Volta a ter saldo", "0")
	expect(t, k.dono.do("POST", "/v1/produtos/"+base+"/alternativos", map[string]any{"alternativo_id": inverso, "bidirecional": true}), 201)

	catalogo := func(q string) (itens map[string]string, removidos []string) {
		t.Helper()
		r := k.vendedor.do("GET", "/v1/campo/catalogo?sincronizar=true&per_page=500"+q, nil)
		expect(t, r, 200)
		var out struct {
			Items     []map[string]any `json:"items"`
			Removidos []string         `json:"removidos"`
			Proximo   string           `json:"proximo"`
		}
		r.JSON(&out)
		if out.Proximo != "" {
			t.Fatal("o cenário cabe numa página")
		}
		itens = map[string]string{}
		for _, x := range out.Items {
			b, _ := json.Marshal(x)
			itens[x["id"].(string)] = string(b)
		}
		return itens, out.Removidos
	}
	antes, _ := catalogo("")
	if antes[inverso] == "" || antes[zera] == "" || antes[volta] != "" {
		t.Fatalf("cenário: %d itens", len(antes))
	}
	var desde time.Time
	if err := h.db.Sys.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&desde); err != nil {
		t.Fatal(err)
	}
	saldo := `UPDATE item_lojas SET atual = $2, updated_at = clock_timestamp() WHERE item_id = $1`
	sql(saldo, base, 0) // o alternativo perde o saldo: some a base e o produto que só aparecia por causa dela
	sql(saldo, zera, 0)
	sql(saldo, volta, 7)
	sql(`UPDATE item_precos SET updated_at = clock_timestamp() WHERE item_id = $1`, preco)
	sql(`UPDATE itens SET ativo = false, updated_at = now() WHERE id = $1`, sai)
	sql(`UPDATE item_lojas SET updated_at = clock_timestamp() WHERE item_id IN (SELECT id FROM itens WHERE variacao = 'Coco' AND pai_id IS NOT NULL)`)

	inteiro, _ := catalogo("")
	delta, removidos := catalogo("&desde=" + url.QueryEscape(desde.UTC().Format(time.RFC3339Nano)))
	recorte := map[string]string{}
	for id, corpo := range inteiro {
		var x struct {
			AtualizadoEm time.Time `json:"atualizado_em"`
		}
		if err := json.Unmarshal([]byte(corpo), &x); err != nil {
			t.Fatal(err)
		}
		if x.AtualizadoEm.After(desde) {
			recorte[id] = corpo
		}
	}
	for id, corpo := range recorte {
		if delta[id] != corpo {
			t.Errorf("perdido ou diferente no delta: %s\n inteiro %s\n delta %s", id, corpo, delta[id])
		}
	}
	for id := range delta {
		if recorte[id] == "" {
			t.Errorf("a mais no delta: %s %s", id, delta[id])
		}
	}
	if recorte[preco] == "" || recorte[volta] == "" || delta[parado] != "" {
		t.Errorf("o cenário não exercitou preço, volta e item parado: %v %v %v", recorte[preco] != "", recorte[volta] != "", delta[parado] != "")
	}
	for _, id := range []string{base, inverso, zera, sai} {
		if !slices.Contains(removidos, id) {
			t.Errorf("deveria sair do aparelho: %s (%v)", id, removidos)
		}
	}
	for _, id := range removidos {
		if inteiro[id] != "" {
			t.Errorf("removido mas ainda no catálogo: %s", id)
		}
	}
}

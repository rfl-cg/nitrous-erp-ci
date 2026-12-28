package app_test

import (
	"context"
	"slices"
	"testing"

	"nitrous/api/internal/platform/br"
)

// Lista do celular (CEL-04): ordem de agenda, índice por letra, última compra e saldo vencido, com permissão, lojas e isolamento.
func TestClientesAgendaLetrasECompras(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Agenda de clientes")
	v := montarVendas(t, x.admin)

	ids := map[string]string{}
	for _, nome := range []string{"Zilda Prado", "ana paula", "123 Comércio", "Bruno Sá", "Álvaro Lima"} {
		ids[nome] = novoCliente(t, x.admin, nome, nil)
	}

	nomes := func(c *client, query string) []string {
		t.Helper()
		r := c.do("GET", "/v1/clientes?per_page=100&"+query, nil)
		expect(t, r, 200)
		var out []string
		for _, i := range r.M()["items"].([]any) {
			out = append(out, i.(map[string]any)["nome"].(string))
		}
		return out
	}
	letras := func(c *client, query string) map[string]int {
		t.Helper()
		r := c.do("GET", "/v1/clientes/letras?"+query, nil)
		expect(t, r, 200)
		out := map[string]int{}
		for _, l := range r.M()["letras"].([]any) {
			m := l.(map[string]any)
			out[m["letra"].(string)] = int(m["total"].(float64))
		}
		return out
	}

	// «Mercado Serra» já vem do cenário de vendas
	ordem := []string{"Álvaro Lima", "ana paula", "Bruno Sá", "Mercado Serra", "Zilda Prado", "123 Comércio"}
	if got := nomes(x.admin, "sort=agenda"); !slices.Equal(got, ordem) {
		t.Fatalf("ordem de agenda: %v", got)
	}
	got := letras(x.admin, "")
	if len(got) != 5 || got["A"] != 2 || got["B"] != 1 || got["M"] != 1 || got["Z"] != 1 || got["#"] != 1 {
		t.Fatalf("índice: %v", got)
	}
	// a busca tem lista própria, por relevância
	expect(t, x.admin.do("GET", "/v1/clientes/letras?q=ana", nil), 422)
	if got := letras(x.admin, "ativo=false"); len(got) != 0 {
		t.Fatalf("o índice respeita os filtros da lista: %v", got)
	}

	// compras: Álvaro comprou há 40 dias; Bruno há 40 e há 5; Zilda tem uma conta vencida; ana paula nunca comprou
	n := vendasPassadas(t, h, x.lojaA, ids["Álvaro Lima"], v.sitVen["Concretizada"], 700, 40)
	n = vendasPassadas(t, h, x.lojaA, ids["Bruno Sá"], v.sitVen["Concretizada"], n, 40, 5)
	vendasPassadas(t, h, x.lojaB, ids["ana paula"], v.sitVen["Concretizada"], n, 60)
	forma := formasPorTipo(t, x.admin)
	expect(t, x.admin.do("POST", "/v1/vendas", map[string]any{"cliente_id": ids["Zilda Prado"], "data": br.Hoje(),
		"itens":    []map[string]any{{"item_id": v.arroz, "quantidade": "1", "valor_unit": "80,00"}},
		"parcelas": []map[string]any{{"vencimento": "2099-01-10", "valor": "80,00", "forma_id": forma["boleto"]}}}), 201)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lancamentos SET vencimento = $2::date - 3 WHERE pessoa_id = $1`, ids["Zilda Prado"], br.Hoje()); err != nil {
		t.Fatal(err)
	}

	linhas := func(c *client, query string) map[string]map[string]any {
		t.Helper()
		r := c.do("GET", "/v1/clientes?per_page=100&"+query, nil)
		expect(t, r, 200)
		out := map[string]map[string]any{}
		for _, i := range r.M()["items"].([]any) {
			m := i.(map[string]any)
			out[m["nome"].(string)] = m
		}
		return out
	}
	todas := linhas(x.admin, "compras=true&sort=agenda")
	if todas["Álvaro Lima"]["ultima_compra"] == nil || todas["ana paula"]["ultima_compra"] == nil {
		t.Fatalf("última compra: %v", todas)
	}
	if todas["Zilda Prado"]["vencido"] != "80.00" {
		t.Fatalf("saldo vencido: %v", todas["Zilda Prado"])
	}
	if _, ok := todas["Álvaro Lima"]["vencido"]; ok {
		t.Fatalf("sem conta vencida o campo não vem: %v", todas["Álvaro Lima"])
	}
	if _, ok := linhas(x.admin, "")["Álvaro Lima"]["ultima_compra"]; ok {
		t.Fatal("sem compras=true a lista não muda")
	}

	// quem só alcança a loja A não vê a compra feita na loja B
	soA := linhas(x.soA, "compras=true")
	if _, ok := soA["ana paula"]["ultima_compra"]; ok {
		t.Fatalf("compra de outra loja: %v", soA["ana paula"])
	}
	if soA["Zilda Prado"]["vencido"] != "80.00" {
		t.Fatalf("vencido na loja da pessoa: %v", soA["Zilda Prado"])
	}
	if got := nomes(x.soA, "sem_compra_dias=30&sort=agenda"); !slices.Equal(got, []string{"Álvaro Lima"}) {
		t.Fatalf("sem compras há 30 dias na loja A: %v", got)
	}
	// quem já comprou e parou; quem nunca comprou fica de fora
	if got := nomes(x.admin, "sem_compra_dias=30&sort=agenda"); !slices.Equal(got, []string{"Álvaro Lima", "ana paula"}) {
		t.Fatalf("sem compras há 30 dias: %v", got)
	}
	if got := letras(x.soA, "sem_compra_dias=30"); len(got) != 1 || got["A"] != 1 {
		t.Fatalf("índice do filtro: %v", got)
	}

	semVendas, _ := usuarioNoGrupo(t, h, x.admin, "Só cadastro", []string{"cadastros.clientes.ver"})
	if _, ok := linhas(semVendas, "compras=true")["Álvaro Lima"]["ultima_compra"]; ok {
		t.Fatal("sem vendas.vendas.ver não vem a última compra")
	}
	expect(t, semVendas.do("GET", "/v1/clientes?sem_compra_dias=30", nil), 403)

	// outra empresa não conta nada desta
	outra, _ := h.empresa("Outra da agenda")
	if got := letras(outra, ""); len(got) != 0 {
		t.Fatalf("isolamento: %v", got)
	}
}

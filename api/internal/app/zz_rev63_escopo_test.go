package app_test

import (
	"fmt"
	"net/url"
	"testing"
)

// Sonda do revisor (motor-63): vendedor que só vê a própria carteira, venda sem cliente e cadastro inativo na busca geral.
func TestRev63Escopo(t *testing.T) {
	x := novoEscopoCenario(t, "Rev Escopo")
	x.ligar(t, "ativo", x.uA, "proprio")
	for _, q := range []string{"zzescopo", "zzescopo beta", "zzescopo alfa"} {
		r := x.a.do("GET", "/v1/busca-global?q="+url.QueryEscape(q), nil)
		expect(t, r, 200)
		t.Logf("REV escopo q=%q: %s", q, r.Body)
		semVazamento(t, "busca geral "+q, r.Body, x.idsDe("B"), marcaEscopoB)
	}
	// venda sem cliente: que título a sugestão mostra
	v := montarVendasSemCliente(t, x)
	r := x.admin.do("GET", "/v1/busca-global?q="+fmt.Sprint(v), nil)
	expect(t, r, 200)
	t.Logf("REV venda sem cliente: %s", r.Body)
	// cadastro inativo
	c := novoCliente(t, x.admin, "Inativildo Antigo", map[string]any{"ativo": false})
	r = x.admin.do("GET", "/v1/busca-global?q=inativildo", nil)
	expect(t, r, 200)
	t.Logf("REV inativo %s: %s", c, r.Body)
}

func montarVendasSemCliente(t *testing.T, x escopoCenario) int {
	t.Helper()
	var itens struct{ Items []map[string]any }
	x.admin.do("GET", "/v1/produtos?q=arroz", nil).JSON(&itens)
	r := x.admin.do("POST", "/v1/vendas", map[string]any{"data": "2026-11-09", "itens": []map[string]any{{"item_id": itens.Items[0]["id"], "quantidade": "1", "valor_unit": "10"}}})
	if r.Status != 201 {
		t.Logf("REV venda sem cliente recusada: %d %s", r.Status, r.Body)
		return 0
	}
	return int(r.M()["numero_venda"].(float64))
}

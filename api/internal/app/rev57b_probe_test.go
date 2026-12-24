package app_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

func (k cen57) pedirEAprovar57b(t *testing.T, id string) {
	t.Helper()
	r := pedirTeto57(k.a.c, "compra", id)
	expect(t, r, 201)
	expect(t, decidir57(k.b.c, r.M()["id"].(string)), 200)
}

func TestRev57bSoCodigoPagamento(t *testing.T) {
	k := montar57(t, "Rev57b P4", slices.Clone(perms56Fin))
	k.teto(t, k.a.id, pagDia56, 100, 800)
	k.modo(t, `{"financeiro":"ativo"}`)
	fin := k.al.fin
	r := k.a.c.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(map[string]any{"valor": "200,00", "forma_pagamento_id": fin.din, "pago": true, "data_pagamento": br.HojeData().Format(time.DateOnly)}))
	t.Logf("SONDA P4a conta nova já paga => %d %s", r.Status, r.Body)
	forn := fornecedor(t, k.admin, "11444777000161", "Adiantado Fornecedor")
	r = k.a.c.do("POST", "/v1/financeiro/adiantamentos", map[string]any{"fornecedor_id": forn, "valor": "200,00", "forma_pagamento_id": fin.din, "conta_bancaria_id": fin.conta2})
	t.Logf("SONDA P4d adiantamento => %d %s", r.Status, r.Body)
}

// Controle do P7: o mesmo recebimento em duas partes com a aprovação comum (teto em compat) e com a de teto.
func TestRev57bControleRecebimento(t *testing.T) {
	for _, comTeto := range []bool{false, true} {
		k := montar57(t, fmt.Sprint("Rev57b P7 ", comTeto), slices.Clone(perms56Compra))
		k.teto(t, k.a.id, comprMes56, 100, 800)
		if comTeto {
			k.modo(t, `{"compras":"ativo"}`)
		}
		definirAlcada(t, k.admin, "compra", "100,00", true, nil)
		id := k.compraAberta(t, k.a.c, "20")
		k.pedirEAprovar57b(t, id)
		corpo := map[string]any{"itens": []map[string]any{{"ordem": 1, "quantidade": "5"}}}
		if comTeto {
			corpo[codigoCampo] = codigo56
		}
		r := k.a.c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", corpo)
		t.Logf("SONDA P7 teto=%v primeiro => %d", comTeto, r.Status)
		r = k.a.c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true})
		t.Logf("SONDA P7 teto=%v segundo => %d %.250s", comTeto, r.Status, r.Body)
	}
}

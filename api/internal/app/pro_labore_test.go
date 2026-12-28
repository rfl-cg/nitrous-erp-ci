package app_test

import (
	"context"
	"reflect"
	"testing"
)

func TestProLaboreNoPlanoDeContasEDRE(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Pró-labore")
	const path = "/v1/financeiro/plano-contas"
	var conta, grupo map[string]any
	for _, p := range lista(t, c, path) {
		if p["nome"] == "Pró-labore" {
			conta = p
		}
		if p["nome"] == "Despesas com pessoal" {
			grupo = p
		}
	}
	if conta["parent_id"] != grupo["id"] || conta["codigo"] != "1.6.1" || conta["movimentacao"] != "pagamento" || conta["categoria_dre"] != "Pró-labore" || conta["ativo"] != true {
		t.Fatalf("plano de contas: %+v", conta)
	}
	b := montarFin(t, c)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{
		"descricao": "Pró-labore", "valor": "150,00", "plano_conta_id": conta["id"],
	})), 201)
	r := c.do("GET", "/v1/financeiro/dre?de=2026-11&ate=2026-11&buscar_por=competencia", nil)
	expect(t, r, 200)
	confereLinha(t, r.M(), "Lucro operacional", 1, "0.00")
	confereLinha(t, r.M(), "Pró-labore", 1, "-150.00")
	confereLinha(t, r.M(), "Resultado depois do pró-labore", 1, "-150.00")

	ctx := context.Background()
	// Simula uma conta equivalente já personalizada antes de aplicar a semente.
	if _, err := h.db.Sys.Exec(ctx, `UPDATE plano_contas SET nome = 'Pagamento de PRO LABORE', ativo = false WHERE id = $1`, conta["id"]); err != nil {
		t.Fatal(err)
	}
	antes := lista(t, c, path)
	if _, err := h.db.Sys.Exec(ctx, `SELECT app_seed_pro_labore(tenant_id) FROM plano_contas WHERE id = $1`, conta["id"]); err != nil {
		t.Fatal(err)
	}
	if depois := lista(t, c, path); !reflect.DeepEqual(antes, depois) {
		t.Fatalf("a semente alterou o plano de contas com pró-labore já cadastrado: antes %d, depois %d", len(antes), len(depois))
	}
	// Com o código de fábrica ocupado por outra conta, a semente usa o próximo e reaproveita a categoria.
	if _, err := h.db.Sys.Exec(ctx, `UPDATE plano_contas SET nome = 'Outra despesa dos sócios' WHERE id = $1`, conta["id"]); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `SELECT app_seed_pro_labore(tenant_id) FROM plano_contas WHERE id = $1`, conta["id"]); err != nil {
		t.Fatal(err)
	}
	nova, anterior := false, false
	for _, p := range lista(t, c, path) {
		if p["codigo"] == "1.6.2" {
			nova = p["nome"] == "Pró-labore" && p["categoria_dre_id"] == conta["categoria_dre_id"]
		}
		if p["id"] == conta["id"] {
			anterior = p["codigo"] == "1.6.1" && p["nome"] == "Outra despesa dos sócios" && p["ativo"] == false
		}
	}
	if !nova || !anterior {
		t.Fatalf("nova conta válida: %t, conta existente preservada: %t", nova, anterior)
	}
}

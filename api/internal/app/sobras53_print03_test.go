package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/relatorios"
)

// PRINT-03: acima do máximo de linhas a impressão é recusada falando em imprimir, também no relatório agrupado, em que a tela conta
// grupos e o limite conta as linhas. A carteira em risco ganha o limite de linhas na tela dos outros relatórios.
func TestSobras53ImpressaoAcimaDoTeto(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Print grande")
	v := montarVendas(t, x.admin)
	// uma venda de dois itens: um grupo na tela, duas linhas no papel
	expect(t, x.admin.do("POST", "/v1/vendas", map[string]any{"cliente_id": v.cliente, "data": "2026-03-11", "situacao_id": v.sitVen["Concretizada"],
		"itens": []map[string]any{{"item_id": v.arroz, "quantidade": "1"}, {"item_id": v.copo, "quantidade": "1"}}}), 201)
	numero := 900
	for _, nome := range []string{"Sumiu um", "Sumiu dois"} { // ciclo 40, 80 dias sem comprar
		r := x.admin.do("POST", "/v1/clientes", map[string]any{"nome": nome, "tipo_pessoa": "PF"})
		expect(t, r, 201)
		numero = vendasPassadas(t, h, x.lojaA, r.M()["id"].(string), v.sitVen["Concretizada"], numero, 200, 160, 120, 80)
	}
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM lojas WHERE id=$1`, x.lojaA).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	modosPERM19(t, h, tenant, `{"relatorios":"ativo","cadastros":"ativo"}`)
	politica := func(set string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, `UPDATE acesso_config SET `+set+` WHERE tenant_id=$1`, tenant); err != nil {
			t.Fatal(err)
		}
	}
	politica(`exportar_aprovar_acima=1`)

	const periodo = "?loja_id=todas&de=2026-03-11&ate=2026-03-11"
	const impressao = "/v1/relatorios/itens-vendidos/impressao" + periodo
	g := x.admin.do("GET", "/v1/relatorios/itens-vendidos"+periodo, nil)
	expect(t, g, 200) // um grupo não passa do limite de 1 linha na tela
	// o papel conta as duas linhas, não o grupo: pede motivo e aprovação
	expect(t, x.admin.do("GET", impressao, nil), 422)
	req, _ := http.NewRequest("GET", h.srv.URL+impressao, nil)
	req.Header.Set("Authorization", "Bearer "+x.admin.token)
	req.Header.Set("X-Motivo-Exportacao", "Conferência")
	expect(t, x.admin.send(req), 409)

	h.app.Relatorios.Teto = 1
	defer func() { h.app.Relatorios.Teto = relatorios.TetoPadrao }()
	r := x.admin.do("GET", impressao, nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "máximo para imprimir") || strings.Contains(string(r.Body), "exportar") {
		t.Fatalf("recusa da impressão: %s", r.Body)
	}
	r = x.admin.do("GET", "/v1/relatorios/itens-vendidos/exportar"+periodo+"&formato=csv", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "máximo para exportar") {
		t.Fatalf("exportação acima do teto: %s", r.Body)
	}

	const carteira = "/v1/clientes/carteira-em-risco"
	r = x.admin.do("GET", carteira, nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "A tela mostra até 1 linhas") {
		t.Fatalf("limite de linhas da carteira: %s", r.Body)
	}
	politica(`exportar_aprovar_acima=NULL`)
	expect(t, x.admin.do("GET", carteira, nil), 200)
}

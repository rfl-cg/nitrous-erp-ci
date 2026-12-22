package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/relatorios"
)

// PRINT-03: acima do máximo de linhas a recusa da impressão fala em imprimir e, com a página que está na tela, autoriza só ela
// (a exportação continua recusada, e o limite de aprovação continua contando o relatório inteiro). A carteira em risco ganha o
// limite de linhas na tela dos outros relatórios.
func TestSobras53ImpressaoAcimaDoTeto(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Print grande")
	v := montarVendas(t, x.admin)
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
	politica(`exportar_marca=true`)
	h.app.Relatorios.Teto = 1
	defer func() { h.app.Relatorios.Teto = relatorios.TetoPadrao }()

	const impressao = "/v1/relatorios/clientes/impressao?colunas=nome"
	recusaImpressao := func(path string) {
		t.Helper()
		r := x.admin.do("GET", path, nil)
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "máximo para imprimir") || strings.Contains(string(r.Body), "exportar") {
			t.Fatalf("recusa da impressão: %s", r.Body)
		}
	}
	recusaImpressao(impressao)
	r := x.admin.do("GET", impressao+"&page=1&per_page=1", nil)
	expect(t, r, 200)
	if o, _ := r.M()["origem"].(string); o == "" {
		t.Fatalf("página sem a identificação: %s", r.Body)
	}
	r = x.admin.do("GET", "/v1/relatorios/clientes/exportar?colunas=nome&formato=csv", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "máximo para exportar") {
		t.Fatalf("exportação acima do teto: %s", r.Body)
	}
	politica(`exportar_aprovar_acima=1`) // o relatório inteiro passa do limite: a página não sai sem a aprovação que ele pede
	recusaImpressao(impressao + "&page=1&per_page=1")

	const carteira = "/v1/clientes/carteira-em-risco"
	r = x.admin.do("GET", carteira, nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "A tela mostra até 1 linhas") {
		t.Fatalf("limite de linhas da carteira: %s", r.Body)
	}
	politica(`exportar_aprovar_acima=NULL`)
	expect(t, x.admin.do("GET", carteira, nil), 200)
}

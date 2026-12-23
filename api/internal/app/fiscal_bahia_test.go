package app_test

import (
	"context"
	"testing"
)

func TestFiscalSeedNormalIdempotente(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fiscal Bahia Seed")
	x := montarFiscal(t, c)
	if len(x.grupo) != 12 {
		t.Fatalf("grupos iniciais: %d", len(x.grupo))
	}
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `UPDATE fiscal_grupos SET regras=jsonb_set(regras,'{0,icms,aliquota}','"19"') WHERE nome='Venda regime normal BA - conferir contador'; SELECT app_seed_fiscal(id) FROM tenants; SELECT app_seed_fiscal(id) FROM tenants`); err != nil {
		t.Fatal(err)
	}
	var quantidade int
	var aliquota string
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM fiscal_grupos`).Scan(&quantidade); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Sys.QueryRow(ctx, `SELECT regras#>>'{0,icms,aliquota}' FROM fiscal_grupos WHERE nome='Venda regime normal BA - conferir contador'`).Scan(&aliquota); err != nil {
		t.Fatal(err)
	}
	if quantidade != 12 || aliquota != "19" {
		t.Fatalf("seed duplicou ou sobrescreveu configuração: %d, %s", quantidade, aliquota)
	}
}

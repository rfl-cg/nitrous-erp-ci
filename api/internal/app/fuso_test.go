package app_test

import (
	"context"
	"testing"

	"nitrous/api/internal/platform/br"
)

// As conexões rodam no horário de Brasília: current_date é o dia da loja, mesmo depois das 21h (quando em UTC já é amanhã).
func TestDatasNoFusoDeBrasilia(t *testing.T) {
	h := setup(t)
	var tz, hoje string
	if err := h.db.App.QueryRow(context.Background(), `SELECT current_setting('TimeZone'), current_date::text`).Scan(&tz, &hoje); err != nil {
		t.Fatal(err)
	}
	if tz != "America/Sao_Paulo" || hoje != br.Hoje() {
		t.Fatalf("sessão do banco em %s, current_date %s, hoje em Brasília %s", tz, hoje, br.Hoje())
	}
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT current_setting('TimeZone')`).Scan(&tz); err != nil || tz != "America/Sao_Paulo" {
		t.Fatalf("conexão de administrador em %s (%v)", tz, err)
	}

}

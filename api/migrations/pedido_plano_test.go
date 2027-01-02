package migrations_test

import (
	"regexp"
	"testing"

	"nitrous/api/migrations"
)

// CON-69D: a chave estrangeira trava «tenants»; sem prazo, uma transação longa seguraria a migration e as gravações atrás dela.
func TestPedidoDePlanoTemPrazoDeTrava(t *testing.T) {
	sql, err := migrations.FS.ReadFile("2920_pedido_plano_empresa.sql")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?s)\+goose Up.*SET LOCAL lock_timeout = '10s';.*ADD CONSTRAINT`).Match(sql) {
		t.Fatal("a migration 2920 não define o lock_timeout antes de alterar a tabela")
	}
}

package app_test

import (
	"context"
	"github.com/jackc/pgx/v5"
	"testing"
)

func TestIsolamentoPerfilIAPERM36(t *testing.T) {
	x := novoP22(t, "Perfil A")
	_, email := x.h.empresa("Perfil B")
	txEmpresa(t, x.h, x.tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO politica_ia(sujeito_tipo,sujeito_id) VALUES ('empresa',app_tenant())`)
		return err
	})
	txEmpresa(t, x.h, tenantDe(t, x.h, email), false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM politica_ia WHERE tenant_id=$1`, x.tenant).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Fatal("perfil de outra empresa visível")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO politica_ia(tenant_id,sujeito_tipo,sujeito_id) VALUES ($1,'usuario',$1)`, x.tenant); err == nil {
			t.Fatal("gravou em outra empresa")
		}
		return nil
	})
}

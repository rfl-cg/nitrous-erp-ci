package notas

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/migrations"
)

// ROB-76: rejeitarPorFalha grava dentro de uma transação sem cancelamento (a gravação sobrevive ao cliente que desconectou). Com o
// contexto da chamada já cancelado, a nota tem de ficar «Rejeitada» com o motivo, e não rascunho sem explicação.
func TestRejeitarPorFalhaGravaComContextoCancelado(t *testing.T) {
	urls := dbtest.Exigir(t)
	admin, app := urls.Admin, urls.App
	ctx := t.Context()
	dbtest.Travar(t, admin)
	if err := db.Migrate(ctx, admin, migrations.FS); err != nil {
		t.Fatal(err)
	}
	superuser, err := pgxpool.New(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	defer superuser.Close()
	pool, err := pgxpool.New(ctx, app)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	tenant, loja, nota := uuid.New(), uuid.New(), uuid.New()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO tenants (id, nome) VALUES ($1, 'Rob76 Rejeitar')`, []any{tenant}},
		{`INSERT INTO lojas (id, tenant_id, nome) VALUES ($1, $2, 'Loja Rob76')`, []any{loja, tenant}},
		{`INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, numero, token, emissao) VALUES ($1, $2, $3, 55, 760, $4, now())`, []any{nota, tenant, loja, "tok-rob76-" + nota.String()}},
	} {
		if _, err := superuser.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, sql := range []string{`DELETE FROM audit_log WHERE tenant_id = $1`, `DELETE FROM notas_fiscais WHERE tenant_id = $1`, `DELETE FROM lojas WHERE tenant_id = $1`, `DELETE FROM tenants WHERE id = $1`} {
			_, _ = superuser.Exec(context.Background(), sql, tenant)
		}
	})

	chamada, cancelar := context.WithCancel(authctx.With(ctx, authctx.Principal{TenantID: tenant, Tipo: "sistema", Canal: "api"}))
	cancelar() // o cliente desconectou antes da gravação
	(&Service{db: &db.DB{App: pool}}).rejeitarPorFalha(chamada, nota, "Sem natureza de operação.", "situacao_da_venda")

	var status, motivo string
	var auditorias int
	if err := superuser.QueryRow(ctx, `SELECT status, motivo FROM notas_fiscais WHERE id = $1`, nota).Scan(&status, &motivo); err != nil {
		t.Fatal(err)
	}
	if err := superuser.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entidade_id = $1 AND acao = 'rejeitada'`, nota).Scan(&auditorias); err != nil {
		t.Fatal(err)
	}
	if status != "rejeitada" || motivo != "Sem natureza de operação." || auditorias != 1 {
		t.Fatalf("a nota deveria ficar rejeitada com o motivo e a auditoria: status=%q motivo=%q auditorias=%d", status, motivo, auditorias)
	}
}

package ibscbs

import (
	"context"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/migrations"
)

var (
	refOnce  sync.Once
	refUnica *Referencia
	refErr   error
)

// refTeste carrega as tabelas rtc_* do banco de teste (migrations aplicadas) uma vez por processo, pelo papel da aplicação.
func refTeste(t *testing.T) *Referencia {
	t.Helper()
	urls := dbtest.Ambiente()
	admin, app := urls.Admin, urls.App
	dbtest.Travar(t, admin)
	refOnce.Do(func() {
		ctx := context.Background()
		if refErr = db.Migrate(ctx, admin, migrations.FS); refErr != nil {
			return
		}
		var pool *pgxpool.Pool
		pool, refErr = pgxpool.New(ctx, app)
		if refErr != nil {
			return
		}
		refUnica, refErr = Carregar(ctx, pool)
	})
	if refErr != nil {
		t.Fatal(refErr)
	}
	return refUnica
}

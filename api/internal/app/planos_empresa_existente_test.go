package app_test

import (
	"context"
	"database/sql"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"

	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/migrations"
)

// bancoNaVersao cria um banco à parte, migrado só até a versão pedida, para provar o que uma migration faz com dados que já existiam.
func bancoNaVersao(t *testing.T, sigla string, versao int64) (*sql.DB, *goose.Provider) {
	t.Helper()
	ctx := context.Background()
	urls := dbtest.Exigir(t)
	admin, err := sql.Open("pgx", urls.Admin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	nome := "nitrous_test_" + sigla + "_" + uuid.NewString()[:8]
	if _, err := admin.ExecContext(ctx, `CREATE DATABASE `+nome); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), `DROP DATABASE IF EXISTS `+nome+` WITH (FORCE)`)
	})
	u, err := url.Parse(urls.Admin)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + nome
	banco, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = banco.Close() })
	provedor, err := goose.NewProvider(goose.DialectPostgres, banco, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provedor.UpTo(ctx, versao); err != nil {
		t.Fatal(err)
	}
	return banco, provedor
}

// EMP-04: empresa que já existia quando os planos entraram não ganha prazo nem bloqueio. Um banco à parte é migrado até antes da 1472,
// recebe empresas «antigas» e só então termina de migrar.
func TestPlanoEmpresaExistenteSemPrazoNemLimite(t *testing.T) {
	ctx := context.Background()
	banco, provedor := bancoNaVersao(t, "emp04", 1471)
	emTeste, ativa := uuid.New(), uuid.New()
	if _, err := banco.ExecContext(ctx, `INSERT INTO tenants (id, nome, situacao, teste_ate) VALUES ($1, 'Antiga em teste', 'teste', now() - interval '30 days'), ($2, 'Antiga ativa', 'ativa', NULL)`,
		emTeste, ativa); err != nil {
		t.Fatal(err)
	}
	if _, err := provedor.Up(ctx); err != nil {
		t.Fatal(err)
	}

	ler := func(id uuid.UUID) (semLimites bool, testeAte *time.Time) {
		t.Helper()
		if err := banco.QueryRowContext(ctx, `SELECT sem_limites, teste_ate FROM tenants WHERE id = $1`, id).Scan(&semLimites, &testeAte); err != nil {
			t.Fatal(err)
		}
		return
	}
	limites := func(id uuid.UUID) (usuarios, lojas sql.NullInt64) {
		t.Helper()
		tx, err := banco.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback() }()
		if _, err := tx.ExecContext(ctx, `SELECT set_config('app.tenant_id', $1, true)`, id.String()); err != nil {
			t.Fatal(err)
		}
		if err := tx.QueryRowContext(ctx, `SELECT max_usuarios, max_lojas FROM app_plano_empresa()`).Scan(&usuarios, &lojas); err != nil {
			t.Fatal(err)
		}
		return
	}
	for _, id := range []uuid.UUID{emTeste, ativa} {
		sem, ate := ler(id)
		if usuarios, lojas := limites(id); !sem || ate != nil || usuarios.Valid || lojas.Valid {
			t.Fatalf("empresa existente ganhou prazo ou limite: sem_limites=%v teste_ate=%v limites=%v/%v", sem, ate, usuarios, lojas)
		}
	}
	// a empresa criada depois nasce com os limites do plano
	nova := uuid.New()
	if _, err := banco.ExecContext(ctx, `INSERT INTO tenants (id, nome) VALUES ($1, 'Nova')`, nova); err != nil {
		t.Fatal(err)
	}
	if usuarios, lojas := limites(nova); usuarios.Int64 != 3 || lojas.Int64 != 1 {
		t.Fatalf("limites da empresa nova: %v/%v", usuarios, lojas)
	}
	// o dono encerra a isenção ao mudar o plano, ou ao ativar quem estava em teste; suspender não encerra
	mudar := func(id uuid.UUID, situacao, plano string) {
		t.Helper()
		if _, err := banco.ExecContext(ctx, `SELECT app_console_tenant_atualizar($1, $2, $3, NULL)`, id, situacao, plano); err != nil {
			t.Fatal(err)
		}
	}
	mudar(ativa, "suspensa", "essencial")
	if sem, _ := ler(ativa); !sem {
		t.Fatal("suspender não pode encerrar a isenção")
	}
	mudar(ativa, "ativa", "pro")
	if sem, _ := ler(ativa); sem {
		t.Fatal("mudar o plano encerra a isenção")
	}
	mudar(emTeste, "ativa", "essencial")
	if usuarios, _ := limites(emTeste); usuarios.Int64 != 3 {
		t.Fatalf("ativar encerra a isenção: %v", usuarios)
	}
}

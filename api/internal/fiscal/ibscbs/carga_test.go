package ibscbs

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"nitrous/api/internal/platform/db/dbtest"
)

func TestCargaDasTabelasRTC(t *testing.T) {
	r := refTeste(t)
	if len(r.Classificacoes) < 150 || len(r.Tratamentos) < 30 || len(r.Situacoes) < 20 {
		t.Fatalf("carga incompleta: %d classificações, %d tratamentos, %d situações", len(r.Classificacoes), len(r.Tratamentos), len(r.Situacoes))
	}
	if len(r.ncmAplic) < 1000 || len(r.nbsClass) < 3000 || len(r.reducoes) < 400 {
		t.Fatalf("vínculos incompletos: ncm %d, nbs %d, reduções %d", len(r.ncmAplic), len(r.nbsClass), len(r.reducoes))
	}
	if r.CodigoUF("BA") != 29 {
		t.Fatalf("UF BA = %d, quer 29", r.CodigoUF("BA"))
	}
	if r.Versao == "" {
		t.Fatal("versão da base vazia")
	}
	t.Log(r.Versao)
}

// As tabelas rtc_* são globais e somente leitura para o papel da aplicação.
func TestTabelasRTCSomenteLeitura(t *testing.T) {
	refTeste(t)
	app := dbtest.Ambiente().App
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, app)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for _, sql := range []string{
		`INSERT INTO rtc_tributo (id, nome, sigla, ente_federativo, inicio_vigencia) VALUES (99, 'x', 'X', 'UNIÃO', '2026-01-01')`,
		`UPDATE rtc_classificacao_tributaria SET descricao = 'x'`,
		`DELETE FROM rtc_situacao_tributaria`,
		`TRUNCATE rtc_percentual_reducao`,
	} {
		if _, err := pool.Exec(ctx, sql); err == nil {
			t.Errorf("o papel da aplicação não pode escrever: %s", sql)
		}
	}
}

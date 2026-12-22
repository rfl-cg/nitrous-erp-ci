package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/platform/authctx"
)

func TestTmpExplainReservaIA(t *testing.T) {
	t.Helper()
	x := novoP22(t, "PERM39 bench")
	_, u := x.pessoa(t, "Ana", []string{"vendas.vendas.ver"})
	g := x.grupo(t, "Vendedores", "papel", []string{"vendas.vendas.ver"}, nil)
	expect(t, x.atribuir(t, x.admin, u, g), 200)
	d := int64(1_000_000_000)
	politicaGrupo39(t, x, g, &d, &d)
	limite39(t, x, "usuario", u, "ia.gasto_dia", 1_000_000_000)
	limite39(t, x, "usuario", u, "ia.gasto_mes", 1_000_000_000)
	x.modo(t, `{"ia":"ativo"}`)
	if _, err := x.h.db.Sys.Exec(context.Background(), `INSERT INTO ia_gastos(id,tenant_id,dia,usuario_id,origem,modelo,estado,custo_microusd,grupos)
		SELECT gen_random_uuid(),$1,date_trunc('month',now() AT TIME ZONE 'America/Sao_Paulo')::date,$2,'assistente','fake','liquidado',1,ARRAY[$3::uuid] FROM generate_series(1,50000)`, x.tenant, u, g); err != nil {
		t.Fatal(err)
	}
	l := iagasto.New(x.h.db)
	if err := l.SalvarConfig(authctx.With(context.Background(), authctx.Principal{TenantID: x.tenant, Tipo: "sistema", TodasLojas: true}), iagasto.Config{Ligada: true, TetoMicroUSD: 100_000_000, ReservaResumoMicroUSD: 0}); err != nil {
		t.Fatal(err)
	}
	_ = l
	c := ctxIA39(t, x, u)
	for nome, q := range map[string]string{
		"dia":    `SELECT COALESCE(sum(custo_microusd),0) FROM ia_gastos WHERE dia = (now() AT TIME ZONE 'America/Sao_Paulo')::date AND (estado='liquidado' OR created_at > now() - interval '10 minutes')`,
		"grupo":  `SELECT coalesce(sum(custo_microusd),0) FROM ia_gastos WHERE dia>=date_trunc('month',now())::date AND dia<(date_trunc('month',now())+interval '1 month')::date AND (estado='liquidado' OR created_at>now()-interval '10 minutes') AND grupos @> ARRAY[` + "'" + g + "'" + `::uuid]`,
		"pessoa": `SELECT coalesce(sum(custo_microusd),0) FROM ia_gastos WHERE dia>=date_trunc('month',now())::date AND dia<(date_trunc('month',now())+interval '1 month')::date AND (estado='liquidado' OR created_at>now()-interval '10 minutes') AND usuario_id = ` + "'" + u + "'" + ``,
	} {
		if err := x.h.db.Tx(c, func(tx pgx.Tx) error {
			rows, err := tx.Query(c, "EXPLAIN (ANALYZE, BUFFERS) "+q)
			if err != nil {
				return err
			}
			linhas, err := pgx.CollectRows(rows, pgx.RowTo[string])
			t.Log(nome + ":\n" + strings.Join(linhas, "\n"))
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
}

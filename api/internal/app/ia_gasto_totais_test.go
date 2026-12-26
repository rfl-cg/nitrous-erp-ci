package app_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/iagasto"
)

// IA-RESERVA-PERF: diferenças entre ia_gastos_totais e a soma real do razão (só o liquidado conta), por teto e dia.
const sqlDivergenciasIA = `
	WITH real AS (
	  SELECT g.tenant_id, d.dimensao, d.chave, g.dia, sum(g.custo_microusd)::bigint AS v FROM ia_gastos g CROSS JOIN LATERAL (
	    SELECT 'empresa' AS dimensao, '' AS chave UNION SELECT 'origem', g.origem
	    UNION SELECT 'usuario', g.usuario_id::text WHERE g.usuario_id IS NOT NULL UNION SELECT 'grupo', x::text FROM unnest(g.grupos) x) d
	  WHERE g.estado = 'liquidado' GROUP BY 1, 2, 3, 4)
	SELECT count(*) FROM real FULL JOIN (SELECT * FROM ia_gastos_totais WHERE custo_microusd <> 0) t USING (tenant_id, dimensao, chave, dia)
	WHERE coalesce(real.v, 0) <> coalesce(t.custo_microusd, 0)`

func conferirTotaisIA(t *testing.T, h *harness, quando string) {
	t.Helper()
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), sqlDivergenciasIA).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("%s: %d totais divergem de ia_gastos", quando, n)
	}
}

func TestIAGastosTotaisReconciliacao(t *testing.T) {
	h := setup(t)
	ctx, l, tid := ctxIAGasto(t, h, "IAG Totais")
	if err := l.SalvarConfig(ctx, iagasto.Config{Ligada: true, TetoMicroUSD: 1_000_000, ReservaResumoMicroUSD: 0}); err != nil {
		t.Fatal(err)
	}
	reservar := func(origem string, custo int64) iagasto.Reserva {
		r, err := l.Reservar(ctx, iagasto.Pedido{Origem: origem, CustoFixo: custo})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	a, b, c := reservar(iagasto.OrigemAssistente, 1_000), reservar(iagasto.OrigemVoz, 2_000), reservar(iagasto.OrigemAssistente, 3_000)
	for _, x := range []struct {
		r     iagasto.Reserva
		custo int64
	}{{a, 1_500}, {b, 7}} { // acima e abaixo da estimativa
		if err := l.Liquidar(ctx, x.r, iagasto.Consumo{CustoFixo: x.custo}); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Liquidar(ctx, a, iagasto.Consumo{CustoFixo: 900}); err != nil { // liquidar de novo não soma duas vezes
		t.Fatal(err)
	}
	if err := l.Cancelar(ctx, c); err != nil {
		t.Fatal(err)
	}
	conferirTotaisIA(t, h, "reserva, liquidação e cancelamento")
	if u, err := l.Uso(ctx); err != nil || u.GastoMicroUSD != 907 {
		t.Fatalf("gasto: %+v", u)
	}
	// escrita direta (várias linhas numa instrução, com grupos repetidos, outro dia, mudança de dia e exclusão)
	g := uuid.New()
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO ia_gastos (id, tenant_id, dia, origem, estado, custo_microusd, grupos)
		SELECT gen_random_uuid(), $1, DATE '2026-03-01' + (n % 3), 'monitor', 'liquidado', n, ARRAY[$2::uuid, $2::uuid] FROM generate_series(1, 30) n`, tid, g); err != nil {
		t.Fatal(err)
	}
	conferirTotaisIA(t, h, "inserção em lote")
	for _, sql := range []string{
		`UPDATE ia_gastos SET dia = dia + 40, custo_microusd = custo_microusd * 2 WHERE tenant_id = $1 AND origem = 'monitor'`,
		`DELETE FROM ia_gastos WHERE tenant_id = $1 AND origem = 'monitor' AND custo_microusd > 30`,
	} {
		if _, err := h.db.Sys.Exec(context.Background(), sql, tid); err != nil {
			t.Fatal(err)
		}
		conferirTotaisIA(t, h, sql)
	}
	// o preenchimento da migration 1820 refaz os mesmos totais
	for _, sql := range []string{`DELETE FROM ia_gastos_totais`, `SELECT app_ia_gastos_somar('{}', ARRAY(SELECT g FROM ia_gastos g WHERE g.estado = 'liquidado'))`} {
		if _, err := h.db.Sys.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	conferirTotaisIA(t, h, "preenchimento")
}

// Liquidações correndo junto com as reservas (a liquidação não passa pela trava): o teto nunca é ultrapassado nem sobra folga falsa.
func TestIAGastosTotaisTetoComLiquidacaoConcorrente(t *testing.T) {
	h := setup(t)
	ctx, l, tid := ctxIAGasto(t, h, "IAG Concorrente")
	if err := l.SalvarConfig(ctx, iagasto.Config{Ligada: true, TetoMicroUSD: 2_000, ReservaResumoMicroUSD: 0}); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	aceitas := 0
	for range 60 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := l.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemAssistente, CustoFixo: 100, TetoOrigem: 1_500})
			if err != nil {
				if c := codigoErroIA(err); c != iagasto.CodigoTetoOrigem && c != iagasto.CodigoTeto {
					t.Error(err)
				}
				return
			}
			mu.Lock()
			aceitas++
			mu.Unlock()
			if err := l.Liquidar(ctx, r, iagasto.Consumo{CustoFixo: 100}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if aceitas != 15 {
		t.Fatalf("aceitas %d, esperado 15 (sub-teto de 1500)", aceitas)
	}
	var soma int64
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT sum(custo_microusd)::bigint FROM ia_gastos WHERE tenant_id = $1`, tid).Scan(&soma); err != nil || soma != 1_500 {
		t.Fatal(soma, err)
	}
	conferirTotaisIA(t, h, "concorrência")
}

func TestIsolamentoIAGastosTotais(t *testing.T) {
	h := setup(t)
	ctxA, l, a := ctxIAGasto(t, h, "IAG Iso A")
	ctxB, _, b := ctxIAGasto(t, h, "IAG Iso B")
	r, err := l.Reservar(ctxA, iagasto.Pedido{Origem: iagasto.OrigemAssistente, CustoFixo: 500})
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Liquidar(ctxA, r, iagasto.Consumo{CustoFixo: 500}); err != nil {
		t.Fatal(err)
	}
	if u, err := l.Uso(ctxB); err != nil || u.GastoMicroUSD != 0 {
		t.Fatalf("B viu o gasto de A: %+v", u)
	}
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM ia_gastos_totais`).Scan(&n); err != nil || n != 0 {
		t.Fatal("RLS: sem empresa não se vê nada", n, err)
	}
	// o app não escreve nos totais, nem os da própria empresa (só os gatilhos)
	for _, sql := range []string{
		`INSERT INTO ia_gastos_totais (tenant_id, dimensao, chave, dia) VALUES (app_tenant(), 'empresa', '', '2026-11-01')`,
		`UPDATE ia_gastos_totais SET custo_microusd = 0`,
		`DELETE FROM ia_gastos_totais`,
		`TRUNCATE ia_gastos_totais`,
	} {
		txEmpresa(t, h, a, false, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, sql); err == nil || !strings.Contains(err.Error(), "permission denied") {
				t.Fatalf("o app não pode: %s (%v)", sql, err)
			}
			return nil
		})
	}
	if u, err := l.Uso(ctxA); err != nil || u.GastoMicroUSD != 500 {
		t.Fatalf("o gasto continua entrando nos totais pelo gatilho: %+v %v", u, err)
	}
	conferirTotaisIA(t, h, "depois das tentativas")
	txEmpresa(t, h, b, false, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM ia_gastos_totais`).Scan(&n); err != nil || n != 0 {
			t.Fatal("B viu totais de A", n, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ia_gastos_totais (tenant_id, dimensao, chave, dia) VALUES ($1, 'empresa', '', '2026-11-01')`, a); err == nil {
			t.Fatal("B não grava total na empresa de A")
		}
		return nil
	})
}

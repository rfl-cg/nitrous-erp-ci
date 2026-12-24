package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acesso/consumo"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
)

func TestAcessoPERM12Concorrencia(t *testing.T) {
	h := setup(t)
	x := montar9(t, h, "Consumo Doze")
	x.limites(linha8(acesso.VendaDiaria, "valor", "31.20", "46.80"))
	x.modo(`{"vendas":"ativo"}`)
	respostas := make(chan resp, 50)
	for range 50 {
		go func() { respostas <- x.vendedor.do("POST", "/v1/vendas", x.pedido("1", "", nil)) }()
	}
	var ids []string
	for range 50 {
		r := <-respostas
		if r.Status == 201 {
			ids = append(ids, r.M()["id"].(string))
		} else if r.Status != 422 {
			t.Errorf("venda: %d %s", r.Status, r.Body)
		}
	}
	if len(ids) != 2 {
		t.Fatalf("passaram %d vendas", len(ids))
	}
	saldo := func(centavos int) {
		if v := contar8(t, h, "SELECT (consumido*100)::int FROM limite_consumos WHERE tenant_id=$1", x.tenant); v != centavos {
			t.Fatalf("saldo %d, esperava %d", v, centavos)
		}
	}
	saldo(3120)
	aprovar := func() resp {
		return x.vendedor.do("POST", "/v1/vendas", x.pedido("1", "", map[string]any{"codigo_gerente": "7070"}))
	}
	r := aprovar()
	expect(t, r, 201)
	expect(t, aprovar(), 409)
	saldo(4680)
	for range 2 {
		expect(t, x.k.dono.do("PUT", "/v1/vendas/"+r.M()["id"].(string)+"/situacao", map[string]any{"situacao_id": x.k.x.sitVen["Cancelada"]}), 200)
		saldo(3120)
	}
	if _, err := h.db.Sys.Exec(context.Background(), "UPDATE limite_consumos SET consumido=0 WHERE tenant_id=$1", x.tenant); err != nil {
		t.Fatal(err)
	}
	txEmpresa(t, h, x.tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		return consumo.ReconciliarConsumos(authctx.With(ctx, authctx.Principal{TenantID: x.tenant, Tipo: "sistema", Nome: "Teste"}), tx)
	})
	saldo(3120)
	if contar8(t, h, "SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND acao='limite_divergencia'", x.tenant) != 1 {
		t.Fatal("faltou auditoria da correção")
	}
}

func TestIsolamentoLimiteConsumosPERM12(t *testing.T) {
	h := setup(t)
	x := montar9(t, h, "Consumo A")
	_, mail := h.empresa("Consumo B")
	b := tenantDe(t, h, mail)
	x.limites(linha8(acesso.VendaDiaria, "valor", "20", "30"))
	x.modo(`{"vendas":"ativo"}`)
	r := x.vendedor.do("POST", "/v1/vendas", x.pedido("1", "", nil))
	expect(t, r, 201)
	txEmpresa(t, h, b, false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, "SELECT (SELECT count(*) FROM limite_consumos)+(SELECT count(*) FROM limite_consumo_eventos)").Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Fatal("B viu consumos de A")
		}
		return nil
	})
	for _, q := range []string{
		"INSERT INTO limite_consumos(tenant_id,usuario_id,chave,periodo) SELECT $1,usuario_id,chave,periodo FROM limite_consumos WHERE tenant_id=$2",
		"INSERT INTO limite_consumo_eventos(tenant_id,usuario_id,chave,periodo,pedido_id,valor,extra) SELECT $1,usuario_id,chave,periodo,pedido_id,valor,extra FROM limite_consumo_eventos WHERE tenant_id=$2",
	} {
		if _, err := h.db.Sys.Exec(context.Background(), q, b, x.tenant); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
			t.Fatalf("FK composta: %v", err)
		}
	}
}

// A data digitada não escolhe o balde: venda retroativa ou futura consome o dia de hoje (Brasília), e o devolvido sai mesmo se o modo mudou.
func TestAcessoPERM12PeriodoEEstornoSemModo(t *testing.T) {
	h := setup(t)
	x := montar9(t, h, "Consumo Periodo")
	x.limites(linha8(acesso.VendaDiaria, "valor", "100", "200"))
	x.modo(`{"vendas":"ativo"}`)
	hoje := br.HojeData().Format(time.DateOnly)
	var ids []string
	for _, d := range []string{"2020-01-15", "2099-12-31"} {
		p := x.pedido("1", "", map[string]any{"data": d})
		r := x.vendedor.do("POST", "/v1/vendas", p)
		expect(t, r, 201)
		ids = append(ids, r.M()["id"].(string))
	}
	if n := contar8(t, h, "SELECT count(*) FROM limite_consumos WHERE tenant_id=$1 AND periodo=$2::date AND consumido=31.20", x.tenant, hoje); n != 1 {
		t.Fatalf("esperava um balde de hoje com R$ 31,20, achei %d", n)
	}
	if n := contar8(t, h, "SELECT count(*) FROM limite_consumos WHERE tenant_id=$1 AND periodo<>$2::date", x.tenant, hoje); n != 0 {
		t.Fatalf("outro dia consumido: %d", n)
	}
	x.modo(`{"vendas":"compat"}`)
	expect(t, x.k.dono.do("PUT", "/v1/vendas/"+ids[0]+"/situacao", map[string]any{"situacao_id": x.k.x.sitVen["Cancelada"]}), 200)
	if v := contar8(t, h, "SELECT (consumido*100)::int FROM limite_consumos WHERE tenant_id=$1", x.tenant); v != 1560 {
		t.Fatalf("saldo %d depois do cancelamento com o modo fora de ativo, esperava 1560", v)
	}
	// a venda cancelada tem a reserva num dia antigo e vazio: reativada, conta hoje (e não no dia antigo)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE limite_consumo_eventos SET periodo='2020-01-15' WHERE pedido_id=$1`, ids[0]); err != nil {
		t.Fatal(err)
	}
	x.modo(`{"vendas":"ativo"}`)
	expect(t, x.vendedor.do("PUT", "/v1/vendas/"+ids[0]+"/situacao", map[string]any{"situacao_id": x.k.x.sitVen["Em aberto"]}), 200)
	if n := contar8(t, h, "SELECT count(*) FROM limite_consumos WHERE tenant_id=$1 AND periodo<>$2::date", x.tenant, hoje); n != 0 {
		t.Fatalf("a venda reativada contou no dia antigo: %d", n)
	}
	if v := contar8(t, h, "SELECT (consumido*100)::int FROM limite_consumos WHERE tenant_id=$1 AND periodo=$2::date", x.tenant, hoje); v != 3120 {
		t.Fatalf("saldo de hoje %d depois de reativar, esperava 3120", v)
	}
}

package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/seguranca"
)

// ANOM-01 (permissoes-v2.md §21): aprovacao_carimbo, aprovacao_circular e delegacao_cadeia. Cada regra com um caso que dispara e um que não.

type cenarioAnom01 struct {
	h          *harness
	admin      *client
	tenant     uuid.UUID
	loja       uuid.UUID
	a, b, c, d uuid.UUID
}

func montarAnom01(t *testing.T, nome string) cenarioAnom01 {
	t.Helper()
	x := novoP22(t, nome)
	pessoa := func(n string) uuid.UUID {
		_, id := x.pessoa(t, n, []string{"cadastros.clientes.ver"})
		return uuid.MustParse(id)
	}
	out := cenarioAnom01{h: x.h, admin: x.admin, tenant: x.tenant, a: pessoa("Ana Carimbo"), b: pessoa("Bia Cruzada"), c: pessoa("Caio Pouco"), d: pessoa("Davi Delega")}
	if err := x.h.db.Sys.QueryRow(t.Context(), `SELECT id FROM lojas WHERE tenant_id = $1 LIMIT 1`, x.tenant).Scan(&out.loja); err != nil {
		t.Fatal(err)
	}
	return out
}

// decidir grava direto n pedidos já decididos (o relógio das decisões é o do banco): pedidos por quem pede, decididos por quem decide, um a
// cada intervalo, terminando em fim.
func (x cenarioAnom01) decidir(t *testing.T, pede, decide uuid.UUID, n int, estado string, fim time.Time, intervalo time.Duration) {
	t.Helper()
	for i := range n {
		if _, err := x.h.db.Sys.Exec(t.Context(), `INSERT INTO aprovacoes (id,tenant_id,loja_id,tipo,alvo_id,valor,estado,solicitante_id,solicitante_usuario_id,decisor_id,decisao_motivo,decidida_em)
			VALUES (gen_random_uuid(),$1,$2,'compra',gen_random_uuid(),10,$3,$4,$4,$5,'motivo',$6)`, x.tenant, x.loja, estado, pede, decide, fim.Add(-time.Duration(i)*intervalo)); err != nil {
			t.Fatal(err)
		}
	}
}

func (x cenarioAnom01) ligar(t *testing.T, limites map[string]int) {
	t.Helper()
	expect(t, x.admin.do("PUT", "/v1/acesso/anomalias/config", map[string]any{"ativa": true, "limites": limites}), 200)
}

func TestAcessoANOM01Carimbo(t *testing.T) {
	x := montarAnom01(t, "Carimbo")
	// decisões coladas na última hora cheia cabem no dia de hoje ou no anterior; a regra lê o dia de uma hora atrás em diante
	fim := time.Now()
	if inicio, _ := br.DataISOEm(br.Hoje(), br.Fuso); fim.Sub(inicio) < time.Hour {
		fim = inicio.Add(-time.Minute)
	}
	x.decidir(t, x.d, x.a, 21, "aprovada", fim, 2*time.Second)  // dispara
	x.decidir(t, x.d, x.b, 21, "aprovada", fim, 10*time.Second) // ritmo de quem lê
	x.decidir(t, x.d, x.c, 20, "rejeitada", fim, time.Second)   // no limite, não passa
	conferir28(t, x.h, x.tenant, seguranca.AprovacaoCarimbo, 0) // desligada por padrão
	x.ligar(t, map[string]int{})
	conferir28(t, x.h, x.tenant, seguranca.AprovacaoCarimbo, 1)
	conferir28(t, x.h, x.tenant, seguranca.AprovacaoCarimbo, 1) // o mesmo fato não repete
	x.ligar(t, map[string]int{"carimbo_segundos": 15})
	conferir28(t, x.h, x.tenant, seguranca.AprovacaoCarimbo, 2) // o limite ajustado vale
}

func TestAcessoANOM01Circular(t *testing.T) {
	x := montarAnom01(t, "Circular")
	agora := time.Now()
	x.decidir(t, x.b, x.a, 4, "aprovada", agora, 0)
	x.decidir(t, x.a, x.b, 3, "aprovada", agora, 0)  // um sentido no limite: não passa
	x.decidir(t, x.a, x.b, 5, "rejeitada", agora, 0) // recusa não é aprovação cruzada
	x.decidir(t, x.c, x.d, 9, "aprovada", agora, 0)  // só num sentido
	x.ligar(t, map[string]int{})
	conferir28(t, x.h, x.tenant, seguranca.AprovacaoCircular, 0)
	x.decidir(t, x.a, x.b, 1, "aprovada", agora, 0)
	conferir28(t, x.h, x.tenant, seguranca.AprovacaoCircular, 1)
	conferir28(t, x.h, x.tenant, seguranca.AprovacaoCircular, 1)
}

func TestAcessoANOM01DelegacaoCadeia(t *testing.T) {
	x := montarAnom01(t, "Cadeia")
	delegar := func(de, para uuid.UUID, inicio, fim string) {
		t.Helper()
		if _, err := x.h.db.Sys.Exec(t.Context(), `INSERT INTO delegacoes (id,tenant_id,de_usuario_id,para_usuario_id,acoes,motivo,inicio,fim,criada_por)
			VALUES (gen_random_uuid(),$1,$2,$3,'{cadastros.clientes.ver}','férias',now()+$4::interval,now()+$5::interval,$2)`, x.tenant, de, para, inicio, fim); err != nil {
			t.Fatal(err)
		}
	}
	delegar(x.b, x.a, "-1 hour", "1 day")
	delegar(x.c, x.a, "-1 hour", "1 day")
	delegar(x.c, x.a, "-1 hour", "2 days") // a mesma pessoa duas vezes conta uma
	delegar(x.d, x.a, "1 day", "2 days")   // ainda não começou
	delegar(x.d, x.a, "-2 days", "-1 day") // já acabou
	x.ligar(t, map[string]int{})
	conferir28(t, x.h, x.tenant, seguranca.DelegacaoCadeia, 0)
	delegar(x.d, x.a, "-1 hour", "1 day")
	conferir28(t, x.h, x.tenant, seguranca.DelegacaoCadeia, 1)
	conferir28(t, x.h, x.tenant, seguranca.DelegacaoCadeia, 1)
}

// Isolamento: os pedidos decididos e as delegações de uma empresa não viram alerta na outra, mesmo com a detecção ligada nas duas.
func TestIsolamentoAnomaliasAprovacoes(t *testing.T) {
	x := montarAnom01(t, "Iso Anom A")
	outra, email := x.h.empresa("Iso Anom B")
	tenantB := tenantDe(t, x.h, email)
	x.decidir(t, x.b, x.a, 25, "aprovada", time.Now(), 0)
	x.decidir(t, x.a, x.b, 5, "aprovada", time.Now(), 0)
	x.ligar(t, map[string]int{})
	expect(t, outra.do("PUT", "/v1/acesso/anomalias/config", map[string]any{"ativa": true, "limites": map[string]any{}}), 200)
	conferir28(t, x.h, x.tenant, seguranca.AprovacaoCircular, 1)
	for _, tipo := range []string{seguranca.AprovacaoCarimbo, seguranca.AprovacaoCircular, seguranca.DelegacaoCadeia} {
		if n := alertas28(t, x.h, tenantB, tipo); n != 0 {
			t.Errorf("%s: a empresa B recebeu %d alerta(s) pelos fatos da A", tipo, n)
		}
	}
	txEmpresa(t, x.h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM aprovacoes) + (SELECT count(*) FROM delegacoes)`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("a empresa B enxerga %d linha(s) da A", n)
		}
		return nil
	})
}

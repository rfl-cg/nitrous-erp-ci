package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/seguranca"
)

// ANOM-01 (permissoes-v2.md §21): aprovacao_carimbo, aprovacao_circular e delegacao_cadeia. Cada regra com um caso que dispara e um que não.

// meio-dia de Brasília num dia fixo: as decisões do teste e o «agora» das regras não dependem de quando ele roda
var agoraAnom01 = time.Date(2026, 3, 12, 15, 0, 0, 0, time.UTC)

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
	t.Cleanup(seguranca.ComRelogio(func() time.Time { return agoraAnom01 }))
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
	fim := agoraAnom01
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
	agora := agoraAnom01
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
	_, id := p22{h: x.h, admin: x.admin, tenant: x.tenant}.pessoa(t, "Eva Delega", []string{"cadastros.clientes.ver"})
	e := uuid.MustParse(id)
	delegar := func(de uuid.UUID, inicio, fim string) {
		t.Helper()
		if _, err := x.h.db.Sys.Exec(t.Context(), `INSERT INTO delegacoes (id,tenant_id,de_usuario_id,para_usuario_id,acoes,motivo,inicio,fim,criada_por)
			VALUES (gen_random_uuid(),$1,$2,$3,'{cadastros.clientes.ver}','férias',now()+$4::interval,now()+$5::interval,$2)`, x.tenant, de, x.a, inicio, fim); err != nil {
			t.Fatal(err)
		}
	}
	mudar := func(de uuid.UUID, sql string) {
		t.Helper()
		if _, err := x.h.db.Sys.Exec(t.Context(), `UPDATE delegacoes SET `+sql+` WHERE tenant_id = $1 AND de_usuario_id = $2`, x.tenant, de); err != nil {
			t.Fatal(err)
		}
	}
	delegar(e, "1 day", "3 days") // agendada, criada antes de todas as outras
	delegar(x.b, "-1 hour", "1 day")
	delegar(x.c, "-1 hour", "1 day")
	delegar(x.c, "-1 hour", "2 days") // a mesma pessoa duas vezes conta uma
	delegar(x.d, "-2 days", "-1 day") // já acabou
	x.ligar(t, map[string]int{})
	conferir28(t, x.h, x.tenant, seguranca.DelegacaoCadeia, 0)
	delegar(x.d, "-1 hour", "1 day")
	conferir28(t, x.h, x.tenant, seguranca.DelegacaoCadeia, 1)
	conferir28(t, x.h, x.tenant, seguranca.DelegacaoCadeia, 1)
	mudar(e, "inicio = now() - interval '1 minute'") // a agendada começa: o conjunto cresceu
	conferir28(t, x.h, x.tenant, seguranca.DelegacaoCadeia, 2)
	mudar(x.d, "revogada_em = now()") // diminuiu: nada de novo
	conferir28(t, x.h, x.tenant, seguranca.DelegacaoCadeia, 2)
}

// O código do gerente no balcão não conta, e um voto com a decisão gravada no mesmo pedido conta uma vez só.
func TestAcessoANOM01OQueContaComoDecisao(t *testing.T) {
	x := montarAnom01(t, "Contagem")
	x.decidir(t, x.d, x.a, 2, "aprovada", agoraAnom01, time.Second)
	if _, err := x.h.db.Sys.Exec(t.Context(), `INSERT INTO aprovacao_votos (tenant_id,aprovacao_id,nivel,usuario_id,aprovado,canal,criado_em)
		SELECT tenant_id, id, 1, decisor_id, true, 'app', decidida_em FROM aprovacoes WHERE tenant_id = $1`, x.tenant); err != nil {
		t.Fatal(err)
	}
	x.decidir(t, x.d, x.b, 3, "aprovada", agoraAnom01, time.Second)
	if _, err := x.h.db.Sys.Exec(t.Context(), `UPDATE aprovacoes SET canal_decisao = 'presencial' WHERE tenant_id = $1 AND decisor_id = $2`, x.tenant, x.b); err != nil {
		t.Fatal(err)
	}
	x.ligar(t, map[string]int{"carimbo_decisoes": 2})
	conferir28(t, x.h, x.tenant, seguranca.AprovacaoCarimbo, 0) // Ana tem 2 (não 4) e Bia nenhuma
	x.decidir(t, x.d, x.a, 1, "aprovada", agoraAnom01.Add(time.Second), 0)
	conferir28(t, x.h, x.tenant, seguranca.AprovacaoCarimbo, 1)
}

// Se os destinatários escolhidos são todos pessoas de quem o alerta fala, os outros administradores também recebem.
func TestAcessoANOM01EnvolvidoNaoRecebeSozinho(t *testing.T) {
	x := montarAnom01(t, "Destino")
	outro, _, _ := usuarioDoGrupo(t, x.h, x.admin, "Outro Admin", []string{"config.grupos", "config.seguranca"})
	dono, segundo := idPessoa26(t, x.admin), idPessoa26(t, outro)
	expect(t, x.admin.do("PUT", "/v1/config/seguranca", map[string]any{"desligados": []string{}, "destinatarios": []string{dono.String()}, "sino": true, "email": true}), 200)
	x.ligar(t, map[string]int{})
	destino := func(tipo string, u uuid.UUID) bool {
		return contar(t, x.h, `SELECT count(*) FROM seguranca_alertas WHERE tenant_id = $1 AND tipo = $2 AND $3 = ANY(destinatarios)`, x.tenant, tipo, u) > 0
	}
	// quem decide é o único destinatário escolhido
	x.decidir(t, x.d, dono, 21, "aprovada", agoraAnom01, time.Second)
	conferir28(t, x.h, x.tenant, seguranca.AprovacaoCarimbo, 1)
	if !destino(seguranca.AprovacaoCarimbo, segundo) || !destino(seguranca.AprovacaoCarimbo, dono) {
		t.Error("o outro administrador devia receber o alerta sobre o único destinatário")
	}
	// o alerta não fala do destinatário escolhido: a escolha vale
	x.decidir(t, x.d, x.a, 21, "aprovada", agoraAnom01, time.Second)
	conferir28(t, x.h, x.tenant, seguranca.AprovacaoCarimbo, 2)
	if n := contar(t, x.h, `SELECT count(*) FROM seguranca_alertas WHERE tenant_id = $1 AND tipo = $2 AND user_id = $3 AND destinatarios = ARRAY[$4::uuid]`,
		x.tenant, seguranca.AprovacaoCarimbo, x.a, dono); n != 1 {
		t.Error("alerta sobre outra pessoa devia ir só ao destinatário escolhido")
	}
}

// Isolamento: os pedidos decididos e as delegações de uma empresa não viram alerta na outra, mesmo com a detecção ligada nas duas.
func TestIsolamentoAnomaliasAprovacoes(t *testing.T) {
	x := montarAnom01(t, "Iso Anom A")
	outra, email := x.h.empresa("Iso Anom B")
	tenantB := tenantDe(t, x.h, email)
	x.decidir(t, x.b, x.a, 25, "aprovada", agoraAnom01, 0)
	x.decidir(t, x.a, x.b, 5, "aprovada", agoraAnom01, 0)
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

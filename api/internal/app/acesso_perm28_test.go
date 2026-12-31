package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acessolog"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/seguranca"
)

// PERM-28 (permissoes-v2.md §21): anomalias com linha de base. Desligada por padrão; cada regra com um caso que dispara e um que não dispara.

func alertas28(t *testing.T, h *harness, tenant uuid.UUID, tipo string) int {
	t.Helper()
	return contar(t, h, `SELECT count(*) FROM seguranca_alertas WHERE tenant_id = $1 AND tipo = $2`, tenant, tipo)
}

func grava28(t *testing.T, h *harness, tenant, usuario uuid.UUID, n int, ev acessolog.EventoAcesso, distintos bool) {
	t.Helper()
	ctx := ctx27(tenant, usuario)
	for range n {
		e := ev
		if distintos {
			e.EntidadeID = uuid.New()
		}
		if err := h.api.Tx(ctx, func(tx pgx.Tx) error { return acessolog.Registrar(ctx, tx, e) }); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAcessoPERM28Anomalias(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	admin, email := h.empresa("Anomalias Loja")
	tenant := tenantDe(t, h, email)
	comum, _ := usuarioNoGrupo(t, h, admin, "Pessoa Anomalia", []string{"cadastros.clientes.ver"})
	idAdmin, idComum := idPessoa26(t, admin), idPessoa26(t, comum)
	outro1, outro2, outro3 := uuid.New(), uuid.New(), uuid.New()
	svc := h.app.Seguranca

	// A cadeia tem relógio monotônico. Primeiro os dias anteriores, em ordem.
	agora := time.Now()
	for d := 5; d >= 1; d-- {
		func() {
			defer acessolog.ComRelogio(func() time.Time { return agora.Add(-time.Duration(d) * 24 * time.Hour) })()
			grava28(t, h, tenant, idAdmin, 12, acessolog.EventoAcesso{Tipo: acessolog.EventoVer, Dominio: "financeiro.receber"}, true)
			if d <= 3 {
				grava28(t, h, tenant, idComum, 1, acessolog.EventoAcesso{Tipo: acessolog.EventoExportar, Dominio: "clientes", Quantidade: acessolog.Quantidade(5000)}, false)
			}
		}()
	}
	// dados: exportação enorme, rajada de recusas e varredura de clientes
	// Uma rajada entre duas rodadas não pode escapar só por ter terminado há mais de 10 min.
	func() {
		defer acessolog.ComRelogio(func() time.Time { return agora.Add(-12 * time.Minute) })()
		grava28(t, h, tenant, outro1, 31, acessolog.EventoAcesso{Tipo: acessolog.EventoNegado, Motivo: "permissao"}, false)
		grava28(t, h, tenant, outro2, 30, acessolog.EventoAcesso{Tipo: acessolog.EventoNegado, Motivo: "permissao"}, false) // no limite, não passa
	}()
	grava28(t, h, tenant, outro1, 1, acessolog.EventoAcesso{Tipo: acessolog.EventoExportar, Dominio: "clientes", Quantidade: acessolog.Quantidade(5000)}, false)
	grava28(t, h, tenant, outro2, 1, acessolog.EventoAcesso{Tipo: acessolog.EventoExportar, Dominio: "clientes", Quantidade: acessolog.Quantidade(500)}, false) // abaixo do mínimo
	grava28(t, h, tenant, outro1, 201, acessolog.EventoAcesso{Tipo: acessolog.EventoVer, Dominio: "clientes"}, true)
	grava28(t, h, tenant, outro3, 200, acessolog.EventoAcesso{Tipo: acessolog.EventoVer, Dominio: "clientes"}, true) // no limite, não passa

	// desligada por padrão: nada nasce
	if n, err := svc.RodarAnomalias(ctx); err != nil || n != 0 {
		t.Fatalf("desligada, a rotina não devia alertar: n=%d err=%v", n, err)
	}
	expect(t, comum.do("GET", "/v1/acesso/anomalias/config", nil), 403)
	expect(t, comum.do("PUT", "/v1/acesso/anomalias/config", map[string]any{"ativa": true, "limites": map[string]any{}}), 403)
	if r := admin.do("GET", "/v1/acesso/anomalias/config", nil); r.Status != 200 || r.M()["ativa"] != false {
		t.Fatalf("padrão desligado: %d %s", r.Status, r.Body)
	}
	expect(t, admin.do("PUT", "/v1/acesso/anomalias/config", map[string]any{"ativa": true, "limites": map[string]any{}}), 200)

	if n, err := svc.RodarAnomalias(ctx); err != nil || n != 3 {
		t.Fatalf("ligada: devia nascer exportacao_volume, negacoes_rajada e clientes_varredura (3), nasceram %d (err=%v)", n, err)
	}
	for _, tipo := range []string{seguranca.ExportacaoVolume, seguranca.NegacoesRajada, seguranca.ClientesVarredura} {
		if n := alertas28(t, h, tenant, tipo); n != 1 {
			t.Errorf("%s: %d alertas, esperava 1 (só a pessoa acima do limite)", tipo, n)
		}
	}
	// o mesmo fato não alerta de novo
	if n, err := svc.RodarAnomalias(ctx); err != nil || n != 0 {
		t.Fatalf("repetir a rotina não pode duplicar: n=%d err=%v", n, err)
	}
	// o ajuste do limite vale: com o mínimo em 400, quem exportou 500 passa a disparar
	expect(t, admin.do("PUT", "/v1/acesso/anomalias/config", map[string]any{"ativa": true, "limites": map[string]any{"exportacao_minimo": 400}}), 200)
	if n, _ := svc.RodarAnomalias(ctx); n != 1 || alertas28(t, h, tenant, seguranca.ExportacaoVolume) != 2 {
		t.Fatalf("com o mínimo em 400 a exportação de 500 devia alertar: n=%d", n)
	}

	// linha de base: quem exporta 5.000 por dia só alerta acima de 3 × p95 (15.000)
	if err := svc.RodarBasesAnomalias(ctx); err != nil {
		t.Fatal(err)
	}
	var p95 float64
	if err := h.db.Sys.QueryRow(ctx, `SELECT p95 FROM anomalias_base WHERE tenant_id = $1 AND usuario_id = $2 AND metrica = 'exportacao_dia'`, tenant, idComum).Scan(&p95); err != nil || p95 != 5000 {
		t.Fatalf("p95 da base: %v err=%v", p95, err)
	}
	grava28(t, h, tenant, idComum, 1, acessolog.EventoAcesso{Tipo: acessolog.EventoExportar, Dominio: "clientes", Quantidade: acessolog.Quantidade(6000)}, false)
	antes := alertas28(t, h, tenant, seguranca.ExportacaoVolume)
	svc.RodarAnomalias(ctx)
	if alertas28(t, h, tenant, seguranca.ExportacaoVolume) != antes {
		t.Fatalf("6.000 está abaixo de 3 × p95 (15.000): não devia alertar")
	}
	grava28(t, h, tenant, idComum, 1, acessolog.EventoAcesso{Tipo: acessolog.EventoExportar, Dominio: "clientes", Quantidade: acessolog.Quantidade(12000)}, false) // 18.000 no dia
	svc.RodarAnomalias(ctx)
	if alertas28(t, h, tenant, seguranca.ExportacaoVolume) != antes+1 {
		t.Fatalf("18.000 passa de 3 × p95: devia alertar")
	}

	// horário fora do padrão: 60 acessos em 5 dias, sempre na mesma hora de outros dias da semana; agora cai numa posição sem marca
	if err := svc.RodarBasesAnomalias(ctx); err != nil {
		t.Fatal(err)
	}
	grava28(t, h, tenant, idAdmin, 1, acessolog.EventoAcesso{Tipo: acessolog.EventoVer, Dominio: "financeiro.receber"}, true)
	svc.RodarAnomalias(ctx)
	if n := alertas28(t, h, tenant, seguranca.AcessoForaPadrao); n != 1 {
		t.Fatalf("acesso fora do padrão devia alertar uma vez: %d", n)
	}
	// quem não tem base (outro1) não dispara essa regra, e a trilha continua íntegra
	if v := verificar27(t, h, tenant, agora.Add(-7*24*time.Hour), agora.Add(time.Hour)); !v.Integro {
		t.Fatalf("a cadeia quebrou: %+v", v)
	}
}

// Isolamento: a empresa B não lê nem grava a configuração e as bases de anomalias da A.
func TestIsolamentoAnomalias(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	adminA, emailA := h.empresa("Anom Iso A")
	_, emailB := h.empresa("Anom Iso B")
	tenantA, tenantB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	idA := idPessoa26(t, adminA)
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO anomalias_config (tenant_id, ativa) VALUES ($1, true)`, tenantA); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO anomalias_base (tenant_id, usuario_id, metrica, p95) VALUES ($1, $2, 'exportacao_dia', 10)`, tenantA, idA); err != nil {
		t.Fatal(err)
	}
	txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		for _, tabela := range []string{"anomalias_config", "anomalias_base"} {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("a empresa B enxerga %d linha(s) de %s da A", n, tabela)
			}
		}
		for _, sql := range []string{
			`INSERT INTO anomalias_config (tenant_id, ativa) VALUES ('` + tenantA.String() + `', false)`,
			`INSERT INTO anomalias_base (tenant_id, usuario_id, metrica) VALUES ('` + tenantB.String() + `', '` + idA.String() + `', 'horarios')`, // a pessoa é da A: a FK composta recusa
		} {
			if _, err := tx.Exec(ctx, `SAVEPOINT s`); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, sql); err == nil {
				t.Errorf("a empresa B gravou na A (ou usou a pessoa dela): %s", sql)
			}
			if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT s`); err != nil {
				return err
			}
		}
		return nil
	})
}

func conferir28(t *testing.T, h *harness, tenant uuid.UUID, tipo string, esperado int) {
	t.Helper()
	if _, err := h.app.Seguranca.RodarAnomalias(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := alertas28(t, h, tenant, tipo); n != esperado {
		t.Fatalf("%s: %d alertas, esperava %d", tipo, n, esperado)
	}
}

func TestAcessoPERM28Fatiamento(t *testing.T) {
	h := setup(t)
	x := montar9(t, h, "Fatiamento")
	x.limites(linha8(acesso.LimiteValorMaxPedido, "valor", "16.00", "20.00"))
	x.modo(`{"vendas":"ativo"}`)
	expect(t, x.k.dono.do("PUT", "/v1/acesso/anomalias/config", map[string]any{"ativa": true, "limites": map[string]int{}}), 200)
	for i := 1; i <= 3; i++ {
		expect(t, x.vendedor.do("POST", "/v1/vendas", x.pedido("1", "", nil)), 201)
		conferir28(t, h, x.tenant, seguranca.LimiteFatiamento, i/3)
	}
	conferir28(t, h, x.tenant, seguranca.LimiteFatiamento, 1)
}

func TestAcessoPERM28Comissao(t *testing.T) {
	x := novoP22(t, "Comissão e devolução")
	f := montarComissoes(t, x.h, x.admin)
	expect(t, x.admin.do("PUT", "/v1/acesso/anomalias/config", map[string]any{"ativa": true, "limites": map[string]int{"cancelamentos": 1}}), 200)
	expect(t, fechar(t, x.admin, "2020-03-01", "2020-03-31", f.ana), 201)
	conferir28(t, x.h, x.tenant, seguranca.CancelamentoPosComissao, 0)
	expect(t, x.admin.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": f.v1, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 201)
	conferir28(t, x.h, x.tenant, seguranca.CancelamentoPosComissao, 1)
}

func TestAcessoPERM28AparelhoEPermissao(t *testing.T) {
	x := novoP22(t, "Aparelho e permissão")
	_, uid := x.pessoa(t, "Usuário", []string{"cadastros.clientes.ver"})
	u := uuid.MustParse(uid)
	expect(t, x.admin.do("PUT", "/v1/acesso/anomalias/config", map[string]any{"ativa": true, "limites": map[string]int{}}), 200)
	const acao = "cadastros.clientes.exportar"
	expect(t, x.ajustar(t, x.admin, uid, acao, "liga"), 200)
	for i, horas := range []int{25, 1} {
		ap := uuid.New()
		if _, err := x.h.db.Sys.Exec(t.Context(), `INSERT INTO sessoes_aparelhos (id,tenant_id,usuario_id,impressao,criado_em) VALUES ($1,$2,$3,decode(repeat($4::text,32),'hex'),now()-make_interval(hours=>$5))`, ap, x.tenant, u, []string{"ab", "cd"}[i], horas); err != nil {
			t.Fatal(err)
		}
		ctx := authctx.With(t.Context(), authctx.Principal{TenantID: x.tenant, UserID: u, Tipo: "usuario", Canal: "api", AparelhoID: ap})
		if err := x.h.api.Tx(ctx, func(tx pgx.Tx) error {
			return acessolog.Registrar(ctx, tx, acessolog.EventoAcesso{Tipo: acessolog.EventoExportar, Dominio: "clientes"})
		}); err != nil {
			t.Fatal(err)
		}
		conferir28(t, x.h, x.tenant, seguranca.AparelhoNovoExportacao, i)
	}
	conferir28(t, x.h, x.tenant, seguranca.PermissaoJanela, 0)
	expect(t, x.ajustar(t, x.admin, uid, acao, ""), 200)
	conferir28(t, x.h, x.tenant, seguranca.PermissaoJanela, 1)
}

func TestAcessoPERM28TetoAntesDoDia10(t *testing.T) {
	h := setup(t)
	x := montar9(t, h, "Teto dez")
	const chave = "vendas.desconto_mensal_valor"
	x.limites(linha8(chave, "valor", "", "100.00"))
	u := uuid.MustParse(x.vendedorID)
	if _, err := h.db.Sys.Exec(t.Context(), `INSERT INTO limite_consumos (tenant_id,usuario_id,chave,periodo,consumido) VALUES ($1,$2,$3,'2026-03-01',0)`, x.tenant, u, chave); err != nil {
		t.Fatal(err)
	}
	ctx := authctx.With(t.Context(), authctx.Principal{TenantID: x.tenant, UserID: u, Tipo: "usuario", Canal: "api"})
	achados := func(dia int, consumido string) int {
		if _, err := h.db.Sys.Exec(t.Context(), `UPDATE limite_consumos SET consumido=$1 WHERE tenant_id=$2 AND usuario_id=$3 AND chave=$4`, consumido, x.tenant, u, chave); err != nil {
			t.Fatal(err)
		}
		var n int
		agora := time.Date(2026, 3, dia, 15, 0, 0, 0, time.UTC)
		if err := h.api.Tx(ctx, func(tx pgx.Tx) error {
			a, err := seguranca.AchadosTeto(ctx, tx, seguranca.LimitesAnomalia{TetoPct: 80}, agora)
			n = len(a)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := achados(5, "85.00"); n != 1 {
		t.Errorf("dia 5 com 85%% do teto: %d achados, esperava 1", n)
	}
	if n := achados(5, "70.00"); n != 0 {
		t.Errorf("dia 5 com 70%% do teto: %d achados, esperava 0", n)
	}
	if n := achados(10, "85.00"); n != 0 {
		t.Errorf("dia 10 com 85%% do teto: %d achados, esperava 0 (a regra só vale antes do dia 10)", n)
	}
}

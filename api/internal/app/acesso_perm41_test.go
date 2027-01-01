package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acessolog"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/metricas"
	"nitrous/api/internal/seguranca"
)

// PERM-41: relatório de uso de IA que bate com ia_gastos, métricas de IA do §28 e as anomalias ia_gasto_pico e ia_sondagem.

func gasto41(t *testing.T, x p22, usuario uuid.UUID, diasAtras int, micro int64, estado string) {
	t.Helper()
	txEmpresa(t, x.h, x.tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO ia_gastos(id,dia,usuario_id,origem,modelo,estado,custo_microusd,tokens_entrada,tokens_saida)
			VALUES(gen_random_uuid(),(now() AT TIME ZONE 'America/Sao_Paulo')::date - $2::int,$1,'assistente','fake',$3,$4,10,5)`, usuario, diasAtras, estado, micro)
		return err
	})
}

func TestAcessoPERM41GastoPico(t *testing.T) {
	x := novoP22(t, "Pico IA")
	ctx := context.Background()
	a, _ := x.pessoa(t, "Pessoa Habitual", []string{"ia.usar"})
	b, _ := x.pessoa(t, "Pessoa Sem Base", []string{"ia.usar"})
	c, _ := x.pessoa(t, "Pessoa Abaixo", []string{"ia.usar"})
	ua, ub, uc := idPessoa26(t, a), idPessoa26(t, b), idPessoa26(t, c)
	for d := 1; d <= 10; d++ {
		gasto41(t, x, ua, d, 400_000, "liquidado") // p95 = 400.000 → limite 5 × = 2.000.000
	}
	gasto41(t, x, ua, 0, 1_500_000, "liquidado") // abaixo de 5 × p95: não dispara
	gasto41(t, x, ub, 0, 600_000, "liquidado")   // sem base: vale o piso (500.000) e dispara
	gasto41(t, x, uc, 0, 400_000, "liquidado")   // abaixo do piso: não dispara
	gasto41(t, x, uc, 0, 9_000_000, "reservado") // reserva não é gasto: não conta
	svc := x.h.app.Seguranca

	if n, err := svc.RodarAnomalias(ctx); err != nil || n != 0 {
		t.Fatalf("desligada, nada nasce: n=%d err=%v", n, err)
	}
	expect(t, x.admin.do("PUT", "/v1/acesso/anomalias/config", map[string]any{"ativa": true, "limites": map[string]any{}}), 200)
	if n, err := svc.RodarAnomalias(ctx); err != nil || n != 1 {
		t.Fatalf("só a pessoa sem base acima do piso devia disparar (1): n=%d err=%v", n, err)
	}
	if n := alertas28(t, x.h, x.tenant, seguranca.IAGastoPico); n != 1 {
		t.Fatalf("ia_gasto_pico: %d alertas, esperava 1", n)
	}
	if n, _ := svc.RodarAnomalias(ctx); n != 0 {
		t.Fatalf("o mesmo fato não alerta de novo: %d", n)
	}
	// 2.100.000 passa de 5 × p95 (2.000.000): dispara
	gasto41(t, x, ua, 0, 600_000, "liquidado")
	if n, _ := svc.RodarAnomalias(ctx); n != 1 || alertas28(t, x.h, x.tenant, seguranca.IAGastoPico) != 2 {
		t.Fatalf("2,10 USD passa de 5 × p95: devia alertar: n=%d", n)
	}
	// o limite é da empresa: com o piso em US$ 5, ninguém dispara de novo
	expect(t, x.admin.do("PUT", "/v1/acesso/anomalias/config", map[string]any{"ativa": true, "limites": map[string]any{"ia_gasto_minimo": 5_000_000}}), 200)
	gasto41(t, x, uc, 0, 500_000, "liquidado") // 0,9 USD: abaixo dos dois pisos
	if n, _ := svc.RodarAnomalias(ctx); n != 0 {
		t.Fatalf("abaixo do piso configurado: %d", n)
	}
}

func TestAcessoPERM41Sondagem(t *testing.T) {
	x := novoP22(t, "Sondagem IA")
	ctx := context.Background()
	a, _ := x.pessoa(t, "Pessoa Sonda", []string{"ia.usar"})
	b, _ := x.pessoa(t, "Pessoa Limite", []string{"ia.usar"})
	c, _ := x.pessoa(t, "Pessoa Outra Recusa", []string{"ia.usar"})
	ia := acessolog.EventoAcesso{Tipo: acessolog.EventoNegado, Dominio: "ia.consultar_contas_pagar", Motivo: "ia_ferramenta_fora_do_perfil"}
	grava28(t, x.h, x.tenant, idPessoa26(t, a), 11, ia, false)
	grava28(t, x.h, x.tenant, idPessoa26(t, b), 10, ia, false) // no limite: não passa
	// 11 recusas comuns de permissão (não são de IA) caem na outra regra, não nesta
	grava28(t, x.h, x.tenant, idPessoa26(t, c), 11, acessolog.EventoAcesso{Tipo: acessolog.EventoNegado, Dominio: "clientes", Motivo: "permissao"}, false)
	expect(t, x.admin.do("PUT", "/v1/acesso/anomalias/config", map[string]any{"ativa": true, "limites": map[string]any{}}), 200)
	if _, err := x.h.app.Seguranca.RodarAnomalias(ctx); err != nil {
		t.Fatal(err)
	}
	if n := alertas28(t, x.h, x.tenant, seguranca.IASondagem); n != 1 {
		t.Fatalf("ia_sondagem: %d alertas, esperava 1 (só quem passou de 10)", n)
	}
	if n, _ := x.h.app.Seguranca.RodarAnomalias(ctx); n != 0 {
		t.Fatalf("o mesmo fato não alerta de novo: %d", n)
	}
}

// A recusa de ferramenta fora do perfil vira métrica e linha da trilha (só código), e quem só filtra a lista não conta.
func TestAcessoPERM41RecusaMedida(t *testing.T) {
	x := novoP22(t, "Recusa IA")
	pessoa, _ := x.pessoa(t, "Pessoa Recusa", []string{"ia.usar"})
	u := idPessoa26(t, pessoa)
	pctx := ctx27(x.tenant, u)
	t.Cleanup(func() { acessolog.UsarBanco(nil) })
	acessolog.UsarBanco(x.h.api)
	acesso.AnotarRecusaIA(pctx, acesso.IATipoFerramenta, "consultar_contas_pagar", apperr.Forbidden("ferramenta_fora_do_perfil"))
	acesso.AnotarRecusaIA(pctx, acesso.IATipoFerramenta, "outra", apperr.Forbidden("sem permissão")) // outro erro: ignora
	acesso.AnotarRecusaIA(pctx, acesso.IATipoFerramenta, "outra", nil)
	if _, err := acessolog.Descarregar(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := contar(t, x.h, `SELECT count(*) FROM acesso_log WHERE tenant_id=$1 AND usuario_id=$2 AND evento='negado' AND dominio='ia.consultar_contas_pagar' AND motivo='ia_ferramenta_fora_do_perfil'`, x.tenant, u); n != 1 {
		t.Fatalf("a recusa devia entrar na trilha uma vez: %d", n)
	}
	if n := contar(t, x.h, `SELECT count(*) FROM acesso_log WHERE tenant_id=$1 AND usuario_id=$2 AND evento='negado'`, x.tenant, u); n != 1 {
		t.Fatalf("erro de outro tipo não entra na trilha: %d", n)
	}
	saida := metricas.Coletar()
	for _, nome := range []string{"nitrous_ia_ferramenta_recusada_total{", "nitrous_ia_reserva_segundos", "nitrous_ia_teto_recusas_total"} {
		if nome == "nitrous_ia_teto_recusas_total" {
			acesso.MedirTetoIA("pessoa", "app")
			saida = metricas.Coletar()
		}
		if !strings.Contains(saida, nome) {
			t.Errorf("faltou a métrica %s", nome)
		}
	}
	if strings.Contains(saida, u.String()) || strings.Contains(saida, "consultar_contas_pagar") {
		t.Fatal("rótulo de métrica com pessoa ou nome de ferramenta")
	}
}

// Os totais do relatório batem com ia_gastos; grupos sobrepostos somam mais que o total (a pessoa está nos dois), nunca o total some pela metade;
// nenhuma conversa aparece.
func TestAcessoPERM41TotaisBatem(t *testing.T) {
	x := novoP22(t, "Totais IA")
	g1 := x.grupo(t, "Vendas Totais", "papel", []string{"vendas.vendas.ver"}, nil)
	g2 := x.grupo(t, "Caixa Totais", "papel", []string{"vendas.vendas.ver"}, nil)
	a, _ := x.pessoa(t, "Ana Totais", []string{"ia.usar"})
	b, _ := x.pessoa(t, "Beto Totais", []string{"ia.usar"})
	ua, ub := idPessoa26(t, a), idPessoa26(t, b)
	txEmpresa(t, x.h, x.tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		for _, l := range []struct {
			u      uuid.UUID
			micro  int64
			estado string
			grupos []uuid.UUID
		}{{ua, 100, "liquidado", nil}, {ua, 200, "liquidado", nil}, {ub, 300, "liquidado", nil}, {ub, 7_000, "reservado", nil}} {
			l.grupos = []uuid.UUID{uuid.MustParse(g1), uuid.MustParse(g2)}
			if _, err := tx.Exec(ctx, `INSERT INTO ia_gastos(id,dia,usuario_id,origem,modelo,estado,custo_microusd,tokens_entrada,tokens_saida,grupos)
				VALUES(gen_random_uuid(),'2026-01-02',$1,'assistente','fake',$2,$3,10,5,$4)`, l.u, l.estado, l.micro, l.grupos); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO ia_gastos(id,dia,origem,modelo,estado,custo_microusd) VALUES(gen_random_uuid(),'2026-01-03','resumo','fake','liquidado',50)`)
		return err
	})
	var real int64
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT sum(custo_microusd) FROM ia_gastos WHERE tenant_id=$1 AND estado='liquidado'`, x.tenant).Scan(&real); err != nil || real != 650 {
		t.Fatalf("soma real: %d %v", real, err)
	}
	for _, agr := range []string{"pessoa", "canal", "origem"} {
		r := x.admin.do("GET", "/v1/ia/uso/relatorio?de=2026-01-01&ate=2026-01-31&agrupar="+agr, nil)
		expect(t, r, 200)
		var soma int64
		for _, it := range r.M()["itens"].([]any) {
			soma += int64(it.(map[string]any)["custo_microusd"].(float64))
		}
		if int64(r.M()["total_microusd"].(float64)) != real || soma != real {
			t.Fatalf("agrupar=%s: total %v e soma dos itens %d, esperava %d", agr, r.M()["total_microusd"], soma, real)
		}
		if agr == "pessoa" && len(r.M()["itens"].([]any)) != 3 { // Ana, Beto e «Sistema»
			t.Fatalf("pessoa: %s", r.Body)
		}
	}
	r := x.admin.do("GET", "/v1/ia/uso/relatorio?de=2026-01-01&ate=2026-01-31&agrupar=grupo", nil)
	expect(t, r, 200)
	var soma int64
	for _, it := range r.M()["itens"].([]any) {
		soma += int64(it.(map[string]any)["custo_microusd"].(float64))
	}
	if int64(r.M()["total_microusd"].(float64)) != real || soma != 2*600+50 { // as duas pessoas estão nos dois grupos; o resumo, em «Sem grupo»
		t.Fatalf("grupo sobreposto: total %v, soma %d, %s", r.M()["total_microusd"], soma, r.Body)
	}
	// só agregado: o corpo não traz conversa nem texto de pessoa além do rótulo pedido
	for _, proibido := range []string{"mensagem", "conteudo", "conversa", "pergunta", "resposta"} {
		if strings.Contains(strings.ToLower(string(r.Body)), proibido) {
			t.Fatalf("o relatório vazou %q: %s", proibido, r.Body)
		}
	}
	// quem não tem ia.ver nem config.ia não vê o relatório (o MCP `uso_ia` chama o mesmo service; o TestAcessoPERM41 compara os dois)
	sem, _ := x.pessoa(t, "Sem Relatório", []string{"ia.usar"})
	expect(t, sem.do("GET", "/v1/ia/uso/relatorio", nil), 403)
}

// PERM-41b: os dias sem gasto contam zero no p95; quem gasta muito em um dia só não vira a própria régua.
func TestAcessoPERM41bDiasSemGastoContamZero(t *testing.T) {
	x := novoP22(t, "Pico zero IA")
	a, _ := x.pessoa(t, "Pessoa Esporádica", []string{"ia.usar"})
	u := idPessoa26(t, a)
	gasto41(t, x, u, 3, 2_000_000, "liquidado") // um dia só nos 30: p95 = 0 (só contando os dias com gasto seria 2.000.000)
	gasto41(t, x, u, 0, 600_000, "liquidado")   // acima do piso: dispara
	expect(t, x.admin.do("PUT", "/v1/acesso/anomalias/config", map[string]any{"ativa": true, "limites": map[string]any{}}), 200)
	if n, err := x.h.app.Seguranca.RodarAnomalias(context.Background()); err != nil || n != 1 {
		t.Fatalf("o dia sem gasto conta zero: n=%d err=%v", n, err)
	}
}

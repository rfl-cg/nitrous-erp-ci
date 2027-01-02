package app_test

// CD-41: tetos e desligamentos de IA do console. Nenhuma chamada paga: o «provedor» dos testes só conta quantas vezes foi chamado.

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/assistente"
	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

type provedorContado struct{ chamadas atomic.Int32 }

func (p *provedorContado) Name() string         { return "contado" }
func (p *provedorContado) DefaultModel() string { return "fake" }
func (p *provedorContado) Chat(context.Context, ai.Request) (ai.Response, error) {
	p.chamadas.Add(1)
	return ai.Response{Text: "ok", Model: "fake", Usage: ai.Usage{InputTokens: 10, OutputTokens: 5}}, nil
}

type cenarioLimitesIA struct {
	h      *harness
	dono   *client
	ledger *iagasto.Ledger
	a, b   uuid.UUID
	ctxA   context.Context
	ctxB   context.Context
}

func novoCenarioLimitesIA(t *testing.T) cenarioLimitesIA {
	t.Helper()
	h := setupConsole(t)
	if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE plataforma_ia_limites`); err != nil {
		t.Fatal(err)
	}
	x := cenarioLimitesIA{h: h, dono: donoComDuasEtapas(t, h), ledger: iagasto.New(h.api)}
	_, ea := h.empresa("Empresa IA A")
	_, eb := h.empresa("Empresa IA B")
	x.a, x.b = tenantDe(t, h, ea), tenantDe(t, h, eb)
	ctx := func(id uuid.UUID) context.Context {
		return authctx.With(context.Background(), authctx.Principal{TenantID: id, Tipo: "sistema", TodasLojas: true})
	}
	x.ctxA, x.ctxB = ctx(x.a), ctx(x.b)
	return x
}

func (x cenarioLimitesIA) geral(t *testing.T, teto any, parada bool, funcoes []string, versao int) resp {
	t.Helper()
	return x.dono.do("PUT", "/v1/plataforma/ia-limites", map[string]any{"teto_mensal_usd": teto, "parada_total": parada, "funcoes_paradas": funcoes, "versao": versao, "motivo": "Controle de gasto do teste"})
}

func (x cenarioLimitesIA) empresa(t *testing.T, id uuid.UUID, teto any, versao int) resp {
	t.Helper()
	return x.dono.do("PUT", "/v1/plataforma/ia-limites/empresas/"+id.String(), map[string]any{"teto_diario_usd": teto, "versao": versao, "motivo": "Controle de gasto do teste"})
}

// gastar reserva e liquida um valor fixo (sem provedor).
func (x cenarioLimitesIA) gastar(t *testing.T, ctx context.Context, origem string, micro int64) error {
	t.Helper()
	r, err := x.ledger.Reservar(ctx, iagasto.Pedido{Origem: origem, Modelo: "fake", CustoFixo: micro})
	if err != nil {
		return err
	}
	if err := x.ledger.Liquidar(ctx, r, iagasto.Consumo{Provedor: "fake", Modelo: "fake", CustoFixo: micro}); err != nil {
		t.Fatal(err)
	}
	return nil
}

func codigoIA(err error) string {
	if e, ok := err.(*apperr.Error); ok {
		return e.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func (x cenarioLimitesIA) chamar(ctx context.Context, p *provedorContado, origem string) error {
	_, err := assistente.ProvedorComTeto(p, x.ledger, origem).Chat(ctx, ai.Request{System: "s", MaxTokens: 10, Messages: []ai.Message{{Role: ai.User, Content: "oi"}}})
	return err
}

func TestIALimitesSemLinhaNadaMuda(t *testing.T) {
	x := novoCenarioLimitesIA(t)
	p := &provedorContado{}
	for _, o := range []string{iagasto.OrigemAssistente, iagasto.OrigemVoz, iagasto.OrigemResumo, iagasto.OrigemFachada, iagasto.OrigemLerPedido, iagasto.OrigemAtendimento} {
		if err := x.chamar(x.ctxA, p, o); err != nil {
			t.Fatalf("%s: %v", o, err)
		}
	}
	// o teto continua o da empresa (US$ 1,00) e a soma de todas as empresas não é consultada
	u, err := x.ledger.Uso(x.ctxA)
	if err != nil || u.TetoMicroUSD != iagasto.TetoPadraoMicroUSD {
		t.Fatalf("uso: %+v %v", u, err)
	}
	txEmpresa(t, x.h, x.a, false, func(ctx context.Context, tx pgx.Tx) error {
		var soma, diario, mensal *int64
		var parada bool
		if err := tx.QueryRow(ctx, `SELECT parada_total, teto_diario_microusd, teto_mensal_microusd, gasto_mes_microusd FROM app_ia_plataforma(current_date)`).Scan(&parada, &diario, &mensal, &soma); err != nil {
			return err
		}
		if parada || diario != nil || mensal != nil || soma != nil {
			t.Fatalf("sem limite: %v %v %v %v", parada, diario, mensal, soma)
		}
		return nil
	})
	if n := contar(t, x.h, `SELECT count(*) FROM plataforma_ia_limites`); n != 0 {
		t.Fatalf("nenhuma linha deveria existir: %d", n)
	}
}

func TestIATetoDeTodasAsEmpresasRecusaAntesDoProvedor(t *testing.T) {
	x := novoCenarioLimitesIA(t)
	if err := x.gastar(t, x.ctxA, iagasto.OrigemAssistente, 400_000); err != nil {
		t.Fatal(err)
	}
	expect(t, x.geral(t, 0.4, false, nil, 0), 200)
	p := &provedorContado{}
	for _, ctx := range []context.Context{x.ctxA, x.ctxB} {
		if c := codigoIA(x.chamar(ctx, p, iagasto.OrigemAssistente)); c != iagasto.CodigoTetoPlataforma {
			t.Fatalf("código %q", c)
		}
	}
	if p.chamadas.Load() != 0 {
		t.Fatal("o provedor não pode ser chamado acima do teto")
	}
	expect(t, x.geral(t, nil, false, nil, 1), 200)
	if err := x.chamar(x.ctxB, p, iagasto.OrigemAssistente); err != nil || p.chamadas.Load() != 1 {
		t.Fatalf("sem teto volta a responder: %v", err)
	}
}

func TestIATetoDeTodasAsEmpresasNaoPassaComDuasReservasAoMesmoTempo(t *testing.T) {
	x := novoCenarioLimitesIA(t)
	expect(t, x.geral(t, 0.5, false, nil, 0), 200)
	var ok atomic.Int32
	var wg sync.WaitGroup
	for i := range 8 {
		ctx := []context.Context{x.ctxA, x.ctxB}[i%2]
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := x.ledger.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemAssistente, Modelo: "fake", CustoFixo: 300_000}); err == nil {
				ok.Add(1)
			} else if codigoIA(err) != iagasto.CodigoTetoPlataforma {
				t.Errorf("erro inesperado: %v", err)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 1 {
		t.Fatalf("só uma reserva cabe no teto: %d", ok.Load())
	}
}

func TestIATetoDaEmpresaValeOMenorENaoAfetaAOutra(t *testing.T) {
	x := novoCenarioLimitesIA(t)
	expect(t, x.empresa(t, x.a, 0.2, 0), 200)
	if c := codigoIA(x.gastar(t, x.ctxA, iagasto.OrigemAssistente, 300_000)); c != iagasto.CodigoTeto {
		t.Fatalf("A: %q", c)
	}
	if err := x.gastar(t, x.ctxB, iagasto.OrigemAssistente, 300_000); err != nil {
		t.Fatalf("B não é afetada: %v", err)
	}
	ua, err := x.ledger.Uso(x.ctxA)
	if err != nil || ua.TetoMicroUSD != 200_000 {
		t.Fatalf("A mostra o teto que vale: %+v %v", ua, err)
	}
	if n := contar(t, x.h, `SELECT count(*) FROM ia_config`); n != 0 {
		t.Fatal("a configuração da empresa não pode ser escrita")
	}
	// teto do sistema maior que o da empresa: vale o da empresa
	expect(t, x.empresa(t, x.a, 50, 1), 200)
	if c := codigoIA(x.gastar(t, x.ctxA, iagasto.OrigemAssistente, 960_000)); c != iagasto.CodigoTeto {
		t.Fatalf("o teto da empresa continua: %q", c)
	}
	if u, _ := x.ledger.Uso(x.ctxA); u.TetoMicroUSD != iagasto.TetoPadraoMicroUSD {
		t.Fatalf("teto: %d", u.TetoMicroUSD)
	}
}

func TestIADesligarUmaFuncaoEDesligarTudo(t *testing.T) {
	x := novoCenarioLimitesIA(t)
	expect(t, x.geral(t, nil, false, []string{"fachada"}, 0), 200)
	p := &provedorContado{}
	if c := codigoIA(x.chamar(x.ctxA, p, iagasto.OrigemFachada)); c != iagasto.CodigoDesligada {
		t.Fatalf("fachada: %q", c)
	}
	if err := x.chamar(x.ctxA, p, iagasto.OrigemAssistente); err != nil {
		t.Fatalf("as outras seguem: %v", err)
	}
	expect(t, x.geral(t, nil, true, []string{"fachada"}, 1), 200)
	for _, o := range []string{iagasto.OrigemAssistente, iagasto.OrigemResumo, iagasto.OrigemVoz} {
		if c := codigoIA(x.chamar(x.ctxB, p, o)); c != iagasto.CodigoDesligada {
			t.Fatalf("%s com tudo parado: %q", o, c)
		}
	}
	if p.chamadas.Load() != 1 {
		t.Fatalf("chamadas ao provedor: %d", p.chamadas.Load())
	}
}

func TestIALimitesDoConsoleVersaoAuditoriaEAcesso(t *testing.T) {
	x := novoCenarioLimitesIA(t)
	auditorias := func(acao string) int {
		return contar(t, x.h, `SELECT count(*) FROM plataforma_auditoria WHERE acao = $1`, acao)
	}
	expect(t, x.geral(t, 10, false, nil, 0), 200)
	// reenvio do mesmo pedido: nada muda, nada é auditado
	expect(t, x.geral(t, 10, false, nil, 0), 200)
	if auditorias("ia.limite_geral") != 1 {
		t.Fatalf("auditorias: %d", auditorias("ia.limite_geral"))
	}
	// tela desatualizada
	expect(t, x.geral(t, 20, false, nil, 0), 409)
	expect(t, x.geral(t, 10, true, nil, 1), 200)
	expect(t, x.geral(t, 10, false, nil, 2), 200)
	if auditorias("ia.parar") != 1 || auditorias("ia.retomar") != 1 {
		t.Fatal("parar e retomar têm registro próprio")
	}
	expect(t, x.empresa(t, x.a, 2, 0), 200)
	expect(t, x.empresa(t, x.a, 3, 0), 409)
	expect(t, x.empresa(t, x.a, 2, 0), 200)
	if n := contar(t, x.h, `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'ia.limite_empresa' AND empresa_id = $1 AND alvo_nome = 'Empresa IA A' AND motivo = 'Controle de gasto do teste'`, x.a); n != 1 {
		t.Fatalf("auditoria da empresa: %d", n)
	}
	// limpar um teto que nunca existiu não cria linha
	expect(t, x.empresa(t, x.b, nil, 0), 200)
	if n := contar(t, x.h, `SELECT count(*) FROM plataforma_ia_limites WHERE empresa_id = $1`, x.b); n != 0 {
		t.Fatal("não deveria gravar")
	}
	expect(t, x.empresa(t, uuid.New(), 2, 0), 404)
	expect(t, x.geral(t, -1, false, nil, 3), 422)
	expect(t, x.geral(t, 1, false, []string{"inexistente"}, 3), 422) // função que não existe ("monitor" passou a ter chave)
	expect(t, x.dono.do("PUT", "/v1/plataforma/ia-limites", map[string]any{"parada_total": true, "versao": 3, "motivo": "curto"}), 422)
	comum, _ := x.h.empresa("Empresa Comum IA")
	expect(t, comum.do("GET", "/v1/plataforma/ia-consumo", nil), 404)
	expect(t, comum.do("PUT", "/v1/plataforma/ia-limites", map[string]any{"parada_total": true, "versao": 3, "motivo": "Tentativa sem ser dono"}), 404)
}

func TestIAConsumoDoMesNoFusoDeBrasilia(t *testing.T) {
	x := novoCenarioLimitesIA(t)
	local, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	var agora time.Time
	x.h.app.Plataforma.Now = func() time.Time { return agora }
	t.Cleanup(iagasto.FixarRelogio(func() time.Time { return agora }))
	ler := func() (out struct {
		Mes      string   `json:"mes"`
		Gasto    float64  `json:"gasto_mes_usd"`
		Previsao *float64 `json:"previsao_usd"`
		Chamadas int      `json:"chamadas"`
		Aprovado *int     `json:"aprovadas_pct"`
		Empresas []struct {
			Nome   string  `json:"empresa"`
			MesUSD float64 `json:"mes_usd"`
		} `json:"empresas"`
		PorDia []struct {
			Dia     string             `json:"dia"`
			Funcoes map[string]float64 `json:"funcoes"`
		} `json:"por_dia"`
	}) {
		// a sessão do console vence contando do login: o login «acontece» no relógio do teste
		if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE refresh_tokens SET created_at = $1`, agora); err != nil {
			t.Fatal(err)
		}
		r := x.dono.do("GET", "/v1/plataforma/ia-consumo", nil)
		expect(t, r, 200)
		r.JSON(&out)
		return
	}
	// 31/01 às 23h30 de Brasília (já é 01/02 em UTC): o gasto é de janeiro
	agora = time.Date(2027, 1, 31, 23, 30, 0, 0, local)
	if err := x.gastar(t, x.ctxA, iagasto.OrigemAssistente, 310_000); err != nil {
		t.Fatal(err)
	}
	j := ler()
	if j.Mes != "2027-01" || j.Gasto != 0.31 || j.Chamadas != 1 || j.Previsao == nil || *j.Previsao != 0.31 || j.Aprovado != nil {
		t.Fatalf("janeiro: %+v", j)
	}
	if len(j.PorDia) != 14 || j.PorDia[13].Dia != "2027-01-31" || j.PorDia[13].Funcoes["assistente"] != 0.31 || j.Empresas[0].Nome != "Empresa IA A" {
		t.Fatalf("dias e empresas: %+v %+v", j.PorDia, j.Empresas)
	}
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE refresh_tokens SET created_at = $1`, agora); err != nil {
		t.Fatal(err)
	}
	expect(t, x.geral(t, 0.31, false, nil, 0), 200)
	if c := codigoIA(x.gastar(t, x.ctxB, iagasto.OrigemAssistente, 1_000)); c != iagasto.CodigoTetoPlataforma {
		t.Fatalf("janeiro no teto: %q", c)
	}
	// dez minutos depois é fevereiro: o teto do mês zera e não há previsão antes do dia 3
	agora = time.Date(2027, 2, 1, 0, 10, 0, 0, local)
	if err := x.gastar(t, x.ctxB, iagasto.OrigemAssistente, 1_000); err != nil {
		t.Fatalf("fevereiro começa do zero: %v", err)
	}
	f := ler()
	if f.Mes != "2027-02" || f.Gasto != 0.001 || f.Previsao != nil {
		t.Fatalf("fevereiro: %+v", f)
	}
}

// A tabela nova é da plataforma: fechada ao papel da aplicação (lista em TestIsolamentoPlataformaTabelasFechadasAoPapelDaAplicacao) e o
// teto de uma empresa nunca aparece na transação de outra.
func TestIsolamentoIALimitesPorEmpresa(t *testing.T) {
	x := novoCenarioLimitesIA(t)
	expect(t, x.empresa(t, x.a, 0.2, 0), 200)
	for id, quer := range map[uuid.UUID]bool{x.a: true, x.b: false} {
		txEmpresa(t, x.h, id, false, func(ctx context.Context, tx pgx.Tx) error {
			var teto *int64
			if err := tx.QueryRow(ctx, `SELECT teto_diario_microusd FROM app_ia_plataforma(current_date)`).Scan(&teto); err != nil {
				return err
			}
			if (teto != nil) != quer {
				t.Fatalf("empresa %s: teto %v", id, teto)
			}
			return nil
		})
	}
}

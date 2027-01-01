package app_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// TEST-10: o razão de gasto de IA (iagasto) direto no banco: reserva, vencimento, liquidação, cancelamento, corrida e preço de segurança.

// ctxIAGasto devolve o contexto de uma empresa nova (principal de sistema) e o razão ligado ao banco do harness.
func ctxIAGasto(t *testing.T, h *harness, nome string) (context.Context, *iagasto.Ledger, uuid.UUID) {
	t.Helper()
	h.empresa(nome)
	var tid uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM tenants WHERE nome = $1`, nome).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	ctx := authctx.With(context.Background(), authctx.Principal{TenantID: tid, Tipo: "sistema", TodasLojas: true})
	return ctx, iagasto.New(h.db), tid
}

func codigoErroIA(err error) string {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

func TestIAGastoRazao(t *testing.T) {
	h := setup(t)
	ctx0 := context.Background()
	// preço de teste (tabela global): 1 US$ por milhão de tokens de entrada e de saída, cache a 0,1
	if _, err := h.db.Sys.Exec(ctx0, `INSERT INTO ia_precos (modelo, entrada_microusd_mtok, cache_microusd_mtok, saida_microusd_mtok) VALUES ('modelo-teste10', 1000000, 100000, 1000000) ON CONFLICT (modelo) DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	cfg := func(t *testing.T, ctx context.Context, l *iagasto.Ledger, c iagasto.Config) {
		t.Helper()
		if err := l.SalvarConfig(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	uso := func(t *testing.T, ctx context.Context, l *iagasto.Ledger) iagasto.Uso {
		t.Helper()
		u, err := l.Uso(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}

	t.Run("padrao sem config: teto de US$ 1,00 e IA ligada", func(t *testing.T) {
		ctx, l, _ := ctxIAGasto(t, h, "IAG Padrao")
		c, err := l.LerConfig(ctx)
		if err != nil || !c.Ligada || c.TetoMicroUSD != iagasto.TetoPadraoMicroUSD || c.ReservaResumoMicroUSD != iagasto.ReservaResumoPadrao {
			t.Fatalf("config padrão errada: %+v %v", c, err)
		}
		u := uso(t, ctx, l)
		if u.GastoMicroUSD != 0 || u.RestaMicroUSD != iagasto.TetoPadraoMicroUSD || !u.ZeraEm.After(time.Now()) {
			t.Fatalf("uso inicial errado: %+v", u)
		}
	})

	t.Run("IA desligada devolve ia_desligada e nada e gravado", func(t *testing.T) {
		ctx, l, _ := ctxIAGasto(t, h, "IAG Desligada")
		cfg(t, ctx, l, iagasto.Config{Ligada: false, TetoMicroUSD: 1_000_000, ReservaResumoMicroUSD: 50_000})
		_, err := l.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemAssistente, CustoFixo: 1})
		if codigoErroIA(err) != "ia_desligada" {
			t.Fatalf("esperava ia_desligada, veio %v", err)
		}
		if u := uso(t, ctx, l); u.GastoMicroUSD != 0 || u.Ligada {
			t.Fatalf("uso: %+v", u)
		}
	})

	t.Run("teto: a reserva que estoura recebe teto_ia e a anterior continua valendo", func(t *testing.T) {
		ctx, l, _ := ctxIAGasto(t, h, "IAG Teto")
		cfg(t, ctx, l, iagasto.Config{Ligada: true, TetoMicroUSD: 100_000, ReservaResumoMicroUSD: 0})
		if _, err := l.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemAssistente, CustoFixo: 60_000}); err != nil {
			t.Fatal(err)
		}
		_, err := l.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemAssistente, CustoFixo: 60_000})
		if codigoErroIA(err) != iagasto.CodigoTeto {
			t.Fatalf("esperava teto_ia, veio %v", err)
		}
		// cabe exatamente no que sobra (soma + est == limite passa)
		if _, err := l.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemAssistente, CustoFixo: 40_000}); err != nil {
			t.Fatalf("o que sobra exatamente deveria caber: %v", err)
		}
		if u := uso(t, ctx, l); u.GastoMicroUSD != 100_000 || u.RestaMicroUSD != 0 {
			t.Fatalf("uso: %+v", u)
		}
	})

	t.Run("a reserva do resumo diario nao conta contra as outras origens", func(t *testing.T) {
		ctx, l, _ := ctxIAGasto(t, h, "IAG Resumo")
		cfg(t, ctx, l, iagasto.Config{Ligada: true, TetoMicroUSD: 100_000, ReservaResumoMicroUSD: 30_000})
		// as outras origens enxergam teto - reserva = 70.000
		if _, err := l.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemVoz, CustoFixo: 70_001}); codigoErroIA(err) != iagasto.CodigoTeto {
			t.Fatalf("a voz não pode tocar a reserva do resumo: %v", err)
		}
		if _, err := l.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemVoz, CustoFixo: 70_000}); err != nil {
			t.Fatal(err)
		}
		// o resumo ainda usa a sua fatia, até o teto cheio
		if _, err := l.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemResumo, CustoFixo: 30_000}); err != nil {
			t.Fatalf("o resumo deveria usar a reserva: %v", err)
		}
		if _, err := l.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemResumo, CustoFixo: 1}); codigoErroIA(err) != iagasto.CodigoTeto {
			t.Fatalf("nem o resumo passa do teto: %v", err)
		}
	})

	t.Run("reserva vencida (mais de 10 min) deixa de contar; liquidada nao vence", func(t *testing.T) {
		ctx, l, tid := ctxIAGasto(t, h, "IAG Vence")
		cfg(t, ctx, l, iagasto.Config{Ligada: true, TetoMicroUSD: 100_000, ReservaResumoMicroUSD: 0})
		velha, err := l.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemAssistente, CustoFixo: 60_000})
		if err != nil {
			t.Fatal(err)
		}
		liq, err := l.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemAssistente, CustoFixo: 30_000})
		if err != nil {
			t.Fatal(err)
		}
		if err := l.Liquidar(ctx, liq, iagasto.Consumo{Provedor: "teste", Modelo: "x", CustoFixo: 30_000}); err != nil {
			t.Fatal(err)
		}
		if u := uso(t, ctx, l); u.GastoMicroUSD != 90_000 {
			t.Fatalf("antes de vencer: %+v", u)
		}
		// envelhece as duas linhas em 20 minutos
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE ia_gastos SET created_at = now() - interval '20 minutes' WHERE tenant_id = $1 AND id = ANY($2)`, tid, []uuid.UUID{velha.ID, liq.ID}); err != nil {
			t.Fatal(err)
		}
		if u := uso(t, ctx, l); u.GastoMicroUSD != 30_000 {
			t.Fatalf("só a reservada vence; a liquidada fica: %+v", u)
		}
		// com a reserva velha fora, cabem mais 70.000 (30.000 liquidados + 70.000 = 100.000, o teto)
		if _, err := l.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemAssistente, CustoFixo: 70_000}); err != nil {
			t.Fatalf("reserva vencida não deveria bloquear: %v", err)
		}
	})

	t.Run("Cancelar devolve o saldo mas nao apaga lancamento liquidado", func(t *testing.T) {
		ctx, l, _ := ctxIAGasto(t, h, "IAG Cancela")
		cfg(t, ctx, l, iagasto.Config{Ligada: true, TetoMicroUSD: 100_000, ReservaResumoMicroUSD: 0})
		a, err := l.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemAssistente, CustoFixo: 40_000})
		if err != nil {
			t.Fatal(err)
		}
		b, err := l.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemAssistente, CustoFixo: 20_000})
		if err != nil {
			t.Fatal(err)
		}
		if err := l.Liquidar(ctx, b, iagasto.Consumo{Provedor: "teste", Modelo: "x", CustoFixo: 15_000}); err != nil {
			t.Fatal(err)
		}
		if err := l.Cancelar(ctx, a); err != nil {
			t.Fatal(err)
		}
		if u := uso(t, ctx, l); u.GastoMicroUSD != 15_000 {
			t.Fatalf("cancelar devolve só a reserva: %+v", u)
		}
		// cancelar de novo (ou um já liquidado) é inofensivo
		if err := l.Cancelar(ctx, a); err != nil {
			t.Fatal(err)
		}
		if err := l.Cancelar(ctx, b); err != nil {
			t.Fatal(err)
		}
		if u := uso(t, ctx, l); u.GastoMicroUSD != 15_000 {
			t.Fatalf("o liquidado não pode ser apagado: %+v", u)
		}
	})

	t.Run("Liquidar troca a estimativa pelo custo real, com preco do modelo e cache", func(t *testing.T) {
		ctx, l, tid := ctxIAGasto(t, h, "IAG Liquida")
		// pior caso: 1.000 de entrada + 2.000 de saída a US$ 1/Mtok = 3.000 micro-dólares
		r, err := l.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemAssistente, Modelo: "modelo-teste10", EntradaTokens: 1000, SaidaMaxima: 2000})
		if err != nil {
			t.Fatal(err)
		}
		if r.EstimadoMicro != 3_000 {
			t.Fatalf("estimativa = %d", r.EstimadoMicro)
		}
		// real: 1.000 de entrada (400 de cache), 500 de saída = 600*1 + 400*0,1 + 500*1 = 1.140
		if err := l.Liquidar(ctx, r, iagasto.Consumo{Provedor: "teste", Modelo: "modelo-teste10", Entrada: 1000, Cache: 400, Saida: 500}); err != nil {
			t.Fatal(err)
		}
		var custo int64
		var estado string
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT custo_microusd, estado FROM ia_gastos WHERE tenant_id = $1 AND id = $2`, tid, r.ID).Scan(&custo, &estado); err != nil {
			t.Fatal(err)
		}
		if custo != 1_140 || estado != "liquidado" {
			t.Fatalf("custo=%d estado=%s", custo, estado)
		}
		if u := uso(t, ctx, l); u.GastoMicroUSD != 1_140 {
			t.Fatalf("uso: %+v", u)
		}
	})

	t.Run("modelo sem preco cadastrado usa o preco de seguranca", func(t *testing.T) {
		ctx, l, _ := ctxIAGasto(t, h, "IAG Fallback")
		// segurança: 1.000.000 de entrada a 1.320.000/Mtok = 1.320.000, acima do teto padrão de 1.000.000
		_, err := l.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemAssistente, Modelo: "modelo-que-nao-existe", EntradaTokens: 1_000_000})
		if codigoErroIA(err) != iagasto.CodigoTeto {
			t.Fatalf("o preço de segurança deveria estourar o teto: %v", err)
		}
		// 100.000 tokens de entrada = 132.000, cabe, e a estimativa é a do preço de segurança
		r, err := l.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemAssistente, Modelo: "modelo-que-nao-existe", EntradaTokens: 100_000})
		if err != nil || r.EstimadoMicro != 132_000 {
			t.Fatalf("estimativa = %d, %v", r.EstimadoMicro, err)
		}
	})

	t.Run("duas empresas tem tetos independentes", func(t *testing.T) {
		ctxA, la, _ := ctxIAGasto(t, h, "IAG Indep A")
		ctxB, lb, _ := ctxIAGasto(t, h, "IAG Indep B")
		cfg(t, ctxA, la, iagasto.Config{Ligada: true, TetoMicroUSD: 10_000, ReservaResumoMicroUSD: 0})
		if _, err := la.Reservar(ctxA, iagasto.Pedido{Origem: iagasto.OrigemAssistente, CustoFixo: 10_000}); err != nil {
			t.Fatal(err)
		}
		if _, err := lb.Reservar(ctxB, iagasto.Pedido{Origem: iagasto.OrigemAssistente, CustoFixo: 10_000}); err != nil {
			t.Fatalf("o teto da A não vale para a B: %v", err)
		}
		if u := uso(t, ctxB, lb); u.GastoMicroUSD != 10_000 {
			t.Fatalf("B viu gasto errado: %+v", u)
		}
	})

	t.Run("corrida: 8 reservas ao mesmo tempo para um teto de 5, exatamente 5 passam", func(t *testing.T) {
		ctx, l, _ := ctxIAGasto(t, h, "IAG Corrida")
		cfg(t, ctx, l, iagasto.Config{Ligada: true, TetoMicroUSD: 50_000, ReservaResumoMicroUSD: 0})
		var (
			wg           sync.WaitGroup
			mu           sync.Mutex
			ok, teto, ou int
		)
		inicio := make(chan struct{})
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-inicio
				_, err := l.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemAssistente, CustoFixo: 10_000})
				mu.Lock()
				defer mu.Unlock()
				switch {
				case err == nil:
					ok++
				case codigoErroIA(err) == iagasto.CodigoTeto:
					teto++
				default:
					ou++
					t.Errorf("erro inesperado: %v", err)
				}
			}()
		}
		close(inicio)
		wg.Wait()
		if ok != 5 || teto != 3 || ou != 0 {
			t.Fatalf("passaram %d, teto_ia %d, outros %d (esperava 5/3/0)", ok, teto, ou)
		}
		if u := uso(t, ctx, l); u.GastoMicroUSD != 50_000 || u.RestaMicroUSD != 0 {
			t.Fatalf("uso: %+v", u)
		}
	})
}

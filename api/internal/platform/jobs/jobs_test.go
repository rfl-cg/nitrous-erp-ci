package jobs

import (
	"bytes"
	"context"
	"errors"
	"github.com/jackc/pgx/v5/pgxpool"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/observ/observtest"
	"nitrous/api/internal/platform/registro"
)

func esperar(t *testing.T, c <-chan struct{}) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(5 * time.Second):
		t.Fatal("tempo esgotado")
	}
}

func TestGoContemPanico(t *testing.T) {
	feito := make(chan struct{})
	Go(context.Background(), "teste: pânico", func() {
		defer close(feito)
		panic("boom")
	})
	esperar(t, feito)
	time.Sleep(20 * time.Millisecond) // espera:ok o recover roda depois do close; se o pânico vazasse, o processo de teste cairia (prova de ausência)
}

func TestSeguroNaoRelanca(t *testing.T) {
	Seguro("teste: pânico", func() { panic(errors.New("boom")) })
}

func TestProtegerChamaAoPanicoEPreservaResultado(t *testing.T) {
	f := func() (err error) {
		defer Proteger(context.Background(), "teste", func(r any) { err = errors.New("pânico: " + r.(string)) })
		panic("x")
	}
	if err := f(); err == nil || !strings.Contains(err.Error(), "x") {
		t.Fatalf("esperava erro vindo do pânico, veio %v", err)
	}
	g := func() (err error) {
		defer Proteger(context.Background(), "teste", func(any) { err = errors.New("não devia") })
		return nil
	}
	if g() != nil {
		t.Fatal("sem pânico, aoPanico não roda")
	}
}

func TestIniciarRodaARodadaSeguinteDepoisDePanico(t *testing.T) {
	ctx, cancela := context.WithCancel(context.Background())
	defer cancela()
	var n atomic.Int32
	rodou := make(chan struct{})
	pronto := Iniciar(ctx, 5*time.Millisecond, "teste", func(context.Context) error {
		if n.Add(1) == 1 {
			panic("primeira rodada")
		}
		select {
		case <-rodou:
		default:
			close(rodou)
		}
		return nil
	})
	esperar(t, rodou)
	cancela()
	esperar(t, pronto)
	if n.Load() < 2 {
		t.Fatalf("rodadas: %d", n.Load())
	}
}

func TestRodadaDevolvePanicoComoErro(t *testing.T) {
	err := Rodada(context.Background(), "teste", func(context.Context) error { panic("x") })
	if err == nil {
		t.Fatal("esperava erro")
	}
}

// TestGoDeFundoComContextoDoPedidoAvisaOSentry: o padrão dos envios depois da resposta (ROB-05) é jobs.Go(context.WithoutCancel(ctx), …):
// o pedido já terminou (ctx cancelado) e o pânico ainda vai ao Sentry, uma vez, com a empresa.
func TestGoDeFundoComContextoDoPedidoAvisaOSentry(t *testing.T) {
	o, fake := observtest.Abrir(t)
	tenant := uuid.New()
	pedido, acabou := context.WithCancel(authctx.With(o.Contexto(context.Background()), authctx.Principal{TenantID: tenant}))
	fundo := context.WithoutCancel(pedido)
	acabou() // a resposta já saiu
	Go(fundo, "teste: pânico de fundo", func() {
		if fundo.Err() != nil {
			t.Error("o trabalho de fundo foi cancelado junto com o pedido")
		}
		panic("boom")
	})
	dbtest.Esperar(t, func() bool { return len(fake.Eventos()) != 0 }, 5*time.Second, func() string { return "nenhum evento chegou ao Sentry" }, 5*time.Millisecond)
	time.Sleep(50 * time.Millisecond) // espera:ok um segundo evento, se houvesse, chegaria agora (prova de ausência)
	ev := fake.Eventos()
	if len(ev) != 1 {
		t.Fatalf("esperava um evento no Sentry, recebi %d", len(ev))
	}
	if ev[0].Tags["tenant_id"] != tenant.String() {
		t.Fatalf("o evento perdeu a empresa: %v", ev[0].Tags)
	}
}

// Com context.Background() (o defeito que o ROB-05 fechou) o pânico não chega ao Sentry: o teste fixa a razão da guarda.
func TestGoComBackgroundNaoAvisaOSentry(t *testing.T) {
	_, fake := observtest.Abrir(t)
	feito := make(chan struct{})
	Go(context.Background(), "teste: sem observ", func() { defer close(feito); panic("boom") })
	esperar(t, feito)
	time.Sleep(50 * time.Millisecond) // espera:ok prova de ausência: sem observ no contexto nenhum evento sai
	if n := len(fake.Eventos()); n != 0 {
		t.Fatalf("esperava nenhum evento, recebi %d", n)
	}
}

// logCapturado troca o slog padrão por um buffer durante o teste.
func logCapturado(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	anterior := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&lockedWriter{b: &b}, nil)))
	t.Cleanup(func() { slog.SetDefault(anterior) })
	return &b
}

type lockedWriter struct{ b *bytes.Buffer }

var logMu sync.Mutex

func (w *lockedWriter) Write(p []byte) (int, error) {
	logMu.Lock()
	defer logMu.Unlock()
	return w.b.Write(p)
}

func lido(b *bytes.Buffer) string {
	logMu.Lock()
	defer logMu.Unlock()
	return b.String()
}

func TestPeriodicaPrimeiraRodadaSoDepoisDoAtrasoEIntervaloRespeitado(t *testing.T) {
	ctx, cancela := context.WithCancel(context.Background())
	defer cancela()
	inicio := time.Now()
	var mu sync.Mutex
	var quando []time.Duration
	tres := make(chan struct{})
	pronto := Periodica(ctx, Rotina{Rotulo: "teste", AtrasoInicial: 60 * time.Millisecond, Intervalo: 25 * time.Millisecond}, func(context.Context) error {
		mu.Lock()
		defer mu.Unlock()
		quando = append(quando, time.Since(inicio))
		if len(quando) == 3 {
			close(tres)
		}
		return nil
	})
	esperar(t, tres)
	cancela()
	esperar(t, pronto)
	mu.Lock()
	defer mu.Unlock()
	if quando[0] < 60*time.Millisecond {
		t.Errorf("a primeira rodada saiu antes do atraso: %v", quando[0])
	}
	for i := 1; i < 3; i++ {
		if d := quando[i] - quando[i-1]; d < 25*time.Millisecond {
			t.Errorf("rodada %d veio %v depois da anterior, menos que o intervalo", i, d)
		}
	}
}

func TestPeriodicaPanicoNaoDerrubaOLacoEMonitorFazCheckIn(t *testing.T) {
	ctx, cancela := context.WithCancel(context.Background())
	defer cancela()
	var n atomic.Int32
	segunda := make(chan struct{})
	pronto := Periodica(ctx, Rotina{Rotulo: "teste: pânico", Monitor: observ.MonitorIntervalo("teste-periodica", time.Minute, 1, 1), AtrasoInicial: time.Millisecond, Intervalo: 5 * time.Millisecond}, func(context.Context) error {
		if n.Add(1) == 1 {
			panic("primeira")
		}
		select {
		case <-segunda:
		default:
			close(segunda)
		}
		return nil
	})
	esperar(t, segunda)
	cancela()
	esperar(t, pronto)
}

func TestPeriodicaCancelamentoFechaOCanalSemRodar(t *testing.T) {
	ctx, cancela := context.WithCancel(context.Background())
	var n atomic.Int32
	pronto := Periodica(ctx, Rotina{Rotulo: "teste", AtrasoInicial: time.Hour, Intervalo: time.Hour}, func(context.Context) error { n.Add(1); return nil })
	cancela()
	esperar(t, pronto)
	if n.Load() != 0 {
		t.Fatalf("rodou %d vez(es) apesar do cancelamento", n.Load())
	}
}

func TestPeriodicaRegistraErroMasNaoComContextoCancelado(t *testing.T) {
	b := logCapturado(t)
	ctx, cancela := context.WithCancel(context.Background())
	defer cancela()
	pronto := Periodica(ctx, Rotina{Rotulo: "teste: erro visível", AtrasoInicial: time.Millisecond, Intervalo: time.Hour}, func(context.Context) error {
		return errors.New("falhou")
	})
	dbtest.Esperar(t, func() bool {
		return strings.Contains(lido(b), "teste: erro visível")
	}, 5*time.Second, func() string { return "erro não registrado: " + lido(b) }, 5*time.Millisecond)
	cancela()
	esperar(t, pronto)
	if log := lido(b); strings.Count(log, "teste: erro visível") != 1 || !strings.Contains(log, "err=falhou") {
		t.Fatalf("o erro da rodada devia ser registrado uma única vez: %q", log)
	}

	b2 := logCapturado(t)
	ctx2, cancela2 := context.WithCancel(context.Background())
	rodou2 := make(chan struct{})
	pronto2 := Periodica(ctx2, Rotina{Rotulo: "teste: erro mudo", AtrasoInicial: time.Millisecond, Intervalo: time.Hour}, func(c context.Context) error {
		defer close(rodou2)
		cancela2() // o desligamento chega no meio da rodada
		return c.Err()
	})
	esperar(t, rodou2)
	esperar(t, pronto2)
	if strings.Contains(lido(b2), "teste: erro mudo") {
		t.Fatalf("com o contexto cancelado o erro não devia ir ao log: %q", lido(b2))
	}

	b3 := logCapturado(t)
	ctx3, cancela3 := context.WithCancel(context.Background())
	rodou3 := make(chan struct{})
	pronto3 := Periodica(ctx3, Rotina{Rotulo: "teste: já registrado", AtrasoInicial: time.Millisecond, Intervalo: time.Hour, ErroJaRegistrado: true}, func(context.Context) error {
		defer close(rodou3)
		return errors.New("falhou")
	})
	esperar(t, rodou3)
	cancela3()
	esperar(t, pronto3)
	if strings.Contains(lido(b3), "teste: já registrado") {
		t.Fatalf("ErroJaRegistrado não devia repetir o erro: %q", lido(b3))
	}
}

// REG-01: cada rodada tem o seu código de operação, e cada empresa dentro dela outro, com o da rodada como origem.
func TestPeriodicaEPorEmpresaPropagamOCodigoDaOperacao(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), dbtest.Exigir(t).App)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ctx, cancela := context.WithCancel(context.Background())
	defer cancela()
	type visto struct{ rodada, empresa, origem string }
	ch := make(chan visto, 2)
	pronto := Periodica(ctx, Rotina{Rotulo: "teste: operação", AtrasoInicial: time.Millisecond, Intervalo: time.Millisecond}, func(c context.Context) error {
		v := visto{rodada: registro.IDOperacao(c)}
		err := PorEmpresa(c, pool, "SELECT gen_random_uuid() WHERE $1::timestamptz IS NOT NULL", time.Now(), "teste", "Teste", func(e context.Context) error {
			v.empresa, v.origem = registro.IDOperacao(e), registro.Origem(e)
			return nil
		})
		select {
		case ch <- v:
		default:
		}
		return err
	})
	um, dois := <-ch, <-ch
	cancela()
	esperar(t, pronto)
	if um.rodada == "" || um.rodada == dois.rodada || um.empresa == um.rodada || um.origem != um.rodada {
		t.Fatalf("%+v %+v", um, dois)
	}
}

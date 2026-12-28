package db

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/observ/observtest"
)

// ROB-63: TxRegistrando não deixa a falha de uma gravação sumir: manda ao Sentry e ao log, uma vez, e devolve o erro.
// Sem sessão a transação falha antes de tocar no pool, então o teste não precisa de banco.
func TestTxRegistrandoRegistraUmaVezEDevolveOErro(t *testing.T) {
	o, fake := observtest.Abrir(t)
	var log bytes.Buffer
	antigo := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(antigo) })

	chamou := false
	err := (&DB{}).TxRegistrando(o.Contexto(context.Background()), "teste.grava", func(pgx.Tx) error { chamou = true; return nil })
	if err == nil || chamou {
		t.Fatalf("sem sessão a transação devia falhar sem chamar fn: %v (fn chamada: %v)", err, chamou)
	}
	ev := fake.Eventos()
	if len(ev) != 1 || ev[0].Transaction != "teste.grava" {
		t.Fatalf("esperava 1 evento de teste.grava, veio %d: %+v", len(ev), ev)
	}
	if n := strings.Count(log.String(), "operacao=teste.grava"); n != 1 {
		t.Fatalf("esperava 1 linha de log, veio %d: %s", n, log.String())
	}
}

func TestRegistrarFalhaSemErroNaoFazNada(t *testing.T) {
	o, fake := observtest.Abrir(t)
	var log bytes.Buffer
	antigo := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(antigo) })

	registrarFalha(o.Contexto(context.Background()), "teste.ok", nil)
	if len(fake.Eventos()) != 0 || log.Len() != 0 {
		t.Fatalf("sem erro nada se registra: %+v %q", fake.Eventos(), log.String())
	}
	// cancelamento não é falha de gravação: o observ o ignora (o log continua).
	registrarFalha(o.Contexto(context.Background()), "teste.cancelado", context.Canceled)
	if len(fake.Eventos()) != 0 {
		t.Fatalf("cancelamento não vai ao Sentry: %+v", fake.Eventos())
	}
}

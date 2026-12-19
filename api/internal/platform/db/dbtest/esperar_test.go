package dbtest

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestEsperarVoltaAssimQueACondicaoFicaVerdadeira(t *testing.T) {
	var pronto atomic.Bool
	go func() { time.Sleep(30 * time.Millisecond); pronto.Store(true) }() // espera:ok o teste do próprio Esperar: a condição vira verdadeira depois de um tempo real
	ini := time.Now()
	Esperar(t, pronto.Load, 5*time.Second, func() string { return "não ficou pronto" })
	if time.Since(ini) > time.Second {
		t.Fatal("demorou mais do que a condição")
	}
}

// fakeT guarda a falha em vez de parar o teste de verdade.
type fakeT struct {
	testing.TB
	msg string
}

func (f *fakeT) Helper()           {}
func (f *fakeT) Fatal(args ...any) { f.msg = args[0].(string); panic(f) }

func TestEsperarFalhaComOUltimoEstadoObservado(t *testing.T) {
	ultimo := 0
	f := &fakeT{}
	func() {
		defer func() { _ = recover() }()
		Esperar(f, func() bool { ultimo++; return false }, 60*time.Millisecond, func() string {
			if ultimo < 2 {
				return "sem observação"
			}
			return "viu o estado final"
		}, 5*time.Millisecond)
	}()
	if f.msg != "viu o estado final" {
		t.Fatalf("a mensagem deve ser montada na falha, veio %q", f.msg)
	}
}

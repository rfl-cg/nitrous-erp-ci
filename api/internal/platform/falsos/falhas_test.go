package falsos_test

import (
	"sync"
	"sync/atomic"
	"testing"

	"nitrous/api/internal/platform/falsos"
)

func TestFalhasZeroNaoFalha(t *testing.T) {
	var f falsos.Falhas
	if st, ok := f.Falhar(); ok || st != 0 {
		t.Fatalf("o valor zero não deveria falhar: %d %v", st, ok)
	}
	if m := f.Recusada(); m != "" {
		t.Fatalf("o valor zero não deveria recusar: %q", m)
	}
}

func TestFalharProximas(t *testing.T) {
	var f falsos.Falhas
	f.FalharProximas(2, 503)
	for i := range 2 {
		if st, ok := f.Falhar(); !ok || st != 503 {
			t.Fatalf("chamada %d: %d %v", i, st, ok)
		}
	}
	if _, ok := f.Falhar(); ok {
		t.Fatal("a terceira chamada não deveria falhar")
	}
	f.FalharProximas(5, 500)
	f.FalharProximas(0, 0) // desliga
	if _, ok := f.Falhar(); ok {
		t.Fatal("FalharProximas(0) deveria desligar")
	}
}

func TestRecusaConsumidaUmaVez(t *testing.T) {
	var f falsos.Falhas
	f.RecusarProxima("Preço abaixo do mínimo permitido.")
	if m := f.Recusada(); m != "Preço abaixo do mínimo permitido." {
		t.Fatalf("motivo = %q", m)
	}
	if m := f.Recusada(); m != "" {
		t.Fatalf("a regra deveria ser consumida uma vez; veio %q", m)
	}
	f.RecusarProxima("a")
	f.RecusarProxima("b") // troca a regra pendente
	if m := f.Recusada(); m != "b" {
		t.Fatalf("motivo = %q; quero b", m)
	}
}

func TestFalhasSimplesUsaStatusZero(t *testing.T) {
	var f falsos.FalhasSimples
	f.FalharProximas(1)
	if st, ok := f.Falhar(); !ok || st != 0 {
		t.Fatalf("%d %v", st, ok)
	}
	if _, ok := f.Falhar(); ok {
		t.Fatal("só uma chamada deveria falhar")
	}
	f.RecusarProxima("x")
	if f.Recusada() != "x" {
		t.Fatal("RecusarProxima deveria vir da Falhas embutida")
	}
}

func TestFalhasConcorrente(t *testing.T) {
	var f falsos.Falhas
	const goroutines, falhas = 50, 20
	f.FalharProximas(falhas, 503)
	f.RecusarProxima("regra")
	var falharam, recusadas atomic.Int32
	var wg sync.WaitGroup
	for range goroutines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, ok := f.Falhar(); ok {
				falharam.Add(1)
			}
			if f.Recusada() != "" {
				recusadas.Add(1)
			}
			f.FalharProximas(0, 0) // concorre com Falhar sem corrida de dados
		}()
	}
	wg.Wait()
	if falharam.Load() > falhas {
		t.Fatalf("falharam %d chamadas; no máximo %d", falharam.Load(), falhas)
	}
	if recusadas.Load() != 1 {
		t.Fatalf("a regra foi gasta %d vezes; quero 1", recusadas.Load())
	}
}

func TestFalharConcorrenteGastaExatamenteN(t *testing.T) {
	var f falsos.Falhas
	f.FalharProximas(30, 503)
	var falharam atomic.Int32
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, ok := f.Falhar(); ok {
				falharam.Add(1)
			}
		}()
	}
	wg.Wait()
	if falharam.Load() != 30 {
		t.Fatalf("falharam %d chamadas; quero exatamente 30", falharam.Load())
	}
}

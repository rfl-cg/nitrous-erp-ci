package falsos_test

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"nitrous/api/internal/platform/falsos"
)

type anotado struct {
	espera time.Duration
	cru    *string
	reset  bool
}

// responder chama Responder e devolve se limitou, os cabeçalhos escritos e o que o escritor recebeu.
func responder(l interface {
	Responder(http.ResponseWriter, falsos.Cabecalhos) bool
}) (bool, http.Header, anotado) {
	rec := httptest.NewRecorder()
	var a anotado
	ok := l.Responder(rec, func(h http.Header, espera time.Duration, cru *string, reset bool) {
		a = anotado{espera, cru, reset}
		falsos.RetryAfter(falsos.Segundos)(h, espera, cru, reset)
	})
	return ok, rec.Header(), a
}

func TestLimiteZeroNaoLimita(t *testing.T) {
	var l falsos.Limite
	if ok, h, _ := responder(&l); ok || len(h) != 0 {
		t.Fatalf("o valor zero não deveria limitar: %v %v", ok, h)
	}
}

func TestLimitarProximas(t *testing.T) {
	var l falsos.Limite
	l.LimitarProximas(2, 7500*time.Millisecond)
	for i := range 2 {
		ok, h, a := responder(&l)
		if !ok || a.espera != 7500*time.Millisecond || a.cru != nil || a.reset {
			t.Fatalf("chamada %d: %v %+v", i, ok, a)
		}
		if got := h.Get("Retry-After"); got != "7" {
			t.Fatalf("chamada %d: Retry-After = %q; quero 7 (segundos inteiros)", i, got)
		}
	}
	if ok, _, _ := responder(&l); ok {
		t.Fatal("a terceira chamada não deveria ser limitada")
	}
}

func TestLimitarProximasCom(t *testing.T) {
	var l falsos.Limite
	l.LimitarProximas(1, time.Second)
	l.LimitarProximasCom(1, "abc") // troca o pedido anterior
	ok, h, a := responder(&l)
	if !ok || a.cru == nil || *a.cru != "abc" || a.reset || h.Get("Retry-After") != "abc" {
		t.Fatalf("valor bruto: %v %+v %v", ok, a, h)
	}
	if ok, _, _ := responder(&l); ok {
		t.Fatal("só uma chamada deveria ser limitada")
	}
	// LimitarProximas depois do valor bruto volta à espera
	l.LimitarProximas(1, 3*time.Second)
	if _, h, a := responder(&l); a.cru != nil || h.Get("Retry-After") != "3" {
		t.Fatalf("depois do bruto: %+v %v", a, h)
	}
}

func TestLimiteComReset(t *testing.T) {
	var l falsos.LimiteComReset
	l.LimitarProximasComReset(1, "2000000000")
	ok, _, a := responder(&l)
	if !ok || a.cru == nil || *a.cru != "2000000000" || !a.reset {
		t.Fatalf("reset bruto: %v %+v", ok, a)
	}
	// os pedidos do Limite comum desligam o reset
	l.LimitarProximasCom(1, "9")
	if _, _, a := responder(&l); a.reset || *a.cru != "9" {
		t.Fatalf("LimitarProximasCom deveria desligar o reset: %+v", a)
	}
}

func TestLimiteConcorrente(t *testing.T) {
	var l falsos.Limite
	l.LimitarProximas(50, time.Second)
	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		limitadas int
	)
	for range 200 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, _, _ := responder(&l); ok {
				mu.Lock()
				limitadas++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if limitadas != 50 {
		t.Fatalf("limitadas = %d; quero 50", limitadas)
	}
}

func TestSegundos(t *testing.T) {
	for d, quer := range map[time.Duration]int{0: 0, 999 * time.Millisecond: 0, 7 * time.Second: 7, 7500 * time.Millisecond: 7, time.Hour: 3600} {
		if got := falsos.Segundos(d); got != strconv.Itoa(quer) {
			t.Errorf("Segundos(%v) = %q; quero %d", d, got, quer)
		}
	}
}

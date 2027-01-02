package notas

import (
	"context"
	"testing"
	"time"
)

// X-08: a SEFAZ-BA devolveu 217 na consulta logo depois de autorizar a NF-e e 100 cerca de 80 s depois.
func TestConsultarAposAutorizacaoEsperaABaseDaSEFAZ(t *testing.T) {
	esperas := []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	sequencia := func(cstats ...int) (func() (ConsultaNota, error), *int) {
		n := 0
		return func() (ConsultaNota, error) {
			c := cstats[min(n, len(cstats)-1)]
			n++
			q := ConsultaNota{CStat: c}
			if c == 100 {
				q.Protocolo = "129000000000001"
			}
			return q, nil
		}, &n
	}
	f, n := sequencia(217, 217, 100)
	q, err := consultarAposAutorizacao(context.Background(), true, esperas, f)
	if err != nil || q.CStat != 100 || *n != 3 {
		t.Fatalf("nota autorizada deve esperar a base da SEFAZ: %+v %v, %d consultas", q, err, *n)
	}
	f, n = sequencia(217)
	if q, _ := consultarAposAutorizacao(context.Background(), true, esperas, f); q.CStat != 217 || *n != len(esperas)+1 {
		t.Fatalf("217 persistente: %+v, %d consultas", q, *n)
	}
	f, n = sequencia(217, 100)
	if q, _ := consultarAposAutorizacao(context.Background(), false, esperas, f); q.CStat != 217 || *n != 1 {
		t.Fatalf("nota não autorizada não repete a consulta: %+v, %d consultas", q, *n)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f, _ = sequencia(217)
	if _, err := consultarAposAutorizacao(ctx, true, []time.Duration{time.Hour}, f); err == nil {
		t.Fatal("cancelamento deve interromper a espera")
	}
}

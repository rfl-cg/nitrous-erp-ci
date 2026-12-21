package nuvemshop

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// Limite proativo: com pouco saldo no balde (x-rate-limit-remaining) a próxima chamada da MESMA loja espera; com saldo folgado, não.
func TestLimiteProativoPeloSaldoDoBalde(t *testing.T) {
	c, _ := Novo(Config{AppID: "1", ClientSecret: "x"}, nil)
	var esperas []time.Duration
	c.dorme = func(_ context.Context, d time.Duration) error { esperas = append(esperas, d); return nil }
	agora := time.Unix(1_800_000_000, 0)
	c.agora = func() time.Time { return agora }
	cab := func(n string) http.Header { return http.Header{"X-Rate-Limit-Remaining": {n}} }

	c.anotarSaldo("7001", cab("30"))
	if err := c.aguardar(context.Background(), "7001"); err != nil || len(esperas) != 0 {
		t.Fatalf("saldo folgado não espera: %v %v", err, esperas)
	}
	c.anotarSaldo("7001", cab("0"))
	if err := c.aguardar(context.Background(), "7001"); err != nil || len(esperas) != 1 || esperas[0] != 2*time.Second {
		t.Fatalf("balde vazio espera 2 s (4 chamadas a 2 por segundo): %v %v", err, esperas)
	}
	if err := c.aguardar(context.Background(), "9999"); err != nil || len(esperas) != 1 {
		t.Fatalf("outra loja não espera: %v", esperas)
	}
	agora = agora.Add(3 * time.Second) // passou o tempo: libera
	if err := c.aguardar(context.Background(), "7001"); err != nil || len(esperas) != 1 {
		t.Fatalf("depois da pausa não espera mais: %v", esperas)
	}
	c.anotarSaldo("7001", cab("3"))
	if err := c.aguardar(context.Background(), "7001"); err != nil || len(esperas) != 2 || esperas[1] != 500*time.Millisecond {
		t.Fatalf("saldo 3 espera 0,5 s: %v", esperas)
	}
}

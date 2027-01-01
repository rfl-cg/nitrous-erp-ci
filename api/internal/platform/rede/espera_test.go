package rede

import (
	"net/http"
	"testing"
	"time"
)

func TestEsperaDoRetryAfter(t *testing.T) {
	agora := time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)
	for _, c := range []struct {
		valor string
		quer  time.Duration
		ok    bool
	}{
		{"90", 90 * time.Second, true}, {" 5 ", 5 * time.Second, true}, {agora.Add(2 * time.Minute).Format(http.TimeFormat), 2 * time.Minute, true},
		{"99999999999", maiorEsperaLida, true}, {"", 0, false}, {"0", 0, false}, {"-3", 0, false}, {"logo", 0, false},
		{agora.Add(-time.Minute).Format(http.TimeFormat), 0, false},
	} {
		if d, ok := EsperaDoRetryAfter(c.valor, agora); d != c.quer || ok != c.ok {
			t.Errorf("%q: %v %v", c.valor, d, ok)
		}
	}
}

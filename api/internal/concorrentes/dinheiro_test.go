package concorrentes

import (
	"encoding/json"
	"testing"
)

// MONEY-01: o preço lido pela IA vira centavos sem float64 (sem 1,15 -> 114,99999 e sem erro de meio centavo).
func TestCentavosDeSemFloat(t *testing.T) {
	casos := []struct {
		raw  string
		want int64
		ok   bool
	}{
		{`1.15`, 115, true}, {`"1,15"`, 115, true}, {`"R$ 1.234,56"`, 123456, true}, {`1234.56`, 123456, true},
		{`19.9`, 1990, true}, {`"0,10"`, 10, true}, {`1.999`, 200, true}, {`0.005`, 1, true},
		{`0.004`, 0, false}, {`0`, 0, false}, {`-1`, 0, false}, {`1000001`, 0, false}, {`1000000`, 100000000, true},
		{`"abc"`, 0, false}, {`null`, 0, false}, {`1e3`, 0, false},
	}
	for _, c := range casos {
		got, ok := centavosDe(json.RawMessage(c.raw))
		if got != c.want || ok != c.ok {
			t.Errorf("centavosDe(%s) = %d,%v quero %d,%v", c.raw, got, ok, c.want, c.ok)
		}
	}
}

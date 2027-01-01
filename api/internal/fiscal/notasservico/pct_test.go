package notasservico

import "testing"

// DUP-121: o percentual da configuração é lido por num.Texto; o que era aceito continua com o mesmo valor.
func TestPct(t *testing.T) {
	for in, quer := range map[string]string{
		"5": "5", "5,00": "5", "5.00": "5", " 2,5% ": "2.5", "0": "0", "99": "99",
		"100": "", "-1": "", "abc": "", "": "", "1,234": "", "1.234,56": "",
	} {
		if got := pct(in); got != quer {
			t.Errorf("pct(%q) = %q, quero %q", in, got, quer)
		}
	}
}

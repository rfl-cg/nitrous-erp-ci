package observ

import (
	"bufio"
	"os"
	"strings"
	"testing"
)

// DUP-113: a mesma tabela de testdata/pii-casos.tsv é conferida contra o jq de scripts/sentry-issues.sh
// (scripts/testes/sentry-issues.test.sh). Se só um dos dois lados mudar, um dos testes falha.
func TestRedigirPIICasosCompartilhados(t *testing.T) {
	f, err := os.Open("testdata/pii-casos.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	marca := func(tipo string) string { return "[" + tipo + "]" }
	n := 0
	sc := bufio.NewScanner(f)
	for linha := 1; sc.Scan(); linha++ {
		l := sc.Text()
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		entrada, esperada, ok := strings.Cut(l, "\t")
		if !ok {
			t.Fatalf("linha %d sem TAB: %q", linha, l)
		}
		n++
		if got := RedigirPII(entrada, marca); got != esperada {
			t.Errorf("linha %d: RedigirPII(%q) = %q, esperado %q", linha, entrada, got, esperada)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if n < 20 {
		t.Fatalf("tabela com só %d casos", n)
	}
}

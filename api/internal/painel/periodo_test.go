package painel

import "testing"

func TestComparacaoAnoPassadoNoFimDeFevereiro(t *testing.T) {
	de, ate := comparacao("ano_passado", "2028-02-01", "2028-02-29")
	if de != "2027-02-01" || ate != "2027-02-28" {
		t.Fatalf("ano passado de 2028-02-01..29: %s..%s", de, ate)
	}
	de, ate = comparacao("ano_passado", "2027-03-01", "2027-03-31")
	if de != "2026-03-01" || ate != "2026-03-31" {
		t.Fatalf("ano passado comum: %s..%s", de, ate)
	}
	de, ate = comparacao("anterior", "2026-11-01", "2026-11-30")
	if de != "2026-10-02" || ate != "2026-10-31" {
		t.Fatalf("anterior: %s..%s", de, ate)
	}
}

func TestPeriodoLongo(t *testing.T) {
	if periodoLongo("2021-01-01", "2026-01-01") || !periodoLongo("0001-01-01", "9999-12-31") {
		t.Fatal("teto de 5 anos")
	}
}

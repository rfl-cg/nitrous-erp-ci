package financeiro

import (
	"testing"
	"time"
)

func TestDescontoAntecipacaoDe(t *testing.T) {
	pct, ate := "2.50", "2026-12-05"
	p, d := DescontoAntecipacaoDe(&pct, &ate)
	if p.String() != "2.5" || d.Format(time.DateOnly) != "2026-12-05" || d.Location() != time.UTC {
		t.Fatal(p, d)
	}
	// Sem um dos dois, a parcela não tem desconto.
	if p, d := DescontoAntecipacaoDe(&pct, nil); !p.IsZero() || !d.IsZero() {
		t.Fatal(p, d)
	}
	if p, d := DescontoAntecipacaoDe(nil, &ate); !p.IsZero() || !d.IsZero() {
		t.Fatal(p, d)
	}
	// Texto inválido vira zero (como o erro engolido de antes).
	ruim := "x"
	if p, d := DescontoAntecipacaoDe(&ruim, &ruim); !p.IsZero() || !d.IsZero() {
		t.Fatal(p, d)
	}
}

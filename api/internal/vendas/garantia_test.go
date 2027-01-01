package vendas

import (
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

func TestSomarMesesFimDeMes(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v }
	casos := []struct {
		de    string
		meses int
		ate   string
	}{
		{"2027-01-31", 1, "2027-02-28"},
		{"2028-01-31", 1, "2028-02-29"}, // ano bissexto
		{"2026-11-30", 3, "2027-02-28"},
		{"2026-12-15", 1, "2027-01-15"},
		{"2026-05-31", 12, "2027-05-31"},
		{"2026-08-31", 6, "2027-02-28"},
	}
	for _, c := range casos {
		if g := br.SomarMeses(d(c.de), c.meses).Format("2006-01-02"); g != c.ate {
			t.Errorf("%s + %d meses = %s, esperado %s", c.de, c.meses, g, c.ate)
		}
	}
	if garantiaDaLinha(d("2026-01-01"), 0) != nil {
		t.Error("sem prazo não há garantia")
	}
	if g := garantiaDaLinha(d("2026-01-01"), 12); g == nil || g.Format("2006-01-02") != "2027-01-01" {
		t.Errorf("12 meses: %v", g)
	}
}

func TestSituacaoGarantia(t *testing.T) {
	if situacaoGarantia("", "2026-12-03") != "sem_garantia" || situacaoGarantia("2026-12-03", "2026-12-03") != "em_garantia" || situacaoGarantia("2026-12-02", "2026-12-03") != "vencida" {
		t.Error("situação da garantia")
	}
}

package consumo

import (
	"testing"
	"time"

	"nitrous/api/internal/platform/acesso"
)

func TestPeriodoMensalEhODiaUm(t *testing.T) {
	for _, c := range []struct{ d, mes, dia string }{
		{"2026-12-12", "2026-12-01", "2026-12-12"},
		{"2027-02-28", "2027-02-01", "2027-02-28"},
		{"2028-02-29", "2028-02-01", "2028-02-29"},
	} {
		d, _ := time.Parse(time.DateOnly, c.d)
		if got := periodo(acesso.DescontoMensal, d); got != c.mes {
			t.Errorf("mensal %s: %s, esperava %s", c.d, got, c.mes)
		}
		if got := periodo(acesso.VendaDiaria, d); got != c.dia {
			t.Errorf("diário %s: %s, esperava %s", c.d, got, c.dia)
		}
	}
}

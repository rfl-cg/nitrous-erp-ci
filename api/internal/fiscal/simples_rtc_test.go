package fiscal

import (
	"testing"
	"time"
)

func TestSimplesRTCVigencia(t *testing.T) {
	brt := time.FixedZone("BRT", -3*3600)
	for _, c := range []struct {
		quando time.Time
		vigora bool
	}{
		{time.Date(2026, 12, 13, 23, 59, 59, 0, brt), false},
		{time.Date(2026, 12, 14, 0, 0, 0, 0, brt), true},
		{time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), false}, // 21h de 13/12 em Brasília
		{time.Date(2027, 1, 5, 12, 0, 0, 0, brt), true},
		{time.Date(2026, 11, 24, 12, 0, 0, 0, brt), false},
	} {
		if got := SimplesRTCVigente(c.quando); got != c.vigora {
			t.Errorf("%s: vigora=%v, esperado %v", c.quando, got, c.vigora)
		}
	}
}

// NT 2026.005 §2.1 e §2.2, tabela de preenchimento.
func TestSimplesRTCRegras(t *testing.T) {
	casos := []struct {
		crt, regime int
		valido      bool
		atividade   bool
	}{
		{1, 0, true, true}, {2, 0, true, true}, {1, 1, true, true}, {2, 1, true, true},
		{3, 0, true, false}, {3, 2, true, true}, {3, 3, true, true}, {3, 4, true, true},
		{1, 2, false, true}, {1, 4, false, true}, {3, 1, false, false}, {4, 0, true, false}, {4, 1, false, false}, {1, 5, false, true},
	}
	for _, c := range casos {
		if got := RegimeIBSCBSValido(c.crt, c.regime); got != c.valido {
			t.Errorf("RegimeIBSCBSValido(%d, %d) = %v", c.crt, c.regime, got)
		}
		if got := ExigeAtividadeSN(c.crt, c.regime); got != c.atividade {
			t.Errorf("ExigeAtividadeSN(%d, %d) = %v", c.crt, c.regime, got)
		}
	}
	for _, v := range AtividadesSN {
		if !AtividadeSNValida(v) {
			t.Errorf("%s devia ser válido", v)
		}
	}
	if AtividadeSNValida("05") || AtividadeSNValida("") || !AtividadeSNValida("01") {
		t.Error("lista de cAtivSN errada")
	}
}

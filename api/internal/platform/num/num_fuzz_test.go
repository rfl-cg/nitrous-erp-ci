package num

import (
	"testing"

	"nitrous/api/internal/platform/apperr"
)

func FuzzDecimais(f *testing.F) {
	for _, s := range []string{"", "1.234,56", "1234.56", "-0,0001", "10.000", "0.0000", "1e100", "999999999999,9999"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 512 {
			return
		}
		camposDec, camposMoeda := apperr.Fields{}, apperr.Fields{}
		d := Dec(camposDec, "valor", s)
		m := Moeda(camposMoeda, "valor", s)
		if !d.Equal(m) || (len(camposMoeda) == 0) != (len(camposDec) == 0 && d.Exponent() >= -2) {
			t.Fatal("parsers divergiram no valor ou na validação de centavos")
		}
		if len(camposDec) == 0 {
			campos := apperr.Fields{}
			reparse := Dec(campos, "valor", d.String())
			if len(campos) != 0 || !d.Equal(reparse) {
				t.Fatal("decimal canônico mudou ao ser relido")
			}
		}
		if len(camposMoeda) == 0 {
			campos := apperr.Fields{}
			reparse := Moeda(campos, "valor", S2(m))
			if len(campos) != 0 || !m.Equal(reparse) {
				t.Fatal("valor monetário mudou ao ser relido")
			}
		}
	})
}

package num

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestExtenso(t *testing.T) {
	casos := map[string]string{
		"0":          "zero reais",
		"1":          "um real",
		"0.01":       "um centavo",
		"0.50":       "cinquenta centavos",
		"2.01":       "dois reais e um centavo",
		"15":         "quinze reais",
		"21.30":      "vinte e um reais e trinta centavos",
		"100":        "cem reais",
		"101":        "cento e um reais",
		"999.99":     "novecentos e noventa e nove reais e noventa e nove centavos",
		"1000":       "mil reais",
		"1500":       "mil e quinhentos reais",
		"2001":       "dois mil e um reais",
		"1234.56":    "mil, duzentos e trinta e quatro reais e cinquenta e seis centavos",
		"100000":     "cem mil reais",
		"1000000":    "um milhão de reais",
		"2500000":    "dois milhões e quinhentos mil reais",
		"1500000":    "um milhão e quinhentos mil reais",
		"1200000":    "um milhão e duzentos mil reais",
		"1000001":    "um milhão e um reais",
		"1000100":    "um milhão e cem reais",
		"1100":       "mil e cem reais",
		"2000000000": "dois bilhões de reais",
		"0.005":      "um centavo", // arredonda para 2 casas, metade para cima
		"0.004":      "zero reais",
		"1234567.89": "um milhão, duzentos e trinta e quatro mil, quinhentos e sessenta e sete reais e oitenta e nove centavos",
		"3000000.10": "três milhões de reais e dez centavos",
		"-12.5":      "doze reais e cinquenta centavos",
	}
	for in, esperado := range casos {
		if got := Extenso(decimal.RequireFromString(in)); got != esperado {
			t.Errorf("Extenso(%s) = %q, esperava %q", in, got, esperado)
		}
	}
}

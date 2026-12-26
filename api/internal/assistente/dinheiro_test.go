package assistente

import "testing"

// MONEY-01: a edição de número no cartão não passa por float64.
func TestConverterComoOriginalNumero(t *testing.T) {
	for in, want := range map[string]string{"19,90": "19.9", " 1.234,56 ": "1234.56", "0,10": "0.1", "3": "3", "0,005": "0.005"} {
		got, err := converterComoOriginal(float64(1), in)
		if err != nil || got.(interface{ String() string }).String() != want {
			t.Errorf("%q -> %v, %v (quero %s)", in, got, err, want)
		}
	}
	for _, ruim := range []string{"", "abc", "1e3", "NaN"} {
		if _, err := converterComoOriginal(float64(1), ruim); err == nil {
			t.Errorf("%q deveria falhar", ruim)
		}
	}
}

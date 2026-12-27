package seguranca

import "testing"

// UX-70: o título do resumo dos alertas de rede concorda com a quantidade («1 alerta», «2 alertas»).
func TestTituloSuprimidosConcordaComONumero(t *testing.T) {
	for n, quer := range map[int]string{1: "1 alerta de rede suprimido", 2: "2 alertas de rede suprimidos"} {
		if got := tituloSuprimidos(n); got != quer {
			t.Errorf("com %d: got %q, quer %q", n, got, quer)
		}
	}
}

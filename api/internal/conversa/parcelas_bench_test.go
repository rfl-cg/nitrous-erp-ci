package conversa

import "testing"

// BenchmarkParcelasDe mede a leitura da condição de pagamento (PERF-11: os regex ficam em variável de pacote, não são
// compilados a cada chamada).
func BenchmarkParcelasDe(b *testing.B) {
	for _, s := range []string{"30/60/90", "3x"} {
		b.Run(s, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				parcelasDe(s)
			}
		})
	}
}

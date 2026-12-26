package cnab

import (
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

// FuzzLerCodigo: linha digitável ou código de barras digitado de qualquer jeito nunca derruba a leitura, e o que
// ela aceita tem o tamanho certo, o valor sem sinal e o vencimento coerente.
func FuzzLerCodigo(f *testing.F) {
	livre := "0000123456789012345678901"
	f.Add("23793.38128 60000.000003 00000.000408 1 84340000012345")
	f.Add("836100000015 4 20260900105 7 00000000000 0 00000000000 0")
	f.Add(barrasConvenio("3", "7", "12345", livre))
	f.Add("")
	f.Add(strings.Repeat("9", 47))
	f.Add(strings.Repeat("8", 48))
	f.Add("10499999999999999999999999999999999999999999")
	f.Fuzz(func(t *testing.T, texto string) {
		if len(texto) > 4096 {
			return
		}
		ref := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
		l, err := LerCodigo(texto, ref)
		if err != nil {
			return
		}
		if len(l.CodigoBarras) != 44 {
			t.Fatalf("código de barras com %d dígitos", len(l.CodigoBarras))
		}
		if n := len(br.Digits(l.Linha)); n != 47 && n != 48 {
			t.Fatalf("linha digitável com %d dígitos", n)
		}
		if l.Valor != nil && l.Valor.IsNegative() {
			t.Fatalf("valor negativo: %s", l.Valor)
		}
		if l.Tipo != "banco" && l.Tipo != "convenio" {
			t.Fatalf("tipo %q", l.Tipo)
		}
		if l.Vencimento != nil && (l.Vencimento.Year() < 1990 || l.Vencimento.Year() > 2060) {
			t.Fatalf("vencimento fora de época: %s", l.Vencimento)
		}
	})
}

// TestLerCodigoGrandeTerminaRapido: 50 MB de zeros e de pontuação terminam já na conferência do tamanho.
func TestLerCodigoGrandeTerminaRapido(t *testing.T) {
	ref := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	for nome, s := range map[string]string{"zeros": strings.Repeat("0", 50<<20), "pontos": strings.Repeat(".", 50<<20), "oito": strings.Repeat("8 ", 25<<20)} {
		ini := time.Now()
		if _, err := LerCodigo(s, ref); err == nil {
			t.Errorf("%s: aceitou 50 MB", nome)
		}
		if d := time.Since(ini); d > 5*time.Second {
			t.Errorf("%s: %s", nome, d)
		}
	}
}

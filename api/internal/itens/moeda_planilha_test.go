package itens

import (
	"slices"
	"strings"
	"testing"

	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/numtest"
)

// moedaAntiga é o closure `moeda` de paraInput antes do DUP-248 (troca de vírgula e ponto à mão), mantido só aqui (regra 11).
func moedaAntiga(s string) string {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "R$"))
	if strings.Contains(s, ",") {
		s = strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")
	}
	return s
}

// Diferenças esperadas (PENDENCIAS): o milhar mal posto («1.2,3» virava «12.3») volta como veio, com a vírgula, e o cadastro do
// item recusa (DUP-248); «1.234» vale 1234, e não 1,234 (ROB-142). Todo o resto sai igual.
func TestMoedaDaPlanilha_AntigoXNovo(t *testing.T) {
	entradas := append([]string{"R$ 1.234,56", "R$1234,56", "R$ 5", "R$", "1.2,3", "12.5,5", "R$ 1.2,3", "1,234.56", "1.234.567,89", "  ", "1,2,3"}, numtest.Entradas...)
	for _, in := range entradas {
		a, n := moedaAntiga(in), num.DaPlanilha(in)
		if a == n {
			continue
		}
		sem := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(in), "R$"))
		if sem == "1.234" && n == "1234" { // ROB-142: ponto e três dígitos, sem vírgula, é milhar, como na migração e nos lançamentos
			continue
		}
		if !slices.Contains(numtest.MilharMalPosto, sem) || !strings.Contains(n, ",") {
			t.Errorf("%q: antigo %q, novo %q", in, a, n)
		}
	}
}

func TestMoedaDaPlanilha(t *testing.T) {
	for in, quer := range map[string]string{"R$ 1.234,56": "1234.56", "1234.56": "1234.56", "": "", "R$ 12,5": "12.5", "1.2,3": "1.2,3", "1.500": "1500", "1.5": "1.5", "0.750": "0.750", "1500.00": "1500.00"} {
		if got := num.DaPlanilha(in); got != quer {
			t.Errorf("DaPlanilha(%q) = %q, queria %q", in, got, quer)
		}
	}
}

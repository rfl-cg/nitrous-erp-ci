package entregas

import (
	"regexp"
	"testing"
)

// O aviso novo substitui o anterior, mesmo o gravado com o texto antigo, sem tocar nas outras pendências.
func TestAvisoSituacaoTextoAntigoEAtual(t *testing.T) {
	re := regexp.MustCompile(reAvisoSituacao)
	casos := map[string]string{
		"A venda não mudou de situação: estoque insuficiente":              "",
		"A situação da venda não foi alterada: estoque insuficiente":       "",
		"Pagamento já baixado.\nA venda não mudou de situação: sem saldo":  "Pagamento já baixado.",
		"Pagamento já baixado.\nA situação da venda não foi alterada: x":   "Pagamento já baixado.",
		"A situação não foi alterada pela entrega.\nPagamento já baixado.": "A situação não foi alterada pela entrega.\nPagamento já baixado.",
	}
	for entrada, quer := range casos {
		if got := re.ReplaceAllString(entrada, ""); got != quer {
			t.Errorf("%q: veio %q, quero %q", entrada, got, quer)
		}
	}
}

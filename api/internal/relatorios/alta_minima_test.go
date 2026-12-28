package relatorios

import (
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// mensagemDoCampo devolve a mensagem do campo no erro de validação ("" quando não há).
func mensagemDoCampo(err error, campo string) string {
	if e, ok := apperr.As(err); ok {
		return e.Fields[campo]
	}
	return ""
}

// DUP-121: a alta mínima do relatório de custos é lida por num.Texto. Antes, «1.000,00»
// virava «1.000.00» e caía em «Informe uma porcentagem de 0 a 1000.»; o resto continua igual.
func TestAltaMinima(t *testing.T) {
	const erro = "Informe uma porcentagem de 0 a 1000."
	for _, c := range []struct{ in, antes, agora string }{
		{"1.000,5", erro, erro}, // 1000,5 passa do teto
		{"1.000,00", erro, "1000"},
		{"1.234,56", erro, erro},
		{"1234.56", erro, erro},
		{"12,5", "12.5", "12.5"},
		{"12.5", "12.5", "12.5"},
		{"10", "10", "10"},
		{"0", "0", "0"},
		{"abc", erro, erro},
		{"-1", erro, erro},
	} {
		got := ""
		if d, err := altaMinima(c.in); err != nil {
			got = mensagemDoCampo(err, "alta_minima")
		} else {
			got = d.String()
		}
		if got != c.agora {
			t.Errorf("altaMinima(%q) = %q, quero %q (antes: %q)", c.in, got, c.agora, c.antes)
		}
	}
}

// O valor mínimo e o máximo dos relatórios financeiros também passam a aceitar «1.234,56».
func TestValorFiltro_FormatoBrasileiro(t *testing.T) {
	const erro = "Informe um valor, ex.: 150,00."
	for _, c := range []struct{ in, antes, agora string }{
		{"1.234,56", erro, "1234.56"},
		{"1234.56", "1234.56", "1234.56"},
		{"150,00", "150", "150"},
		{" 10 ", "10", "10"},
		{"-3,5", "-3.5", "-3.5"},
		{"abc", erro, erro},
		{"", erro, erro},
	} {
		got := ""
		if d, err := valorFiltro("valor_min", c.in); err != nil {
			got = mensagemDoCampo(err, "valor_min")
		} else {
			got = d.String()
		}
		if got != c.agora {
			t.Errorf("valorFiltro(%q) = %q, quero %q (antes: %q)", c.in, got, c.agora, c.antes)
		}
	}
}

package api

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/br"
)

// As conferências que o DUP-96 trocou em bancos/api, guardadas como eram (regra 11): cada uma é comparada com o validador de hoje,
// com os outros campos válidos, para que só o campo em teste decida a recusa.
func TestTrocasDoDUP96NosBancosDaoAMesmaResposta(t *testing.T) {
	naoDigito := func(s string) bool { return strings.Trim(s, "0123456789") != "" }
	ate := func(max int) func(string) bool { // a cópia de «1 a max dígitos, não todo zero» (Sicoob, Sicredi, Bradesco)
		return func(x string) bool { return x == "" || br.Digits(x) != x || len(x) > max || strings.Trim(x, "0") == "" }
	}
	bbAte3 := func(x string) bool { return br.Digits(x) == "" || br.Digits(x) != x || len(x) > 3 }
	bb := Credenciais{Convenio: "1234567", Carteira: "17", Variacao: "35", AppKey: "chave"}
	for _, c := range []struct {
		onde   string
		antiga func(string) bool // recusa
		atual  func(string) error
	}{
		{"bb convênio",
			func(x string) bool { return len(br.Digits(x)) != 7 || br.Digits(x) != x },
			func(x string) error { c := bb; c.Convenio = x; return validarBB(c) }},
		{"bb carteira", bbAte3, func(x string) error { c := bb; c.Carteira = x; return validarBB(c) }},
		{"bb variação", bbAte3, func(x string) error { c := bb; c.Variacao = x; return validarBB(c) }},
		{"sicoob número do cliente", ate(9),
			func(x string) error {
				return validarSicoob(Credenciais{Convenio: x, Agencia: "1234", Conta: "12345-6", Carteira: "1"})
			}},
		{"sicoob modalidade",
			func(x string) bool {
				m := br.Digits(x)
				return m == "" || m != x || len(m) > 2 || strings.Trim(m, "0") == ""
			},
			func(x string) error { return validarContaSicoob("1234", "12345-6", x) }},
		{"bradesco CNPJ do beneficiário",
			func(x string) bool { d := br.Digits(x); return d != x || !br.ValidCNPJ(d) },
			func(x string) error {
				return validarBradesco(Credenciais{Convenio: x, Agencia: "1234", Conta: "1234567", Carteira: "9"})
			}},
		{"bradesco carteira",
			func(x string) bool {
				c := br.Digits(x)
				return c == "" || c != x || len(c) > 3 || strings.Trim(c, "0") == ""
			},
			func(x string) error { return validarContaBradesco("1234", "1234567", x) }},
		{"sicredi beneficiário",
			func(x string) bool { d := br.Digits(x); return len(d) != 5 || d != x || strings.Trim(d, "0") == "" },
			func(x string) error {
				return validarSicredi(Credenciais{Convenio: x, Agencia: "1234", Conta: "12345-6", Carteira: "03"})
			}},
		{"sicredi conta",
			func(x string) bool {
				n := br.Digits(x)
				return n == "" || len(n) > 12 || strings.Trim(n, "0") == "" || naoDigito(strings.ReplaceAll(x, "-", ""))
			},
			func(x string) error { return validarContaSicredi("1234", x, "03") }},
		{"sicredi posto", ate(2), func(x string) error { return validarContaSicredi("1234", "12345-6", x) }},
	} {
		for _, s := range []string{"", "0", "00", "000", "00000", "1", "01", "12", "123", "1234", "12345", "01234", "123456",
			"1234567", "12345678", "123456789", "1234567890", "1234567890123", "12-3", "12345-6", "-", "--", "1-", "-1", "0-0",
			"١٢", "12a", "1\n", " 1", "1\xff", "11222333000181", "11.222.333/0001-81", "12ABC34501DE35", "11222333000182"} {
			if antes, agora := c.antiga(s), c.atual(s) != nil; antes != agora {
				t.Errorf("%s (%q): antes recusava %v, agora %v", c.onde, s, antes, agora)
			}
		}
	}
}

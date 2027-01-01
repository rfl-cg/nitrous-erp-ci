package br

import (
	"regexp"
	"testing"
)

func TestPadraoTelefoneIsolado(t *testing.T) {
	re := regexp.MustCompile(PadraoTelefoneIsolado)
	casos := []struct {
		in   string
		want string // DDD + prefixo + final; vazio quando não é telefone
	}{
		{"(71) 98888-7777", "71 98888 7777"}, // celular
		{"71988887777", "71 98888 7777"},
		{"(11) 3333-4444", "11 3333 4444"}, // fixo
		{"11.3333.4444", "11 3333 4444"},
		{"+55 71 98888-7777", "71 98888 7777"}, // com +55
		{"+5571988887777", "71 98888 7777"},
		{"55 (11) 3333-4444", "11 3333 4444"},
		{"Tel: 71 98888-7777 CNPJ 11.222.333/0001-81", "71 98888 7777"},
		{"11222333000181", ""}, // CNPJ
		{"11.222.333/0001-81", ""},
		{"12345678909", ""}, // CPF
		{"123.456.789-09", ""},
		{"+55 71 98888-77771", ""}, // um dígito a mais
		{"Pedido 123456789 enviado", ""},
	}
	for _, c := range casos {
		got := ""
		if m := re.FindStringSubmatch(c.in); m != nil {
			got = m[1] + " " + m[2] + " " + m[3]
		}
		if got != c.want {
			t.Errorf("%q: veio %q, queria %q", c.in, got, c.want)
		}
	}
}

// TestTelefoneIsolado: a variável compilada aceita e recusa o mesmo que o padrão (DUP-163) e guarda os grupos DDD, prefixo e final.
func TestTelefoneIsolado(t *testing.T) {
	if got := TelefoneIsolado.String(); got != PadraoTelefoneIsolado {
		t.Fatalf("TelefoneIsolado compila %q, queria PadraoTelefoneIsolado", got)
	}
	m := TelefoneIsolado.FindStringSubmatch("ligue (71) 98888-7777 já")
	if len(m) != 4 || m[1] != "71" || m[2] != "98888" || m[3] != "7777" {
		t.Errorf("grupos = %q", m)
	}
	if TelefoneIsolado.MatchString("12345678000199") {
		t.Error("achou telefone dentro de um CNPJ")
	}
}

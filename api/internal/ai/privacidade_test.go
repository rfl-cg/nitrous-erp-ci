package ai

import "testing"

func TestRemoverDadosPessoais(t *testing.T) {
	casos := []struct{ in, out string }{
		// o que deve passar intacto
		{"paguei 350 de luz da loja 2 ontem", "paguei 350 de luz da loja 2 ontem"},
		{"paguei 1.234,56 de aluguel dia 15/12", "paguei 1.234,56 de aluguel dia 15/12"},
		{"paguei 350 reais de luz", "paguei 350 reais de luz"},
		{"vence 15/12/2026 na loja 2 valor 2 mil", "vence 15/12/2026 na loja 2 valor 2 mil"},
		{"Distribuidora Serra 500 reais", "Distribuidora Serra 500 reais"},
		{"conta de luz da loja 20", "conta de luz da loja 20"},
		{"pagar 10.000.000,00 de imposto", "pagar 10.000.000,00 de imposto"},
		// chave interna primeiro
		{"cliente 0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b pagou 80", "cliente [chave] pagou 80"},
		// CPF, inclusive com espaço, antes do telefone
		{"fornecedor 123.456.789-09 recebeu 90", "fornecedor [documento] recebeu 90"},
		{"cpf 12345678909 recebeu 90", "cpf [documento] recebeu 90"},
		{"cpf 123 456 789 09 recebeu 90", "cpf [documento] recebeu 90"},
		// CNPJ numérico e alfanumérico
		{"cnpj 12.345.678/0001-95 valor 40", "cnpj [documento] valor 40"},
		{"cnpj 12345678000195 valor 40", "cnpj [documento] valor 40"},
		{"cnpj 12.ABC.345/01DE-35 valor 40", "cnpj [documento] valor 40"},
		// telefone: com DDD, +55 e só 8/9 dígitos depois da palavra-chave
		{"ligue (11) 98765-4321 sobre 80", "ligue [telefone] sobre 80"},
		{"zap +55 11 98765-4321", "zap [telefone]"},
		{"tel 3333-4444 pagou 50", "tel [telefone] pagou 50"},
		{"WhatsApp: 98765 4321 pagou 50", "WhatsApp: [telefone] pagou 50"},
		{"cel 98765-4321", "cel [telefone]"},
		// e-mail
		{"mande para ana@nitrous.test 50", "mande para [e-mail] 50"},
		// conta e agência
		{"na conta 12345-6 agência 1234", "na conta [conta] agência [conta]"},
		{"ag. 0012 c/c 0012345-6 pagou 9", "ag. [conta] c/c [conta] pagou 9"},
		{"pela conta itaú", "pela conta itaú"},
	}
	for _, c := range casos {
		if got := RemoverDadosPessoais(c.in); got != c.out {
			t.Errorf("%q: veio %q, esperava %q", c.in, got, c.out)
		}
	}
}

func TestLX15IdentificadorNoNome(t *testing.T) {
	for _, nome := range []string{"Cliente IA tablet.1797612345678", "Cliente IA celular.1797646415904", "Cliente IA tablet-1024.1797646413682"} {
		if got := RemoverDadosPessoais(nome); got != nome {
			t.Fatal(got)
		}
	}
	for _, s := range []string{"5511987654321", "11987654321", "tel 1797612345678"} {
		if RemoverDadosPessoais(s) == s {
			t.Fatal(s)
		}
	}
}

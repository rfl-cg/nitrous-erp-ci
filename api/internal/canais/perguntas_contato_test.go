package canais

import "testing"

func TestContatoNoTexto(t *testing.T) {
	limpos := []string{
		"Código de barras 7891234567895", "NCM 1234.56.78 SKU 4455", "R$ 10,00 R$ 20,00 no kit",
		"Obrigado.Me chame se precisar", "Pedido 123456789 enviado", "Mande uma direct message? Não: respondemos aqui",
		"Serve no modelo 2020 a 2024, 12 volts", "Veja www", "Use a pasta .com de arquivos",
		"CNPJ 11222333000181", "CNPJ 11.222.333/0001-81", "CPF 12345678909", "CPF 123.456.789-09", // ROB-32: documento não é telefone
	}
	for _, s := range limpos {
		if c := ContatoNoTexto(s); c != "" {
			t.Errorf("%q marcado como %q", s, c)
		}
	}
	sujos := map[string]string{
		"me ligue (11) 98765-4321": "telefone", "fale no 11987654321": "telefone", "+55 11 98765 4321": "telefone",
		"tel 11 3456-7890": "telefone", "55 (11) 98765.4321": "telefone",
		"escreva fulano@loja.com.br": "e-mail", "veja loja.com.br": "endereço de site", "acesse loja.com. ok": "endereço de site",
		"https://x.io/a": "endereço de site", "www.loja.com": "endereço de site",
		"chama no WhatsApp": "convite para outro aplicativo de conversa", "me achar no insta": "convite para outro aplicativo de conversa",
	}
	for s, quer := range sujos {
		if c := ContatoNoTexto(s); c != quer {
			t.Errorf("%q: veio %q, queria %q", s, c, quer)
		}
	}
}

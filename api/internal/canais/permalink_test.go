package canais

import "testing"

// SEG-34: o permalink que vem do canal só fica gravado quando é http(s) com servidor e sem usuário; o resto vira vazio.
func TestPermalinkSeguro(t *testing.T) {
	for _, c := range []struct{ in, quer string }{
		{"https://produto.mercadolivre.com.br/MLB1", "https://produto.mercadolivre.com.br/MLB1"},
		{"http://loja.exemplo.com/p/1?a=1#x", "http://loja.exemplo.com/p/1?a=1#x"},
		{"HTTPS://A.COM/x", "HTTPS://A.COM/x"},
		{"https://shopee.com.br/produto-i.1.2", "https://shopee.com.br/produto-i.1.2"},
		{"", ""},
		{"javascript:alert(1)", ""},
		{"JavaScript:alert(1)", ""},
		{"data:text/html,<script>alert(1)</script>", ""},
		{"vbscript:x", ""},
		{"//a.com/x", ""},
		{"/produto/1", ""},
		{"produto 1", ""},
		{"https://u:p@a.com/x", ""},
		{"https:x", ""},
		{"https:///x", ""},
		{"ftp://a.com/x", ""},
		{"https://a.com/\n", ""},
	} {
		if got := permalinkSeguro(c.in); got != c.quer {
			t.Errorf("permalinkSeguro(%q) = %q, quero %q", c.in, got, c.quer)
		}
	}
}

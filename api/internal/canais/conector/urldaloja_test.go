package conector

import "testing"

// DUP-253: URLDaLoja (antes o método site, idêntico em shopify e tray).
func TestURLDaLoja(t *testing.T) {
	casos := []struct{ raiz, loja, want string }{
		{"", "minha.myshopify.com", "https://minha.myshopify.com"},
		{"http://127.0.0.1:9", "minha.myshopify.com", "http://127.0.0.1:9/minha.myshopify.com"},
		{"", "", "https://"},
	}
	for _, c := range casos {
		if got := URLDaLoja(c.raiz, c.loja); got != c.want {
			t.Errorf("URLDaLoja(%q, %q) = %q, quer %q", c.raiz, c.loja, got, c.want)
		}
	}
}

package conector

import "testing"

// DUP-172: HostDaLoja é o começo que a Tray e a Shopify copiavam em NormalizarLoja; não valida nada.
func TestHostDaLoja(t *testing.T) {
	casos := []struct{ entrada, want string }{
		{"https://Loja.Commercesuite.com.br/admin?x=1", "loja.commercesuite.com.br"},
		{"  loja.myshopify.com  ", "loja.myshopify.com"},
		{"LOJA", "loja"},
		{"http://10.0.0.1/", "10.0.0.1"},
		{"HTTP://Loja.com/", "loja.com"}, // minúsculas antes de tirar o esquema
		{"loja.com?a=b", "loja.com"},
		{"loja.com#ancora", "loja.com"},
		{"loja.com/caminho/fundo", "loja.com"},
		{"https://loja.com:8443/x", "loja.com:8443"}, // porta fica: quem recusa é o conector
		{"loja.com.", "loja.com."},                   // ponto final fica: só a Tray o tira
		{"ftp://loja.com", "ftp:"},                   // esquema desconhecido: corta na primeira «/»
		{"   ", ""},
		{"", ""},
	}
	for _, c := range casos {
		if got := HostDaLoja(c.entrada); got != c.want {
			t.Errorf("HostDaLoja(%q) = %q, quer %q", c.entrada, got, c.want)
		}
	}
}

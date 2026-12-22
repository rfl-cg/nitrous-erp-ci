package app

import (
	"strings"
	"testing"
)

// CLI-01: o endereço da página do portal (/portal/{token}) e o da API não vão com o segredo para o log de acesso.
func TestLogDeAcessoMascaraOTokenDoPortal(t *testing.T) {
	for _, c := range []struct{ p, quer string }{
		{"/portal/TOKENSECRETO", "/portal/{token}"},
		{"/v1/publico/portal/TOKENSECRETO", "/v1/publico/portal/{token}"},
		{"/v1/publico/portal/TOKENSECRETO/notas/abc/xml", "/v1/publico/portal/{token}"},
	} {
		if got := maskPath(c.p); got != c.quer || strings.Contains(got, "TOKENSECRETO") {
			t.Fatalf("maskPath(%q) = %q, queria %q", c.p, got, c.quer)
		}
	}
}

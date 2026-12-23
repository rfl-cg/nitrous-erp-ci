package marketing

import (
	"strings"
	"testing"
)

func TestMarketingPersonalizaSomenteTextoDoLink(t *testing.T) {
	const texto = "Olá, **{{primeiro_nome}}**. [Oferta para {{primeiro_nome}}](https://nitrous.test/{{primeiro_nome}})"
	const nome = "<Cliente>"
	html := string(formatarTexto(texto, nome))
	if !strings.Contains(html, "<strong>&lt;Cliente&gt;</strong>") ||
		!strings.Contains(html, `<a href="https://nitrous.test/{{primeiro_nome}}">Oferta para &lt;Cliente&gt;</a>`) {
		t.Fatalf("HTML personalizado: %s", html)
	}
	if corpo := personalizarTexto(texto, nome, true); !strings.Contains(corpo, "[Oferta para <Cliente>](https://nitrous.test/{{primeiro_nome}})") {
		t.Fatalf("texto personalizado: %s", corpo)
	}
}

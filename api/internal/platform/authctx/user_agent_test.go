package authctx

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestWithUserAgentCortaEmBytesSemPartirLetra: o user-agent corta em 300 bytes (ROB-33b). Um «ç» (2 bytes) logo na divisa não
// pode sobrar como byte solto: o corte recua para a letra inteira. ASCII até o limite passa igual.
func TestWithUserAgentCortaEmBytesSemPartirLetra(t *testing.T) {
	ua := strings.Repeat("a", 299) + "ç" // 301 bytes: o corte em 300 cairia no meio do «ç»
	got := UserAgent(WithUserAgent(context.Background(), ua))
	if want := strings.Repeat("a", 299); got != want {
		t.Fatalf("user-agent = %d bytes, esperava as 299 letras antes do «ç» (%d bytes)", len(got), len(want))
	}
	if !utf8.ValidString(got) {
		t.Fatalf("user-agent cortado virou UTF-8 inválido: %q", got)
	}

	ascii := strings.Repeat("b", 400)
	if got := UserAgent(WithUserAgent(context.Background(), ascii)); len(got) != 300 || got != ascii[:300] {
		t.Fatalf("ASCII: len=%d, esperava 300 bytes iguais ao início", len(got))
	}
	curto := "Mozilla/5.0 (X11; Linux) çã"
	if got := UserAgent(WithUserAgent(context.Background(), curto)); got != curto {
		t.Fatalf("texto que cabe mudou: %q", got)
	}
}

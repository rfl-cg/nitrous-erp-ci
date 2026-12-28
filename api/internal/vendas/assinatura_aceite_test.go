package vendas

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// TestMetaAceiteCortaUserAgentSemPartirLetra: o user-agent do aceite corta em 400 bytes (ROB-33b). Um «ç» na divisa não pode
// sobrar partido; ASCII até o limite passa igual.
func TestMetaAceiteCortaUserAgentSemPartirLetra(t *testing.T) {
	ua := strings.Repeat("a", 399) + "ç" // 401 bytes
	m := MetaAceite("10.0.0.1:443", ua)
	if want := strings.Repeat("a", 399); m.agente != want {
		t.Fatalf("agente = %d bytes, esperava as 399 letras antes do «ç»", len(m.agente))
	}
	if !utf8.ValidString(m.agente) {
		t.Fatalf("agente virou UTF-8 inválido: %q", m.agente)
	}
	ascii := strings.Repeat("b", 500)
	if m := MetaAceite("10.0.0.1:443", ascii); m.agente != ascii[:400] {
		t.Fatalf("ASCII: agente = %d bytes, esperava 400", len(m.agente))
	}
}

package sefaz

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// X-36c: os XSD embutidos são os do PL 010h v1.03, e a tabela de SHA-256 do código é a mesma de schemas/ORIGEM.md.
func TestEsquemasVinculoSaoOPL010h(t *testing.T) {
	if falhas := ConferirEsquemasVinculo(); len(falhas) > 0 {
		t.Fatalf("pacote embutido diverge: %v", falhas)
	}
	origem, err := os.ReadFile("schemas/ORIGEM.md")
	if err != nil {
		t.Fatal(err)
	}
	for nome, soma := range esquemasVinculoPL010h {
		linha := regexp.MustCompile("(?m)^\\| `" + regexp.QuoteMeta(nome) + "` \\|.*$").FindString(string(origem))
		if linha == "" || !strings.Contains(linha, soma) {
			t.Fatalf("ORIGEM.md não traz o SHA-256 de %s (%s): %q", nome, soma, linha)
		}
	}
}

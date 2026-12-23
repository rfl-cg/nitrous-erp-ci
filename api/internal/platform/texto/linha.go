package texto

import (
	"strings"

	"nitrous/api/internal/platform/apperr"
)

// Espacos junta cada sequência de espaços (inclusive tabulação, quebras de linha e U+2028/U+2029) num espaço só e apara as
// pontas. É o único lugar com strings.Join(strings.Fields(s), " ") (DUP-102; guarda em arquitetura_espacos_test.go).
func Espacos(s string) string { return strings.Join(strings.Fields(s), " ") }

var tipografia = strings.NewReplacer("–", "-", "—", "-", "‘", "'", "’", "'", "“", `"`, "”", `"`, "…", "...")

// PontuacaoSimples troca a pontuação tipográfica (que o celular e os editores de texto põem sozinhos) pela simples, para os campos
// fiscais que só aceitam Latin-1.
func PontuacaoSimples(s string) string { return tipografia.Replace(s) }

// ForaDoLeiaute diz se o TString dos XSD fiscais recusa o caractere: controle (inclusive quebra de linha) e tudo acima de Latin-1.
func ForaDoLeiaute(r rune) bool { return r < ' ' || r > 0xFF }

// UmaLinha deixa s numa linha só: troca os caracteres de controle (C0, DEL, C1, U+2028/U+2029 e formato Cf, como
// apperr.LimpaControle) por espaço e depois junta os espaços (Espacos). Serve a texto de cadastro que vai para assunto de
// e-mail, mensagem ou tela e não pode abrir linha nova.
func UmaLinha(s string) string { return Espacos(apperr.LimpaControle(s)) }

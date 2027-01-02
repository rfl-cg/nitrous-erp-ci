package melhoria

import (
	"regexp"
	"strings"

	"nitrous/api/internal/platform/observ"
)

var (
	reQuebras = regexp.MustCompile(`\r\n?`)
	reRef     = regexp.MustCompile(`#([0-9])`)
	// «GH-123» e o endereço de uma issue, PR ou discussão também criam referência cruzada no GitHub
	reRefGH  = regexp.MustCompile(`(?i)\b(GH-)([0-9])`)
	reRefURL = regexp.MustCompile(`(?i)(github\.com/[\w.-]+/[\w.-]+/(?:issues|pull|discussions)/)([0-9])`)
)

// NeutralizarReferencias separa o número da referência («# 123», «GH- 123», «issues/ 123»). Aplicar de novo não muda o texto.
func NeutralizarReferencias(s string) string {
	s = reRef.ReplaceAllString(s, "# $1")
	s = reRefGH.ReplaceAllString(s, "$1 $2")
	return reRefURL.ReplaceAllString(s, "$1 $2")
}

// Sanitizar tira dados pessoais e segredos (lista única de observ.RedigirPII) e neutraliza menções (@ vira @ + espaço de largura zero, para não notificar ninguém) e
// referências (#123 vira «# 123», para não ligar a outras issues). Mantém as quebras de linha.
func Sanitizar(s string) string {
	s = reQuebras.ReplaceAllString(s, "\n")
	s = observ.RedigirPII(s, func(tipo string) string { return "[" + tipo + "]" })
	s = NeutralizarReferencias(s)
	// aplicar de novo não acumula o caractere invisível: o texto mostrado é o texto enviado
	return strings.ReplaceAll(strings.ReplaceAll(s, "@\u200b", "@"), "@", "@\u200b")
}

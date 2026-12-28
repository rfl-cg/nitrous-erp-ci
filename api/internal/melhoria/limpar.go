package melhoria

import (
	"regexp"
	"strings"

	"nitrous/api/internal/platform/observ"
)

var (
	reQuebras = regexp.MustCompile(`\r\n?`)
	reRef     = regexp.MustCompile(`#([0-9])`)
)

// Sanitizar tira dados pessoais e segredos (lista única de observ.RedigirPII) e neutraliza menções (@ vira @ + espaço de largura zero, para não notificar ninguém) e
// referências (#123 vira «# 123», para não ligar a outras issues). Mantém as quebras de linha.
func Sanitizar(s string) string {
	s = reQuebras.ReplaceAllString(s, "\n")
	s = observ.RedigirPII(s, func(tipo string) string { return "[" + tipo + "]" })
	s = reRef.ReplaceAllString(s, "# $1")
	return strings.ReplaceAll(s, "@", "@\u200b")
}

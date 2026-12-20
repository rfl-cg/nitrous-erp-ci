package br

import (
	"strconv"
	"strings"
)

// Milhar agrupa os dígitos de um inteiro de 3 em 3 com ponto: «1234567» vira «1.234.567». Aceita «-» na frente
// («-1234567» vira «-1.234.567»). Vazio fica vazio. Não valida: quem chama passa só o inteiro.
func Milhar(inteiro string) string {
	neg := strings.HasPrefix(inteiro, "-")
	inteiro = strings.TrimPrefix(inteiro, "-")
	var b strings.Builder
	for i, r := range inteiro {
		if i > 0 && (len(inteiro)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// MilharInt é Milhar para um inteiro: 1234567 vira «1.234.567» (e -1234567 vira «-1.234.567»).
func MilharInt(n int) string { return Milhar(strconv.Itoa(n)) }

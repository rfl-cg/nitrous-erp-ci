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

// Numero escreve um decimal em texto («1234.5», «-1000») em pt-BR, com ponto de milhar e vírgula decimal («1.234,5», «-1.000»),
// sem acrescentar nem cortar casas. Texto que não é decimal volta igual. É o valor de um campo de número, que não é dinheiro
// (para «R$ 1.234,50» use Moeda ou Reais).
func Numero(s string) string {
	inteiro, fracao, tem := strings.Cut(s, ".")
	if !soDigitos(strings.TrimPrefix(inteiro, "-")) || tem && !soDigitos(fracao) {
		return s
	}
	if tem {
		return Milhar(inteiro) + "," + fracao
	}
	return Milhar(inteiro)
}

func soDigitos(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// MilharInt é Milhar para um inteiro: 1234567 vira «1.234.567» (e -1234567 vira «-1.234.567»).
func MilharInt(n int) string { return Milhar(strconv.Itoa(n)) }

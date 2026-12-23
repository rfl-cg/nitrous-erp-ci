package br

import (
	"regexp"
	"strings"
)

// PadraoTelefone é o corpo da expressão regular de um telefone brasileiro (ROB-32): «+55» opcional, DDD (grupo 1),
// prefixo de 4 dígitos com o 9 do celular opcional (grupo 2) e final de 4 dígitos (grupo 3), com espaço, ponto, hífen
// ou parênteses no meio. Sozinho não tem âncora e acha um «telefone» dentro de qualquer sequência de dígitos (um CNPJ,
// um CPF): use PadraoTelefoneIsolado.
const PadraoTelefone = `(?:\+?55[\s.-]?)?\(?(\d{2})\)?[\s.-]?(9?\d{4})[\s.-]?(\d{4})`

// PadraoTelefoneIsolado é PadraoTelefone cercado por começo do texto ou não-dígito dos dois lados: o número não sai de
// dentro de outro maior (CNPJ, CPF, um dígito a mais). Os grupos são os mesmos de PadraoTelefone.
const PadraoTelefoneIsolado = `(?:^|\D)` + PadraoTelefone + `(?:\D|$)`

// TelefoneIsolado é PadraoTelefoneIsolado já compilado: quem procura telefone no texto usa esta variável, não compila o padrão
// de novo (DUP-163). Os grupos 1 a 3 são o DDD, o prefixo e o final.
var TelefoneIsolado = regexp.MustCompile(PadraoTelefoneIsolado)

// NumeroWhatsApp normaliza um telefone brasileiro para o link wa.me: DDD + número (10 ou 11 dígitos) ganha o 55; com o 55
// na frente (12 ou 13 dígitos) fica como está. Qualquer outro tamanho não serve e devolve "".
func NumeroWhatsApp(valor string) string {
	n := Digits(valor)
	switch {
	case len(n) == 10 || len(n) == 11:
		return "55" + n
	case (len(n) == 12 || len(n) == 13) && strings.HasPrefix(n, "55"):
		return n
	}
	return ""
}

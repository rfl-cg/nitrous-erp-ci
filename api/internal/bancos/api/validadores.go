package api

import "nitrous/api/internal/platform/br"

// codigoNumerico diz se s é um código numérico de 1 a max dígitos ASCII que não é todo zero (convênio e modalidade do Sicoob, posto
// do Sicredi, carteira do Bradesco). O Banco do Brasil aceita carteira e variação zeradas e não passa por aqui.
func codigoNumerico(s string, max int) bool {
	return br.SoDigitos(s) && len(s) <= max && !br.SoZeros(s)
}

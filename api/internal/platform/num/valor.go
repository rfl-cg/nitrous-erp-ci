package num

import (
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
)

// MsgValorPositivo é a mensagem de todo valor (ou limite) em dinheiro que precisa ser maior que zero (DUP-206). Quem tem uma
// regra própria em volta (a baixa, que também confere o saldo; a aprovação, que aceita só a régua de desconto na venda) usa só a
// constante; o literal fora deste pacote reprova na guarda de platform/arqtest.
const MsgValorPositivo = "Informe um valor maior que zero."

// MsgPrecoPositivo é a mesma regra para o preço.
const MsgPrecoPositivo = "Informe um preço maior que zero."

// ValorPositivo acrescenta MsgValorPositivo em campo quando v não é maior que zero e devolve v. Campo que já tem erro (número em
// formato inválido, casas demais) fica com o primeiro: apperr.Fields.Add não sobrescreve.
func ValorPositivo(f apperr.Fields, campo string, v decimal.Decimal) decimal.Decimal {
	if !v.IsPositive() {
		f.Add(campo, MsgValorPositivo)
	}
	return v
}

// MoedaPositiva lê s como Moeda (até 2 casas) e exige que seja maior que zero, em uma chamada.
func MoedaPositiva(f apperr.Fields, campo, s string) decimal.Decimal {
	return ValorPositivo(f, campo, Moeda(f, campo, s))
}

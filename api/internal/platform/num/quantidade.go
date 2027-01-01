package num

import (
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
)

// MsgQuantidadePositiva é a mensagem de toda quantidade que precisa ser maior que zero (DUP-201). Quem tem uma regra própria
// em volta (a contagem cega do recebimento, em que zero vale) usa só a constante; o literal fora deste pacote reprova na guarda
// de platform/arqtest.
const MsgQuantidadePositiva = "Informe uma quantidade maior que zero."

// QuantidadePositiva acrescenta MsgQuantidadePositiva em campo quando q não é maior que zero e devolve q. Campo que já tem erro
// (número em formato inválido, casas demais) fica com o primeiro: apperr.Fields.Add não sobrescreve.
func QuantidadePositiva(f apperr.Fields, campo string, q decimal.Decimal) decimal.Decimal {
	if !q.IsPositive() {
		f.Add(campo, MsgQuantidadePositiva)
	}
	return q
}

// QuantidadePositiva lê s como Quantidade (com as casas da empresa) e exige que seja maior que zero, em uma chamada.
func (p Precisao) QuantidadePositiva(f apperr.Fields, campo, s string) decimal.Decimal {
	return QuantidadePositiva(f, campo, p.Quantidade(f, campo, s))
}

// QuantidadePositivaOk é QuantidadePositiva que também diz se q passou (maior que zero): quem pula a linha sem quantidade não
// relê q.IsPositive() à mão.
func QuantidadePositivaOk(f apperr.Fields, campo string, q decimal.Decimal) (decimal.Decimal, bool) {
	return QuantidadePositiva(f, campo, q), q.IsPositive()
}

// DecQuantidadePositiva é o irmão de LerQuantidadePositiva para o leitor Dec (4 casas, com vírgula) do estoque: lê s com Dec,
// exige maior que zero e diz se passou. Dec e DecimalOperacional não são o mesmo leitor, então não se juntam.
func DecQuantidadePositiva(f apperr.Fields, campo, s string) (decimal.Decimal, bool) {
	return QuantidadePositivaOk(f, campo, Dec(f, campo, s))
}

// LerQuantidadePositiva lê s como DecimalOperacional (o leitor das linhas operacionais), exige que seja maior que zero e diz se
// passou. Não substitui Precisao.Quantidade (casas da empresa) nem Dec (4 casas, vírgula): cada um aceita o seu formato.
func LerQuantidadePositiva(f apperr.Fields, campo, s string) (decimal.Decimal, bool) {
	return QuantidadePositivaOk(f, campo, DecimalOperacional(f, campo, s))
}

// MsgQuantidadeBaseZero é a recusa de uma linha em embalagem cuja quantidade, convertida para a unidade base (quantidade × fator),
// arredonda para zero (ROB-125): cobraria o valor cheio e não mexeria no estoque.
const MsgQuantidadeBaseZero = "A quantidade na unidade base arredonda para zero; aumente a quantidade ou corrija o fator da embalagem."

// CasasQuantidadeArmazenada é a escala das colunas de quantidade (numeric(21,10), migration 0228): o que a base guarda sem arredondar
// a zero. A compra e o recebimento usam ela para conferir a conversão; a venda arredonda antes, nas casas da empresa.
const CasasQuantidadeArmazenada int32 = 10

// QuantidadeBase converte a quantidade da embalagem para a unidade base (quantidade × fator, arredondada a casas) e acrescenta
// MsgQuantidadeBaseZero em campo quando um número positivo vira zero. É a conta única da venda, da compra e do recebimento (ROB-125).
// Quantidade ou fator que não são positivos não são julgados aqui: já têm a sua própria recusa.
func QuantidadeBase(f apperr.Fields, campo string, qtd, fator decimal.Decimal, casas int32) decimal.Decimal {
	q := qtd.Mul(fator).Round(casas)
	if qtd.IsPositive() && fator.IsPositive() && !q.IsPositive() {
		f.Add(campo, MsgQuantidadeBaseZero)
	}
	return q
}

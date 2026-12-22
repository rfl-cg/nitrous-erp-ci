package num

import (
	"math/rand"

	"github.com/shopspring/decimal"
)

// RandPesos gera pesos não negativos (2 casas) para testes de propriedade dos rateios, sempre com semente do chamador.
// Mistura casos forçados (peso único, todos iguais para forçar empate, ordens de grandeza muito diferentes, zeros).
// Fica fora de _test.go para os testes de vários pacotes (notas, relatorios, condicoes, financeiro) usarem o mesmo gerador.
func RandPesos(r *rand.Rand, maxPartes int) []decimal.Decimal {
	n := 1 + r.Intn(max(maxPartes, 1))
	p := make([]decimal.Decimal, n)
	switch r.Intn(6) {
	case 0: // peso único
		return []decimal.Decimal{decimal.New(int64(1+r.Intn(100000)), -2)}
	case 1: // todos iguais: empate de frações
		v := decimal.New(int64(1+r.Intn(1000)), -2)
		for i := range p {
			p[i] = v
		}
	case 2: // ordens de grandeza muito diferentes
		for i := range p {
			p[i] = decimal.New(int64(1+r.Intn(9)), int32(-2+r.Intn(8)))
		}
	default: // comuns, com zeros
		for i := range p {
			if r.Intn(4) != 0 {
				p[i] = decimal.New(int64(r.Intn(100000)), -2)
			}
		}
	}
	return p
}

// RandTotal gera um total em centavos de 0 a cerca de 1e9 (às vezes pequeno, para forçar centavos sobrando).
// Com negativos, cerca de 1 em 6 vem negativo.
func RandTotal(r *rand.Rand, negativos bool) decimal.Decimal {
	var c int64
	if r.Intn(3) == 0 {
		c = int64(r.Intn(50))
	} else {
		c = r.Int63n(100_000_000_000)
	}
	if negativos && r.Intn(6) == 0 {
		c = -c
	}
	return decimal.New(c, -2)
}

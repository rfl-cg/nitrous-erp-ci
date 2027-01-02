package num

import (
	"strings"

	"github.com/shopspring/decimal"
)

var (
	extUnidades = []string{"zero", "um", "dois", "três", "quatro", "cinco", "seis", "sete", "oito", "nove", "dez", "onze", "doze", "treze", "quatorze", "quinze", "dezesseis", "dezessete", "dezoito", "dezenove"}
	extDezenas  = []string{"", "", "vinte", "trinta", "quarenta", "cinquenta", "sessenta", "setenta", "oitenta", "noventa"}
	extCentenas = []string{"", "cento", "duzentos", "trezentos", "quatrocentos", "quinhentos", "seiscentos", "setecentos", "oitocentos", "novecentos"}
)

// ate999 escreve de 1 a 999 por extenso.
func ate999(n int64) string {
	switch {
	case n == 100:
		return "cem"
	case n < 20:
		return extUnidades[n]
	case n < 100:
		if n%10 == 0 {
			return extDezenas[n/10]
		}
		return extDezenas[n/10] + " e " + extUnidades[n%10]
	}
	if n%100 == 0 {
		return extCentenas[n/100]
	}
	return extCentenas[n/100] + " e " + ate999(n%100)
}

// inteiroExtenso escreve um inteiro não negativo por extenso (escala curta do português do Brasil: mil, milhão, bilhão, trilhão).
func inteiroExtenso(n int64) string {
	if n == 0 {
		return "zero"
	}
	escalas := []struct {
		valor    int64
		singular string
		plural   string
	}{{1_000_000_000_000, "trilhão", "trilhões"}, {1_000_000_000, "bilhão", "bilhões"}, {1_000_000, "milhão", "milhões"}, {1000, "mil", "mil"}}
	var partes []string
	ultimo := int64(0) // valor do último grupo de três dígitos escrito
	for _, e := range escalas {
		q := n / e.valor
		if q == 0 {
			continue
		}
		n %= e.valor
		ultimo = q
		switch {
		case e.valor == 1000 && q == 1:
			partes = append(partes, "mil")
		case q == 1:
			partes = append(partes, "um "+e.singular)
		default:
			partes = append(partes, ate999(q)+" "+e.plural)
		}
	}
	if n > 0 {
		partes = append(partes, ate999(n))
		ultimo = n
	}
	// «e» antes da última parte quando ela é menor que 100 ou é centena exata, venha da unidade ou de uma escala
	// («mil e quinhentos», «dois milhões e quinhentos mil», «um milhão e um»); nos demais casos, vírgula.
	if len(partes) > 1 {
		if ultimo < 100 || ultimo%100 == 0 {
			return strings.Join(partes[:len(partes)-1], ", ") + " e " + partes[len(partes)-1]
		}
		return strings.Join(partes, ", ")
	}
	return partes[0]
}

// Extenso escreve um valor em reais por extenso, para recibo: 1234,56 vira «mil, duzentos e trinta e quatro reais e cinquenta e seis centavos».
// Valores negativos saem em módulo (o recibo mostra o sinal à parte). Arredonda para 2 casas, metade para cima (0,005 vira um centavo).
func Extenso(v decimal.Decimal) string {
	v = v.Abs().Round(2)
	cent := v.Mul(decimal.NewFromInt(100)).IntPart()
	reais, centavos := cent/100, cent%100
	var s []string
	if reais > 0 || centavos == 0 {
		moeda := "reais"
		if reais == 1 {
			moeda = "real"
		}
		// «um milhão de reais», «dois bilhões de reais»: o de aparece quando só sobram milhares de milhão
		sufixo := ""
		if reais >= 1_000_000 && reais%1_000_000 == 0 {
			sufixo = " de"
		}
		s = append(s, inteiroExtenso(reais)+sufixo+" "+moeda)
	}
	if centavos > 0 {
		c := "centavos"
		if centavos == 1 {
			c = "centavo"
		}
		s = append(s, inteiroExtenso(centavos)+" "+c)
	}
	return strings.Join(s, " e ")
}

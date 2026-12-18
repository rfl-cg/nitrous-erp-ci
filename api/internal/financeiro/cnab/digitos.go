// Package cnab reúne o que o boleto bancário tem de independente do ERP: dígitos verificadores, código de
// barras, linha digitável e os layouts de remessa e retorno CNAB 240 e 400 por banco. Não acessa banco de
// dados nem rede: recebe valores prontos e devolve texto de arquivo.
package cnab

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// Mod10 é o dígito verificador dos campos da linha digitável: pesos 2 e 1 da direita para a esquerda, e a soma
// dos algarismos de cada produto.
func Mod10(s string) int {
	soma, peso := 0, 2
	for i := len(s) - 1; i >= 0; i-- {
		p := int(s[i]-'0') * peso
		soma += p/10 + p%10
		peso = 3 - peso
	}
	return (10 - soma%10) % 10
}

// resto11 soma os algarismos com pesos 2 a max (da direita para a esquerda, reiniciando em 2) e devolve o resto por 11.
func resto11(s string, max int) int {
	soma, peso := 0, 2
	for i := len(s) - 1; i >= 0; i-- {
		soma += int(s[i]-'0') * peso
		if peso++; peso > max {
			peso = 2
		}
	}
	return soma % 11
}

// Mod11Barras é o dígito geral do código de barras (pesos 2 a 9): 0, 10 e 11 viram 1.
func Mod11Barras(s string) int {
	d := 11 - resto11(s, 9)
	if d == 0 || d == 10 || d == 11 {
		return 1
	}
	return d
}

var baseFator = time.Date(1997, 10, 7, 0, 0, 0, 0, time.UTC)

// Fator é o fator de vencimento (4 dígitos): dias desde 07/10/1997. O contador vai de 1000 a 9999 e recomeça em
// 1000 no dia seguinte a 21/02/2025. Vencimento antes de 03/07/2000 não existe no boleto.
func Fator(venc time.Time) (string, error) {
	v := br.DiaCivil(venc)
	dias := int(v.Sub(baseFator).Hours() / 24)
	if dias < 1000 {
		return "", fmt.Errorf("vencimento %s é anterior ao primeiro fator de vencimento (03/07/2000)", br.DataBRDe(v))
	}
	return fmt.Sprintf("%04d", (dias-1000)%9000+1000), nil
}

// Centavos devolve o valor em centavos como texto de n dígitos, com zeros à esquerda.
func Centavos(v decimal.Decimal, n int) (string, error) {
	bruto := v.Mul(decimal.NewFromInt(100))
	c := bruto.Round(0)
	if c.IsNegative() || !c.Equal(bruto) {
		return "", fmt.Errorf("valor %s inválido para o boleto", v.String())
	}
	s := c.String()
	if len(s) > n {
		return "", fmt.Errorf("valor %s não cabe em %d dígitos", v.StringFixed(2), n)
	}
	return strings.Repeat("0", n-len(s)) + s, nil
}

// CodigoBarras monta os 44 dígitos: banco(3) moeda(1) dígito(1) fator(4) valor(10) campo livre(25).
func CodigoBarras(banco string, venc time.Time, valor decimal.Decimal, campoLivre string) (string, error) {
	if len(banco) != 3 || len(campoLivre) != 25 || !br.SoDigitos(banco+campoLivre) {
		return "", fmt.Errorf("banco e campo livre precisam ter 3 e 25 dígitos")
	}
	fator, err := Fator(venc)
	if err != nil {
		return "", err
	}
	v, err := Centavos(valor, 10)
	if err != nil {
		return "", err
	}
	sem := banco + "9" + fator + v + campoLivre
	return sem[:4] + fmt.Sprint(Mod11Barras(sem)) + sem[4:], nil
}

// LinhaDigitavel converte os 44 dígitos do código de barras na linha digitável de 47 dígitos, com a máscara
// 00000.00000 00000.000000 00000.000000 0 00000000000000.
func LinhaDigitavel(barras string) (string, error) {
	if len(barras) != 44 || !br.SoDigitos(barras) {
		return "", fmt.Errorf("o código de barras precisa ter 44 dígitos")
	}
	f := func(c string) string { return c + fmt.Sprint(Mod10(c)) }
	a, b, c := f(barras[0:4]+barras[19:24]), f(barras[24:34]), f(barras[34:44])
	return a[:5] + "." + a[5:] + " " + b[:5] + "." + b[5:] + " " + c[:5] + "." + c[5:] + " " + barras[4:5] + " " + barras[5:19], nil
}

// ValidarBarras confere o dígito geral de um código de barras de 44 dígitos.
func ValidarBarras(barras string) bool {
	return br.DigitosExatos(barras, 44) && fmt.Sprint(Mod11Barras(barras[:4]+barras[5:])) == barras[4:5]
}

// mod11Zero é o dígito módulo 11 (pesos 2 a max, da direita para a esquerda) em que resto 0 e 1 viram 0 e os demais
// viram 11 - resto. Santander, Caixa, Sicredi e Nordeste usam esta regra no nosso número e no campo livre.
func mod11Zero(s string, max int) int {
	r := resto11(s, max)
	if r < 2 {
		return 0
	}
	return 11 - r
}

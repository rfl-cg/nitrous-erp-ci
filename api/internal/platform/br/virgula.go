package br

import (
	"strings"

	"github.com/shopspring/decimal"
)

// Virgula troca o ponto decimal por vírgula, sem separador de milhar («1234.5» → «1234,5»). É a escrita dos arquivos que
// não aceitam milhar (SPED, DANFE, planilhas de importação, mensagens); para «R$ 1.234,56» use Moeda ou Reais. Só o primeiro
// ponto muda: o texto é um decimal («.» aparece no máximo uma vez). Vazio continua vazio.
func Virgula(s string) string { return strings.Replace(s, ".", ",", 1) }

// VirgulaDe escreve d com casas casas decimais fixas e vírgula, sem milhar («VirgulaDe(1234.5, 2)» → «1234,50»).
func VirgulaDe(d decimal.Decimal, casas int32) string { return Virgula(d.StringFixed(casas)) }

// Quantidade escreve um decimal em texto («1.5000», «12», «-0.250») sem zeros à direita e com vírgula («1,5», «12», «-0,25»),
// sem milhar: a quantidade das mensagens e cartões. Texto que não é decimal volta igual (DUP-91).
func Quantidade(s string) string {
	d, err := decimal.NewFromString(s)
	if err != nil {
		return s
	}
	return Virgula(d.String())
}

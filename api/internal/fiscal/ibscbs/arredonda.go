// Package ibscbs calcula o IBS e a CBS (Reforma Tributária do Consumo, LC 214/2025) para a NF-e, a NFC-e e a NFS-e.
//
// As regras e os dados vêm das calculadoras abertas da Receita Federal (licença MIT; ver THIRD_PARTY_NOTICES.md na raiz
// do repositório): `calculadora-rtc-regime-regular` e `calculadora-rtc-simples-nacional`. Este pacote é puro: não fala com
// o banco nem com a SEFAZ. Os dados de referência (tabelas rtc_*) entram por Referencia, carregada uma vez por processo.
//
// Política numérica (a mesma da Receita, ADR003 delas): a conta é exata; cada número publicado é arredondado uma única vez,
// na casa do leiaute (valor em 2 casas, alíquota em 4), em HALF_EVEN (NBR 5891), e o número publicado é o que entra na
// conta seguinte. Somas usam os valores publicados, então totais e partes sempre fecham.
package ibscbs

import "github.com/shopspring/decimal"

const (
	escalaValor    = 2
	escalaAliquota = 4
	// escalaDivisao: a divisão é a única operação que pode não terminar. A Receita usa 34 dígitos significativos
	// (decimal128); aqui 38 casas decimais, que cobrem o mesmo com folga para valores de até 12 dígitos inteiros.
	escalaDivisao = 38
)

var (
	umDec = decimal.NewFromInt(1)
)

// ArredondarValor é o valor fiscal: 2 casas, HALF_EVEN.
func ArredondarValor(d decimal.Decimal) decimal.Decimal { return d.RoundBank(escalaValor) }

// ArredondarAliquota é a alíquota publicada: 4 casas (pontos percentuais), HALF_EVEN.
func ArredondarAliquota(d decimal.Decimal) decimal.Decimal { return d.RoundBank(escalaAliquota) }

func dividir(a, b decimal.Decimal) decimal.Decimal { return a.DivRound(b, escalaDivisao) }

// percentualParaFracao converte pontos percentuais em fração (exato): 1.25 -> 0.0125.
func percentualParaFracao(p decimal.Decimal) decimal.Decimal { return p.Shift(-2) }

// fracaoParaPercentual converte fração em pontos percentuais (exato): 0.0125 -> 1.25.
func fracaoParaPercentual(f decimal.Decimal) decimal.Decimal { return f.Shift(2) }

// Package condicoes são as condições de pagamento configuráveis (OE-11): "30/60/90", "entrada 30 % + 2x", "28 dias fora o mês",
// "todo dia 10 do mês seguinte". Uma condição só diz como o total vira parcelas (vencimento e valor); o resto, a venda, a compra
// e o Financeiro já faziam. Traz também o desconto por antecipação, que o sistema sugere na baixa (como a multa e os juros da
// OE-17, mas antes do vencimento: o desconto vale até uma data, os encargos só existem depois do vencimento, nunca os dois).
package condicoes

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// Ajuste do vencimento que cai em fim de semana ou feriado (FIN-12).
const (
	AjusteManter          = "manter"            // não mexe na data (padrão, o comportamento de sempre)
	AjusteProximoDiaUtil  = "proximo_dia_util"  // passa para o primeiro dia útil depois
	AjusteDiaUtilAnterior = "dia_util_anterior" // volta para o último dia útil antes
)

// Bases do prazo de uma parcela.
const (
	BaseEmissao = "emissao"  // emissão + N dias
	BaseFimMes  = "fim_mes"  // último dia do mês da emissão + N dias
	BaseDiaFixo = "dia_fixo" // dia N do mês, M meses depois da emissão
)

// Parcelas escolhidas pelo desconto por antecipação.
const (
	DescTodas    = "todas"    // todas as parcelas que vencem depois da emissão
	DescMarcadas = "marcadas" // só as parcelas marcadas
)

// MaxParcelas é o limite de parcelas de uma condição (o mesmo do parcelamento do Financeiro e dos documentos: texto.MaxParcelas).
const MaxParcelas = texto.MaxParcelas

var cem = decimal.NewFromInt(100)

// ParcelaCond é uma linha da condição.
type ParcelaCond struct {
	Numero      int
	Base        string
	Dias        int // emissao e fim_mes: dias depois; dia_fixo: o dia do mês
	Meses       int // só dia_fixo
	Percentual  decimal.Decimal
	ComDesconto bool
}

// Cond é uma condição inteira, o que Gerar precisa.
type Cond struct {
	ID               string
	Nome             string
	DescontoPct      decimal.Decimal
	DescontoDias     int
	DescontoParcelas string
	Ajuste           string // AjusteManter (vazio também) ou um dos outros ajustes do vencimento
	UF               string // UF da loja, para os feriados estaduais (vazio = só os nacionais)
	Parcelas         []ParcelaCond
}

// Gerada é uma parcela calculada.
type Gerada struct {
	Numero      int
	Vencimento  time.Time
	Original    time.Time // vencimento antes do ajuste de dia útil (zero se não foi movido)
	Percentual  decimal.Decimal
	Valor       decimal.Decimal
	DescontoPct decimal.Decimal // zero = sem desconto por antecipação
	DescontoAte time.Time       // último dia para pagar com desconto (zero se não há)
}

// ErroGerar é a recusa de Gerar (texto para o usuário).
type ErroGerar string

func (e ErroGerar) Error() string { return string(e) }

// Vencimento calcula a data de uma parcela a partir da emissão (só o dia conta).
func Vencimento(p ParcelaCond, emissao time.Time) time.Time {
	e := br.DiaCivil(emissao)
	switch p.Base {
	case BaseFimMes:
		return br.FimMesEm(e, time.UTC).AddDate(0, 0, p.Dias)
	case BaseDiaFixo:
		m := time.Date(e.Year(), e.Month()+time.Month(p.Meses), 1, 0, 0, 0, 0, time.UTC)
		d := min(max(p.Dias, 1), diasDoMes(m))
		return time.Date(m.Year(), m.Month(), d, 0, 0, 0, 0, time.UTC)
	}
	return e.AddDate(0, 0, p.Dias)
}

// AjustarDia move o vencimento para um dia útil conforme o ajuste (feriados nacionais e da UF, br.DiaUtil). Dia que já é útil,
// ou ajuste «manter», volta igual. O dia útil anterior nunca fica antes da emissão (minimo): nesse caso vale o próximo dia útil.
func AjustarDia(d time.Time, ajuste, uf string, minimo time.Time) time.Time {
	switch ajuste {
	case AjusteProximoDiaUtil:
		return proximoUtil(d, uf)
	case AjusteDiaUtilAnterior:
		a := d
		for !br.DiaUtil(a, uf) {
			a = a.AddDate(0, 0, -1)
		}
		if a.Before(minimo) {
			return proximoUtil(d, uf)
		}
		return a
	}
	return d
}

func proximoUtil(d time.Time, uf string) time.Time {
	for !br.DiaUtil(d, uf) {
		d = d.AddDate(0, 0, 1)
	}
	return d
}

// Gerar divide o total pelos percentuais da condição: cada parcela é arredondada ao centavo e a última leva o resto, de modo
// que a soma fecha exatamente o total. O desconto por antecipação sai pronto em cada parcela que o tem.
func Gerar(c Cond, total decimal.Decimal, emissao time.Time) ([]Gerada, error) {
	n := len(c.Parcelas)
	if n == 0 {
		return nil, ErroGerar("A condição não tem parcelas.")
	}
	if !total.IsPositive() {
		return nil, ErroGerar("O total precisa ser maior que zero para gerar as parcelas.")
	}
	out := make([]Gerada, n)
	soma, pct := decimal.Zero, decimal.Zero
	e := br.DiaCivil(emissao)
	for i, p := range c.Parcelas {
		g := Gerada{Numero: i + 1, Vencimento: Vencimento(p, e), Percentual: p.Percentual}
		if aj := AjustarDia(g.Vencimento, c.Ajuste, c.UF, e); !aj.Equal(g.Vencimento) {
			g.Original, g.Vencimento = g.Vencimento, aj // o desconto por antecipação conta da data ajustada
		}
		if i < n-1 {
			g.Valor = total.Mul(p.Percentual).Div(cem).Round(2)
			soma = soma.Add(g.Valor)
		}
		pct = pct.Add(p.Percentual)
		if c.DescontoPct.IsPositive() && (c.DescontoParcelas != DescMarcadas || p.ComDesconto) {
			ate := g.Vencimento.AddDate(0, 0, -c.DescontoDias)
			// "Todas" não inclui o que vence na própria emissão (não há o que antecipar); "só as marcadas" vale o que o usuário marcou,
			// desde que a janela do desconto ainda não tenha passado na emissão.
			if !ate.Before(e) && (c.DescontoParcelas == DescMarcadas || g.Vencimento.After(e)) {
				g.DescontoPct, g.DescontoAte = c.DescontoPct, ate
			}
		}
		out[i] = g
	}
	if !pct.Equal(cem) {
		return nil, ErroGerar(fmt.Sprintf("Os percentuais da condição somam %s %%, e precisam fechar 100 %%.", pct.StringFixed(2)))
	}
	out[n-1].Valor = total.Sub(soma)
	for _, g := range out {
		if !g.Valor.IsPositive() {
			return nil, ErroGerar("O total é pequeno demais para dividir nesta condição: uma parcela ficaria sem valor.")
		}
	}
	return out, nil
}

// DescontoDe é o desconto por antecipação de pagar "base" em "pago" uma parcela que dá "pct" % até o dia "ate" (inclusive).
// Fora da janela (pago depois de "ate") ou sem percentual, não há desconto. Arredonda ao centavo, meio para cima.
// "ate" nunca passa do vencimento: ajustado por quem chama com Janela.
func DescontoDe(base, pct decimal.Decimal, ate, pago time.Time) decimal.Decimal {
	if !base.IsPositive() || !pct.IsPositive() || ate.IsZero() || br.DiaCivil(pago).After(br.DiaCivil(ate)) {
		return decimal.Zero
	}
	return base.Mul(pct).Div(cem).Round(2)
}

// Janela é o último dia em que o desconto vale: o dia combinado, nunca depois do vencimento atual da conta (se o vencimento
// foi antecipado depois de gerada a parcela, o desconto não sobrevive ao vencimento). Assim, desconto e encargos de atraso
// (que só existem depois do vencimento) nunca andam juntos.
func Janela(ate, vencimento time.Time) time.Time {
	if br.DiaCivil(ate).After(br.DiaCivil(vencimento)) {
		return br.DiaCivil(vencimento)
	}
	return br.DiaCivil(ate)
}

func diasDoMes(primeiro time.Time) int {
	return br.FimMesEm(primeiro, time.UTC).Day()
}

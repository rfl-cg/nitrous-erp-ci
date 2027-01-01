// Package cobranca é a régua de cobrança (OE-17): multa e juros de atraso por loja, sugeridos na baixa da conta a receber;
// lembretes por dias de vencimento (D-3, D+1, D+7…) enviados por e-mail pela rotina diária da W-01b; saída da cobrança por
// cliente; e o histórico do que foi enviado em cada conta. O envio automático por WhatsApp espera a V-04: hoje só há o link
// wa.me manual. Tudo vem desligado.
package cobranca

import (
	"time"

	"github.com/shopspring/decimal"
	"nitrous/api/internal/platform/br"
)

// DiasPorMes é a base do pro rata die: 1/30 do juros mensal por dia de atraso.
const DiasPorMes = 30

// Politica é o que a loja cobra de quem paga depois do vencimento.
type Politica struct {
	Ativa       bool
	MultaPct    decimal.Decimal // uma vez, sobre o valor em atraso
	JurosMesPct decimal.Decimal // ao mês, pro rata die
	Carencia    int             // dias de atraso sem cobrança
	TetoPct     decimal.Decimal // os juros acumulados nunca passam deste % do valor
	Regua       bool            // a régua de lembretes está ligada na loja (não entra no cálculo)
}

// Calculo é o resultado de Calcular.
type Calculo struct {
	DiasAtraso int
	Multa      decimal.Decimal
	Juros      decimal.Decimal
	Teto       bool // o teto limitou os juros
}

// Total é multa mais juros.
func (c Calculo) Total() decimal.Decimal { return c.Multa.Add(c.Juros) }

var cem = decimal.NewFromInt(100)

// Calcular dá a multa e os juros de pagar "base" na data "pago" uma conta que venceu em "venc" (só a data conta).
// Dentro da carência, ou sem atraso, ou com a política desligada, não há encargo. Passada a carência, cobra-se a multa
// inteira e os juros de todos os dias de atraso (não só dos que passam da carência). Arredonda para o centavo (meio para
// cima), multa e juros cada um.
func Calcular(base decimal.Decimal, venc, pago time.Time, p Politica) Calculo {
	dias := int(br.DiaCivil(pago).Sub(br.DiaCivil(venc)).Hours() / 24)
	out := Calculo{DiasAtraso: max(dias, 0), Multa: decimal.Zero, Juros: decimal.Zero}
	if !p.Ativa || dias <= 0 || dias <= p.Carencia || base.Sign() <= 0 {
		return out
	}
	out.Multa = base.Mul(p.MultaPct).Div(cem).Round(2)
	juros := base.Mul(p.JurosMesPct).Mul(decimal.NewFromInt(int64(dias))).DivRound(cem.Mul(decimal.NewFromInt(DiasPorMes)), 8)
	if teto := base.Mul(p.TetoPct).Div(cem); juros.GreaterThan(teto) {
		juros, out.Teto = teto, true
	}
	out.Juros = juros.Round(2)
	return out
}

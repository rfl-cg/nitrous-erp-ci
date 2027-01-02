package mensalidades

// Contas puras de datas e valores do ciclo. Datas de calendário são meia-noite UTC do dia de Brasília (br.DiaEmBrasilia).

import (
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

const (
	// antecedência com que a fatura é gerada antes do vencimento (R16: a anual precisa existir no aviso de 30 dias)
	antecedenciaMensal = 10
	antecedenciaAnual  = 32
	avisoRenovacaoDias = 30
	// R14: abaixo disto a ampliação não gera fatura
	minimoProporcional = 5
	// R7: prazo de quem contrata com o teste vencido
	prazoPrimeiraDias = 3
)

func mesesDoCiclo(ciclo string) int {
	if ciclo == CicloAnual {
		return 12
	}
	return 1
}

// somarMeses anda n meses mantendo o dia âncora; mês curto fica no último dia (31/01 → 28/02 → 31/03).
func somarMeses(d time.Time, n, dia int) time.Time {
	primeiro := time.Date(d.Year(), d.Month()+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
	ultimo := primeiro.AddDate(0, 1, -1).Day()
	return primeiro.AddDate(0, 0, min(max(dia, 1), ultimo)-1)
}

func fimDoPeriodo(inicio time.Time, ciclo string, dia int) time.Time {
	return somarMeses(inicio, mesesDoCiclo(ciclo), dia).AddDate(0, 0, -1)
}

// diaUtil é o próprio dia ou o próximo útil (R9: sem fim de semana nem feriado nacional).
func diaUtil(d time.Time) time.Time {
	if br.DiaUtil(d, "") {
		return d
	}
	return br.ProximoDiaUtil(d, "")
}

func antecedencia(ciclo string, r ReguaCobranca) int {
	if ciclo == CicloAnual {
		return antecedenciaAnual
	}
	return max(antecedenciaMensal, r.AvisoAntesDias+2)
}

func dias(de, ate time.Time) int { return int(ate.Sub(de).Hours() / 24) }

// proporcional é a diferença pelos dias que restam do período, arredondada para baixo (a favor da empresa, R14).
func proporcional(diferenca decimal.Decimal, restam, total int) decimal.Decimal {
	if total <= 0 || restam <= 0 || !diferenca.IsPositive() {
		return decimal.Zero
	}
	return diferenca.Mul(decimal.NewFromInt(int64(min(restam, total)))).Div(decimal.NewFromInt(int64(total))).RoundDown(2)
}

// mensalizado compara ciclos e planos na mesma base (anual ÷ 12).
func mensalizado(valor decimal.Decimal, ciclo string) decimal.Decimal {
	return valor.Div(decimal.NewFromInt(int64(mesesDoCiclo(ciclo))))
}

func data(t time.Time) string { return t.Format("2006-01-02") }

func dataOpc(t *time.Time) string {
	if t == nil {
		return ""
	}
	return data(*t)
}

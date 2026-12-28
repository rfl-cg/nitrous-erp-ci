package relatorios

import (
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// Comparacao calcula o período de comparação de [de, ate] no servidor: "anterior" é o período de mesma duração logo antes;
// "ano_passado", o mesmo período um ano antes. Serve ao painel e aos relatórios com comparação (o MCP dá o mesmo resultado que a tela).
func Comparacao(modo, de, ate string) (string, string) {
	d, okData1 := br.DataISO(de)
	e, okData2 := br.DataISO(ate)
	if !okData1 || !okData2 || d.After(e) { // período incompleto ou invertido: não há com o que comparar
		return "", ""
	}
	switch modo {
	case "anterior":
		dias := int(e.Sub(d).Hours()/24) + 1
		fim := d.AddDate(0, 0, -1)
		return fim.AddDate(0, 0, -(dias - 1)).Format("2006-01-02"), fim.Format("2006-01-02")
	case "ano_passado":
		return umAnoAntes(d).Format("2006-01-02"), umAnoAntes(e).Format("2006-01-02")
	}
	return "", ""
}

// umAnoAntes volta um ano sem passar do fim do mês: 29/02/2028 vira 28/02/2027 (e não 01/03/2027).
func umAnoAntes(t time.Time) time.Time {
	ultimo := time.Date(t.Year()-1, t.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	dia := t.Day()
	if dia > ultimo {
		dia = ultimo
	}
	return time.Date(t.Year()-1, t.Month(), dia, 0, 0, 0, 0, time.UTC)
}

// VariacaoPct devolve a variação percentual (uma casa) de valor sobre anterior; vazio se não há base de comparação.
func VariacaoPct(valor, anterior decimal.Decimal) string {
	if anterior.IsZero() {
		return ""
	}
	v := valor.Sub(anterior).Div(anterior.Abs()).Mul(decimal.NewFromInt(100)).StringFixed(1)
	if v == "-0.0" { // variação que arredonda para zero não leva sinal
		return "0.0"
	}
	return v
}

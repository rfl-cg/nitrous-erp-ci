package num

import (
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
)

// DescontoAntecipacao lê o desconto por antecipação de uma parcela (OE-11): percentual e último dia vêm juntos, o dia não passa
// do vencimento. Vazio = a parcela não tem.
func DescontoAntecipacao(f apperr.Fields, campo, pct, ate string, venc time.Time) (decimal.Decimal, time.Time) {
	pct, ate = strings.TrimSpace(pct), strings.TrimSpace(ate)
	if pct == "" && ate == "" {
		return decimal.Zero, time.Time{}
	}
	p := Dec(f, campo+".desconto_pct", pct)
	d := Data(f, campo+".desconto_ate", ate, true)
	if !p.IsPositive() || p.GreaterThanOrEqual(decimal.NewFromInt(100)) || p.Exponent() < -2 {
		f.Add(campo+".desconto_pct", "O desconto por antecipação deve ser de 0,01% a menos de 100%.")
	}
	if d == nil {
		return decimal.Zero, time.Time{}
	}
	if d.After(venc) {
		f.Add(campo+".desconto_ate", "O último dia do desconto não pode ser posterior ao vencimento.")
	}
	return p, *d
}

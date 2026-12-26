package correios

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/num"
)

// moeda lê o valor como os Correios devolvem: texto com vírgula decimal («28,50», «1.234,56») ou número JSON.
type moeda struct{ decimal.Decimal }

func (m *moeda) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if bytes.Equal(b, []byte("null")) {
		return nil
	}
	s := strings.Trim(string(b), `"`)
	if s == "" {
		return nil
	}
	d, ok := num.Texto(s) // «28,50», «1.234,56» e «12.3» (DUP-248); milhar mal posto, como «1.2,3», não é número
	if !ok {
		return fmt.Errorf("correios: valor numérico inválido %q", s)
	}
	m.Decimal = d
	return nil
}

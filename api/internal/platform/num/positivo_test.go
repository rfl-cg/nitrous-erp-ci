package num

import (
	"github.com/shopspring/decimal"
	"testing"
)

func TestPositivoOuNil(t *testing.T) {
	for _, v := range []int64{-1, 0, 1} {
		d := decimal.New(v, -2)
		if p := PositivoOuNil(d); (p != nil) != (v > 0) || p != nil && !p.Equal(d) {
			t.Errorf("%v: %v", d, p)
		}
	}
}

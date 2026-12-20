package conector

import (
	"reflect"
	"testing"
)

// DUP-249: SepararEscopos (antes splitEscopos em nuvemshop e shopify, idênticas).
func TestSepararEscopos(t *testing.T) {
	casos := []struct {
		in   string
		want []string
	}{
		{"", []string{}},
		{" , ,", []string{}},
		{"read_products", []string{"read_products"}},
		{"read_products, write_orders ,,read_orders", []string{"read_products", "write_orders", "read_orders"}},
	}
	for _, c := range casos {
		got := SepararEscopos(c.in)
		if got == nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("SepararEscopos(%q) = %#v; esperava %#v (lista não nula)", c.in, got, c.want)
		}
	}
}

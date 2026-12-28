package conector

import "testing"

// DUP-104: IDJSON é o id do canal como número (inteiro de 64 bits) ou texto, como as três cópias que substituiu.
func TestIDJSON(t *testing.T) {
	casos := []struct {
		entrada string
		want    any
	}{
		{"123", int64(123)},
		{"0012", int64(12)},
		{"-5", int64(-5)},
		{"9223372036854775808", "9223372036854775808"}, // passa do int64: fica texto
		{"abc", "abc"},
		{"", ""},
	}
	for _, c := range casos {
		if got := IDJSON(c.entrada); got != c.want {
			t.Errorf("IDJSON(%q) = %#v (%T), quer %#v (%T)", c.entrada, got, got, c.want, c.want)
		}
	}
}

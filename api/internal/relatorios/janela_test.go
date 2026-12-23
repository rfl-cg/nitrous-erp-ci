package relatorios

import (
	"fmt"
	"testing"
)

func TestSQLJanelaIgualAoLiteralAntigo(t *testing.T) {
	for _, c := range []Consulta{{Limite: 25}, {Limite: 25, Offset: 50}, {Limite: 500, Offset: 0}, {Limite: 100, Offset: 100}} {
		if got, want := c.SQLJanela(), fmt.Sprintf(" LIMIT %d OFFSET %d", c.Limite, c.Offset); got != want {
			t.Errorf("%q != %q", got, want)
		}
	}
}

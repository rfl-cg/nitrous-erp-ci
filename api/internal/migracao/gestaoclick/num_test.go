package gestaoclick

import (
	"encoding/json"
	"testing"
)

func TestNumAceitaNumeroOuTexto(t *testing.T) {
	var v struct {
		A, B, C, D, E, F Num
	}
	in := `{"A":3,"B":"4","C":"80.0000","D":null,"E":"abc","F":"1,5"}`
	if err := json.Unmarshal([]byte(in), &v); err != nil {
		t.Fatal(err)
	}
	if v.A != 3 || v.B != 4 || v.C != 80 || v.D != 0 || v.E != 0 || v.F != 0 {
		t.Fatalf("%+v", v)
	}
}

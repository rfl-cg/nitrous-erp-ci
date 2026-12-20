package iagasto

import "testing"

func TestAcessoPERM39(t *testing.T) {
	d, m := int64(100), int64(300)
	u := UsoPessoalIA{Dia: 50, Mes: 270, TetoDia: &d, TetoMes: &m}
	if u.excede(30) || !u.excede(31) {
		t.Fatal("teto mensal")
	}
	u.Mes = 0
	if u.excede(50) || !u.excede(51) {
		t.Fatal("teto diário")
	}
}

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

func TestAcessoPERM39Mensagens(t *testing.T) {
	if m := mensagemTeto("Vendedores", "dia", 0); m != "O limite de IA do grupo Vendedores foi atingido hoje. É renovado à meia-noite." {
		t.Fatal(m)
	}
	if m := mensagemTeto("", "dia", 200_000); m != "Você atingiu o seu limite de IA de hoje (US$ 0,20). É renovado à meia-noite." {
		t.Fatal(m)
	}
	if m := mensagemTeto("Vendas", "mes", 0); m != "O limite de IA do grupo Vendas foi atingido neste mês. É renovado no dia 1º do próximo mês." {
		t.Fatal(m)
	}
	d, m := int64(100), int64(300)
	if p, v := (UsoPessoalIA{Dia: 100, Mes: 0, TetoDia: &d, TetoMes: &m}).bloqueio(1); p != "dia" || v != 100 {
		t.Fatal(p, v)
	}
	if p, v := (UsoPessoalIA{Dia: 0, Mes: 300, TetoDia: &d, TetoMes: &m}).bloqueio(1); p != "mes" || v != 300 {
		t.Fatal(p, v)
	}
}

package avaliacao

import (
	"encoding/json"
	"testing"
)

// conferencia-58: a nota não conta dígito de nome como número, e «zero» vale por 0.
func TestConferencia58NotaDosNumeros(t *testing.T) {
	if temNumeros("Faltam: Cimento (P003) e Fita (P007).", []string{"3", "7"}) {
		t.Error("o dígito do código contou como número")
	}
	if !temNumeros("Cimento CP-II 50kg: saldo zero.", []string{"0"}) {
		t.Error("«saldo zero» devia valer 0")
	}
	if temNumeros("O zerozinho não conta.", []string{"0"}) {
		t.Error("«zero» só como palavra")
	}
}

// Como no produto real, os cartões de uma lista filtrada por pessoa somam só as linhas dela.
func TestConferencia58ResumoDoMundoSegueOCliente(t *testing.T) {
	for _, f := range Ferramentas() {
		if f.Name != "listar_contas_a_receber" {
			continue
		}
		v, err := f.Run(t.Context(), json.RawMessage(`{"cliente":"boa compra","situacao":"vencida"}`))
		if err != nil {
			t.Fatal(err)
		}
		r := v.(saidaFerramenta)["resumo"].(saidaFerramenta)
		// a situação não entra nos cartões: a conta que vence hoje continua contada
		if r["vencidas_total"] != "1250.00" || r["vencidas_quantidade"] != 1 || r["vencem_hoje_total"] != "300.00" || r["a_vencer_quantidade"] != 0 {
			t.Fatalf("resumo do cliente: %v", r)
		}
		return
	}
	t.Fatal("sem listar_contas_a_receber")
}

func TestConferencia58NotaColadaEZero(t *testing.T) {
	for _, tt := range []struct {
		resposta string
		esperado []string
		passa    bool
	}{
		{"Saldo: 7un.", []string{"7"}, true},
		{"São 7pçs.", []string{"7"}, true},
		{"Não há estoque: saldo zero, e o mínimo é 30.", []string{"0"}, true},
		{"Não é saldo zero: temos 30 sacos.", []string{"0"}, false},
		{"Saldo zero e 3 abaixo do mínimo.", []string{"0", "3"}, false},
	} {
		if temNumeros(tt.resposta, tt.esperado) != tt.passa {
			t.Errorf("%q %v: esperava %v", tt.resposta, tt.esperado, tt.passa)
		}
	}
}

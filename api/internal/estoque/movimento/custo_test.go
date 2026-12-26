package movimento

import (
	"testing"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

// misturar é o custo médio ponderado de uma entrada (OE-21). Não arredonda: o arredondamento (max(4, casas da empresa)) é do
// gravarCusto, que precisa do banco e fica coberto pelos testes de custo da suíte app.
func TestMisturar(t *testing.T) {
	casos := []struct {
		nome                       string
		antes, vigente, qtd, custo string
		quer                       string // custo sem arredondar, comparado com Equal
	}{
		{"saldo zero leva o custo da entrada", "0", "10", "5", "20", "20"},
		{"saldo negativo leva o custo da entrada", "-3", "10", "5", "20", "20"},
		{"saldo negativo que a entrada não cobre ainda leva o da entrada", "-5", "10", "5", "20", "20"},
		{"saldo negativo que a entrada deixa positivo leva o da entrada", "-2", "10", "5", "20", "20"},
		{"média simples", "10", "10", "10", "20", "15"},
		{"ponderada", "30", "10", "10", "20", "12.5"},
		{"entrada com custo zero (bonificação) dilui o custo", "10", "10", "10", "0", "5"},
		{"saldo antes e custo vigente zero", "10", "0", "10", "20", "10"},
		{"quantidade fracionada de 3 casas", "1.500", "10", "0.500", "20", "12.5"},
		{"sem entrada (qtd zero) mantém o vigente", "10", "10", "0", "99", "10"},
		{"custo igual não muda", "7", "13.37", "3", "13.37", "13.37"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := misturar(d(c.antes), d(c.vigente), d(c.qtd), d(c.custo)); !got.Equal(d(c.quer)) {
				t.Fatalf("misturar(%s, %s, %s, %s) = %s, quer %s", c.antes, c.vigente, c.qtd, c.custo, got, c.quer)
			}
		})
	}
}

// A média ponderada nunca sai do intervalo entre o custo vigente e o da entrada quando há saldo positivo.
func TestMisturarFicaEntreOsCustos(t *testing.T) {
	for _, antes := range []string{"0.001", "1", "7.5", "1000"} {
		for _, qtd := range []string{"0.001", "1", "3.333", "999"} {
			for _, par := range [][2]string{{"1", "9"}, {"9", "1"}, {"5", "5"}, {"0", "4"}} {
				m := misturar(d(antes), d(par[0]), d(qtd), d(par[1]))
				lo, hi := decimal.Min(d(par[0]), d(par[1])), decimal.Max(d(par[0]), d(par[1]))
				if m.LessThan(lo.Sub(d("0.0000000001"))) || m.GreaterThan(hi.Add(d("0.0000000001"))) {
					t.Errorf("misturar(%s, %s, %s, %s) = %s fora de [%s, %s]", antes, par[0], qtd, par[1], m, lo, hi)
				}
			}
		}
	}
}

func TestOrigemCusto(t *testing.T) {
	casos := []struct{ origem, quer string }{
		{"transferencia", CustoTransferencia},
		{"devolucao", CustoDevolucao},
		{"estorno_venda", CustoEstornoVenda},
		// origens de estoque que NÃO mudam o custo médio por este caminho
		{"compra", ""},
		{"estorno_compra", ""},
		{"ajuste", ""},
		{"zerar", ""},
		{"saldo_inicial", ""},
		{"cadastro", ""},
		{"venda", ""},
		{"", ""},
		{"Transferencia", ""}, // a comparação é exata
		{"transferencia ", ""},
		{"desconhecida", ""},
	}
	for _, c := range casos {
		if got := origemCusto(c.origem); got != c.quer {
			t.Errorf("origemCusto(%q) = %q, quer %q", c.origem, got, c.quer)
		}
	}
}

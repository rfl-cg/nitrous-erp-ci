package vendas

import (
	"testing"

	"github.com/shopspring/decimal"
)

// ROB-123: linha com valor e sem unidades trava a devolução com aviso; linha de graça ou com unidades não.
func TestLinhaSemUnidades(t *testing.T) {
	d := decimal.RequireFromString
	linha := func(ordem int, vendido, liquido string) linhaDev {
		return linhaDev{ordem: ordem, vendido: d(vendido), liquido: d(liquido)}
	}
	casos := []struct {
		nome  string
		itens []linhaDev
		ordem int // 0 = nenhuma
	}{
		{"todas com unidades", []linhaDev{linha(1, "2", "10.00"), linha(2, "1", "5.00")}, 0},
		{"zero e de graça: nada a devolver em dinheiro", []linhaDev{linha(1, "0", "0.00")}, 0},
		{"zero com valor", []linhaDev{linha(1, "2", "10.00"), linha(2, "0", "3.50")}, 2},
		{"negativo com valor", []linhaDev{linha(1, "-1", "3.50")}, 1},
		{"sem linhas", nil, 0},
	}
	for _, c := range casos {
		l, ok := linhaSemUnidades(c.itens)
		if ok != (c.ordem != 0) || (ok && l.ordem != c.ordem) {
			t.Errorf("%s: ok=%v ordem=%d, quer ordem %d", c.nome, ok, l.ordem, c.ordem)
		}
	}
}

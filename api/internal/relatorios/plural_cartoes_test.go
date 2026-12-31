package relatorios

import "testing"

// UX-67: quantidade 1 vai no singular nos cartões; 0 e 2 ou mais continuam como eram.
func TestDetalhesCartoesPlural(t *testing.T) {
	casos := []struct{ got, quer string }{
		{detalheVendasTicket(1, "10,00"), "1 venda · ticket médio R$ 10,00"},
		{detalheVendasTicket(0, "0,00"), "0 vendas · ticket médio R$ 0,00"},
		{detalheVendasTicket(2, "10,00"), "2 vendas · ticket médio R$ 10,00"},
		{detalheVendasSemFrete(1), "1 venda · sem o frete"},
		{detalheVendasSemFrete(0), "0 vendas · sem o frete"},
		{detalheVendasSemFrete(2), "2 vendas · sem o frete"},
		{detalheAgingTotal(1, 1, AgingReceber), "1 título · 1 cliente"},
		{detalheAgingTotal(0, 0, AgingReceber), "0 títulos · 0 clientes"},
		{detalheAgingTotal(5, 1, AgingReceber), "5 títulos · 1 cliente"},
		{detalheAgingTotal(1, 3, AgingReceber), "1 título · 3 clientes"},
		{detalheAgingTotal(1, 1, AgingPagar), "1 título · 1 fornecedor"},
		{detalheAgingTotal(4, 2, AgingPagar), "4 títulos · 2 fornecedores"},
		{detalheAgingTotal(2, 1, AgingPagar), "2 títulos · 1 fornecedor"},
		{detalheAgingFaixa("12,5", 1), "12,5% do total · 1 título"},
		{detalheAgingFaixa("0", 0), "0% do total · 0 títulos"},
		{detalheAgingFaixa("50", 2), "50% do total · 2 títulos"},
		{detalheEstoqueParado(1), "sem venda há 1 dia ou mais"},
		{detalheEstoqueParado(2), "sem venda há 2 dias ou mais"},
		{detalheEstoqueParado(90), "sem venda há 90 dias ou mais"},
	}
	for _, c := range casos {
		if c.got != c.quer {
			t.Errorf("got %q, quer %q", c.got, c.quer)
		}
	}
}

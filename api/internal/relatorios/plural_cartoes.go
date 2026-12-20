package relatorios

import (
	"fmt"

	"nitrous/api/internal/platform/texto"
)

// UX-67: textos dos cartões que chegam a 1 vão no singular («1 venda», «1 título»); o resto sai como era.

// detalheVendasTicket: «1 venda · ticket médio R$ 10,00», «3 vendas · ticket médio R$ 10,00».
func detalheVendasTicket(vendas int, ticket string) string {
	return texto.Plural(vendas, "venda", "vendas") + " · ticket médio R$ " + ticket
}

// detalheVendasSemFrete: «1 venda · sem o frete», «3 vendas · sem o frete».
func detalheVendasSemFrete(vendas int) string {
	return texto.Plural(vendas, "venda", "vendas") + " · sem o frete"
}

// detalheAgingTotal: «1 título · 1 cliente», «3 títulos · 2 fornecedores»; os dois números são independentes.
func detalheAgingTotal(titulos, entidades int, lado string) string {
	ent := texto.Plural(entidades, "cliente", "clientes")
	if lado == AgingPagar {
		ent = texto.Plural(entidades, "fornecedor", "fornecedores")
	}
	return texto.Plural(titulos, "título", "títulos") + " · " + ent
}

// detalheAgingFaixa: «12,5% do total · 1 título».
func detalheAgingFaixa(percentual string, titulos int) string {
	return percentual + "% do total · " + texto.Plural(titulos, "título", "títulos")
}

// detalheEstoqueParado: «sem venda há 1 dia ou mais», «sem venda há 90 dias ou mais».
func detalheEstoqueParado(dias int) string {
	return fmt.Sprintf("sem venda há %s ou mais", texto.Plural(dias, "dia", "dias"))
}

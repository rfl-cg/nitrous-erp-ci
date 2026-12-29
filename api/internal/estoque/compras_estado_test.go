package estoque

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

func linhaProduto(qtd, recebida string) CompraItem {
	return CompraItem{Tipo: "produto", Quantidade: qtd, Recebida: recebida}
}

func linhaServico(qtd, recebida string) CompraItem {
	return CompraItem{Tipo: "servico", Quantidade: qtd, Recebida: recebida}
}

// estadoRecebimento resume a chegada da mercadoria pelas linhas de produto.
func TestEstadoRecebimento(t *testing.T) {
	casos := []struct {
		nome  string
		itens []CompraItem
		quer  string
	}{
		{"sem linhas", nil, "nao_se_aplica"},
		{"só serviços", []CompraItem{linhaServico("1", "0"), linhaServico("2", "0")}, "nao_se_aplica"},
		{"serviço com «recebida» preenchida não conta", []CompraItem{linhaServico("1", "1")}, "nao_se_aplica"},
		{"nada chegou", []CompraItem{linhaProduto("10", "0")}, "pendente"},
		{"chegou em parte", []CompraItem{linhaProduto("10", "4")}, "em_parte"},
		{"chegou tudo", []CompraItem{linhaProduto("10", "10")}, "recebida"},
		{"chegou a mais conta como completo", []CompraItem{linhaProduto("10", "12")}, "recebida"},
		{"duas linhas, uma completa e outra pendente: em parte", []CompraItem{linhaProduto("10", "10"), linhaProduto("5", "0")}, "em_parte"},
		{"duas linhas, as duas em parte", []CompraItem{linhaProduto("10", "1"), linhaProduto("5", "2")}, "em_parte"},
		{"duas linhas, nenhuma chegou", []CompraItem{linhaProduto("10", "0"), linhaProduto("5", "0")}, "pendente"},
		{"duas linhas completas", []CompraItem{linhaProduto("10", "10"), linhaProduto("5", "6")}, "recebida"},
		{"serviço não atrapalha: produto pendente", []CompraItem{linhaServico("1", "0"), linhaProduto("3", "0")}, "pendente"},
		{"serviço não atrapalha: produto completo", []CompraItem{linhaServico("1", "0"), linhaProduto("3", "3")}, "recebida"},
		{"casas decimais: falta um pouco", []CompraItem{linhaProduto("2.5", "2.499")}, "em_parte"},
		{"casas decimais: completo", []CompraItem{linhaProduto("2.500", "2.5")}, "recebida"},
		{"quantidade zero e recebida zero: completo (0 >= 0)", []CompraItem{linhaProduto("0", "0")}, "recebida"},
		{"quantidade zero numa linha e pendente na outra", []CompraItem{linhaProduto("0", "0"), linhaProduto("4", "0")}, "pendente"},
		{"quantidade zero numa linha e parte na outra", []CompraItem{linhaProduto("0", "0"), linhaProduto("4", "1")}, "em_parte"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := estadoRecebimento(c.itens); got != c.quer {
				t.Fatalf("estadoRecebimento = %q; quer %q", got, c.quer)
			}
		})
	}
}

// O texto inválido nas colunas vira zero (o erro é descartado): o teste fixa o que acontece hoje.
func TestEstadoRecebimentoTextoInvalidoViraZero(t *testing.T) {
	casos := []struct {
		nome  string
		itens []CompraItem
		quer  string
	}{
		{"quantidade inválida, nada recebido: 0 >= 0, completo", []CompraItem{linhaProduto("abc", "0")}, "recebida"},
		{"quantidade vazia, nada recebido: completo", []CompraItem{linhaProduto("", "")}, "recebida"},
		{"quantidade inválida e algo recebido: completo", []CompraItem{linhaProduto("abc", "3")}, "recebida"},
		{"recebida inválida com quantidade válida: pendente", []CompraItem{linhaProduto("3", "xyz")}, "pendente"},
		{"recebida vazia com quantidade válida: pendente", []CompraItem{linhaProduto("3", "")}, "pendente"},
		{"vírgula decimal não é lida (a API manda ponto): vira zero", []CompraItem{linhaProduto("2,5", "2,5")}, "recebida"},
		{"recebida com vírgula vira zero: pendente", []CompraItem{linhaProduto("3", "3,0")}, "pendente"},
		{"recebida negativa não conta como recebida", []CompraItem{linhaProduto("3", "-1")}, "pendente"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := estadoRecebimento(c.itens); got != c.quer {
				t.Fatalf("estadoRecebimento = %q; quer %q", got, c.quer)
			}
		})
	}
}

func linhaDev(nome, tipo, comprado, recebido, ja string) linhaDevCompra {
	return linhaDevCompra{
		it:       CompraItem{Nome: nome, Tipo: tipo},
		comprado: decimal.RequireFromString(comprado),
		recebido: decimal.RequireFromString(recebido),
		jaQtd:    decimal.RequireFromString(ja),
	}
}

// regraDevolucaoCompra: o que a compra devolve ao fornecedor, linha a linha (só o recebido, menos o já devolvido).
func TestRegraDevolucaoCompraRecusaServico(t *testing.T) {
	r := regraDevolucaoCompra(false)
	if m := r.Recusa(linhaDev("Frete", "servico", "1", "0", "0"), decimal.NewFromInt(1)); m != "Frete é um serviço: não há mercadoria para devolver." {
		t.Fatalf("serviço: %q", m)
	}
	if m := r.Recusa(linhaDev("Parafuso", "produto", "1", "1", "0"), decimal.NewFromInt(1)); m != "" {
		t.Fatalf("produto não pode ser recusado: %q", m)
	}
	// A recusa vale para qualquer tipo que não seja «produto» (inclusive vazio).
	if m := r.Recusa(linhaDev("X", "", "1", "1", "0"), decimal.NewFromInt(1)); m == "" {
		t.Fatalf("tipo vazio deveria ser recusado como não-produto")
	}
}

func TestRegraDevolucaoCompraMensagensDeExcesso(t *testing.T) {
	q := decimal.NewFromInt(99)
	casos := []struct {
		nome   string
		oculta bool
		l      linhaDevCompra
		quer   string
	}{
		{"chegou tudo, oculta ou não: comprado e já devolvido", false, linhaDev("Parafuso", "produto", "10", "10", "3"),
			"Parafuso: é possível devolver no máximo 7 (comprado 10, já devolvido 3)."},
		{"chegou tudo e oculta: a primeira mensagem vence", true, linhaDev("Parafuso", "produto", "10", "10", "3"),
			"Parafuso: é possível devolver no máximo 7 (comprado 10, já devolvido 3)."},
		{"chegou em parte e oculta (YT-10): não revela o pedido", true, linhaDev("Parafuso", "produto", "10", "4", "1"),
			"Parafuso: é possível devolver no máximo 3 (o recebido, menos o já devolvido)."},
		{"chegou em parte e visível: mostra comprado, recebido e devolvido", false, linhaDev("Parafuso", "produto", "10", "4", "1"),
			"Parafuso: é possível devolver no máximo 3 (comprado 10, recebido 4, já devolvido 1)."},
		{"recebido a mais que o comprado cai na terceira mensagem", false, linhaDev("Parafuso", "produto", "10", "12", "0"),
			"Parafuso: é possível devolver no máximo 12 (comprado 10, recebido 12, já devolvido 0)."},
		{"recebido a mais e oculta cai na segunda", true, linhaDev("Parafuso", "produto", "10", "12", "0"),
			"Parafuso: é possível devolver no máximo 12 (o recebido, menos o já devolvido)."},
		{"casas decimais saem sem zeros à direita", false, linhaDev("Fio", "produto", "2.50", "2.5", "0.25"),
			"Fio: é possível devolver no máximo 2.25 (comprado 2.5, já devolvido 0.25)."},
		{"nada recebido: disponível zero", false, linhaDev("Parafuso", "produto", "10", "0", "0"),
			"Parafuso: é possível devolver no máximo 0 (comprado 10, recebido 0, já devolvido 0)."},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := regraDevolucaoCompra(c.oculta).Excede(c.l, q); got != c.quer {
				t.Fatalf("Excede:\n got %q\nquer %q", got, c.quer)
			}
		})
	}
}

func TestRegraDevolucaoCompraMensagemFixaEDisponivel(t *testing.T) {
	r := regraDevolucaoCompra(false)
	if r.NaoExiste != "Esta linha não existe na compra." {
		t.Fatalf("NaoExiste = %q", r.NaoExiste)
	}
	// Em nenhuma mensagem de excesso vaza a palavra «pedido» (YT-10).
	for _, oculta := range []bool{true, false} {
		for _, l := range []linhaDevCompra{linhaDev("P", "produto", "10", "10", "0"), linhaDev("P", "produto", "10", "4", "0")} {
			if m := regraDevolucaoCompra(oculta).Excede(l, decimal.NewFromInt(1)); strings.Contains(strings.ToLower(m), "pedido") {
				t.Fatalf("a mensagem não pode falar do pedido: %q", m)
			}
		}
	}
	// O que pode voltar é o recebido menos o já devolvido, nunca o comprado.
	if d := r.Disponivel(linhaDev("P", "produto", "10", "4", "1")); !d.Equal(decimal.NewFromInt(3)) {
		t.Fatalf("Disponivel = %s; quer 3", d)
	}
}

func TestRegraDevolucaoCompraValor(t *testing.T) {
	r := regraDevolucaoCompra(false)
	l := linhaDev("P", "produto", "4", "4", "0")
	l.liquido, l.jaValor = decimal.RequireFromString("100.00"), decimal.Zero
	// Uma de quatro: o proporcional.
	if v := r.Valor(l, decimal.NewFromInt(1)); !v.Equal(decimal.RequireFromString("25")) {
		t.Fatalf("1 de 4 = %s; quer 25", v)
	}
	// Tudo o que falta fecha a linha: sai o resto, para a soma das devoluções fechar com a compra.
	l.jaValor, l.jaQtd = decimal.RequireFromString("33.33"), decimal.NewFromInt(1)
	if v := r.Valor(l, decimal.NewFromInt(3)); !v.Equal(decimal.RequireFromString("66.67")) {
		t.Fatalf("o que falta (3 de 4, já 33,33) = %s; quer 66.67", v)
	}
	// Recebido menor que o comprado: a linha só fecha pela quantidade comprada, não pela recebida.
	p := linhaDev("P", "produto", "4", "2", "0")
	p.liquido = decimal.RequireFromString("100.00")
	if v := r.Valor(p, decimal.NewFromInt(2)); !v.Equal(decimal.RequireFromString("50")) {
		t.Fatalf("2 de 4 comprados (2 recebidos) = %s; quer 50 (não fecha a linha)", v)
	}
}

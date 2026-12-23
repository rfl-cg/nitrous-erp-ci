package vendas

import (
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// TEST-108: mesmasLinhasDePreco decide se o pedido gravado pode manter os preços; mexer em qualquer um dos campos refaz o cálculo.
func TestMesmasLinhasDePrecoTabela(t *testing.T) {
	loja, item := uuid.New(), uuid.New()
	d := decimal.RequireFromString
	novoAntes := func() Pedido {
		return Pedido{
			Etapa: Orcamento, LojaID: loja, CupomCodigo: "VERAO10", DataOrcamento: "2026-11-30", DataVenda: "2026-12-05",
			Itens: []PedidoItem{{ItemID: item, Quantidade: "2", ValorUnit: "10.00", Desconto: "1.00", DescontoTipo: "valor"}},
		}
	}
	linhas := func() []linha {
		return []linha{{itemID: item, qtd: d("2"), valor: d("10"), desc: d("1"), descTipo: "valor"}}
	}
	if !mesmasLinhasDePreco(novoAntes(), linhas(), loja, "2026-11-30", "verao10") {
		t.Fatalf("mesmas linhas, loja, data e cupom (sem diferenciar maiúscula): deveria ser igual")
	}
	// A data vazia (de um lado ou do outro) não conta como mudança.
	if !mesmasLinhasDePreco(novoAntes(), linhas(), loja, "", "VERAO10") {
		t.Errorf("data nova vazia: deveria ser igual")
	}
	semData := novoAntes()
	semData.DataOrcamento = ""
	if !mesmasLinhasDePreco(semData, linhas(), loja, "2026-11-30", "VERAO10") {
		t.Errorf("data gravada vazia: deveria ser igual")
	}
	// Na venda, a data que vale é a da venda, não a do orçamento.
	venda := novoAntes()
	venda.Etapa = Venda
	if mesmasLinhasDePreco(venda, linhas(), loja, "2026-11-30", "VERAO10") {
		t.Errorf("venda: a data do orçamento não vale, deveria diferir da data da venda")
	}
	if !mesmasLinhasDePreco(venda, linhas(), loja, "2026-12-05", "VERAO10") {
		t.Errorf("venda: a data da venda igual deveria ser igual")
	}

	casos := map[string]func(a *Pedido, ls []linha, l *uuid.UUID, data, cupom *string){
		"outra loja":       func(a *Pedido, ls []linha, l *uuid.UUID, data, cupom *string) { *l = uuid.New() },
		"outro cupom":      func(a *Pedido, ls []linha, l *uuid.UUID, data, cupom *string) { *cupom = "OUTRO" },
		"cupom tirado":     func(a *Pedido, ls []linha, l *uuid.UUID, data, cupom *string) { *cupom = "" },
		"outra data":       func(a *Pedido, ls []linha, l *uuid.UUID, data, cupom *string) { *data = "2026-12-01" },
		"quantidade":       func(a *Pedido, ls []linha, l *uuid.UUID, data, cupom *string) { ls[0].qtd = d("3") },
		"valor":            func(a *Pedido, ls []linha, l *uuid.UUID, data, cupom *string) { ls[0].valor = d("11") },
		"desconto manual":  func(a *Pedido, ls []linha, l *uuid.UUID, data, cupom *string) { ls[0].desc = d("2") },
		"tipo do desconto": func(a *Pedido, ls []linha, l *uuid.UUID, data, cupom *string) { ls[0].descTipo = "percentual" },
		"outro produto":    func(a *Pedido, ls []linha, l *uuid.UUID, data, cupom *string) { ls[0].itemID = uuid.New() },
		"linha a mais":     func(a *Pedido, ls []linha, l *uuid.UUID, data, cupom *string) { a.Itens = append(a.Itens, a.Itens[0]) },
		"linha a menos":    func(a *Pedido, ls []linha, l *uuid.UUID, data, cupom *string) { a.Itens = nil },
	}
	for nome, muda := range casos {
		a, ls, l, data, cupom := novoAntes(), linhas(), loja, "2026-11-30", "VERAO10"
		muda(&a, ls, &l, &data, &cupom)
		if mesmasLinhasDePreco(a, ls, l, data, cupom) {
			t.Errorf("%s: deveria diferir", nome)
		}
	}
}

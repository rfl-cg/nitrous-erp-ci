package vendas

import (
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
)

// TEST-122: itemInputDe refaz o input de uma linha gravada. Com a embalagem completa (fator, quantidade e valor digitados) volta o que
// foi digitado, com o fator; faltando qualquer uma das três partes, volta a quantidade base e o valor unitário gravados. Sem o id (a
// embalagem saiu do cadastro, fator-61b) a linha segue na caixa gravada.
func TestItemInputDeEmbalagem(t *testing.T) {
	item, emb, tab := uuid.New(), uuid.New(), uuid.New()
	base := PedidoItem{
		ItemID: item, Detalhes: "cor azul", Quantidade: "1200", ValorUnit: "1.7083", TabelaID: &tab, Desconto: "5", DescontoTipo: "percentual",
		EmbalagemFator: "12",
	}
	completa := base
	completa.EmbalagemID, completa.EmbalagemQuantidade, completa.EmbalagemValor = &emb, "100", "20.50"
	got := itemInputDe(completa)
	if got.EmbalagemID == nil || *got.EmbalagemID != emb || got.Fator != "12" || got.Quantidade != "100" || got.ValorUnit != "20.50" {
		t.Errorf("embalagem completa: embalagem %v, quantidade %q, valor %q; esperava a da embalagem (100 a 20.50)", got.EmbalagemID, got.Quantidade, got.ValorUnit)
	}
	if got.ItemID != item || got.Detalhes != "cor azul" || got.TabelaID == nil || *got.TabelaID != tab || got.Desconto != "5" || got.DescontoTipo != "percentual" {
		t.Errorf("os demais campos da linha têm que voltar: %+v", got)
	}

	semFator := completa
	semFator.EmbalagemFator = ""
	semQtd := completa
	semQtd.EmbalagemQuantidade = ""
	semValor := completa
	semValor.EmbalagemValor = ""
	semID := completa
	semID.EmbalagemID = nil
	if got := itemInputDe(semID); got.EmbalagemID != nil || got.Fator != "12" || got.Quantidade != "100" || got.ValorUnit != "20.50" {
		t.Errorf("embalagem excluída: embalagem %v, fator %q, quantidade %q, valor %q; esperava a caixa gravada, sem id", got.EmbalagemID, got.Fator, got.Quantidade, got.ValorUnit)
	}
	incompletas := map[string]PedidoItem{"sem fator": semFator, "sem quantidade da embalagem": semQtd, "sem valor da embalagem": semValor, "sem embalagem": base}
	for nome, it := range incompletas {
		got := itemInputDe(it)
		if got.EmbalagemID != nil || got.Fator != "" || got.Quantidade != "1200" || got.ValorUnit != "1.7083" {
			t.Errorf("%s: embalagem %v, quantidade %q, valor %q; esperava a quantidade base (1200 a 1.7083), sem embalagem", nome, got.EmbalagemID, got.Quantidade, got.ValorUnit)
		}
	}
}

// Só o preço «manual» sobrevive à refeita da linha; a origem que veio de regra de preço é resolvida de novo.
func TestItemInputDePrecoOrigemEOpcional(t *testing.T) {
	sim := true
	casos := []struct{ origem, esperado string }{
		{"manual", "manual"},
		{"Tabela Atacado · a partir de 12 un", ""},
		{"", ""},
		{"Manual", ""}, // só a grafia exata guardada pelo sistema vale
	}
	for _, c := range casos {
		got := itemInputDe(PedidoItem{PrecoOrigem: c.origem, Opcional: true, OpcionalAceito: &sim})
		if got.PrecoOrigem != c.esperado {
			t.Errorf("origem %q: voltou %q, esperava %q", c.origem, got.PrecoOrigem, c.esperado)
		}
		if !got.Opcional || got.OpcionalAceito == nil || !*got.OpcionalAceito {
			t.Errorf("origem %q: a escolha do opcional tem que voltar: %+v", c.origem, got)
		}
	}
}

// TEST-122: o que o documento travado mantém (itens com os lotes escolhidos, transporte, frete, entrega, desconto, condição e tipo)
// vem sempre do gravado; o que não é travado (cliente, observações) fica como o usuário mandou.
func TestTravarCamposMantemODocumento(t *testing.T) {
	d := decimal.RequireFromString
	item1, item2, lote1, lote2, transp, cliente := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	cond := uuid.New()
	end := &EnderecoEntrega{CEP: "01001000", Logradouro: "Rua Teste"}
	a := Pedido{
		Tipo: "servico", TransportadoraID: &transp, Frete: "15.90", EnderecoEntrega: end, EntregaNaNFe: true,
		Desconto: "10", DescontoTipo: "percentual", Condicao: "parcelado", CondicaoPagamentoID: &cond,
		Itens: []PedidoItem{
			{ItemID: item1, Quantidade: "5", ValorUnit: "2.00", lotesEscolhidos: []movimento.LoteQtd{{LoteID: lote1, Qtd: d("3")}, {LoteID: lote2, Qtd: d("2.50")}}},
			{ItemID: item2, Quantidade: "1", ValorUnit: "9.99"},
		},
		Parcelas: []ParcelaPedido{{Numero: 1, Vencimento: "2026-12-05", Valor: "10.00"}, {Numero: 2, Vencimento: "2027-01-05", Valor: "10.00"}},
	}
	outroItem := PedidoItemInput{ItemID: uuid.New(), Quantidade: "99", ValorUnit: "1"}
	in := PedidoInput{
		ClienteID: &cliente, Observacoes: "entregar de manhã", Tipo: "produto", Frete: "0", Desconto: "50", DescontoTipo: "valor", Condicao: "sem",
		Itens: []PedidoItemInput{outroItem, outroItem, outroItem},
	}
	got := travarCampos(in, a)

	if len(got.Itens) != 2 || got.Itens[0].ItemID != item1 || got.Itens[1].ItemID != item2 {
		t.Fatalf("itens = %+v, esperava os dois gravados, na ordem", got.Itens)
	}
	if got.Itens[0].Quantidade != "5" || got.Itens[0].ValorUnit != "2.00" || got.Itens[1].Quantidade != "1" || got.Itens[1].ValorUnit != "9.99" {
		t.Errorf("quantidade e valor dos itens têm que ser os gravados: %+v", got.Itens)
	}
	// Lotes escolhidos voltam como texto da decimal (2.50 → 2.5); a linha sem lotes não ganha lista.
	if l := got.Itens[0].Lotes; len(l) != 2 || l[0].LoteID != lote1 || l[0].Quantidade != "3" || l[1].LoteID != lote2 || l[1].Quantidade != "2.5" {
		t.Errorf("lotes da primeira linha = %+v", l)
	}
	if got.Itens[1].Lotes != nil {
		t.Errorf("linha sem lotes escolhidos não pode ganhar lotes: %+v", got.Itens[1].Lotes)
	}
	if got.TransportadoraID == nil || *got.TransportadoraID != transp || got.Frete != "15.90" || got.EnderecoEntrega != end || !got.EntregaNaNFe {
		t.Errorf("transporte e entrega: %+v", got)
	}
	if got.Desconto != "10" || got.DescontoTipo != "percentual" || got.Condicao != "parcelado" || got.CondicaoPagamentoID == nil || *got.CondicaoPagamentoID != cond {
		t.Errorf("desconto e condição: %+v", got)
	}
	if got.Tipo != "servico" {
		t.Errorf("tipo = %q, esperava o do documento (servico)", got.Tipo)
	}
	if len(got.Parcelas) != 2 || got.Parcelas[0].Valor != "10.00" || got.Parcelas[1].Vencimento != "2027-01-05" {
		t.Errorf("parcelas = %+v", got.Parcelas)
	}
	// O que não é travado segue o que o usuário mandou.
	if got.ClienteID == nil || *got.ClienteID != cliente || got.Observacoes != "entregar de manhã" {
		t.Errorf("cliente e observações não são travados: %+v", got)
	}
}

// Documento sem itens e sem parcelas: as listas voltam vazias (e não as da entrada).
func TestTravarCamposDocumentoVazio(t *testing.T) {
	in := PedidoInput{Itens: []PedidoItemInput{{ItemID: uuid.New(), Quantidade: "1"}}, Parcelas: []ParcelaPedidoInput{{Valor: "1"}}}
	got := travarCampos(in, Pedido{})
	if len(got.Itens) != 0 || len(got.Parcelas) != 0 {
		t.Errorf("itens %d, parcelas %d; esperava as listas do documento (vazias)", len(got.Itens), len(got.Parcelas))
	}
}

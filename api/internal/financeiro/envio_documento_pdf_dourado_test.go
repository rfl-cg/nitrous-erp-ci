package financeiro

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/pdfkit/pdfkittest"
)

// Dourado do PDF do recibo e da fatura (DUP-254): o conteúdo é reprodutível (data de criação fixa), então o hash dos bytes só muda
// se o PDF mudar. Mudou de propósito? Confira o PDF no leitor e atualize o hash no mesmo commit.
func TestDocumentoPDFDourado(t *testing.T) {
	base := DocumentoLancamento{
		Numero: 1234, Descricao: "Mensalidade de novembro", Parcela: 2, Parcelas: 3, Empresa: "Empresa Ação Ltda",
		LojaNome: "Loja Matriz", LojaCNPJ: "11222333000181", ParteNome: "Cliente Ñandú", ParteDocumento: "52998224725",
		Vencimento: "2026-11-30", ValorRecibo: "150.00", ValorExtenso: "cento e cinquenta reais", DataQuitacao: "2026-11-28",
		ValorPago: "50.00", Saldo: "100.00", Observacao: strings.Repeat("Observação longa para quebrar a linha. ", 6),
		TextoPadrao: "Pague até o vencimento para evitar juros.", EmitidoEm: "2026-12-01",
		Baixas:        []DocumentoBaixa{{Data: "2026-11-28", Valor: "50.00", FormaNome: "Pix", ContaNome: "Caixa"}, {Data: "2026-11-29", Valor: "100.00", FormaNome: "Dinheiro", ContaNome: "Cofre"}},
		ParcelasGrupo: []LancamentoParcelaGrupo{{Parcela: 1, Vencimento: "2026-10-30", Valor: "150.00"}, {Parcela: 2, Vencimento: "2026-11-30", Valor: "150.00"}},
	}
	esperado := map[string]string{
		DocRecibo: "3a0a300ba4d181a12d7154fc8a4d8af9d891434148899fcdb614381b0d390255",
		DocFatura: "61b57022c19eff3542b738cc274197824ee07f8b2e4a5dc6b0fe38e0f12a8e3a",
	}
	for modelo := range esperado {
		d := base
		d.Modelo = modelo
		b, err := documentoPDF(d)
		if err != nil {
			t.Fatal(err)
		}
		if got := pdfkittest.Hash(b); got != esperado[modelo] {
			t.Errorf("%s: sha256 = %s", modelo, got)
		}
	}
}

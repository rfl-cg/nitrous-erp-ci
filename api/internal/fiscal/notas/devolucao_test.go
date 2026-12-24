package notas

import (
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/num"
)

func TestTributosDaDevolucaoPorCRT(t *testing.T) {
	origem := ImpostosItem{ICMS: ICMSItem{Situacao: "00", Base: "100.00", Aliquota: "18.0000", Valor: "18.00"}, PIS: PISCOFINSItem{Situacao: "01", Base: "100.00", Aliquota: "1.6500", Valor: "1.65"}}
	for _, tc := range []struct {
		crt                       int
		tipo, icms, pis, valorPIS string
	}{
		{1, "venda", "900", "98", "0.83"},
		{3, "venda", "00", "50", "0.83"},
		{1, "compra", "900", "49", "0.83"},
		{3, "compra", "00", "49", "0.83"},
	} {
		imp := tributosDaDevolucao(origem, tc.crt, tc.tipo, rateioDevolucao{qtd: num.DecOuZero("1"), qtdOriginal: num.DecOuZero("2")})
		if imp.ICMS.Situacao != tc.icms || imp.ICMS.Base != "50.00" || imp.ICMS.Valor != "9.00" || imp.PIS.Situacao != tc.pis || imp.PIS.Valor != tc.valorPIS {
			t.Fatalf("CRT %d %s: %+v %+v", tc.crt, tc.tipo, imp.ICMS, imp.PIS)
		}
	}
}

func TestDevolucaoUsaValoresFiscaisProporcionais(t *testing.T) {
	origem := itemFiscalOrigem{NotaItem: NotaItem{
		Quantidade: "2", ValorUnit: "20", Subtotal: "40", Desconto: "2", Frete: "4",
		Impostos: ImpostosItem{
			ICMS: ICMSItem{Situacao: "10", Base: "42", Aliquota: "18", Valor: "7.56", BaseST: "50", ValorST: "3"},
			IBSCBS: IBSCBSItem{Emite: true, Base: "42", ValorIBSUF: "0.04", ValorIBSMun: "0.02", ValorCBS: "0.38", ValorIBS: "0.06",
				CBS: &IBSCBSTributoItem{Valor: "0.38"}},
		},
	}}
	item := itemDaDevolucao(linhaDevolucaoFiscal{qtd: num.DecOuZero("1")}, origem, fiscal.DFeReferenciado{}, 3, "venda", nil)
	if item.ValorUnit != "20" || !item.subtotalDevolucao.Equal(num.DecOuZero("20")) || item.Desconto != "1.00" || item.Frete != "2.00" {
		t.Fatalf("Valores fiscais da devolução: %+v", item)
	}
	imp := item.impostosDevolucao
	if imp.ICMS.Base != "21.00" || imp.ICMS.Valor != "3.78" || imp.ICMS.ValorST != "1.50" ||
		imp.IBSCBS.Base != "21.00" || imp.IBSCBS.ValorIBS != "0.03" || imp.IBSCBS.CBS.Valor != "0.19" ||
		origem.Impostos.IBSCBS.CBS.Valor != "0.38" {
		t.Fatalf("Tributos proporcionais: %+v", imp)
	}
}

func TestDevolucaoCompraBloqueiaICMSParaRevisao(t *testing.T) {
	for _, original := range []ICMSItem{
		{Situacao: "101", AliquotaCredito: "3", ValorCredito: "1.20"},
		{Situacao: "201", AliquotaCredito: "3", ValorCredito: "1.20", BaseST: "50", ValorST: "3"},
		{Situacao: "51", Base: "40", Aliquota: "18", Valor: "3.60", ValorDiferido: "3.60"},
	} {
		imp := tributosDaDevolucao(ImpostosItem{ICMS: original}, 3, "compra", rateioDevolucao{qtd: num.DecOuZero("1"), qtdOriginal: num.DecOuZero("2")})
		if len(imp.BloqueiosEmissao) != 1 || imp.ICMS.Situacao != original.Situacao ||
			imp.ICMS.AliquotaCredito != "" || imp.ICMS.ValorCredito != "" {
			t.Fatalf("ICMS pendente de revisão: %+v", imp)
		}
	}
}

func TestDevolucaoCompraComVinculoAmbiguo(t *testing.T) {
	linha := linhaDevolucaoFiscal{codigo: "P1", qtd: num.DecOuZero("1"), qtdOriginal: num.DecOuZero("2")}
	origens := []itemFiscalOrigem{
		{NotaItem: NotaItem{Ordem: 1, Codigo: "P1", Quantidade: "2"}},
		{NotaItem: NotaItem{Ordem: 2, Codigo: "P1", Quantidade: "2"}},
	}
	if _, err := selecionarOrigem(linha, origens, "compra"); err == nil {
		t.Fatal("Sem nItem, duas origens correspondentes exigem revisão.")
	}
	posicao := 2
	linha.nItemXML = &posicao
	if origem, err := selecionarOrigem(linha, origens, "compra"); err != nil || origem.Ordem != 2 {
		t.Fatalf("Vínculo explícito do lote: %+v, %v", origem, err)
	}
}

func TestDevolucoesParciaisNaoPassamDoOriginal(t *testing.T) {
	origem := itemFiscalOrigem{NotaItem: NotaItem{
		Quantidade: "3", ValorUnit: "3.3333333333", Subtotal: "10.00", Frete: "0.05", Desconto: "0.10",
		Impostos: ImpostosItem{ICMS: ICMSItem{Situacao: "10", Base: "10.05", Aliquota: "18", Valor: "1.81", BaseST: "12.07", ValorST: "0.37"}},
	}}
	var antes *devolvidoAntes
	soma := map[string]decimal.Decimal{}
	for i := 0; i < 3; i++ {
		item := itemDaDevolucao(linhaDevolucaoFiscal{qtd: num.DecOuZero("1")}, origem, fiscal.DFeReferenciado{}, 3, "venda", antes)
		gravado := NotaItem{Quantidade: item.Quantidade, Subtotal: num.S2(*item.subtotalDevolucao), Frete: item.Frete, Desconto: item.Desconto, Impostos: *item.impostosDevolucao}
		for campo, v := range map[string]string{"subtotal": gravado.Subtotal, "frete": gravado.Frete, "desconto": gravado.Desconto,
			"base": gravado.Impostos.ICMS.Base, "icms": gravado.Impostos.ICMS.Valor, "base_st": gravado.Impostos.ICMS.BaseST, "st": gravado.Impostos.ICMS.ValorST} {
			soma[campo] = soma[campo].Add(num.DecOuZero(v))
		}
		if antes == nil {
			antes = &devolvidoAntes{}
		}
		antes.qtd = antes.qtd.Add(num.DecOuZero(gravado.Quantidade))
		antes.itens = append(antes.itens, gravado)
	}
	for campo, quer := range map[string]string{"subtotal": "10.00", "frete": "0.05", "desconto": "0.10", "base": "10.05", "icms": "1.81", "base_st": "12.07", "st": "0.37"} {
		if !soma[campo].Equal(num.DecOuZero(quer)) {
			t.Fatalf("A soma das devoluções parciais de %s deu %s; o original é %s.", campo, soma[campo], quer)
		}
	}
	if antes.itens[0].Frete != "0.02" || antes.itens[1].Frete != "0.01" || antes.itens[2].Frete != "0.02" {
		t.Fatalf("Rateio acumulado do frete: %s, %s, %s", antes.itens[0].Frete, antes.itens[1].Frete, antes.itens[2].Frete)
	}
}

package notas

// TEST-123: a ligação das linhas da devolução com os itens da nota de origem (vincularLinhas) e o que a edição da NF-e de
// devolução não pode mudar (preservarDevolucao). Sem banco.

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/num"
)

var (
	itemVincA = uuid.MustParse("00000000-0000-0000-0000-00000000000a")
	itemVincB = uuid.MustParse("00000000-0000-0000-0000-00000000000b")
)

func linhaVinc(ordem int, item uuid.UUID, qtd, original string) linhaDevolucaoFiscal {
	return linhaDevolucaoFiscal{ordem: ordem, posicao: ordem, item: item, qtd: num.DecOuZero(qtd), qtdOriginal: num.DecOuZero(original)}
}

func origemVinc(chave string, ordem int, item uuid.UUID, qtd string) itemFiscalOrigem {
	return itemFiscalOrigem{NotaItem: NotaItem{Ordem: ordem, ItemID: &item, Quantidade: qtd}, chave: chave}
}

func TestVinculoDeLinhasDeVenda(t *testing.T) {
	c1, c2 := chaveTeste(t, "11111111", 1), chaveTeste(t, "22222222", 2)

	t.Run("ordem das linhas, referência por item e chaves sem repetir", func(t *testing.T) {
		origens := []itemFiscalOrigem{origemVinc(c1, 1, itemVincA, "5"), origemVinc(c2, 3, itemVincB, "2")}
		agrupadas, chaves, err := vincularLinhas([]linhaDevolucaoFiscal{
			linhaVinc(1, itemVincB, "1", "2"), linhaVinc(2, itemVincA, "5", "5"),
		}, origens, "venda")
		if err != nil {
			t.Fatal(err)
		}
		if len(agrupadas) != 2 || agrupadas[0].ref != (fiscal.DFeReferenciado{ChaveAcesso: c2, NItem: 3}) ||
			agrupadas[1].ref != (fiscal.DFeReferenciado{ChaveAcesso: c1, NItem: 1}) ||
			agrupadas[1].linha.qtd.String() != "5" || !slices.Equal(chaves, []string{c2, c1}) {
			t.Fatalf("vínculo: %+v %v", agrupadas, chaves)
		}
		outras := []itemFiscalOrigem{origemVinc(c1, 1, itemVincA, "5"), origemVinc(c1, 2, itemVincB, "2")}
		_, chaves, err = vincularLinhas([]linhaDevolucaoFiscal{linhaVinc(1, itemVincA, "1", "5"), linhaVinc(2, itemVincB, "1", "2")}, outras, "venda")
		if err != nil || !slices.Equal(chaves, []string{c1}) {
			t.Fatalf("uma chave só: %v %v", chaves, err)
		}
	})

	t.Run("nota com todos os itens casa pela posição", func(t *testing.T) {
		primeiro, segundo := origemVinc(c1, 1, itemVincA, "2"), origemVinc(c1, 2, itemVincA, "2")
		primeiro.completa, segundo.completa = true, true
		linha := linhaVinc(1, itemVincA, "1", "2")
		linha.posicao = 2
		agrupadas, _, err := vincularLinhas([]linhaDevolucaoFiscal{linha}, []itemFiscalOrigem{primeiro, segundo}, "venda")
		if err != nil || agrupadas[0].ref.NItem != 2 {
			t.Fatalf("posição 2: %+v %v", agrupadas, err)
		}
	})

	for _, tc := range []struct {
		nome    string
		linhas  []linhaDevolucaoFiscal
		origens []itemFiscalOrigem
		trecho  string
	}{
		{"quantidade maior que a de origem", []linhaDevolucaoFiscal{linhaVinc(4, itemVincA, "5.0001", "5")},
			[]itemFiscalOrigem{origemVinc(c1, 1, itemVincA, "5")}, "A linha 4 da devolução não tem item de origem compatível"},
		{"quantidade original diferente da nota", []linhaDevolucaoFiscal{linhaVinc(1, itemVincA, "1", "3")},
			[]itemFiscalOrigem{origemVinc(c1, 1, itemVincA, "5")}, "não tem item de origem compatível"},
		{"item que não está na nota", []linhaDevolucaoFiscal{linhaVinc(1, itemVincB, "1", "5")},
			[]itemFiscalOrigem{origemVinc(c1, 1, itemVincA, "5")}, "não tem item de origem compatível"},
		{"duas linhas no mesmo item da venda", []linhaDevolucaoFiscal{linhaVinc(1, itemVincA, "1", "5"), linhaVinc(2, itemVincA, "1", "5")},
			[]itemFiscalOrigem{origemVinc(c1, 1, itemVincA, "5")}, "Mais de uma linha da devolução aponta para o mesmo item fiscal"},
		{"dois itens de origem iguais", []linhaDevolucaoFiscal{linhaVinc(1, itemVincA, "1", "5")},
			[]itemFiscalOrigem{origemVinc(c1, 1, itemVincA, "5"), origemVinc(c2, 1, itemVincA, "5")}, "corresponde a mais de um item fiscal"},
		{"chave de origem com dígito errado", []linhaDevolucaoFiscal{linhaVinc(1, itemVincA, "1", "5")},
			[]itemFiscalOrigem{origemVinc(c1[:43]+string('0'+(c1[43]-'0'+1)%10), 1, itemVincA, "5")}, "Chave da nota fiscal de origem inválida"},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			agrupadas, chaves, err := vincularLinhas(tc.linhas, tc.origens, "venda")
			if agrupadas != nil || chaves != nil || !strings.Contains(erroApp(t, err).Msg, tc.trecho) {
				t.Fatalf("esperava %q: %+v %v %v", tc.trecho, agrupadas, chaves, err)
			}
		})
	}
}

func TestVinculoDeLinhasDeCompra(t *testing.T) {
	chave := chaveTeste(t, "33333333", 3)
	origem := origemVinc(chave, 1, itemVincA, "3")
	origem.Codigo, origem.EAN = "F-01", "7890000000017"
	origens := []itemFiscalOrigem{origem}
	linha := func(item uuid.UUID, qtd, codigo, ean string) linhaDevolucaoFiscal {
		l := linhaVinc(1, item, qtd, "3")
		l.codigo, l.ean = codigo, ean
		return l
	}

	t.Run("casa pelo código ou pelo EAN", func(t *testing.T) {
		for _, l := range []linhaDevolucaoFiscal{linha(itemVincA, "1", "F-01", ""), linha(itemVincA, "1", "outro", "7890000000017")} {
			if a, _, err := vincularLinhas([]linhaDevolucaoFiscal{l}, origens, "compra"); err != nil || a[0].ref.NItem != 1 {
				t.Fatalf("%+v: %v", l, err)
			}
		}
	})

	t.Run("linhas do mesmo item somam até a quantidade de origem", func(t *testing.T) {
		linhas := []linhaDevolucaoFiscal{linha(itemVincA, "1", "F-01", ""), linha(itemVincA, "2", "F-01", "")}
		a, chaves, err := vincularLinhas(linhas, origens, "compra")
		if err != nil || len(a) != 1 || a[0].linha.qtd.String() != "3" || !slices.Equal(chaves, []string{chave}) {
			t.Fatalf("soma: %+v %v %v", a, chaves, err)
		}
		if linhas[0].qtd.String() != "1" {
			t.Fatalf("a linha recebida não muda: %s", linhas[0].qtd)
		}
	})

	nItem := 1
	comNItem := linha(itemVincA, "1", "F-01", "")
	comNItem.nItemXML = &nItem
	jaVinculada := linha(itemVincA, "1", "F-01", "")
	jaVinculada.nItensVinculados = []int{1}
	for _, tc := range []struct {
		nome   string
		linhas []linhaDevolucaoFiscal
		trecho string
	}{
		{"soma maior que a origem", []linhaDevolucaoFiscal{linha(itemVincA, "2", "F-01", ""), linha(itemVincA, "1.0001", "F-01", "")}, "Mais de uma linha"},
		{"itens diferentes no mesmo item fiscal", []linhaDevolucaoFiscal{linha(itemVincA, "1", "F-01", ""), linha(itemVincB, "1", "F-01", "")}, "Mais de uma linha"},
		{"uma linha com nItem e outra sem", []linhaDevolucaoFiscal{linha(itemVincA, "1", "F-01", ""), comNItem}, "Mais de uma linha"},
		{"código e EAN diferentes", []linhaDevolucaoFiscal{linha(itemVincA, "1", "outro", "")}, "não tem item de origem compatível"},
		{"item do XML já vinculado a outra linha", []linhaDevolucaoFiscal{jaVinculada}, "não tem item de origem compatível"},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			a, _, err := vincularLinhas(tc.linhas, origens, "compra")
			if a != nil || !strings.Contains(erroApp(t, err).Msg, tc.trecho) {
				t.Fatalf("esperava %q: %+v %v", tc.trecho, a, err)
			}
		})
	}

	t.Run("EAN vazio não casa com EAN vazio", func(t *testing.T) {
		semEAN := origemVinc(chave, 1, itemVincA, "3")
		semEAN.Codigo = "F-01"
		if _, _, err := vincularLinhas([]linhaDevolucaoFiscal{linha(itemVincA, "1", "outro", "")}, []itemFiscalOrigem{semEAN}, "compra"); err == nil {
			t.Fatal("código diferente e sem EAN não pode casar")
		}
	})
}

func devolucaoAnterior(venda bool) NotaFiscal {
	natureza, registro, item := uuid.New(), uuid.New(), itemVincA
	n := NotaFiscal{
		NaturezaID: &natureza, TipoOperacao: 0, Finalidade: 4, Destino: 1,
		NFeReferenciadas: []string{"chave-1"},
		Itens: []NotaItem{{ItemID: &item, Codigo: "C1", EAN: "E1", Descricao: "Produto", NCM: "61091000", CEST: "2806400", CFOP: "1202",
			Unidade: "UN", Origem: 0, Quantidade: "2", ValorUnit: "10", Desconto: "1.00", Frete: "2.00", Seguro: "0.50", Outras: "0.25",
			Subtotal: "20.00", Impostos: ImpostosItem{ICMS: ICMSItem{Situacao: "00"}}}},
	}
	if venda {
		n.DevolucaoVendaID = &registro
	} else {
		n.DevolucaoCompraID = &registro
	}
	return n
}

// edicaoDevolucao é o que a tela devolve ao salvar sem mexer no que é da devolução (com outra escrita dos decimais).
func edicaoDevolucao() NotaInput {
	item := itemVincA
	return NotaInput{
		NaturezaID:   uuid.New(),
		Destinatario: &NotaDestinatario{UF: "BA"},
		Pagamentos:   []NotaPagamento{{Meio: "01", Valor: "10"}},
		Itens: []NotaItemInput{{ItemID: &item, Quantidade: "2.0000", ValorUnit: "10.00", Desconto: "1", Frete: "2", Seguro: "0.5",
			Outras: "0.25", Descricao: "Outra descrição", NCM: "00000000", CFOP: "5102", AtividadeSN: " 01 "}},
	}
}

func TestPreservarDevolucao(t *testing.T) {
	t.Run("o que é da devolução volta ao registrado", func(t *testing.T) {
		anterior, in := devolucaoAnterior(true), edicaoDevolucao()
		info := "texto livre"
		in.InfoComplementar = &info
		if err := preservarDevolucao(&in, anterior, false); err != nil {
			t.Fatal(err)
		}
		it := in.Itens[0]
		if in.NaturezaID != *anterior.NaturezaID || *in.TipoOperacao != 0 || *in.Finalidade != 4 || *in.Destino != 1 ||
			in.devolucaoVendaID != anterior.DevolucaoVendaID || in.devolucaoCompraID != nil || in.Pagamentos != nil ||
			!slices.Equal(in.NFeReferenciadas, []string{"chave-1"}) || *in.InfoComplementar != "texto livre" || in.Destinatario == nil {
			t.Fatalf("cabeçalho: %+v", in)
		}
		if it.Descricao != "Produto" || it.NCM != "61091000" || it.CFOP != "1202" || it.Codigo != "C1" || it.Quantidade != "2" ||
			it.AtividadeSN != "01" || it.subtotalDevolucao.String() != "20" || it.impostosDevolucao.ICMS.Situacao != "00" || it.atualizarCFOPDevolucao {
			t.Fatalf("item: %+v", it)
		}
	})

	t.Run("venda sem cliente identificado aceita destinatário e refaz destino e CFOP", func(t *testing.T) {
		for _, dest := range []*NotaDestinatario{nil, {UF: "SP"}} {
			in := edicaoDevolucao()
			in.Destinatario = dest
			if err := preservarDevolucao(&in, devolucaoAnterior(true), true); err != nil {
				t.Fatal(err)
			}
			if in.Destino != nil || in.Destinatario != dest || !in.Itens[0].atualizarCFOPDevolucao {
				t.Fatalf("consumidor anônimo: %+v", in)
			}
		}
	})

	sem := func(f func(in *NotaInput)) func(*NotaInput, *NotaFiscal) {
		return func(in *NotaInput, _ *NotaFiscal) { f(in) }
	}
	const (
		fixos  = "Produto, quantidade e valores são definidos pela devolução registrada."
		itens  = "Os itens fiscais são definidos pela devolução registrada."
		destUF = "Mantenha a UF do destinatário da devolução registrada."
	)
	outro := itemVincB
	for _, tc := range []struct {
		nome    string
		compra  bool
		anonimo bool
		muda    func(in *NotaInput, anterior *NotaFiscal)
		msg     string
	}{
		{"natureza excluída", false, false, func(_ *NotaInput, a *NotaFiscal) { a.NaturezaID = nil },
			"A natureza da devolução foi excluída. Gere um novo rascunho com uma natureza disponível."},
		{"sem destinatário", false, false, sem(func(in *NotaInput) { in.Destinatario = nil }), destUF},
		{"compra nunca é consumidor anônimo", true, true, sem(func(in *NotaInput) { in.Destinatario = nil }), destUF},
		{"item a menos", false, false, sem(func(in *NotaInput) { in.Itens = nil }), itens},
		{"item a mais", false, false, sem(func(in *NotaInput) { in.Itens = append(in.Itens, in.Itens[0]) }), itens},
		{"outro produto", false, false, sem(func(in *NotaInput) { in.Itens[0].ItemID = &outro }), fixos},
		{"produto em branco", false, false, sem(func(in *NotaInput) { in.Itens[0].ItemID = nil }), fixos},
		{"origem sem produto", false, false, func(_ *NotaInput, a *NotaFiscal) { a.Itens[0].ItemID = nil }, fixos},
		{"quantidade", false, false, sem(func(in *NotaInput) { in.Itens[0].Quantidade = "1.9999" }), fixos},
		{"valor unitário", false, false, sem(func(in *NotaInput) { in.Itens[0].ValorUnit = "10.01" }), fixos},
		{"desconto", false, false, sem(func(in *NotaInput) { in.Itens[0].Desconto = "" }), fixos},
		{"frete", false, false, sem(func(in *NotaInput) { in.Itens[0].Frete = "2.01" }), fixos},
		{"seguro", false, false, sem(func(in *NotaInput) { in.Itens[0].Seguro = "0" }), fixos},
		{"outras despesas", false, false, sem(func(in *NotaInput) { in.Itens[0].Outras = "0.26" }), fixos},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			anterior, in := devolucaoAnterior(!tc.compra), edicaoDevolucao()
			tc.muda(&in, &anterior)
			if got := erroApp(t, preservarDevolucao(&in, anterior, tc.anonimo)).Msg; got != tc.msg {
				t.Fatalf("mensagem = %q, esperado %q", got, tc.msg)
			}
		})
	}
}

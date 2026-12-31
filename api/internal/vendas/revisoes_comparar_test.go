package vendas

import (
	"testing"

	"github.com/google/uuid"
)

// TEST-108: comparar mostra ao vendedor o que mudou entre duas revisões do orçamento. Retratos montados à mão, sem banco.

func revisaoTeste(r Retrato) Revisao { return Revisao{Retrato: r} }

func itemRetrato(id uuid.UUID, nome, qtd, valor, subtotal string) RetratoItem {
	return RetratoItem{ItemID: id, Nome: nome, Quantidade: qtd, ValorUnit: valor, Desconto: "0.00", DescontoTipo: "valor", Subtotal: subtotal}
}

func retratoBase(itens ...RetratoItem) Retrato {
	return Retrato{ClienteNome: "Cliente Teste", Validade: "10 dias", ValidadeAte: "2026-12-20", Desconto: "10.00", DescontoTipo: "valor",
		Frete: "0.00", TotalProdutos: "100.00", Total: "90.00", Condicao: "avista", Itens: itens,
		Parcelas: []RetratoParcela{{Numero: 1, Vencimento: "2026-12-20", Valor: "90.00", FormaNome: "Pix"}}}
}

func TestRevisoesCompararRevisoesIguais(t *testing.T) {
	id := uuid.New()
	a := revisaoTeste(retratoBase(itemRetrato(id, "Caneta", "2", "50.00", "100.00")))
	b := revisaoTeste(retratoBase(itemRetrato(id, "Caneta", "2", "50.00", "100.00")))
	c := comparar(a, b)
	if !c.SemMudanca || len(c.Campos) != 0 || len(c.Linhas) != 0 {
		t.Fatalf("revisões iguais: sem_mudanca %v campos %v linhas %v", c.SemMudanca, c.Campos, c.Linhas)
	}
	if c.Diferenca != "0.00" || c.TotalDe != "90.00" || c.TotalPara != "90.00" {
		t.Fatalf("diferença %q total de %q para %q, queria 0.00, 90.00 e 90.00", c.Diferenca, c.TotalDe, c.TotalPara)
	}
	if c.Campos == nil || c.Linhas == nil {
		t.Fatalf("campos e linhas vão como lista vazia (não nula) para o JSON")
	}
}

func TestRevisoesCompararDescontoDeValorParaPorcentagem(t *testing.T) {
	a := retratoBase()
	b := retratoBase()
	b.Desconto, b.DescontoTipo = "10.00", "percentual"
	c := comparar(revisaoTeste(a), revisaoTeste(b))
	if len(c.Campos) != 1 || c.Campos[0].Campo != "desconto" {
		t.Fatalf("campos = %+v, queria só o desconto", c.Campos)
	}
	got := c.Campos[0]
	if got.Rotulo != "Desconto geral" || got.Antes != "10.00" || got.Depois != "10.00%" {
		t.Fatalf("desconto: rótulo %q antes %q depois %q, queria «Desconto geral», 10.00 e 10.00%%", got.Rotulo, got.Antes, got.Depois)
	}
	if c.SemMudanca {
		t.Fatalf("trocar o tipo do desconto é mudança")
	}
}

func TestRevisoesDescontoTexto(t *testing.T) {
	casos := []struct{ valor, tipo, quer string }{
		{"", "valor", ""},
		{"0", "percentual", ""},
		{"0.00", "percentual", ""},
		{"10.00", "valor", "10.00"},
		{"10.00", "percentual", "10.00%"},
		{"10.00", "", "10.00"},
	}
	for _, c := range casos {
		if got := descontoTexto(c.valor, c.tipo); got != c.quer {
			t.Errorf("descontoTexto(%q, %q) = %q, queria %q", c.valor, c.tipo, got, c.quer)
		}
	}
}

func TestRevisoesCompararCamposEDiferencaDoTotal(t *testing.T) {
	a := retratoBase()
	b := retratoBase()
	b.ClienteNome, b.ValidadeAte, b.Total = "Outro Cliente", "2026-12-31", "120.50"
	b.Parcelas = []RetratoParcela{{Numero: 1, Vencimento: "2026-12-20", Valor: "60.25"}, {Numero: 2, Vencimento: "2027-01-20", Valor: "60.25", FormaNome: "Boleto"}}
	c := comparar(revisaoTeste(a), revisaoTeste(b))
	quer := map[string][2]string{
		"cliente_nome": {"Cliente Teste", "Outro Cliente"},
		"validade_ate": {"2026-12-20", "2026-12-31"},
		"total":        {"90.00", "120.50"},
		"parcela_1":    {"2026-12-20 · 90.00 · Pix", "2026-12-20 · 60.25"},
		"parcela_2":    {"", "2027-01-20 · 60.25 · Boleto"},
	}
	if len(c.Campos) != len(quer) {
		t.Fatalf("campos = %+v, queria %d", c.Campos, len(quer))
	}
	for _, f := range c.Campos {
		q, ok := quer[f.Campo]
		if !ok || f.Antes != q[0] || f.Depois != q[1] {
			t.Errorf("campo %s: antes %q depois %q, queria %v", f.Campo, f.Antes, f.Depois, q)
		}
	}
	if c.Diferenca != "30.50" {
		t.Errorf("diferença = %q, queria 30.50", c.Diferenca)
	}
	// Parcela a menos na revisão nova: o texto novo fica vazio.
	d := comparar(revisaoTeste(b), revisaoTeste(a))
	var p2 *CampoDiferente
	for i := range d.Campos {
		if d.Campos[i].Campo == "parcela_2" {
			p2 = &d.Campos[i]
		}
	}
	if p2 == nil || p2.Antes == "" || p2.Depois != "" {
		t.Errorf("parcela removida: %+v, queria antes preenchido e depois vazio", p2)
	}
	if d.Diferenca != "-30.50" {
		t.Errorf("diferença ao contrário = %q, queria -30.50", d.Diferenca)
	}
}

func TestRevisoesCompararLinhasIncluidaRemovidaEAlterada(t *testing.T) {
	cano, caneta, lapis := uuid.New(), uuid.New(), uuid.New()
	antes := []RetratoItem{
		itemRetrato(cano, "Cano", "1", "30.00", "30.00"),
		itemRetrato(caneta, "Caneta", "2", "50.00", "100.00"),
	}
	depois := []RetratoItem{
		itemRetrato(caneta, "Caneta", "3", "50.00", "150.00"),
		itemRetrato(lapis, "Lápis", "10", "2.00", "20.00"),
	}
	depois[1].Variacao = "HB"
	c := comparar(revisaoTeste(retratoBase(antes...)), revisaoTeste(retratoBase(depois...)))
	if len(c.Linhas) != 3 {
		t.Fatalf("linhas = %+v, queria 3 (removida, alterada, adicionada)", c.Linhas)
	}
	// A ordem: as linhas da revisão antiga primeiro (na ordem em que estavam), depois as que entraram.
	rem, alt, add := c.Linhas[0], c.Linhas[1], c.Linhas[2]
	if rem.Mudanca != "removida" || rem.ItemID != cano || rem.QuantidadeDe != "1" || rem.SubtotalDe != "30.00" || rem.QuantidadePara != "" || rem.SubtotalPara != "" {
		t.Errorf("removida: %+v", rem)
	}
	if alt.Mudanca != "alterada" || alt.ItemID != caneta || alt.QuantidadeDe != "2" || alt.QuantidadePara != "3" || alt.SubtotalDe != "100.00" || alt.SubtotalPara != "150.00" {
		t.Errorf("alterada: %+v", alt)
	}
	if add.Mudanca != "adicionada" || add.ItemID != lapis || add.Nome != "Lápis · HB" || add.QuantidadePara != "10" || add.SubtotalPara != "20.00" || add.QuantidadeDe != "" {
		t.Errorf("adicionada: %+v", add)
	}
}

func TestRevisoesCompararLinhasMesmoProdutoDuasVezes(t *testing.T) {
	id := uuid.New()
	// Duas linhas do mesmo produto são distinguidas pela ordem: só a segunda mudou.
	antes := []RetratoItem{itemRetrato(id, "Caneta", "1", "10.00", "10.00"), itemRetrato(id, "Caneta", "1", "10.00", "10.00")}
	depois := []RetratoItem{itemRetrato(id, "Caneta", "1", "10.00", "10.00"), itemRetrato(id, "Caneta", "5", "10.00", "50.00")}
	got := compararLinhas(antes, depois)
	if len(got) != 1 || got[0].Mudanca != "alterada" || got[0].QuantidadePara != "5" {
		t.Fatalf("linhas = %+v, queria só a segunda alterada", got)
	}
	// Uma linha a mais do mesmo produto entra como adicionada.
	got = compararLinhas(antes[:1], antes)
	if len(got) != 1 || got[0].Mudanca != "adicionada" {
		t.Fatalf("linha repetida a mais: %+v, queria uma adicionada", got)
	}
}

func TestRevisoesCompararLinhasDescontoPorTexto(t *testing.T) {
	id := uuid.New()
	a := itemRetrato(id, "Caneta", "1", "10.00", "9.00")
	a.Desconto, a.DescontoTipo = "1.00", "valor"
	b := a
	b.DescontoTipo = "percentual" // 1.00 de valor virou 1.00%: o texto muda, a linha entra
	got := compararLinhas([]RetratoItem{a}, []RetratoItem{b})
	if len(got) != 1 || got[0].DescontoDe != "1.00" || got[0].DescontoPara != "1.00%" {
		t.Fatalf("linhas = %+v, queria desconto 1.00 → 1.00%%", got)
	}
	// Desconto «0» e «0.00» têm o mesmo texto (vazio): nada muda.
	x, y := a, a
	x.Desconto, y.Desconto = "0", "0.00"
	x.Subtotal, y.Subtotal = "10.00", "10.00"
	if got := compararLinhas([]RetratoItem{x}, []RetratoItem{y}); len(got) != 0 {
		t.Fatalf("0 e 0.00 são o mesmo desconto: %+v", got)
	}
	// Valor unitário diferente é mudança, mesmo com o subtotal igual.
	z := x
	z.ValorUnit = "11.00"
	if got := compararLinhas([]RetratoItem{x}, []RetratoItem{z}); len(got) != 1 || got[0].ValorDe != "10.00" || got[0].ValorPara != "11.00" {
		t.Fatalf("valor unitário: %+v", got)
	}
}

func TestRevisoesDiferencaValor(t *testing.T) {
	casos := []struct{ antes, depois, quer string }{
		{"", "", "0.00"},
		{"", "10.50", "10.50"},
		{"100", "40.25", "-59.75"},
		{"10.005", "10.01", "0.005"}, // mais que 2 casas: o texto sai como está, sem arredondar
	}
	for _, c := range casos {
		if got := diferencaValor(c.antes, c.depois); got != c.quer {
			t.Errorf("diferencaValor(%q, %q) = %q, queria %q", c.antes, c.depois, got, c.quer)
		}
	}
}

func TestRevisoesNomeLinha(t *testing.T) {
	if got := nomeLinha(RetratoItem{Nome: "Camisa"}); got != "Camisa" {
		t.Errorf("sem variação: %q", got)
	}
	if got := nomeLinha(RetratoItem{Nome: "Camisa", Variacao: "M"}); got != "Camisa · M" {
		t.Errorf("com variação: %q", got)
	}
}

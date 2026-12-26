package itens

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func linha(item uuid.UUID, qtd, preco string) LinhaPromo {
	q, p := d(qtd), d(preco)
	return LinhaPromo{ItemID: item, Qtd: q, Cheio: q.Mul(p).Round(2)}
}

func alvoItem(id uuid.UUID, qtd string) AlvoPromocao {
	return AlvoPromocao{ItemID: &id, Qtd: d(qtd)}
}

func TestLeveTresPagueDois(t *testing.T) {
	a := uuid.New()
	p := PromocaoAtiva{ID: uuid.New(), Nome: "3 por 2", Tipo: "leve_n_pague_m", Escopo: "item", LeveN: 3, PagueM: 2, Alvos: []AlvoPromocao{alvoItem(a, "1")}}
	r := CalcularPromocoes([]LinhaPromo{linha(a, "7", "10.00")}, []PromocaoAtiva{p})
	// 7 unidades = 2 grupos de 3 → 2 de brinde
	if !r[0].Promocao.Equal(d("20.00")) || r[0].Origem != "Promoção 3 por 2 · leve 3 pague 2" {
		t.Fatalf("leve 3 pague 2: %v %q", r[0].Promocao, r[0].Origem)
	}
	r = CalcularPromocoes([]LinhaPromo{linha(a, "2", "10.00")}, []PromocaoAtiva{p})
	if !r[0].Promocao.IsZero() || r[0].PromocaoID != nil {
		t.Fatalf("abaixo de 3 não ganha nada: %v", r[0])
	}
}

func TestPrioridadeVence(t *testing.T) {
	a := uuid.New()
	p1 := PromocaoAtiva{ID: uuid.New(), Nome: "dez", Tipo: "percentual", Escopo: "item", Valor: d("10"), Prioridade: 1, Alvos: []AlvoPromocao{alvoItem(a, "1")}}
	p2 := PromocaoAtiva{ID: uuid.New(), Nome: "vinte", Tipo: "percentual", Escopo: "pedido", Valor: d("20"), Prioridade: 5}
	r := CalcularPromocoes([]LinhaPromo{linha(a, "1", "100")}, []PromocaoAtiva{p1, p2})
	if !r[0].Promocao.Equal(d("20.00")) || *r[0].PromocaoID != p2.ID {
		t.Fatalf("maior prioridade vence: %v", r[0])
	}
}

func TestPrecoFixoNuncaSobePreco(t *testing.T) {
	a := uuid.New()
	p := PromocaoAtiva{ID: uuid.New(), Nome: "fixo", Tipo: "preco_fixo", Escopo: "item", Valor: d("12"), Alvos: []AlvoPromocao{alvoItem(a, "1")}}
	r := CalcularPromocoes([]LinhaPromo{linha(a, "2", "15")}, []PromocaoAtiva{p})
	if !r[0].Promocao.Equal(d("6.00")) {
		t.Fatalf("preço fixo: %v", r[0].Promocao)
	}
	r = CalcularPromocoes([]LinhaPromo{linha(a, "2", "10")}, []PromocaoAtiva{p})
	if r[0].PromocaoID != nil {
		t.Fatalf("preço fixo maior que o da tabela não vale: %v", r[0])
	}
}

func TestComboRateiaEmCentavos(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	p := PromocaoAtiva{ID: uuid.New(), Nome: "kit", Tipo: "combo", Escopo: "item", Valor: d("25.00"), Alvos: []AlvoPromocao{alvoItem(a, "1"), alvoItem(b, "2")}, Criada: time.Now()}
	ls := []LinhaPromo{linha(a, "1", "10.00"), linha(b, "2", "10.00"), linha(uuid.New(), "1", "5.00")}
	r := CalcularPromocoes(ls, []PromocaoAtiva{p})
	// lista = 10 + 20 = 30; combo 25 → 5,00 rateados 1/3 e 2/3
	soma := r[0].Promocao.Add(r[1].Promocao).Add(r[2].Promocao)
	if !soma.Equal(d("5.00")) || !r[2].Promocao.IsZero() || !r[0].Promocao.Equal(d("1.67")) || !r[1].Promocao.Equal(d("3.33")) {
		t.Fatalf("combo: %v %v %v", r[0].Promocao, r[1].Promocao, r[2].Promocao)
	}
	// falta um componente: não vale
	r = CalcularPromocoes(ls[:1], []PromocaoAtiva{p})
	if r[0].PromocaoID != nil {
		t.Fatalf("combo incompleto não vale")
	}
	// dois combos completos
	ls = []LinhaPromo{linha(a, "2", "10.00"), linha(b, "4", "10.00")}
	r = CalcularPromocoes(ls, []PromocaoAtiva{p})
	if !r[0].Promocao.Add(r[1].Promocao).Equal(d("10.00")) {
		t.Fatalf("dois combos: %v %v", r[0].Promocao, r[1].Promocao)
	}
}

func TestValorMinimoETravada(t *testing.T) {
	a := uuid.New()
	p := PromocaoAtiva{ID: uuid.New(), Nome: "acima de 100", Tipo: "percentual", Escopo: "pedido", Valor: d("10"), ValorMinimo: d("100")}
	if r := CalcularPromocoes([]LinhaPromo{linha(a, "1", "99.99")}, []PromocaoAtiva{p}); r[0].PromocaoID != nil {
		t.Fatal("abaixo do mínimo não vale")
	}
	l := linha(a, "1", "100")
	if r := CalcularPromocoes([]LinhaPromo{l}, []PromocaoAtiva{p}); !r[0].Promocao.Equal(d("10.00")) {
		t.Fatalf("no mínimo vale: %v", r[0].Promocao)
	}
	l.Travada = true
	if r := CalcularPromocoes([]LinhaPromo{l}, []PromocaoAtiva{p}); r[0].PromocaoID != nil {
		t.Fatal("preço manual não recebe promoção")
	}
}

func TestCupomDepoisDaPromocaoRateado(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	p := PromocaoAtiva{ID: uuid.New(), Nome: "dez", Tipo: "percentual", Escopo: "item", Valor: d("10"), Alvos: []AlvoPromocao{alvoItem(a, "1")}}
	ls := []LinhaPromo{linha(a, "1", "100"), linha(b, "1", "50")}
	desc := CalcularPromocoes(ls, []PromocaoAtiva{p})
	total, msg := CalcularCupom(ls, desc, CupomAtivo{Codigo: "VALE10", Tipo: "percentual", Valor: d("10")})
	// sobra 90 + 50 = 140 → 14,00 em 90/140 e 50/140
	if msg != "" || !total.Equal(d("14.00")) || !desc[0].Cupom.Add(desc[1].Cupom).Equal(d("14.00")) || !desc[0].Cupom.Equal(d("9.00")) {
		t.Fatalf("cupom: %v %q %v %v", total, msg, desc[0].Cupom, desc[1].Cupom)
	}
	_, msg = CalcularCupom(ls, CalcularPromocoes(ls, nil), CupomAtivo{Codigo: "GRANDE", Tipo: "valor", Valor: d("5"), ValorMinimo: d("500")})
	if msg == "" {
		t.Fatal("valor mínimo do cupom")
	}
	// cupom em R$ maior que o pedido não passa do valor
	ls = []LinhaPromo{linha(a, "1", "8")}
	total, _ = CalcularCupom(ls, CalcularPromocoes(ls, nil), CupomAtivo{Tipo: "valor", Valor: d("20")})
	if !total.Equal(d("8.00")) {
		t.Fatalf("cupom limitado ao valor: %v", total)
	}
}

func TestDescontoManualEPromocaoNaoPassamDaLinha(t *testing.T) {
	a := uuid.New()
	p := PromocaoAtiva{ID: uuid.New(), Nome: "cem", Tipo: "percentual", Escopo: "pedido", Valor: d("100")}
	l := linha(a, "1", "10")
	l.Manual = d("4")
	r := CalcularPromocoes([]LinhaPromo{l}, []PromocaoAtiva{p})
	if !r[0].Promocao.Equal(d("6.00")) {
		t.Fatalf("a promoção respeita o que sobrou: %v", r[0].Promocao)
	}
}

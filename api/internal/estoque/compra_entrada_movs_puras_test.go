package estoque

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
)

// TEST-115: o que a compra lança no estoque (sem banco): custo unitário, movimentos e comparação entre eles.

// OE-02: custo = (subtotal + rateio) ÷ (quantidade × fator), em 4 casas; a quantidade é em unidades de estoque.
func TestEntradaDeCustoUnitario(t *testing.T) {
	casos := []struct {
		nome                         string
		qtd, subtotal, rateio, fator string
		quantidade, custo            string
	}{
		{"sem rateio e fator 1: subtotal ÷ quantidade", "10", "100", "0", "1", "10", "10"},
		{"subtotal e rateio somam", "10", "100", "20", "1", "10", "12"},
		{"fator multiplica a quantidade e divide o custo", "2", "48", "0", "12", "24", "2"},
		{"fator com rateio", "2", "48", "12", "12", "24", "2.5"},
		{"fator zero vira 1", "4", "100", "0", "0", "4", "25"},
		{"fator negativo vira 1", "4", "100", "0", "-3", "4", "25"},
		{"arredonda em 4 casas (para baixo)", "3", "10", "0", "1", "3", "3.3333"},
		{"arredonda em 4 casas (para cima)", "3", "20", "0", "1", "3", "6.6667"},
		{"quantidade fracionada", "2.5", "10", "0", "1", "2.5", "4"},
		{"subtotal zero (bonificação)", "5", "0", "0", "1", "5", "0"},
		{"só rateio", "5", "0", "10", "1", "5", "2"},
	}
	id := uuid.New()
	for _, c := range casos {
		m := entradaDe(d(c.qtd), d(c.subtotal), d(c.rateio), d(c.fator), id)
		if m.itemID != id {
			t.Errorf("%s: item trocado", c.nome)
		}
		if !m.qtd.Equal(d(c.quantidade)) || !m.custo.Equal(d(c.custo)) {
			t.Errorf("%s: qtd %s custo %s; queria %s e %s", c.nome, m.qtd, m.custo, c.quantidade, c.custo)
		}
		if m.medio || m.lote != nil {
			t.Errorf("%s: entradaDe não decide custo médio nem lote (%v %v)", c.nome, m.medio, m.lote)
		}
	}
}

// ROB-124: quantidade zero ou negativa não divide por zero (shopspring/decimal entrava em pânico): a entrada sai sem custo.
// A compra já guardada traz sempre quantidade > 0, então é só rede de proteção para recebimento e devolução.
func TestEntradaDeQuantidadeNaoPositivaDevolveCustoZero(t *testing.T) {
	for _, qtd := range []string{"0", "-3"} {
		m := entradaDe(d(qtd), d("10"), decimal.Zero, d("1"), uuid.New())
		if !m.custo.IsZero() {
			t.Errorf("quantidade %s: custo %s, queria 0", qtd, m.custo)
		}
	}
}

func itemCompra(item uuid.UUID, qtd, subtotal, rateio, fator, recebida string) CompraItem {
	return CompraItem{ItemID: item, Tipo: "produto", Quantidade: qtd, Subtotal: subtotal, Rateio: rateio, Fator: fator, Recebida: recebida}
}

func TestMovsCompraPedidoSemSobra(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	c := Compra{Itens: []CompraItem{
		itemCompra(a, "10", "100", "20", "1", "0"),
		{Tipo: "servico", Quantidade: "1", Subtotal: "50", Fator: "1"}, // serviço não entra no estoque
		itemCompra(b, "0", "0", "0", "1", "0"),                         // quantidade zero não gera movimento
		itemCompra(uuid.New(), "-2", "10", "0", "1", "0"),              // nem negativa
		itemCompra(b, "2", "48", "0", "12", "0"),
	}}
	movs := movsCompra(c, false)
	if len(movs) != 2 {
		t.Fatalf("movimentos = %d, queria 2: %+v", len(movs), movs)
	}
	if movs[0].itemID != a || !movs[0].qtd.Equal(d("10")) || !movs[0].custo.Equal(d("12")) {
		t.Errorf("primeiro: %+v", movs[0])
	}
	if movs[1].itemID != b || !movs[1].qtd.Equal(d("24")) || !movs[1].custo.Equal(d("2")) {
		t.Errorf("segundo: %+v", movs[1])
	}
	if got := movsDe(c); !movsIguais(got, movs) {
		t.Errorf("movsDe deve ser movsCompra sem sobra")
	}
}

// REC-03: com a sobra (recebido acima do pedido), a quantidade é a recebida × fator, ao mesmo custo unitário do pedido.
func TestMovsCompraComSobraMantemOCustoUnitario(t *testing.T) {
	a := uuid.New()
	c := Compra{Itens: []CompraItem{itemCompra(a, "10", "100", "20", "1", "12")}}

	sem := movsCompra(c, false)[0]
	com := movsCompra(c, true)[0]
	if !sem.qtd.Equal(d("10")) || !sem.custo.Equal(d("12")) {
		t.Errorf("sem sobra: %+v", sem)
	}
	if !com.qtd.Equal(d("12")) || !com.custo.Equal(d("12")) {
		t.Errorf("com sobra: qtd %s custo %s; queria 12 e 12 (o custo unitário não muda)", com.qtd, com.custo)
	}
	if got := movsEntrados(c); !movsIguais(got, movsCompra(c, true)) {
		t.Errorf("movsEntrados deve ser movsCompra com sobra")
	}
}

func TestMovsCompraSobraConverteAUnidadeDeEstoque(t *testing.T) {
	c := Compra{Itens: []CompraItem{itemCompra(uuid.New(), "2", "48", "0", "12", "3")}} // pediu 2 caixas de 12, chegaram 3
	m := movsCompra(c, true)[0]
	if !m.qtd.Equal(d("36")) || !m.custo.Equal(d("2")) {
		t.Fatalf("qtd %s custo %s; queria 36 e 2", m.qtd, m.custo)
	}
}

// Recebido igual ou abaixo do pedido não é sobra: o movimento é sempre o do pedido.
func TestMovsCompraRecebidoAteOPedidoNaoEhSobra(t *testing.T) {
	for _, rec := range []string{"0", "4", "10", ""} {
		c := Compra{Itens: []CompraItem{itemCompra(uuid.New(), "10", "100", "0", "1", rec)}}
		if m := movsCompra(c, true)[0]; !m.qtd.Equal(d("10")) {
			t.Errorf("recebida %q: qtd %s, queria 10", rec, m.qtd)
		}
	}
}

func TestMovsCompraLoteECustoMedio(t *testing.T) {
	it := itemCompra(uuid.New(), "10", "100", "0", "1", "0")
	it.Lote, it.LoteValidade, it.LoteFabricacao = "L-77", "2027-03-31", "2026-11-30"
	it.medioAplicado = true
	m := movsCompra(Compra{Itens: []CompraItem{it}}, false)[0]
	if !m.medio {
		t.Error("o custo médio aplicado deve acompanhar o movimento")
	}
	if m.lote == nil || m.lote.Codigo != "L-77" {
		t.Fatalf("lote: %+v", m.lote)
	}
	if dstr(m.lote.Validade) != "2027-03-31" || dstr(m.lote.Fabricacao) != "2026-11-30" {
		t.Errorf("datas do lote: validade %s, fabricação %s", dstr(m.lote.Validade), dstr(m.lote.Fabricacao))
	}

	it.LoteValidade, it.LoteFabricacao = "31/03/2027", "" // data fora do formato ISO ou vazia: sem data, o lote continua
	m = movsCompra(Compra{Itens: []CompraItem{it}}, false)[0]
	if m.lote == nil || m.lote.Validade != nil || m.lote.Fabricacao != nil {
		t.Errorf("datas inválidas devem virar nil: %+v", m.lote)
	}

	it.Lote = ""
	if m := movsCompra(Compra{Itens: []CompraItem{it}}, false)[0]; m.lote != nil || !m.medio {
		t.Errorf("sem lote digitado: %+v", m)
	}
}

func TestMovsCompraSemItens(t *testing.T) {
	if got := movsCompra(Compra{}, true); got == nil || len(got) != 0 {
		t.Fatalf("%#v, queria lista vazia (não nil)", got)
	}
}

func TestMovsIguais(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	val := time.Date(2027, 3, 31, 0, 0, 0, 0, time.UTC)
	mov := func(item uuid.UUID, qtd, custo string, lote *movimento.NovoLote) movCompra {
		return movCompra{itemID: item, qtd: d(qtd), custo: d(custo), lote: lote}
	}
	base := []movCompra{mov(a, "10", "12", nil), mov(b, "24", "2", &movimento.NovoLote{Codigo: "L1", Validade: &val})}
	copia := func() []movCompra {
		out := []movCompra{mov(a, "10.00", "12.0000", nil), mov(b, "24", "2", &movimento.NovoLote{Codigo: "L1", Validade: &val})}
		return out
	}

	casos := []struct {
		nome string
		x, y []movCompra
		quer bool
	}{
		{"iguais por valor (10 = 10.00)", base, copia(), true},
		{"as mesmas", base, base, true},
		{"as duas vazias", []movCompra{}, nil, true},
		{"tamanhos diferentes", base, base[:1], false},
		{"vazia e com itens", nil, base, false},
		{"ordem diferente", base, []movCompra{base[1], base[0]}, false},
		{"quantidade diferente", base, []movCompra{mov(a, "11", "12", nil), base[1]}, false},
		{"custo diferente", base, []movCompra{mov(a, "10", "12.0001", nil), base[1]}, false},
		{"item diferente", base, []movCompra{mov(uuid.New(), "10", "12", nil), base[1]}, false},
		{"lote que aparece", base, []movCompra{mov(a, "10", "12", &movimento.NovoLote{Codigo: "L1"}), base[1]}, false},
		{"lote que some", base, []movCompra{base[0], mov(b, "24", "2", nil)}, false},
		{"código de lote diferente", base, []movCompra{base[0], mov(b, "24", "2", &movimento.NovoLote{Codigo: "L2", Validade: &val})}, false},
		{"validade do lote diferente", base, []movCompra{base[0], mov(b, "24", "2", &movimento.NovoLote{Codigo: "L1"})}, false},
	}
	for _, c := range casos {
		if got := movsIguais(c.x, c.y); got != c.quer {
			t.Errorf("%s: %v, queria %v", c.nome, got, c.quer)
		}
		if got := movsIguais(c.y, c.x); got != c.quer {
			t.Errorf("%s (invertido): %v, queria %v", c.nome, got, c.quer)
		}
	}
}

// movsIguais não olha o custo médio (medio): só o que muda o estoque (item, quantidade, custo e lote).
func TestMovsIguaisIgnoraOFlagDeCustoMedio(t *testing.T) {
	a := uuid.New()
	x := []movCompra{{itemID: a, qtd: d("1"), custo: d("2"), medio: true}}
	y := []movCompra{{itemID: a, qtd: d("1"), custo: d("2"), medio: false}}
	if !movsIguais(x, y) {
		t.Fatal("o flag medio não entra na comparação")
	}
}

func TestCompraItemNumeros(t *testing.T) {
	it := CompraItem{Quantidade: "1.25", Subtotal: "23.40", Rateio: "-0.12", Fator: "5", Recebida: ""}
	q, s, r, f, recebida := it.Numeros()
	if q.String() != "1.25" || s.String() != "23.4" || r.String() != "-0.12" || f.String() != "5" || !recebida.IsZero() {
		t.Fatal(q, s, r, f, recebida)
	}
}

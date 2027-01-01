package vendas

import (
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// TEST-108: a margem do pedido é o número que o dono olha para decidir desconto. Pedido montado à mão, sem banco.

// itemMargemTeste monta a linha de um pedido já gravado: quantidade, subtotal (depois dos descontos da linha) e custo unitário.
func itemMargemTeste(qtd, subtotal, custoUnit string) PedidoItem {
	return PedidoItem{ItemID: uuid.New(), Tipo: "produto", Quantidade: qtd, Subtotal: subtotal, CustoUnit: custoUnit}
}

func TestMargemPedidoComDescontoGeral(t *testing.T) {
	// Receita 100,00 nas linhas, desconto geral 20,00: a venda recebe 80,00; com custo 60,00 sobram 20,00 (25% da receita).
	p := &Pedido{DescontoValor: "20.00", Itens: []PedidoItem{itemMargemTeste("1", "100.00", "60.00")}}
	preencherMargem(p)
	if p.Lucro != "20.00" || p.MargemPct != "25.00" {
		t.Fatalf("pedido: lucro %q margem %q, queria 20.00 e 25.00", p.Lucro, p.MargemPct)
	}
	it := p.Itens[0]
	if it.Lucro != "20.00" || it.MargemPct != "25.00" || it.AbaixoCusto {
		t.Fatalf("linha: lucro %q margem %q abaixo %v, queria 20.00, 25.00 e falso", it.Lucro, it.MargemPct, it.AbaixoCusto)
	}
	if p.ItensSemCusto != 0 {
		t.Fatalf("itens sem custo = %d, queria 0", p.ItensSemCusto)
	}
}

func TestMargemPedidoSemDescontoGeral(t *testing.T) {
	// 3 un a 40,00 (subtotal 120,00) com custo 25,00 a unidade: lucro 45,00, margem 37,50%.
	p := &Pedido{Itens: []PedidoItem{itemMargemTeste("3", "120.00", "25.00")}}
	preencherMargem(p)
	if p.Lucro != "45.00" || p.MargemPct != "37.50" {
		t.Fatalf("lucro %q margem %q, queria 45.00 e 37.50", p.Lucro, p.MargemPct)
	}
}

func TestMargemDescontoGeralMaiorQueAsLinhasZeraAReceita(t *testing.T) {
	// Desconto maior que as linhas: o fator vira 0 (nunca negativo), a receita é 0 e não há divisão por zero.
	d := decimal.NewFromInt
	if f := fatorDescontoGeral(d(100), d(150)); !f.IsZero() {
		t.Fatalf("fator = %s, queria 0", f)
	}
	p := &Pedido{DescontoValor: "150.00", Itens: []PedidoItem{itemMargemTeste("1", "100.00", "60.00")}}
	preencherMargem(p)
	if p.MargemPct != "" {
		t.Fatalf("margem do pedido = %q, queria vazia (receita zero)", p.MargemPct)
	}
	if p.Lucro != "-60.00" {
		t.Fatalf("lucro = %q, queria -60.00 (só o custo)", p.Lucro)
	}
	it := p.Itens[0]
	if it.MargemPct != "" || it.Lucro != "-60.00" || !it.AbaixoCusto {
		t.Fatalf("linha: margem %q lucro %q abaixo %v, queria vazia, -60.00 e verdadeiro", it.MargemPct, it.Lucro, it.AbaixoCusto)
	}
}

func TestFatorDescontoGeral(t *testing.T) {
	d := func(s string) decimal.Decimal { return decimal.RequireFromString(s) }
	casos := []struct {
		nome       string
		soma, desc string
		quer       string
	}{
		{"sem desconto", "100", "0", "1"},
		{"desconto negativo não conta", "100", "-5", "1"},
		{"sem linhas", "0", "10", "1"},
		{"20 de 100", "100", "20", "0.8"},
		{"igual às linhas", "100", "100", "0"},
		{"maior que as linhas", "100", "100.01", "0"},
	}
	for _, c := range casos {
		if got := fatorDescontoGeral(d(c.soma), d(c.desc)); !got.Equal(d(c.quer)) {
			t.Errorf("%s: fator = %s, queria %s", c.nome, got, c.quer)
		}
	}
}

func TestMargemLinhaSemCustoFicaForaDaMargem(t *testing.T) {
	p := &Pedido{Itens: []PedidoItem{
		itemMargemTeste("1", "100.00", "60.00"),
		itemMargemTeste("1", "50.00", ""),     // sem custo cadastrado
		itemMargemTeste("1", "30.00", "0.00"), // custo zero também conta como sem custo
	}}
	preencherMargem(p)
	if p.ItensSemCusto != 2 {
		t.Fatalf("itens sem custo = %d, queria 2", p.ItensSemCusto)
	}
	for _, i := range []int{1, 2} {
		it := p.Itens[i]
		if it.Lucro != "" || it.MargemPct != "" || it.AbaixoCusto {
			t.Fatalf("linha %d sem custo: lucro %q margem %q abaixo %v, queria tudo vazio", i, it.Lucro, it.MargemPct, it.AbaixoCusto)
		}
	}
}

// ROB-116: a linha sem custo fica fora da receita e do custo do pedido (como diz ItensSemCusto e mostra a tela, «N sem custo»).
// Com uma linha de 100,00 (custo 60,00) e outra de 50,00 sem custo, o certo é lucro 40,00 e margem 40,00%.
func TestMargemPedidoComLinhaSemCusto(t *testing.T) {
	p := &Pedido{Itens: []PedidoItem{itemMargemTeste("1", "100.00", "60.00"), itemMargemTeste("1", "50.00", "")}}
	preencherMargem(p)
	if p.Lucro != "40.00" || p.MargemPct != "40.00" {
		t.Fatalf("pedido: lucro %q margem %q, queria 40.00 e 40.00", p.Lucro, p.MargemPct)
	}
	if p.ItensSemCusto != 1 {
		t.Fatalf("itens sem custo = %d, queria 1", p.ItensSemCusto)
	}
}

// O desconto geral é rateado sobre todas as linhas (inclusive a sem custo), mas só a parte das linhas com custo entra na margem.
// Linhas 100,00 (custo 60,00) e 100,00 sem custo, desconto geral 20,00: fator 0,9; a linha com custo recebe 90,00, lucro 30,00 e 33,33%.
func TestMargemLinhaSemCustoComDescontoGeral(t *testing.T) {
	p := &Pedido{DescontoValor: "20.00", Itens: []PedidoItem{itemMargemTeste("1", "100.00", "60.00"), itemMargemTeste("1", "100.00", "")}}
	preencherMargem(p)
	if p.Lucro != "30.00" || p.MargemPct != "33.33" {
		t.Fatalf("pedido: lucro %q margem %q, queria 30.00 e 33.33", p.Lucro, p.MargemPct)
	}
}

// Só linhas sem custo: nada a medir, lucro e margem ficam em zero/vazio e as linhas são contadas.
func TestMargemSoLinhasSemCusto(t *testing.T) {
	p := &Pedido{Itens: []PedidoItem{itemMargemTeste("1", "50.00", ""), itemMargemTeste("1", "30.00", "")}}
	preencherMargem(p)
	if p.Lucro != "0.00" || p.MargemPct != "" || p.ItensSemCusto != 2 {
		t.Fatalf("pedido: lucro %q margem %q sem custo %d, queria 0.00, vazio e 2", p.Lucro, p.MargemPct, p.ItensSemCusto)
	}
}

func TestMargemLinhaAbaixoDoCusto(t *testing.T) {
	p := &Pedido{Itens: []PedidoItem{itemMargemTeste("2", "100.00", "60.00")}} // recebe 100,00, custo 120,00
	preencherMargem(p)
	it := p.Itens[0]
	if !it.AbaixoCusto || it.Lucro != "-20.00" || it.MargemPct != "-20.00" {
		t.Fatalf("linha: abaixo %v lucro %q margem %q, queria verdadeiro, -20.00 e -20.00", it.AbaixoCusto, it.Lucro, it.MargemPct)
	}
	if p.Lucro != "-20.00" || p.MargemPct != "-20.00" {
		t.Fatalf("pedido: lucro %q margem %q, queria -20.00 e -20.00", p.Lucro, p.MargemPct)
	}
	// No ponto de equilíbrio a linha não está abaixo do custo.
	q := &Pedido{Itens: []PedidoItem{itemMargemTeste("2", "120.00", "60.00")}}
	preencherMargem(q)
	if q.Itens[0].AbaixoCusto || q.Itens[0].Lucro != "0.00" || q.Itens[0].MargemPct != "0.00" {
		t.Fatalf("equilíbrio: abaixo %v lucro %q margem %q", q.Itens[0].AbaixoCusto, q.Itens[0].Lucro, q.Itens[0].MargemPct)
	}
}

func TestMargemOpcionalNaoAceitoNaoEntra(t *testing.T) {
	sim, nao := true, false
	opcNao := itemMargemTeste("1", "500.00", "10.00")
	opcNao.Opcional, opcNao.OpcionalAceito = true, &nao
	opcSemEscolha := itemMargemTeste("1", "500.00", "10.00")
	opcSemEscolha.Opcional = true
	opcSim := itemMargemTeste("1", "40.00", "30.00")
	opcSim.Opcional, opcSim.OpcionalAceito = true, &sim
	// Resquícios de um cálculo anterior numa linha que não conta: são limpos.
	opcNao.Lucro, opcNao.MargemPct, opcNao.AbaixoCusto = "9", "9", true

	p := &Pedido{Itens: []PedidoItem{itemMargemTeste("1", "100.00", "60.00"), opcNao, opcSemEscolha, opcSim}}
	preencherMargem(p)
	for _, i := range []int{1, 2} {
		it := p.Itens[i]
		if it.Lucro != "" || it.MargemPct != "" || it.AbaixoCusto {
			t.Fatalf("opcional %d fora do total: lucro %q margem %q abaixo %v, queria tudo vazio", i, it.Lucro, it.MargemPct, it.AbaixoCusto)
		}
	}
	// Só a linha fechada (100,00; custo 60,00) e a opcional aceita (40,00; custo 30,00): receita 140,00, custo 90,00.
	if p.Lucro != "50.00" || p.MargemPct != "35.71" {
		t.Fatalf("pedido: lucro %q margem %q, queria 50.00 e 35.71", p.Lucro, p.MargemPct)
	}
	if p.ItensSemCusto != 0 {
		t.Fatalf("itens sem custo = %d, queria 0 (opcional recusada não conta)", p.ItensSemCusto)
	}
}

func TestMargemDescontoGeralRateadoEmProporcao(t *testing.T) {
	// Linhas 60,00 e 40,00 com desconto geral 10,00: fator 0,9 (recebe 54,00 e 36,00).
	p := &Pedido{DescontoValor: "10.00", Itens: []PedidoItem{itemMargemTeste("1", "60.00", "30.00"), itemMargemTeste("1", "40.00", "36.00")}}
	preencherMargem(p)
	if got := p.Itens[0].Lucro; got != "24.00" {
		t.Errorf("lucro da linha 1 = %q, queria 24.00", got)
	}
	if got := p.Itens[1].Lucro; got != "0.00" {
		t.Errorf("lucro da linha 2 = %q, queria 0.00", got)
	}
	if p.Itens[1].AbaixoCusto {
		t.Errorf("linha 2 recebe 36,00 para custo 36,00: não está abaixo do custo")
	}
	if p.Lucro != "24.00" || p.MargemPct != "26.67" {
		t.Errorf("pedido: lucro %q margem %q, queria 24.00 e 26.67", p.Lucro, p.MargemPct)
	}
}

// ---------- igualAoAnterior ----------

func TestIgualAoAnteriorDescontoGeralSubindoPioraAsLinhas(t *testing.T) {
	item := uuid.New()
	antes := Pedido{DescontoValor: "10.00", Itens: []PedidoItem{{ItemID: item, Subtotal: "100.00", ValorUnit: "100.00", Desconto: "0", DescontoTipo: "valor"}}}
	l := linha{itemID: item, valor: decimal.NewFromInt(100), desc: decimal.Zero, descTipo: "valor"}
	d := decimal.RequireFromString
	soma := d("100")

	// A linha é a mesma e o desconto geral continua 10,00: isenta.
	if !igualAoAnterior(l, antes, d("10"), fatorDescontoGeral(soma, d("10"))) {
		t.Errorf("linha igual com o desconto geral igual deveria ser isenta")
	}
	// O desconto geral caiu: a linha ficou melhor, segue isenta.
	if !igualAoAnterior(l, antes, d("5"), fatorDescontoGeral(soma, d("5"))) {
		t.Errorf("desconto geral menor: a linha deveria seguir isenta")
	}
	// O desconto geral subiu para 30,00: a mesma linha deixa de ser isenta.
	if igualAoAnterior(l, antes, d("30"), fatorDescontoGeral(soma, d("30"))) {
		t.Errorf("desconto geral maior piora todas as linhas: a linha não pode ser isenta")
	}
}

func TestIgualAoAnteriorLinhaMudada(t *testing.T) {
	item := uuid.New()
	antes := Pedido{Itens: []PedidoItem{{ItemID: item, Subtotal: "100.00", ValorUnit: "100.00", Desconto: "5.00", DescontoTipo: "valor", DescontoPromocao: "2.00", DescontoCupom: "1.00"}}}
	d := decimal.RequireFromString
	base := linha{itemID: item, valor: d("100"), desc: d("5"), descTipo: "valor", descPromo: d("2"), descCupom: d("1")}
	fator := decimal.NewFromInt(1)
	if !igualAoAnterior(base, antes, decimal.Zero, fator) {
		t.Fatalf("linha idêntica deveria ser isenta")
	}
	casos := map[string]func(l *linha){
		"valor diferente":       func(l *linha) { l.valor = d("90") },
		"desconto diferente":    func(l *linha) { l.desc = d("10") },
		"tipo do desconto":      func(l *linha) { l.descTipo = "percentual" },
		"promoção diferente":    func(l *linha) { l.descPromo = d("3") },
		"cupom diferente":       func(l *linha) { l.descCupom = d("0") },
		"produto que não havia": func(l *linha) { l.itemID = uuid.New() },
	}
	for nome, muda := range casos {
		l := base
		muda(&l)
		if igualAoAnterior(l, antes, decimal.Zero, fator) {
			t.Errorf("%s: a linha mudou e não pode ser isenta", nome)
		}
	}
}

// linhasAbaixoCusto usa o igualAoAnterior: editar a observação de um pedido antigo não esbarra em venda abaixo do custo.
func TestLinhasAbaixoCustoIsentaLinhaAntiga(t *testing.T) {
	item := uuid.New()
	antes := Pedido{Itens: []PedidoItem{{ItemID: item, Subtotal: "50.00", ValorUnit: "50.00", Desconto: "0", DescontoTipo: "valor"}}}
	d := decimal.RequireFromString
	l := linha{itemID: item, qtd: d("1"), valor: d("50"), desc: decimal.Zero, descTipo: "valor", sub: d("50"), custo: d("80")}
	if got := linhasAbaixoCusto([]linha{l}, decimal.Zero, nil); len(got) != 1 || got[0] != 0 {
		t.Fatalf("pedido novo: abaixo do custo = %v, queria [0]", got)
	}
	if got := linhasAbaixoCusto([]linha{l}, decimal.Zero, &antes); len(got) != 0 {
		t.Fatalf("linha igual à gravada: abaixo do custo = %v, queria nenhuma", got)
	}
	// Linha sem custo, ou sem quantidade, nunca conta.
	semCusto := l
	semCusto.custo = decimal.Zero
	if got := linhasAbaixoCusto([]linha{semCusto}, decimal.Zero, nil); len(got) != 0 {
		t.Fatalf("sem custo: abaixo do custo = %v, queria nenhuma", got)
	}
}

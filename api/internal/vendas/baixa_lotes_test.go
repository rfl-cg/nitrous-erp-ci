package vendas

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

// TEST-122: o item compara a baixa gravada com a que a edição refaria (mesmaBaixa) e a escolha de lotes (mesmosLotes). Errar aqui
// baixa o estoque duas vezes ou deixa de baixar. Os dois são a mesma conta com a chave diferente (item, lote).
func TestMesmaBaixaMesmosLotes(t *testing.T) {
	d := decimal.RequireFromString
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	m := func(id uuid.UUID, qtd, custo string) mov { return mov{ItemID: id, Qtd: d(qtd), Custo: d(custo)} }
	lq := func(id uuid.UUID, qtd string) movimento.LoteQtd { return movimento.LoteQtd{LoteID: id, Qtd: d(qtd)} }

	// Cada caso vale para os dois comparadores: mesmo saldo por chave = igual.
	casos := []struct {
		nome  string
		a, b  [][2]any // chave, quantidade
		igual bool
	}{
		{"vazias", nil, nil, true},
		{"uma de cada, igual", [][2]any{{a, "2"}}, [][2]any{{a, "2"}}, true},
		{"ordem diferente", [][2]any{{a, "2"}, {b, "3"}}, [][2]any{{b, "3"}, {a, "2"}}, true},
		{"quantidade diferente", [][2]any{{a, "2"}}, [][2]any{{a, "2.5"}}, false},
		{"item a mais no segundo", [][2]any{{a, "2"}}, [][2]any{{a, "2"}, {b, "1"}}, false},
		{"item a menos no segundo", [][2]any{{a, "2"}, {b, "1"}}, [][2]any{{a, "2"}}, false},
		{"outro item com a mesma quantidade", [][2]any{{a, "2"}}, [][2]any{{c, "2"}}, false},
		{"repetido na mesma lista soma", [][2]any{{a, "1"}, {a, "2"}}, [][2]any{{a, "3"}}, true},
		{"repetido dos dois lados, outra divisão", [][2]any{{a, "1"}, {a, "2"}}, [][2]any{{a, "2"}, {a, "1"}}, true},
		{"repetido que não fecha", [][2]any{{a, "1"}, {a, "1"}}, [][2]any{{a, "3"}}, false},
		{"escala diferente, 1.0 contra 1.000", [][2]any{{a, "1.0"}}, [][2]any{{a, "1.000"}}, true},
		{"escala diferente com casas", [][2]any{{a, "2.50"}}, [][2]any{{a, "2.5000"}}, true},
		{"uma menos outra dá o mesmo total mas por itens diferentes", [][2]any{{a, "1"}, {b, "2"}}, [][2]any{{a, "2"}, {b, "1"}}, false},
		{"quantidade zerada contra ausente", [][2]any{{a, "2"}, {b, "0"}}, [][2]any{{a, "2"}}, true},
		{"estorno que cancela contra ausente", [][2]any{{a, "2"}, {a, "-2"}}, nil, true},
	}
	for _, c := range casos {
		var baixaA, baixaB []mov
		var lotesA, lotesB []movimento.LoteQtd
		for _, p := range c.a {
			baixaA = append(baixaA, m(p[0].(uuid.UUID), p[1].(string), "7"))
			lotesA = append(lotesA, lq(p[0].(uuid.UUID), p[1].(string)))
		}
		for _, p := range c.b {
			baixaB = append(baixaB, m(p[0].(uuid.UUID), p[1].(string), "9")) // custo diferente do lado A: não conta
			lotesB = append(lotesB, lq(p[0].(uuid.UUID), p[1].(string)))
		}
		if got := mesmaBaixa(baixaA, baixaB); got != c.igual {
			t.Errorf("mesmaBaixa %q: obteve %v, esperava %v", c.nome, got, c.igual)
		}
		if got := mesmaBaixa(baixaB, baixaA); got != c.igual {
			t.Errorf("mesmaBaixa %q (invertida): obteve %v, esperava %v", c.nome, got, c.igual)
		}
		if got := mesmosLotes(lotesA, lotesB); got != c.igual {
			t.Errorf("mesmosLotes %q: obteve %v, esperava %v", c.nome, got, c.igual)
		}
		if got := mesmosLotes(lotesB, lotesA); got != c.igual {
			t.Errorf("mesmosLotes %q (invertida): obteve %v, esperava %v", c.nome, got, c.igual)
		}
	}
}

// O custo não entra em mesmaBaixa (a edição não refaz a baixa porque o custo médio mudou) e os lotes escolhidos da linha também não:
// quem compara lotes é mesmosLotes.
func TestMesmaBaixaIgnoraCustoELotes(t *testing.T) {
	d := decimal.RequireFromString
	item, lote := uuid.New(), uuid.New()
	gravada := []mov{{ItemID: item, Qtd: d("4"), Custo: d("10.00")}}
	refeita := []mov{{ItemID: item, Qtd: d("4"), Custo: d("12.3456"), Lotes: []movimento.LoteQtd{{LoteID: lote, Qtd: d("4")}}}}
	if !mesmaBaixa(gravada, refeita) {
		t.Errorf("mesmo item e quantidade, custo e lotes diferentes: deveria ser a mesma baixa")
	}
}

// TEST-122: lotesDaLinha exige que a soma dos lotes feche com a quantidade da linha; lote com quantidade que não é positiva é
// recusado no campo dele e não entra na soma. O mesmo lote repetido vira uma entrada só, com a soma (ROB-129).
func TestLotesDaLinha(t *testing.T) {
	d := decimal.RequireFromString
	l1, l2 := uuid.New(), uuid.New()
	in := func(ls ...any) []LoteEscolhaInput {
		var out []LoteEscolhaInput
		for i := 0; i < len(ls); i += 2 {
			out = append(out, LoteEscolhaInput{LoteID: ls[i].(uuid.UUID), Quantidade: ls[i+1].(string)})
		}
		return out
	}
	casos := []struct {
		nome   string
		campo  string
		in     []LoteEscolhaInput
		qtd    string
		lotes  []movimento.LoteQtd
		campos map[string]string // erro esperado: campo → mensagem (só a conferida por inteiro quando não vazia)
	}{
		{"soma certa", "itens.0.", in(l1, "3", l2, "2"), "5", []movimento.LoteQtd{{LoteID: l1, Qtd: d("3")}, {LoteID: l2, Qtd: d("2")}}, nil},
		{"um lote só, soma certa com decimais", "", in(l1, "2.5"), "2.500", []movimento.LoteQtd{{LoteID: l1, Qtd: d("2.5")}}, nil},
		{"soma errada para menos", "itens.1.", in(l1, "3", l2, "1"), "5", []movimento.LoteQtd{{LoteID: l1, Qtd: d("3")}, {LoteID: l2, Qtd: d("1")}},
			map[string]string{"itens.1.lotes": "A soma dos lotes (4) precisa ser igual à quantidade (5)."}},
		{"soma errada para mais", "", in(l1, "6"), "5", []movimento.LoteQtd{{LoteID: l1, Qtd: d("6")}},
			map[string]string{"lotes": "A soma dos lotes (6) precisa ser igual à quantidade (5)."}},
		{"lista vazia não confere nada", "", nil, "5", []movimento.LoteQtd{}, nil},
		{"lote repetido vira uma entrada com a soma", "", in(l1, "2", l1, "3"), "5", []movimento.LoteQtd{{LoteID: l1, Qtd: d("5")}}, nil},
		{"repetido intercalado fica na ordem da primeira ocorrência", "", in(l2, "1", l1, "2", l2, "3"), "6", []movimento.LoteQtd{{LoteID: l2, Qtd: d("4")}, {LoteID: l1, Qtd: d("2")}}, nil},
		{"repetido com decimais soma exata", "", in(l1, "0.1", l1, "0.2"), "0.3", []movimento.LoteQtd{{LoteID: l1, Qtd: d("0.3")}}, nil},
		{"repetido com soma errada", "", in(l1, "2", l1, "2"), "5", []movimento.LoteQtd{{LoteID: l1, Qtd: d("4")}},
			map[string]string{"lotes": "A soma dos lotes (4) precisa ser igual à quantidade (5)."}},
		{"repetido com uma entrada zerada: erro no campo dela", "", in(l1, "5", l1, "0"), "5", []movimento.LoteQtd{{LoteID: l1, Qtd: d("5")}},
			map[string]string{"lotes.1.quantidade": num.MsgQuantidadePositiva}},
		{"quantidade zero no segundo lote", "itens.0.", in(l1, "5", l2, "0"), "5", []movimento.LoteQtd{{LoteID: l1, Qtd: d("5")}},
			map[string]string{"itens.0.lotes.1.quantidade": num.MsgQuantidadePositiva}},
		{"quantidade negativa no primeiro lote", "", in(l1, "-1", l2, "5"), "5", []movimento.LoteQtd{{LoteID: l2, Qtd: d("5")}},
			map[string]string{"lotes.0.quantidade": num.MsgQuantidadePositiva}},
		{"só lote zerado: não há soma a conferir", "", in(l1, "0"), "5", []movimento.LoteQtd{},
			map[string]string{"lotes.0.quantidade": num.MsgQuantidadePositiva}},
		{"zero e soma do resto errada: os dois erros", "", in(l1, "0", l2, "4"), "5", []movimento.LoteQtd{{LoteID: l2, Qtd: d("4")}},
			map[string]string{"lotes.0.quantidade": num.MsgQuantidadePositiva, "lotes": "A soma dos lotes (4) precisa ser igual à quantidade (5)."}},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		got := lotesDaLinha(f, c.campo, c.in, d(c.qtd))
		if len(got) != len(c.lotes) {
			t.Errorf("%s: %d lotes, esperava %d (%v)", c.nome, len(got), len(c.lotes), got)
			continue
		}
		for i := range got {
			if got[i].LoteID != c.lotes[i].LoteID || !got[i].Qtd.Equal(c.lotes[i].Qtd) {
				t.Errorf("%s: lote %d = %v, esperava %v", c.nome, i, got[i], c.lotes[i])
			}
		}
		if len(f) != len(c.campos) {
			t.Errorf("%s: erros %v, esperava %v", c.nome, f, c.campos)
		}
		for campo, msg := range c.campos {
			if f[campo] != msg {
				t.Errorf("%s: erro em %q = %q, esperava %q", c.nome, campo, f[campo], msg)
			}
		}
	}
}

// Número ilegível num lote vira erro no campo dele e o lote é pulado, sem derrubar a conferência dos outros.
func TestLotesDaLinhaQuantidadeIlegivel(t *testing.T) {
	l1, l2 := uuid.New(), uuid.New()
	f := apperr.Fields{}
	got := lotesDaLinha(f, "", []LoteEscolhaInput{{LoteID: l1, Quantidade: "abc"}, {LoteID: l2, Quantidade: "5"}}, decimal.NewFromInt(5))
	if len(got) != 1 || got[0].LoteID != l2 {
		t.Errorf("lotes = %v, esperava só o segundo", got)
	}
	if f["lotes.0.quantidade"] == "" {
		t.Errorf("sem erro no campo do lote ilegível: %v", f)
	}
	if _, ok := f["lotes"]; ok || len(f) != 1 {
		t.Errorf("a soma do que sobrou fecha com a quantidade: só o erro do lote 0 era esperado, veio %v", f)
	}
}

// TEST-122: travarCampos num documento de uma e de duas parcelas. As parcelas gravadas voltam inteiras (valor, vencimento, forma,
// observação, vale e desconto por antecipação); a de uma parcela «avista» também.
func TestTravarCamposParcelas(t *testing.T) {
	forma1, forma2 := uuid.New(), uuid.New()
	pct, ate := "2.5", "2026-12-10"
	p1 := ParcelaPedido{Numero: 1, Vencimento: "2026-12-05", Valor: "100.00", FormaID: &forma1, Observacao: "entrada", ValeCodigo: "VALE1"}
	p2 := ParcelaPedido{Numero: 2, Vencimento: "2027-01-05", Valor: "50.50", FormaID: &forma2, DescontoPct: &pct, DescontoAte: &ate}

	// Duas parcelas «parcelado»: as duas voltam, na ordem, e a entrada do cliente é descartada.
	a := Pedido{Condicao: "parcelado", Parcelas: []ParcelaPedido{p1, p2}}
	in := PedidoInput{Condicao: "avista", Parcelas: []ParcelaPedidoInput{{Vencimento: "2030-01-01", Valor: "1.00"}}}
	got := travarCampos(in, a)
	want := []ParcelaPedidoInput{
		{Vencimento: "2026-12-05", Valor: "100.00", FormaID: &forma1, Observacao: "entrada", ValeCodigo: "VALE1"},
		{Vencimento: "2027-01-05", Valor: "50.50", FormaID: &forma2, DescontoPct: "2.5", DescontoAte: "2026-12-10"},
	}
	if got.Condicao != "parcelado" {
		t.Errorf("condição = %q, esperava a do documento (parcelado)", got.Condicao)
	}
	if len(got.Parcelas) != 2 {
		t.Fatalf("%d parcelas, esperava 2: %+v", len(got.Parcelas), got.Parcelas)
	}
	for i, w := range want {
		g := got.Parcelas[i]
		if g.Vencimento != w.Vencimento || g.Valor != w.Valor || g.Observacao != w.Observacao || g.ValeCodigo != w.ValeCodigo ||
			g.DescontoPct != w.DescontoPct || g.DescontoAte != w.DescontoAte || *g.FormaID != *w.FormaID {
			t.Errorf("parcela %d = %+v, esperava %+v", i, g, w)
		}
	}

	// «avista» com uma parcela: a parcela gravada volta como está, mesmo com outras na entrada.
	a = Pedido{Condicao: "avista", Parcelas: []ParcelaPedido{p1}}
	in = PedidoInput{Condicao: "parcelado", Parcelas: []ParcelaPedidoInput{{Vencimento: "2031-01-01", Valor: "1"}, {Vencimento: "2031-02-01", Valor: "2"}}}
	got = travarCampos(in, a)
	if got.Condicao != "avista" || len(got.Parcelas) != 1 {
		t.Fatalf("à vista: condição %q, %d parcelas; esperava avista e 1", got.Condicao, len(got.Parcelas))
	}
	if g := got.Parcelas[0]; g.Vencimento != "2026-12-05" || g.Valor != "100.00" || g.ValeCodigo != "VALE1" || g.DescontoPct != "" || g.DescontoAte != "" {
		t.Errorf("parcela à vista = %+v", g)
	}

	// Sem parcelas gravadas (condição «sem»): a lista fica vazia, não herda as da entrada.
	got = travarCampos(PedidoInput{Parcelas: []ParcelaPedidoInput{{Vencimento: "2031-01-01", Valor: "1"}}}, Pedido{Condicao: "sem"})
	if got.Condicao != "sem" || len(got.Parcelas) != 0 {
		t.Errorf("sem parcelas: condição %q, parcelas %+v", got.Condicao, got.Parcelas)
	}
}

// O desconto por antecipação só vira entrada com o percentual E a data; faltando um dos dois a parcela volta sem desconto.
func TestParcelaInputDeDescontoAntecipacao(t *testing.T) {
	pct, ate := "3", "2026-12-20"
	casos := []struct {
		nome      string
		p         ParcelaPedido
		pct, data string
	}{
		{"completo", ParcelaPedido{DescontoPct: &pct, DescontoAte: &ate}, "3", "2026-12-20"},
		{"só percentual", ParcelaPedido{DescontoPct: &pct}, "", ""},
		{"só data", ParcelaPedido{DescontoAte: &ate}, "", ""},
		{"nenhum", ParcelaPedido{}, "", ""},
	}
	for _, c := range casos {
		got := parcelaInputDe(c.p)
		if got.DescontoPct != c.pct || got.DescontoAte != c.data {
			t.Errorf("%s: desconto %q até %q, esperava %q até %q", c.nome, got.DescontoPct, got.DescontoAte, c.pct, c.data)
		}
	}
}

// ROB-129: pedido gravado com o mesmo lote repetido abre com uma entrada só, com a soma, e a resposta leva o cadastro do lote.
func TestLotesLidos(t *testing.T) {
	d := decimal.RequireFromString
	l1, l2 := uuid.New(), uuid.New()
	info := map[uuid.UUID]dadosLote{l1: {codigo: "A", validade: "2027-01-31"}, l2: {codigo: "B"}}
	got := lotesLidos([]movimento.LoteQtd{{LoteID: l1, Qtd: d("2")}, {LoteID: l2, Qtd: d("1.5")}, {LoteID: l1, Qtd: d("3")}}, info, true)
	quer := []LoteEscolhido{
		{LoteID: l1, Codigo: "A", Validade: "2027-01-31", Quantidade: "5", Escolhido: true},
		{LoteID: l2, Codigo: "B", Quantidade: "1.5", Escolhido: true},
	}
	if !slices.Equal(got, quer) {
		t.Errorf("%+v, esperava %+v", got, quer)
	}
	if got := lotesLidos(nil, info, false); got == nil || len(got) != 0 {
		t.Errorf("sem lotes: %+v, esperava lista vazia", got)
	}
}

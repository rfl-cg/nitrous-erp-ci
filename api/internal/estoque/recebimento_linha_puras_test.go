package estoque

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

// TEST-115: contas puras do recebimento de compra (sem banco). Valores calculados à mão.

func linhaR(pedido, recebido string) linhaReceb {
	return linhaReceb{ordem: 1, pedido: d(pedido), recebido: d(recebido), fator: d("1")}
}

// REC-02: o que ainda pode chegar = pedido + tolerância %, cortado nas casas da quantidade, menos o já recebido.
func TestRecebimentoMaximoComTolerancia(t *testing.T) {
	casos := []struct {
		nome                  string
		pedido, recebido, tol string
		casas                 int32
		quer                  string
	}{
		{"pedido 10, nada recebido, 5 % em 3 casas", "10", "0", "5", 3, "10.5"},
		{"recebido exatamente o teto", "10", "10.5", "5", 3, "0"},
		{"recebeu parte do teto", "10", "4", "5", 3, "6.5"},
		{"tolerância zero devolve o pendente", "10", "4", "0", 3, "6"},
		{"tolerância negativa devolve o pendente", "10", "4", "-5", 3, "6"},
		{"o teto trunca: 3 + 10 % = 3,3 vira 3 sem casas", "3", "0", "10", 0, "3"},
		{"o teto trunca em 2 casas: 3 + 10 % = 3,30", "3", "0", "10", 2, "3.3"},
		{"o teto trunca em 2 casas e não arredonda para cima", "7", "0", "1.5", 2, "7.1"}, // 7,105 → 7,10
		{"tolerância grande", "10", "0", "100", 3, "20"},
		{"recebido acima do teto: nada mais chega", "10", "12", "5", 3, "0"},
		{"recebido acima do pedido, sem tolerância: nada mais chega", "10", "12", "0", 3, "0"},
		{"pedido zerado com tolerância", "0", "0", "5", 3, "0"},
	}
	for _, c := range casos {
		if got := linhaR(c.pedido, c.recebido).maximo(d(c.tol), c.casas); !got.Equal(d(c.quer)) {
			t.Errorf("%s: maximo = %s, queria %s", c.nome, got, c.quer)
		}
	}
}

// A tolerância nunca é estourada pelo arredondamento: o máximo, somado ao recebido, não passa de pedido × (1 + tol %).
func TestRecebimentoMaximoNaoEstouraATolerancia(t *testing.T) {
	l := linhaR("3", "0")
	m := l.maximo(d("10"), 0) // 3,3 → 3
	if m.GreaterThan(d("3.3")) {
		t.Fatalf("maximo %s passa de 3,3", m)
	}
	l = linhaR("3", "0")
	if m := l.maximo(d("34"), 0); !m.Equal(d("4")) { // 4,02 → 4
		t.Fatalf("34 %% de 3 sem casas: %s, queria 4", m)
	}
}

func TestRecebimentoPendenteEAMais(t *testing.T) {
	casos := []struct {
		pedido, recebido, pendente, aMais string
	}{
		{"10", "0", "10", "0"},
		{"10", "4", "6", "0"},
		{"10", "10", "0", "0"},
		{"10", "12", "0", "2"},         // sobra recebida (REC-02): pendente nunca é negativo
		{"10", "10.001", "0", "0.001"}, // por menos que seja
		{"0", "3", "0", "3"},           // pedido não informado: tudo é «a mais»
	}
	for _, c := range casos {
		l := linhaR(c.pedido, c.recebido)
		if got := l.pendente(); !got.Equal(d(c.pendente)) {
			t.Errorf("pedido %s recebido %s: pendente %s, queria %s", c.pedido, c.recebido, got, c.pendente)
		}
		if got := l.aMais(); !got.Equal(d(c.aMais)) {
			t.Errorf("pedido %s recebido %s: aMais %s, queria %s", c.pedido, c.recebido, got, c.aMais)
		}
	}
}

func TestLinhasRecebiveis(t *testing.T) {
	c := Compra{Itens: []CompraItem{
		{Tipo: "produto", Nome: "Parafuso", Quantidade: "10", Recebida: "4", Fator: "12"},
		{Tipo: "servico", Nome: "Frete", Quantidade: "1", Recebida: "0", Fator: "1"},
		{Tipo: "produto", Nome: "Porca", Quantidade: "2.5", Recebida: "", Fator: "0"},   // fator zero vira 1; recebida vazia vira 0
		{Tipo: "produto", Nome: "Arruela", Quantidade: "x", Recebida: "?", Fator: "-3"}, // texto inválido vira 0; fator negativo vira 1
		{Tipo: "produto", Nome: "Prego", Quantidade: "1", Recebida: "0", Fator: ""},
	}}
	ls := linhasRecebiveis(c)
	if len(ls) != 5 {
		t.Fatalf("linhas = %d, queria 5 (uma por item, serviço incluso)", len(ls))
	}
	quer := []struct{ pedido, recebido, fator string }{
		{"10", "4", "12"}, {"1", "0", "1"}, {"2.5", "0", "1"}, {"0", "0", "1"}, {"1", "0", "1"},
	}
	for i, q := range quer {
		l := ls[i]
		if l.ordem != i+1 {
			t.Errorf("linha %d: ordem %d (a ordem é a posição, a partir de 1)", i, l.ordem)
		}
		if l.it.Nome != c.Itens[i].Nome {
			t.Errorf("linha %d: item %q, queria %q", i, l.it.Nome, c.Itens[i].Nome)
		}
		if !l.pedido.Equal(d(q.pedido)) || !l.recebido.Equal(d(q.recebido)) || !l.fator.Equal(d(q.fator)) {
			t.Errorf("linha %d (%s): pedido %s recebido %s fator %s; queria %s %s %s", i, l.it.Nome, l.pedido, l.recebido, l.fator, q.pedido, q.recebido, q.fator)
		}
	}
	if got := linhasRecebiveis(Compra{}); got == nil || len(got) != 0 {
		t.Fatalf("compra sem itens: %#v, queria lista vazia (não nil)", got)
	}
}

// ---------- lerContagem (conferência cega, YT-10) ----------

func linhasContagem() []linhaReceb {
	return []linhaReceb{
		{ordem: 1, it: CompraItem{Tipo: "produto", Nome: "Parafuso"}, pedido: d("10"), recebido: d("0"), fator: d("1")},
		{ordem: 2, it: CompraItem{Tipo: "servico", Nome: "Frete"}, pedido: d("1"), recebido: d("0"), fator: d("1")},
		{ordem: 3, it: CompraItem{Tipo: "produto", Nome: "Porca"}, pedido: d("5"), recebido: d("5"), fator: d("1")}, // nada pendente
		{ordem: 4, it: CompraItem{Tipo: "produto", Nome: "Arruela"}, pedido: d("8"), recebido: d("2"), fator: d("1")},
	}
}

func contar(cega bool, p num.Precisao, itens ...RecebimentoItemInput) ([]contagem, apperr.Fields) {
	f := apperr.Fields{}
	return lerContagem(f, linhasContagem(), itens, cega, p), f
}

func TestLerContagemNormalLeOQueFoiInformado(t *testing.T) {
	out, f := contar(false, num.Precisao{},
		RecebimentoItemInput{Ordem: 4, Quantidade: "3", Avaria: "  caixa aberta  "},
		RecebimentoItemInput{Ordem: 1, Quantidade: "7.5"},
	)
	if len(f) != 0 {
		t.Fatalf("erros: %v", f)
	}
	if len(out) != 2 {
		t.Fatalf("contagens = %d, queria 2", len(out))
	}
	// a ordem do resultado é a do que foi enviado; o índice é a posição enviada
	if out[0].indice != 0 || out[0].l.ordem != 4 || !out[0].qtd.Equal(d("3")) || out[0].avaria != "caixa aberta" {
		t.Errorf("primeira: %+v", out[0])
	}
	if out[1].indice != 1 || out[1].l.ordem != 1 || !out[1].qtd.Equal(d("7.5")) || out[1].avaria != "" {
		t.Errorf("segunda: %+v", out[1])
	}
}

// Fora da conferência cega faltar linha não é erro: só recebe o que foi informado.
func TestLerContagemNormalNaoExigeTodasAsLinhas(t *testing.T) {
	out, f := contar(false, num.Precisao{})
	if len(out) != 0 || len(f) != 0 {
		t.Fatalf("sem itens: %v %v", out, f)
	}
	if out == nil {
		t.Fatal("sem itens deve devolver lista vazia, não nil")
	}
}

func TestLerContagemNormalRecusaQuantidadeZeroVaziaENegativa(t *testing.T) {
	casos := []struct{ nome, qtd, msg string }{
		{"zero", "0", num.MsgQuantidadePositiva},
		{"vazia", "", num.MsgQuantidadePositiva}, // texto vazio vira zero
		{"em branco", "   ", num.MsgQuantidadePositiva},
		{"negativa", "-1", "A quantidade não pode ser negativa."},
		{"inválida", "abc", "Número inválido."},
	}
	for _, c := range casos {
		out, f := contar(false, num.Precisao{}, RecebimentoItemInput{Ordem: 1, Quantidade: c.qtd})
		if len(out) != 0 {
			t.Errorf("%s: aceitou %+v", c.nome, out)
		}
		if f["itens.0.quantidade"] != c.msg {
			t.Errorf("%s: mensagem %q, queria %q", c.nome, f["itens.0.quantidade"], c.msg)
		}
	}
}

func TestLerContagemLinhaInexistenteERepetida(t *testing.T) {
	for _, cega := range []bool{false, true} {
		out, f := contar(cega, num.Precisao{},
			RecebimentoItemInput{Ordem: 0, Quantidade: "1"},
			RecebimentoItemInput{Ordem: 9, Quantidade: "1"},
			RecebimentoItemInput{Ordem: 1, Quantidade: "1"},
			RecebimentoItemInput{Ordem: 1, Quantidade: "2"},
		)
		if f["itens.0.ordem"] != "Esta linha não existe na compra." || f["itens.1.ordem"] != "Esta linha não existe na compra." {
			t.Errorf("cega=%v inexistente: %v", cega, f)
		}
		if f["itens.3.ordem"] != "Esta linha foi informada duas vezes." {
			t.Errorf("cega=%v repetida: %v", cega, f)
		}
		if len(out) != 1 || out[0].indice != 2 || !out[0].qtd.Equal(d("1")) {
			t.Errorf("cega=%v: só a primeira ocorrência vale: %+v", cega, out)
		}
	}
}

func TestLerContagemServicoNaoRecebeMercadoria(t *testing.T) {
	out, f := contar(false, num.Precisao{}, RecebimentoItemInput{Ordem: 2, Quantidade: "1"})
	if len(out) != 0 {
		t.Fatalf("serviço aceito: %+v", out)
	}
	if got := f["itens.0.ordem"]; got != "Frete é um serviço: não há mercadoria para receber." {
		t.Fatalf("mensagem: %q", got)
	}
}

// Conferência cega: zero vale («não chegou»), mas toda linha de produto com pendência precisa ser informada.
func TestLerContagemCegaAceitaZeroEExigeAsLinhasPendentes(t *testing.T) {
	out, f := contar(true, num.Precisao{},
		RecebimentoItemInput{Ordem: 1, Quantidade: "0", Avaria: "não veio"},
		RecebimentoItemInput{Ordem: 4, Quantidade: ""},
	)
	if len(f) != 0 {
		t.Fatalf("erros: %v", f)
	}
	if len(out) != 2 || !out[0].qtd.IsZero() || !out[1].qtd.IsZero() || out[0].avaria != "não veio" {
		t.Fatalf("contagens: %+v", out)
	}
}

func TestLerContagemCegaSemLinhasPedeAsPendentes(t *testing.T) {
	out, f := contar(true, num.Precisao{})
	if len(out) != 0 {
		t.Fatalf("contagens: %+v", out)
	}
	// só «itens»: guarda a primeira mensagem (Fields.Add não sobrescreve), a do Parafuso (linha 1)
	if got := f["itens"]; got != "Parafuso: informe a contagem (zero, se não foi recebido)." {
		t.Fatalf("itens: %q", got)
	}
	// informando a 1, a que falta passa a ser a Arruela; Porca (nada pendente) e Frete (serviço) nunca são exigidos
	_, f = contar(true, num.Precisao{}, RecebimentoItemInput{Ordem: 1, Quantidade: "1"})
	if got := f["itens"]; got != "Arruela: informe a contagem (zero, se não foi recebido)." {
		t.Fatalf("itens: %q", got)
	}
	_, f = contar(true, num.Precisao{}, RecebimentoItemInput{Ordem: 1, Quantidade: "1"}, RecebimentoItemInput{Ordem: 4, Quantidade: "1"})
	if len(f) != 0 {
		t.Fatalf("todas as pendentes informadas: %v", f)
	}
}

func TestLerContagemCegaRecusaNegativa(t *testing.T) {
	out, f := contar(true, num.Precisao{}, RecebimentoItemInput{Ordem: 1, Quantidade: "-0.5"}, RecebimentoItemInput{Ordem: 4, Quantidade: "1"})
	if f["itens.0.quantidade"] != "A quantidade não pode ser negativa." {
		t.Fatalf("mensagem: %v", f)
	}
	if len(out) != 1 || out[0].indice != 1 {
		t.Fatalf("contagens: %+v", out)
	}
}

// lerContagem não confere o teto do pedido (isso é do RegistrarRecebimento, com a tolerância da empresa): só lê e valida o formato.
func TestLerContagemNaoConfereOTetoDoPedido(t *testing.T) {
	out, f := contar(false, num.Precisao{}, RecebimentoItemInput{Ordem: 1, Quantidade: "9999"})
	if len(f) != 0 || len(out) != 1 || !out[0].qtd.Equal(d("9999")) {
		t.Fatalf("acima do pedido deve passar: %+v %v", out, f)
	}
}

// A precisão de quantidade da empresa vale para a contagem.
func TestLerContagemRespeitaAsCasasDaEmpresa(t *testing.T) {
	duas := int32(2)
	out, f := contar(false, num.Precisao{Quantidades: &duas}, RecebimentoItemInput{Ordem: 1, Quantidade: "1.234"})
	if len(out) != 1 { // o valor é lido mesmo com o erro (o erro barra depois, em f.Err)
		t.Fatalf("contagens: %+v", out)
	}
	if got := f["itens.0.quantidade"]; !strings.Contains(got, "no máximo 2 casas") {
		t.Fatalf("mensagem: %q", got)
	}
	out, f = contar(false, num.Precisao{Quantidades: &duas}, RecebimentoItemInput{Ordem: 1, Quantidade: "1.23"})
	if len(f) != 0 || len(out) != 1 {
		t.Fatalf("duas casas devem passar: %v", f)
	}
}

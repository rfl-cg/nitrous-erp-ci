package vendas

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// TEST-111: a conta da comissão do vendedor. Sem banco: valores montados à mão, sem relógio.

func TestFracaoRecebidaSemLancamentoNaoRecebeuNada(t *testing.T) {
	// Nada lançado (zero ou negativo): a fração é 0, mesmo que algo já tenha sido recebido.
	casos := []struct{ lancado, recebido string }{{"0", "0"}, {"0", "50.00"}, {"-10.00", "0"}, {"-10.00", "5.00"}}
	for _, c := range casos {
		if got := fracaoRecebida(decimal.RequireFromString(c.lancado), decimal.RequireFromString(c.recebido)); !got.IsZero() {
			t.Errorf("fracaoRecebida(%s, %s) = %s, queria 0", c.lancado, c.recebido, got)
		}
	}
}

func TestFracaoRecebidaDeZeroARecebidoTotal(t *testing.T) {
	casos := []struct{ lancado, recebido, quer string }{
		{"100.00", "0", "0"},
		{"100.00", "25.00", "0.25"},
		{"100.00", "100.00", "1"}, // recebido = lançado: tudo
		{"100.00", "100.01", "1"}, // recebeu a mais (juros, multa): não passa de 1
		{"100.00", "1000", "1"},
	}
	for _, c := range casos {
		got := fracaoRecebida(decimal.RequireFromString(c.lancado), decimal.RequireFromString(c.recebido))
		if !got.Equal(decimal.RequireFromString(c.quer)) {
			t.Errorf("fracaoRecebida(%s, %s) = %s, queria %s", c.lancado, c.recebido, got, c.quer)
		}
	}
}

func TestFracaoRecebidaDizima(t *testing.T) {
	// 1/3 não fecha: é o Div do pacote decimal (16 casas). Quem soma frações precisa somar a diferença entre elas.
	got := fracaoRecebida(decimal.RequireFromString("3.00"), decimal.RequireFromString("1.00"))
	if got.String() != "0.3333333333333333" {
		t.Fatalf("1/3 = %s, queria 0.3333333333333333", got)
	}
}

func TestFracaoRecebidaEmTresBaixasFechaEmUm(t *testing.T) {
	// A comissão ao receber usa a diferença entre a fração depois e antes de cada baixa: a soma das diferenças é a fração final,
	// sem sobrar dízima. Três baixas de 33,33 / 33,33 / 33,34 num lançamento de 100,00.
	lancado := decimal.RequireFromString("100.00")
	recebido, soma := decimal.Zero, decimal.Zero
	for _, baixa := range []string{"33.33", "33.33", "33.34"} {
		antes := fracaoRecebida(lancado, recebido)
		recebido = recebido.Add(decimal.RequireFromString(baixa))
		soma = soma.Add(fracaoRecebida(lancado, recebido).Sub(antes))
	}
	if !soma.Equal(decimal.NewFromInt(1)) {
		t.Fatalf("soma das frações = %s, queria 1", soma)
	}
}

func TestDefeitoConhecidoFracaoRecebidaNegativaNaoTemPiso(t *testing.T) {
	// Pinado: o comentário diz «de 0 a 1», mas recebido negativo (estorno maior que o recebido) dá fração negativa; só o teto é aplicado.
	// Hoje eventosComissao só lê baixas não estornadas e positivas, então não aparece em produção.
	got := fracaoRecebida(decimal.RequireFromString("100.00"), decimal.RequireFromString("-25.00"))
	if !got.Equal(decimal.RequireFromString("-0.25")) {
		t.Fatalf("fracaoRecebida(100, -25) = %s, fixava -0.25", got)
	}
}

func TestAcumuladorComissoesMesmoVendedorSoma(t *testing.T) {
	a := newAcumuladorComissoes()
	id := uuid.New()
	cv1 := a.vendedor(id, "Ana", decimal.RequireFromString("5"), "integral")
	cv2 := a.vendedor(id, "Ana", decimal.RequireFromString("5"), "integral")
	if cv1 != cv2 || len(a.ordem) != 1 {
		t.Fatalf("o mesmo vendedor deve voltar o mesmo registro: iguais=%v ordem=%d", cv1 == cv2, len(a.ordem))
	}
	a.soma(id, decimal.RequireFromString("100.00"), decimal.RequireFromString("5.00"), decimal.Zero)
	a.soma(id, decimal.RequireFromString("50.50"), decimal.RequireFromString("2.53"), decimal.Zero)
	var out RelatorioComissoes
	a.fechar(&out)
	if len(out.Vendedores) != 1 {
		t.Fatalf("vendedores = %d, queria 1", len(out.Vendedores))
	}
	v := out.Vendedores[0]
	if v.Base != "150.50" || v.Comissao != "7.53" || v.Abatido != "0.00" || v.Percentual != "5.00" || v.Liberacao != "integral" {
		t.Fatalf("vendedor = %+v", v)
	}
	if out.TotalBase != "150.50" || out.TotalComissao != "7.53" || out.TotalAbatido != "0.00" {
		t.Fatalf("totais = %s / %s / %s", out.TotalBase, out.TotalComissao, out.TotalAbatido)
	}
}

func TestAcumuladorComissoesDevolucaoAbateEFicaPositivoNoAbatido(t *testing.T) {
	// A devolução entra como base e comissão negativas e o abatido positivo; os totais são líquidos.
	a := newAcumuladorComissoes()
	id := uuid.New()
	a.vendedor(id, "Ana", decimal.RequireFromString("10"), "integral")
	a.soma(id, decimal.RequireFromString("200.00"), decimal.RequireFromString("20.00"), decimal.Zero)
	com := decimal.RequireFromString("-5.00")
	a.soma(id, decimal.RequireFromString("-50.00"), com, com.Neg())
	var out RelatorioComissoes
	a.fechar(&out)
	v := out.Vendedores[0]
	if v.Base != "150.00" || v.Comissao != "15.00" || v.Abatido != "5.00" {
		t.Fatalf("vendedor = base %s comissão %s abatido %s, queria 150.00, 15.00 e 5.00", v.Base, v.Comissao, v.Abatido)
	}
	if out.TotalBase != "150.00" || out.TotalComissao != "15.00" || out.TotalAbatido != "5.00" {
		t.Fatalf("totais = %s / %s / %s", out.TotalBase, out.TotalComissao, out.TotalAbatido)
	}
}

func TestAcumuladorComissoesNomesDiferentesSomamSeparadoETotalJunta(t *testing.T) {
	a := newAcumuladorComissoes()
	zeca, bia := uuid.New(), uuid.New()
	a.vendedor(zeca, "Zeca", decimal.RequireFromString("2.5"), "parcial")
	a.vendedor(bia, "Bia", decimal.RequireFromString("4"), "integral")
	a.soma(zeca, decimal.RequireFromString("100.00"), decimal.RequireFromString("2.50"), decimal.Zero)
	a.soma(bia, decimal.RequireFromString("300.00"), decimal.RequireFromString("12.00"), decimal.Zero)
	var out RelatorioComissoes
	a.fechar(&out)
	if len(out.Vendedores) != 2 || out.Vendedores[0].Nome != "Bia" || out.Vendedores[1].Nome != "Zeca" {
		t.Fatalf("a lista sai por nome: %+v", out.Vendedores)
	}
	if out.Vendedores[0].Base != "300.00" || out.Vendedores[1].Comissao != "2.50" || out.Vendedores[1].Percentual != "2.50" || out.Vendedores[1].Liberacao != "parcial" {
		t.Fatalf("cada vendedor soma só o que é dele: %+v", out.Vendedores)
	}
	if out.TotalBase != "400.00" || out.TotalComissao != "14.50" {
		t.Fatalf("totais = %s / %s, queria 400.00 e 14.50", out.TotalBase, out.TotalComissao)
	}
}

func TestAcumuladorComissoesPercentualZeroEVendaSemComissao(t *testing.T) {
	a := newAcumuladorComissoes()
	id := uuid.New()
	cv := a.vendedor(id, "Sem Comissão", decimal.Zero, "integral")
	if cv.Percentual != "0.00" {
		t.Fatalf("percentual = %q, queria 0.00", cv.Percentual)
	}
	a.soma(id, decimal.RequireFromString("80.00"), decimal.Zero, decimal.Zero)
	var out RelatorioComissoes
	a.fechar(&out)
	v := out.Vendedores[0]
	if v.Base != "80.00" || v.Comissao != "0.00" || out.TotalComissao != "0.00" {
		t.Fatalf("base %s comissão %s total %s", v.Base, v.Comissao, out.TotalComissao)
	}
}

func TestAcumuladorComissoesPrimeiroRegistroMandaNoNomeEPercentual(t *testing.T) {
	// Fixa o que o código faz: o cadastro do vendedor é lido na primeira linha e o resto da apuração reaproveita o registro.
	a := newAcumuladorComissoes()
	id := uuid.New()
	a.vendedor(id, "Ana", decimal.RequireFromString("5"), "integral")
	cv := a.vendedor(id, "Ana Maria", decimal.RequireFromString("7"), "parcial")
	if cv.Nome != "Ana" || cv.Percentual != "5.00" || cv.Liberacao != "integral" {
		t.Fatalf("o primeiro registro deve valer: %+v", cv)
	}
}

func TestAcumuladorComissoesVazioNaoTemVendedores(t *testing.T) {
	var out RelatorioComissoes
	newAcumuladorComissoes().fechar(&out)
	if len(out.Vendedores) != 0 || out.TotalBase != "0.00" || out.TotalComissao != "0.00" || out.TotalAbatido != "0.00" {
		t.Fatalf("vazio: %+v", out)
	}
}

// ROB-121: a lista sai na ordem do português (sem olhar acento nem caixa); antes saía por byte e «bruno» e «Édson» vinham depois de «Zeca».
func TestAcumuladorComissoesOrdenaNomeEmPortugues(t *testing.T) {
	a := newAcumuladorComissoes()
	for _, nome := range []string{"Édson", "bruno", "Zeca", "Ana"} {
		a.vendedor(uuid.New(), nome, decimal.Zero, "integral")
	}
	var out RelatorioComissoes
	a.fechar(&out)
	var nomes []string
	for _, v := range out.Vendedores {
		nomes = append(nomes, v.Nome)
	}
	if quer := []string{"Ana", "bruno", "Édson", "Zeca"}; !slices.Equal(nomes, quer) {
		t.Fatalf("ordem = %v, queria %v", nomes, quer)
	}
}

func TestAcumuladorComissoesMesmoNomeMantemAOrdemDeChegada(t *testing.T) {
	a := newAcumuladorComissoes()
	primeiro, segundo := uuid.New(), uuid.New()
	a.vendedor(primeiro, "Ana", decimal.Zero, "integral")
	a.vendedor(segundo, "Ana", decimal.Zero, "integral")
	var out RelatorioComissoes
	a.fechar(&out)
	if out.Vendedores[0].VendedorID != primeiro || out.Vendedores[1].VendedorID != segundo {
		t.Fatalf("a ordenação é estável: %v", out.Vendedores)
	}
}

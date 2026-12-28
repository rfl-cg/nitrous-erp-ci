package financeiro

import (
	"regexp"
	"testing"

	"github.com/shopspring/decimal"

	bancoapi "nitrous/api/internal/bancos/api"
	"nitrous/api/internal/integracoes/mercadopago"
)

// TEST-116: a conversão do extrato do banco (API) e do relatório do Mercado Pago no formato interno da conciliação.
// O sinal do valor vem pronto das duas fontes; a conversão não filtra por data nem recalcula a taxa.

func TestExtratoDaAPICreditoEDebitoComSinal(t *testing.T) {
	de, ate := fixaDia(2026, 3, 1), fixaDia(2026, 3, 31)
	x := extratoDaAPI(bancoapi.Extrato{Lancamentos: []bancoapi.Lancamento{
		{ID: "a1", Data: fixaDia(2026, 3, 5), Valor: dec("150.25"), Tipo: "PIX", Descricao: "Pix recebido", Documento: "E123"},
		{ID: "a2", Data: fixaDia(2026, 3, 6), Valor: dec("-80.00"), Tipo: "BOLETO_COBRANCA", Descricao: "Pagamento de boleto"},
		{ID: "a3", Data: fixaDia(2026, 3, 7), Valor: dec("-1.90"), Tipo: "TARIFA", Descricao: "Tarifa Pix"},
	}}, de, ate)
	if x.Formato != "api" || x.Moeda != "BRL" || x.Banco != "API" || !x.Inicio.Equal(de) || !x.Fim.Equal(ate) || x.Descartadas != 0 {
		t.Errorf("cabeçalho %+v", x)
	}
	if len(x.Transacoes) != 3 {
		t.Fatalf("%d transações", len(x.Transacoes))
	}
	quer := []struct {
		chave, tipo, valor, desc, doc string
		neg                           bool
	}{
		{"a1", "PIX", "150.25", "Pix recebido", "E123", false},
		{"a2", "BOLETO_COBRANCA", "-80.00", "Pagamento de boleto", "", true},
		{"a3", "TARIFA", "-1.90", "Tarifa Pix", "", true},
	}
	for i, q := range quer {
		tr := x.Transacoes[i]
		if tr.Chave != q.chave || tr.FITID != q.chave || tr.Tipo != q.tipo || tr.Valor.StringFixed(2) != q.valor || tr.Descricao != q.desc || tr.Documento != q.doc || tr.Valor.IsNegative() != q.neg {
			t.Errorf("transação %d: %+v", i, tr)
		}
	}
}

func TestExtratoDaAPIListaVazia(t *testing.T) {
	de, ate := fixaDia(2026, 3, 1), fixaDia(2026, 3, 31)
	for nome, e := range map[string]bancoapi.Extrato{"sem lançamentos": {}, "lista vazia": {Lancamentos: []bancoapi.Lancamento{}}} {
		x := extratoDaAPI(e, de, ate)
		if x == nil || len(x.Transacoes) != 0 || x.Descartadas != 0 || !x.Inicio.Equal(de) || !x.Fim.Equal(ate) {
			t.Errorf("%s: %+v", nome, x)
		}
	}
}

func TestExtratoDaAPIValorZeroEDescartado(t *testing.T) {
	x := extratoDaAPI(bancoapi.Extrato{Lancamentos: []bancoapi.Lancamento{
		{ID: "z1", Data: fixaDia(2026, 3, 5), Valor: decimal.Zero, Tipo: "PIX"},
		{ID: "z2", Data: fixaDia(2026, 3, 5), Valor: dec("0.00"), Tipo: "PIX"},
		{ID: "ok", Data: fixaDia(2026, 3, 5), Valor: dec("0.01"), Tipo: "PIX"},
	}}, fixaDia(2026, 3, 1), fixaDia(2026, 3, 31))
	if x.Descartadas != 2 || len(x.Transacoes) != 1 || x.Transacoes[0].Chave != "ok" {
		t.Errorf("descartadas %d, transações %+v", x.Descartadas, x.Transacoes)
	}
}

// Fixa o comportamento de hoje: lançamento com data fora da janela pedida não é filtrado nem muda
// Inicio/Fim do extrato (quem filtra a janela é o banco, na consulta; a conversão só traduz).
func TestExtratoDaAPINaoFiltraPorData(t *testing.T) {
	de, ate := fixaDia(2026, 3, 1), fixaDia(2026, 3, 31)
	x := extratoDaAPI(bancoapi.Extrato{Lancamentos: []bancoapi.Lancamento{
		{ID: "antes", Data: fixaDia(2026, 2, 28), Valor: dec("10.00")},
		{ID: "depois", Data: fixaDia(2026, 4, 2), Valor: dec("20.00")},
	}}, de, ate)
	if len(x.Transacoes) != 2 || !x.Transacoes[0].Data.Equal(fixaDia(2026, 2, 28)) || !x.Transacoes[1].Data.Equal(fixaDia(2026, 4, 2)) {
		t.Errorf("transações %+v", x.Transacoes)
	}
	if !x.Inicio.Equal(de) || !x.Fim.Equal(ate) {
		t.Errorf("a janela não acompanha as datas: %v a %v", x.Inicio, x.Fim)
	}
}

func TestExtratoDaAPIDataZeradaUsaOFimDaJanela(t *testing.T) {
	ate := fixaDia(2026, 3, 31)
	x := extratoDaAPI(bancoapi.Extrato{Lancamentos: []bancoapi.Lancamento{{ID: "s", Valor: dec("5.00")}}}, fixaDia(2026, 3, 1), ate)
	if len(x.Transacoes) != 1 || !x.Transacoes[0].Data.Equal(ate) {
		t.Errorf("transações %+v", x.Transacoes)
	}
}

// A chave é o ID do banco; sem ID, um hash estável da data, valor e descrição; repetida, ganha «~2», «~3».
func TestExtratoDaAPIChaveEstavelEUnica(t *testing.T) {
	de, ate := fixaDia(2026, 3, 1), fixaDia(2026, 3, 31)
	l := bancoapi.Lancamento{Data: fixaDia(2026, 3, 10), Valor: dec("10.50"), Descricao: "Pix"}
	e := bancoapi.Extrato{Lancamentos: []bancoapi.Lancamento{l, l, l, {Data: l.Data, Valor: l.Valor, Descricao: "Outro pix"}}}
	x, y := extratoDaAPI(e, de, ate), extratoDaAPI(e, de, ate)
	re := regexp.MustCompile(`^[0-9a-f]{8}$`)
	base := x.Transacoes[0].Chave
	if !re.MatchString(base) {
		t.Fatalf("a chave sem ID é um hash de 8 hexadecimais, veio %q", base)
	}
	if x.Transacoes[1].Chave != base+"~2" || x.Transacoes[2].Chave != base+"~3" {
		t.Errorf("repetidas: %q %q", x.Transacoes[1].Chave, x.Transacoes[2].Chave)
	}
	if o := x.Transacoes[3].Chave; o == base || !re.MatchString(o) {
		t.Errorf("descrição diferente, chave diferente: %q", o)
	}
	for i := range x.Transacoes { // reimportar o mesmo extrato gera as mesmas chaves (não duplica na conciliação)
		if x.Transacoes[i].Chave != y.Transacoes[i].Chave || x.Transacoes[i].FITID != x.Transacoes[i].Chave {
			t.Errorf("chave %d instável: %q %q", i, x.Transacoes[i].Chave, y.Transacoes[i].Chave)
		}
	}
	// mesmo ID repetido também ganha o sufixo
	z := extratoDaAPI(bancoapi.Extrato{Lancamentos: []bancoapi.Lancamento{{ID: "k", Valor: dec("1")}, {ID: "k", Valor: dec("1")}}}, de, ate)
	if z.Transacoes[0].Chave != "k" || z.Transacoes[1].Chave != "k~2" {
		t.Errorf("ID repetido: %q %q", z.Transacoes[0].Chave, z.Transacoes[1].Chave)
	}
}

func TestExtratoDoMPCreditoDebitoETaxa(t *testing.T) {
	a := mercadopago.ArquivoRelatorio{Nome: "liberacoes.csv", Inicio: fixaDia(2026, 3, 1), Fim: fixaDia(2026, 3, 31)}
	x := extratoDoMP([]mercadopago.LinhaRelatorio{
		// venda de 100,00 com taxa de 4,99: entra o líquido (95,01), não o bruto
		{Data: fixaDia(2026, 3, 5), OrigemID: "P1", Referencia: "pedido-9", Tipo: "release", Descricao: "Liberação", Liquido: dec("95.01"), Bruto: dec("100.00"), Taxa: dec("4.99"), Chave: "c1"},
		{Data: fixaDia(2026, 3, 8), OrigemID: "P2", Tipo: "payout", Descricao: "Saque", Liquido: dec("-50.00"), Bruto: dec("-50.00"), Chave: "c2"},
		{Data: fixaDia(2026, 3, 9), Tipo: "fee", Descricao: "  ", Liquido: dec("-2.50"), Taxa: dec("2.50"), Chave: "c3"},
		{Data: fixaDia(2026, 3, 10), Tipo: "release", Liquido: decimal.Zero, Chave: "c4"},
	}, a)
	if x.Formato != "api" || x.Moeda != "BRL" || x.Banco != "Mercado Pago" || !x.Inicio.Equal(a.Inicio) || !x.Fim.Equal(a.Fim) || len(x.Transacoes) != 4 {
		t.Fatalf("extrato %+v", x)
	}
	quer := []struct{ chave, tipo, valor, desc, doc string }{
		{"c1", "CREDIT", "95.01", "Mercado Pago Liberação ref pedido-9", "P1"},
		{"c2", "DEBIT", "-50.00", "Mercado Pago Saque", "P2"},
		{"c3", "DEBIT", "-2.50", "Mercado Pago fee", ""}, // descrição em branco cai no tipo
		{"c4", "CREDIT", "0.00", "Mercado Pago release", ""},
	}
	for i, q := range quer {
		tr := x.Transacoes[i]
		if tr.Chave != q.chave || tr.FITID != q.chave || tr.Tipo != q.tipo || tr.Valor.StringFixed(2) != q.valor || tr.Descricao != q.desc || tr.Documento != q.doc {
			t.Errorf("transação %d: %+v", i, tr)
		}
	}
}

func TestExtratoDoMPListaVazia(t *testing.T) {
	a := mercadopago.ArquivoRelatorio{Inicio: fixaDia(2026, 3, 1), Fim: fixaDia(2026, 3, 31)}
	for nome, l := range map[string][]mercadopago.LinhaRelatorio{"nil": nil, "vazia": {}} {
		x := extratoDoMP(l, a)
		if len(x.Transacoes) != 0 || !x.Inicio.Equal(a.Inicio) || !x.Fim.Equal(a.Fim) {
			t.Errorf("%s: %+v", nome, x)
		}
	}
}

// Diferente do extrato da API, o do MP estica a janela do arquivo até a primeira e a última data das linhas.
func TestExtratoDoMPJanelaAcompanhaAsLinhas(t *testing.T) {
	a := mercadopago.ArquivoRelatorio{Inicio: fixaDia(2026, 3, 10), Fim: fixaDia(2026, 3, 20)}
	x := extratoDoMP([]mercadopago.LinhaRelatorio{
		{Data: fixaDia(2026, 3, 5), Liquido: dec("1.00"), Chave: "antes"},
		{Data: fixaDia(2026, 3, 15), Liquido: dec("2.00"), Chave: "dentro"},
		{Data: fixaDia(2026, 3, 25), Liquido: dec("3.00"), Chave: "depois"},
	}, a)
	if len(x.Transacoes) != 3 || !x.Inicio.Equal(fixaDia(2026, 3, 5)) || !x.Fim.Equal(fixaDia(2026, 3, 25)) {
		t.Errorf("janela %v a %v, %d transações", x.Inicio, x.Fim, len(x.Transacoes))
	}
	// arquivo sem datas na janela: a das linhas passa a valer
	x = extratoDoMP([]mercadopago.LinhaRelatorio{
		{Data: fixaDia(2026, 3, 12), Liquido: dec("1.00"), Chave: "a"},
		{Data: fixaDia(2026, 3, 8), Liquido: dec("1.00"), Chave: "b"},
	}, mercadopago.ArquivoRelatorio{})
	if !x.Inicio.Equal(fixaDia(2026, 3, 8)) || !x.Fim.Equal(fixaDia(2026, 3, 12)) {
		t.Errorf("sem janela no arquivo: %v a %v", x.Inicio, x.Fim)
	}
}

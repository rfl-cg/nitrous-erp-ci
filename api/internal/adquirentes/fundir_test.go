package adquirentes

import (
	"reflect"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// TEST-100: Fundir junta o registro de captura com o de liquidação da mesma venda. A captura fica com os dados da venda, seja qual for
// a ordem dos argumentos; a outra metade só preenche o que faltar e traz a parcela liquidada. Nada é somado.

func dd(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func dia(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }

// captura e liquidacao devolvem cópias novas (Fundir escreve nas parcelas de «a»).
func captura() Transacao {
	return Transacao{Chave: "N1", Capturada: true, Metodo: Credito, Bandeira: "Visa", Autorizacao: "A1", NumParcelas: 2, Bruto: dd("100"),
		Parcelas: []Parcela{
			{Numero: 1, Bruto: dd("50"), Liquido: dd("48"), Previsao: dia(20)},
			{Numero: 2, Bruto: dd("50"), Liquido: dd("48"), Previsao: dia(21)}}}
}

func liquidacao() Transacao {
	return Transacao{Chave: "N1", RefExterna: "PED-9", Bruto: dd("999"), NumParcelas: 7,
		Parcelas: []Parcela{{Numero: 1, Bruto: dd("50"), Liquido: dd("47"), TaxaMDR: dd("2"), TaxaAntecipacao: dd("1"), PagoEm: dia(18), Previsao: dia(1), Antecipada: true}},
		Eventos:  []Evento{{Tipo: EvCancelamento, Chave: "e1", Valor: dd("10")}}}
}

func TestFundirCapturaFicaComOsDadosDaVendaNasDuasOrdens(t *testing.T) {
	a, b := Fundir(captura(), liquidacao()), Fundir(liquidacao(), captura())
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("a ordem mudou o resultado:\n%+v\n%+v", a, b)
	}
	if !a.Capturada || a.Autorizacao != "A1" || a.NumParcelas != 2 || !a.Bruto.Equal(dd("100")) || a.Bandeira != "Visa" || a.Metodo != Credito {
		t.Fatalf("a venda perdeu dados da captura: %+v", a)
	}
	if a.RefExterna != "PED-9" {
		t.Fatalf("a referência que faltava na captura deveria vir da outra metade: %q", a.RefExterna)
	}
	p := a.Parcelas[0]
	if len(a.Parcelas) != 2 || !p.Taxa().Equal(dd("3")) || !p.PagoEm.Equal(dia(18)) || !p.Antecipada || !p.Liquido.Equal(dd("47")) {
		t.Fatalf("parcela liquidada não entrou: %+v", a.Parcelas)
	}
	if !p.Previsao.Equal(dia(20)) { // a previsão da captura vale; a data real é o PagoEm
		t.Fatalf("a previsão da captura deveria ficar: %v", p.Previsao)
	}
	if !a.Parcelas[1].PagoEm.IsZero() || len(a.Eventos) != 1 {
		t.Fatalf("a parcela 2 não deveria mudar e o evento entra uma vez: %+v", a)
	}
}

func TestFundirNaoSomaValoresNemTaxas(t *testing.T) {
	// Duas metades capturadas ou duas liquidações da mesma parcela: o valor da parcela é o do registro que fica, não a soma.
	a := Transacao{Chave: "N", Capturada: true, Bruto: dd("10"), Parcelas: []Parcela{{Numero: 1, Bruto: dd("10"), TaxaMDR: dd("1")}}}
	b := Transacao{Chave: "N", Capturada: true, Bruto: dd("10"), Parcelas: []Parcela{{Numero: 1, Bruto: dd("10"), TaxaMDR: dd("1")}}}
	r := Fundir(a, b)
	if !r.Bruto.Equal(dd("10")) || len(r.Parcelas) != 1 || !r.Parcelas[0].Bruto.Equal(dd("10")) || !r.Parcelas[0].Taxa().Equal(dd("1")) {
		t.Fatalf("somou: %+v", r)
	}
}

func TestFundirMetadeVaziaNaoZeraNada(t *testing.T) {
	for nome, par := range map[string][2]Transacao{
		"liquidação vazia depois": {captura(), {}},
		"liquidação vazia antes":  {{}, captura()},
	} {
		r := Fundir(par[0], par[1])
		if !r.Capturada || r.Metodo != Credito || r.Bandeira != "Visa" || r.NumParcelas != 2 || len(r.Parcelas) != 2 || !r.Parcelas[0].Liquido.Equal(dd("48")) {
			t.Errorf("%s: perdeu dado: %+v", nome, r)
		}
	}
}

func TestFundirSoPreencheOQueFalta(t *testing.T) {
	a := Transacao{Chave: "N", Capturada: true, RefExterna: "R-A", Metodo: Debito, Bandeira: "Elo"}
	b := Transacao{Chave: "N", RefExterna: "R-B", Metodo: Credito, Bandeira: "Visa"}
	r := Fundir(a, b)
	if r.RefExterna != "R-A" || r.Metodo != Debito || r.Bandeira != "Elo" {
		t.Fatalf("sobrescreveu o que a captura já tinha: %+v", r)
	}
	r = Fundir(Transacao{Chave: "N", Capturada: true}, b)
	if r.RefExterna != "R-B" || r.Metodo != Credito || r.Bandeira != "Visa" {
		t.Fatalf("não preencheu o que faltava: %+v", r)
	}
}

func TestFundirParcelaSemPagamentoNaoSubstitui(t *testing.T) {
	// A parcela da outra metade só entra no lugar da que já existe quando traz o pagamento; sem PagoEm, a existente fica.
	a := Transacao{Chave: "N", Capturada: true, Parcelas: []Parcela{{Numero: 1, Liquido: dd("48")}}}
	b := Transacao{Chave: "N", Parcelas: []Parcela{{Numero: 1, Liquido: dd("1")}, {Numero: 2, Liquido: dd("2")}}}
	r := Fundir(a, b)
	if len(r.Parcelas) != 2 || !r.Parcelas[0].Liquido.Equal(dd("48")) || r.Parcelas[1].Numero != 2 {
		t.Fatalf("%+v", r.Parcelas)
	}
}

func TestFundirSemCapturaMantemAOrdem(t *testing.T) {
	a := Transacao{Chave: "N", Bandeira: "A", Eventos: []Evento{{Chave: "1"}}}
	b := Transacao{Chave: "N", Bandeira: "B", Eventos: []Evento{{Chave: "2"}}}
	r := Fundir(a, b)
	if r.Bandeira != "A" || len(r.Eventos) != 2 || r.Eventos[0].Chave != "1" || r.Eventos[1].Chave != "2" {
		t.Fatalf("sem captura nenhuma, «a» fica e os eventos seguem a ordem: %+v", r)
	}
}

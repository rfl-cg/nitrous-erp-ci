package notasservico

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal/nfse"
)

// V27-04: o corte é a competência. Até 31/12/2026 os totais são os de sempre; de 2027 em diante PIS e Cofins saem da conta e do líquido,
// e a CSLL, o IR e o INSS continuam.
func TestVirada57NFSeSemPISCOFINS(t *testing.T) {
	d := decimal.RequireFromString
	entrada := func() entradaCalculo {
		e := entradaCalculo{servicos: d("1000"), aliquotaISS: d("5"), descontar: true}
		e.impostos.ir.aliquota, e.impostos.csll.aliquota, e.impostos.inss.aliquota = d("1.5"), d("1"), d("11")
		e.impostos.pis.aliquota = d("0.65")
		e.impostos.cofins = valorImposto{valor: d("30"), valorInformado: true}
		return e
	}
	brt := time.FixedZone("BRT", -3*3600)

	e := entrada()
	if tirarPISCOFINSServico(&e, time.Date(2026, 12, 31, 0, 0, 0, 0, brt)) {
		t.Fatal("2026 não muda")
	}
	tot, imp := calcular(e)
	if tot.PIS != "6.50" || tot.COFINS != "30.00" || tot.Retido != "171.50" || tot.Liquido != "828.50" || imp.PIS.Aliquota != "0.65" || imp.COFINS.Valor != "30.00" {
		t.Fatalf("2026: %+v %+v", tot, imp)
	}

	e = entrada()
	if !tirarPISCOFINSServico(&e, time.Date(2027, 1, 1, 0, 0, 0, 0, brt)) {
		t.Fatal("havia o que apagar")
	}
	tot, imp = calcular(e)
	if tot.PIS != "0.00" || tot.COFINS != "0.00" || tot.CSLL != "10.00" || tot.IR != "15.00" || tot.Retido != "135.00" || tot.Liquido != "865.00" ||
		imp.PIS != (ImpostoServico{}) || imp.COFINS != (ImpostoServico{}) {
		t.Fatalf("2027: %+v %+v", tot, imp)
	}
	// Sem PIS nem Cofins informados não há o que avisar.
	if tirarPISCOFINSServico(&e, time.Date(2027, 3, 1, 0, 0, 0, 0, brt)) {
		t.Fatal("nada a apagar")
	}
}

// Nota recebida: a de competência de 2027 com PIS/Cofins marcados como retidos não desconta nada deles e pede confirmação; a CSLL segue.
func TestVirada57NFSeRecebidaSemPISCOFINS(t *testing.T) {
	l := &nfse.Lida{VServ: "1000.00", TpRetISSQN: 1, VPis: "6.50", VCofins: "30.00", VRetCSLL: "10.00", TpRetPisCofins: 3, Competencia: "2026-12-31"}
	if q := quadroRetencoes(l); q.pagar.StringFixed(2) != "953.50" || len(q.confirmacoes) != 0 {
		t.Fatalf("2026: %s %v", q.pagar, q.confirmacoes)
	}
	l.Competencia = "2027-01-01"
	q := quadroRetencoes(l)
	if q.pagar.StringFixed(2) != "990.00" || q.retido.StringFixed(2) != "10.00" || !temTexto(q.confirmacoes, "deixaram de existir") {
		t.Fatalf("2027: %s %s %v", q.pagar, q.retido, q.confirmacoes)
	}
}

// A retenção na fonte segue a data do pagamento: a nota de 2026 com PIS e Cofins retidos avisa de 2027 em diante; nenhum valor muda.
func TestVirada57RetencaoPagaDepois(t *testing.T) {
	brt := time.FixedZone("BRT", -3*3600)
	antes, depois := time.Date(2026, 12, 31, 23, 0, 0, 0, brt), time.Date(2027, 1, 1, 0, 30, 0, 0, brt)
	for _, c := range []struct {
		competencia string
		retida      bool
		hoje        time.Time
		quer        bool
	}{
		{"2026-12-31", true, depois, true},
		{"2026-12-31", true, antes, false},
		{"2026-12-31", false, depois, false},
		{"2027-01-01", true, depois, false},
		{"", true, depois, false},
	} {
		if got := retencaoPagaDepoisDaVirada(c.competencia, c.retida, c.hoje); got != c.quer {
			t.Fatalf("%+v: %v", c, got)
		}
	}
	nota := func(status string, descontar bool) []string {
		n := NotaServico{Status: status, Competencia: "2026-11-01", DescontarImpostos: descontar, Totais: TotaisServico{PIS: "6.50", COFINS: "30.00"}}
		avisarRetencaoPagamento(&n, depois)
		return n.Informativos
	}
	if len(nota(Aberta, true)) != 1 || len(nota(Aberta, false)) != 0 || len(nota(Cancelada, true)) != 0 {
		t.Fatal("aviso só na nota não cancelada que desconta PIS e Cofins")
	}
}

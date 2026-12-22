package condicoes

import (
	"testing"
	"time"
)

func TestAjusteVencimentoDiaUtil(t *testing.T) {
	casos := []struct {
		nome, ajuste, uf, emissao string
		parcela                   ParcelaCond
		venc, original            string
	}{
		{"manter não muda o sábado", AjusteManter, "", "2026-11-21", emissao(0, "100"), "2026-11-21", ""},
		{"vazio é manter", "", "", "2026-11-21", emissao(0, "100"), "2026-11-21", ""},
		{"sábado vira segunda", AjusteProximoDiaUtil, "", "2026-11-21", emissao(0, "100"), "2026-11-23", "2026-11-21"},
		{"sábado volta à quinta, pulando o feriado de 20/11", AjusteDiaUtilAnterior, "", "2026-11-11", emissao(10, "100"), "2026-11-19", "2026-11-21"},
		{"anterior nunca antes da emissão: sábado de prazo 0 vai para segunda", AjusteDiaUtilAnterior, "", "2026-11-21", emissao(0, "100"), "2026-11-23", "2026-11-21"},
		{"anterior nunca antes da emissão: 1º de janeiro de prazo 0 vai para segunda", AjusteDiaUtilAnterior, "", "2027-01-01", emissao(0, "100"), "2027-01-04", "2027-01-01"},
		{"anterior pode voltar ao mês anterior se não passar da emissão", AjusteDiaUtilAnterior, "", "2026-12-20", emissao(12, "100"), "2026-12-31", "2027-01-01"},
		{"dia útil fica", AjusteProximoDiaUtil, "", "2026-11-18", emissao(0, "100"), "2026-11-18", ""},
		{"2 de julho na Bahia", AjusteProximoDiaUtil, "BA", "2026-07-02", emissao(0, "100"), "2026-07-03", "2026-07-02"},
		{"2 de julho em SP é dia útil", AjusteProximoDiaUtil, "SP", "2026-07-02", emissao(0, "100"), "2026-07-02", ""},
		{"Sexta-feira da Paixão", AjusteProximoDiaUtil, "", "2026-04-03", emissao(0, "100"), "2026-04-06", "2026-04-03"},
		{"fim do mês no domingo não passa para junho", AjusteDiaUtilAnterior, "", "2026-05-10", ParcelaCond{Base: BaseFimMes, Percentual: d("100")}, "2026-05-29", "2026-05-31"},
	}
	for _, c := range casos {
		gs, err := Gerar(Cond{Ajuste: c.ajuste, UF: c.uf, Parcelas: []ParcelaCond{c.parcela}}, d("100"), data(c.emissao))
		if err != nil {
			t.Fatalf("%s: %v", c.nome, err)
		}
		g := gs[0]
		if g.Vencimento != data(c.venc) {
			t.Errorf("%s: vencimento %s, esperado %s", c.nome, g.Vencimento.Format(time.DateOnly), c.venc)
		}
		if (c.original == "") != g.Original.IsZero() || (c.original != "" && g.Original != data(c.original)) {
			t.Errorf("%s: original %v, esperado %q", c.nome, g.Original, c.original)
		}
	}
}

func TestAjusteVencimentoDescontoContaDaDataAjustada(t *testing.T) {
	c := Cond{Ajuste: AjusteProximoDiaUtil, DescontoPct: d("5"), DescontoDias: 3, DescontoParcelas: DescTodas, Parcelas: []ParcelaCond{emissao(10, "100")}}
	gs, err := Gerar(c, d("100"), data("2026-11-11")) // vence sábado 21/11 -> segunda 23/11; desconto até 20/11
	if err != nil {
		t.Fatal(err)
	}
	if gs[0].Vencimento != data("2026-11-23") || gs[0].DescontoAte != data("2026-11-20") {
		t.Fatalf("vencimento %v, desconto até %v", gs[0].Vencimento, gs[0].DescontoAte)
	}
}

package fiscal

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var brtTeste = time.FixedZone("BRT", -3*3600)

// notaSimples2027 é a notaValida emitida em 01/01/2027 por uma loja CRT 1 sem regime regular, com gTribSN nos dois itens.
func notaSimples2027() Nota {
	n := notaValida()
	n.Emissao = time.Date(2027, 1, 1, 0, 0, 0, 0, brtTeste)
	n.Emitente.CRT = 1
	for i := range n.Itens {
		n.Itens[i].AtividadeSN = "01"
		n.Itens[i].IBSCBS = &IBSCBS{CST: "000", Classificacao: "000001", TribSN: &TribSN{PIBSSN: "0.50", VIBSSN: "0.50", PCBSSN: "1.20", VCBSSN: "1.20"}}
	}
	n.Totais.IBSCBS = &IBSCBSTotais{Base: "0.00", SemGIBSCBS: true, TribSN: &TribSNTotais{VIBSSN: "1.00", VCBSSN: "2.40"}}
	return n
}

func divergencias(t *testing.T, n Nota) []string {
	t.Helper()
	err := ValidarNota(n)
	if err == nil {
		return nil
	}
	var ev *ErroValidacao
	if !errors.As(err, &ev) {
		t.Fatalf("erro inesperado: %v", err)
	}
	return ev.Divergencias
}

func TestTribSNNotaBoaPassa(t *testing.T) {
	if d := divergencias(t, notaSimples2027()); d != nil {
		t.Fatalf("nota com gTribSN coerente reprovada: %v", d)
	}
	// Opção pendente sem regime regular, CRT 2 (regime 3): só gCBSSN; o total do IBS do Simples é zero.
	n := notaSimples2027()
	n.Emitente.CRT, n.Emitente.RegimeIBSCBS = 3, RegimeIBSCBSPendenteCRT2
	for i := range n.Itens {
		n.Itens[i].IBSCBS.TribSN.PIBSSN, n.Itens[i].IBSCBS.TribSN.VIBSSN = "", ""
	}
	n.Totais.IBSCBS.TribSN.VIBSSN = "0.00"
	if d := divergencias(t, n); d != nil {
		t.Fatalf("regime 3 com só gCBSSN reprovado: %v", d)
	}
}

// RVs W59h-10 (1275), W59h-20 (1276), W59i-10 (1277) e W59j-10 (1284) da NT 2026.005, mais a tabela do §2.3.
func TestTribSNRegrasDeValidacao(t *testing.T) {
	casos := []struct {
		nome, esperado string
		ajus           func(n *Nota)
	}{
		{"1275 sem total", "Rejeição 1275", func(n *Nota) { n.Totais.IBSCBS = nil }},
		{"1275 total sem gTribSN", "Rejeição 1275", func(n *Nota) { n.Totais.IBSCBS.TribSN = nil }},
		{"1276 total sem itens", "Rejeição 1276", func(n *Nota) {
			for i := range n.Itens {
				n.Itens[i].IBSCBS = nil
			}
		}},
		{"1277 soma do IBS", "Rejeição 1277", func(n *Nota) { n.Totais.IBSCBS.TribSN.VIBSSN = "1.01" }},
		{"1284 soma da CBS", "Rejeição 1284", func(n *Nota) { n.Totais.IBSCBS.TribSN.VCBSSN = "2.39" }},
		{"antes de 2027", "a partir de 01/01/2027", func(n *Nota) { n.Emissao = time.Date(2026, 12, 31, 23, 59, 59, 0, brtTeste) }},
		{"regime regular", "só se informa no Simples sem regime regular", func(n *Nota) { n.Emitente.RegimeIBSCBS = RegimeIBSCBSSimplesRegular }},
		{"regime normal comum", "só se informa no Simples sem regime regular", func(n *Nota) {
			n.Emitente.CRT = 3
			for i := range n.Itens {
				n.Itens[i].AtividadeSN = ""
			}
		}},
		{"CRT 1 sem gIBSSN", "falta o grupo gIBSSN", func(n *Nota) { n.Itens[0].IBSCBS.TribSN.PIBSSN, n.Itens[0].IBSCBS.TribSN.VIBSSN = "", "" }},
		{"CRT 2 com gIBSSN", "leva só o gCBSSN", func(n *Nota) { n.Emitente.CRT = 2 }},
		{"CRT 1 com gIBSCBS", "não leva o gIBSCBS", func(n *Nota) {
			n.Itens[0].IBSCBS.Grupo = &IBSCBSGrupo{Base: "0.00", ValorIBS: "0.00", IBSUF: IBSCBSTributo{Aliquota: "0", Valor: "0.00"}, IBSMun: IBSCBSTributo{Aliquota: "0", Valor: "0.00"}, CBS: IBSCBSTributo{Aliquota: "0", Valor: "0.00"}}
		}},
		{"MEI", "o MEI (CRT 4) não informa", func(n *Nota) {
			n.Emitente.CRT = 4
			for i := range n.Itens {
				n.Itens[i].AtividadeSN = ""
			}
		}},
		{"vIBSSN negativo", "não pode ser negativo", func(n *Nota) {
			n.Itens[0].IBSCBS.TribSN.VIBSSN = "-0.50"
			n.Totais.IBSCBS.TribSN.VIBSSN = "0.00"
		}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			n := notaSimples2027()
			c.ajus(&n)
			d := divergencias(t, n)
			if !strings.Contains(strings.Join(d, " | "), c.esperado) {
				t.Fatalf("esperava %q em %v", c.esperado, d)
			}
		})
	}
}

func TestTribSNVigenciaNaVirada(t *testing.T) {
	for _, c := range []struct {
		quando time.Time
		vigora bool
	}{
		{time.Date(2026, 12, 31, 23, 59, 59, 0, brtTeste), false},
		{time.Date(2027, 1, 1, 0, 0, 0, 0, brtTeste), true},
		{time.Date(2027, 1, 1, 2, 59, 59, 0, time.UTC), false}, // 23h59 de 31/12 em Brasília
	} {
		if got := IBSCBSSimplesVigente(c.quando); got != c.vigora {
			t.Errorf("%s: vigora=%v, esperado %v", c.quando, got, c.vigora)
		}
	}
}

func TestSugereAtividadeSN90(t *testing.T) {
	for _, c := range []struct {
		finalidade, tipo int
		cfop             string
		sugere           bool
	}{
		{1, 1, "5102", false}, {1, 1, "6102", false}, {1, 1, "5405", false}, {1, 1, "5922", false}, {1, 1, "5949", false}, {1, 1, "5929", false},
		{4, 1, "5202", true}, {4, 0, "1202", true}, {1, 0, "1102", true},
		{1, 1, "5152", true}, {1, 1, "6152", true}, {1, 1, "5409", false}, {1, 1, "5411", true}, {1, 1, "5552", true}, {1, 1, "5551", true}, {1, 1, "6551", true},
		{1, 1, "5910", true}, {1, 1, "6910", true}, {1, 1, "5915", true}, {1, 1, "5916", true}, {1, 1, "5905", true}, {1, 1, "5934", true},
		{1, 1, "", false}, {1, 1, "51x2", false},
	} {
		if got := SugereAtividadeSN90(c.finalidade, c.tipo, c.cfop); got != c.sugere {
			t.Errorf("SugereAtividadeSN90(%d, %d, %q) = %v, esperado %v", c.finalidade, c.tipo, c.cfop, got, c.sugere)
		}
	}
}

func TestTribSNPermitido(t *testing.T) {
	for _, c := range []struct {
		crt, regime  int
		pode, comIBS bool
	}{
		{1, 0, true, true}, {2, 0, true, false}, {3, 2, true, true}, {3, 3, true, false},
		{1, 1, false, false}, {2, 1, false, false}, {3, 0, false, false}, {3, 4, false, false}, {4, 0, false, false},
	} {
		if p, i := TribSNPermitido(c.crt, c.regime); p != c.pode || i != c.comIBS {
			t.Errorf("TribSNPermitido(%d, %d) = %v, %v", c.crt, c.regime, p, i)
		}
	}
}

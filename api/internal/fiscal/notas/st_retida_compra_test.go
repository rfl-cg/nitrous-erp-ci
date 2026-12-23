package notas

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestRetencaoDoGrupoXML(t *testing.T) {
	// CST 10 (fornecedor substituto): vBCST/pICMSST/vICMSST viram a retenção; o ICMS próprio é o substituto.
	b, a, v, s, ok := retencaoDoGrupoXML(map[string]string{"CST": "10", "vICMS": "3.60", "vBCST": "30.00", "pICMSST": "18.0000", "vICMSST": "1.80"})
	if !ok || !b.Equal(dd("30")) || !a.Equal(dd("18")) || !v.Equal(dd("1.80")) || !s.Equal(dd("3.60")) {
		t.Fatalf("CST 10: %v %v %v %v %v", b, a, v, s, ok)
	}
	// CST 60: os campos de retenção já são os do XML.
	b, a, v, s, ok = retencaoDoGrupoXML(map[string]string{"CST": "60", "vBCSTRet": "50.00", "pST": "17.0000", "vICMSSubstituto": "2.00", "vICMSSTRet": "6.50"})
	if !ok || !b.Equal(dd("50")) || !a.Equal(dd("17")) || !v.Equal(dd("6.5")) || !s.Equal(dd("2")) {
		t.Fatalf("CST 60: %v %v %v %v %v", b, a, v, s, ok)
	}
	// CSOSN 500 também; CST 00, CSOSN 102 e CST 60 sem os campos não geram retenção.
	if _, _, _, _, ok = retencaoDoGrupoXML(map[string]string{"CSOSN": "500", "vBCSTRet": "10.00", "pST": "18", "vICMSSTRet": "1.80"}); !ok {
		t.Fatal("CSOSN 500")
	}
	for _, g := range []map[string]string{{"CST": "00", "vBC": "10", "vICMS": "1.8"}, {"CSOSN": "102"}, {"CST": "60"}, {"CST": "10", "vICMSST": "0.00"}} {
		if _, _, _, _, ok = retencaoDoGrupoXML(g); ok {
			t.Fatalf("não deveria gerar retenção: %v", g)
		}
	}
}

func TestMediaPonderadaDaRetencao(t *testing.T) {
	m := mediaRetencao([]retencaoUnitaria{
		{base: dd("10"), valor: dd("1"), substituto: dd("2"), aliquota: dd("18"), quantidade: dd("1")},
		{base: dd("20"), valor: dd("3"), substituto: dd("4"), aliquota: dd("18"), quantidade: dd("3")},
	})
	if m == nil || !m.base.Equal(dd("17.5")) || !m.valor.Equal(dd("2.5")) || !m.substituto.Equal(dd("3.5")) || !m.aliquota.Equal(dd("18")) {
		t.Fatalf("média ponderada: %+v", m)
	}
	r := m.paraRetencao(decimal.NewFromInt(2))
	if r.Base != "35.00" || r.Valor != "5.00" || r.Substituto != "7.00" || r.Aliquota != "18.0000" {
		t.Fatalf("escala pela quantidade vendida: %+v", r)
	}
	if mediaRetencao(nil) != nil {
		t.Fatal("sem linhas não há média")
	}
}

func TestSituacaoRevendaSTRetida(t *testing.T) {
	for _, c := range []struct {
		crt       int
		sit, nova string
		troca     bool
	}{{3, "00", "60", true}, {3, "20", "60", true}, {3, "10", "60", false}, {3, "40", "60", false}, {3, "60", "60", false}, {1, "102", "500", true}, {1, "101", "500", true}, {1, "500", "500", false}, {1, "400", "500", false}} {
		nova, troca := situacaoRevendaSTRetida(c.crt, c.sit)
		if nova != c.nova || troca != c.troca {
			t.Fatalf("CRT %d %s: %s %v, esperado %s %v", c.crt, c.sit, nova, troca, c.nova, c.troca)
		}
	}
}

// Com a retenção do XML, o CST 60 do item sai com os quatro campos (rejeição 938 se faltassem).
func TestCST60AutomaticoCalculaComOsValoresDaCompra(t *testing.T) {
	rg := regra("60", "49")
	e := entrada(3, rg)
	e.Quantidade, e.ValorUnit, e.Desconto = dd("2"), dd("50"), dd("0")
	e.RetencaoST = (&retencaoUnitaria{base: dd("15"), valor: dd("0.9"), substituto: dd("1.8"), aliquota: dd("18"), quantidade: dd("2")}).paraRetencao(dd("2"))
	r := CalcularItem(e)
	if len(r.BloqueiosEmissao) > 0 || r.ICMS.Situacao != "60" || r.ICMS.BaseSTRetida != "30.00" || r.ICMS.ValorSTRetido != "1.80" || r.ICMS.ValorSubstituto != "3.60" || r.ICMS.AliquotaST != "18.0000" || r.ICMS.Valor != "0.00" {
		t.Fatalf("%+v", r.ICMS)
	}
}

func TestCFOPSTSubstituido(t *testing.T) {
	for de, para := range map[string]string{"5102": "5405", "6102": "6404", "5101": "5101", "6108": "6108", "5405": "5405", "5403": "5403"} {
		if got := cfopSTSubstituido(de); got != para {
			t.Fatalf("%s: %s, esperado %s", de, got, para)
		}
	}
}

func TestCFOPRevendaSubstituivel(t *testing.T) {
	for cfop, want := range map[string]bool{"5102": true, "6102": true, "5101": false, "5152": false, "5910": false, "5949": false, "5202": false, "6108": false} {
		if cfopRevendaSubstituivel(cfop) != want {
			t.Fatalf("%s: %v", cfop, !want)
		}
	}
}

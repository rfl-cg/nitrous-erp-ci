package notas

import (
	"testing"
)

func TestSTSimplesDeduzOperacaoPropria(t *testing.T) {
	for _, sit := range []string{"201", "202", "203"} {
		t.Run(sit, func(t *testing.T) {
			rg := regra(sit, "49")
			rg.ICMS.Aliquota, rg.ICMS.AliquotaST, rg.ICMS.MVA, rg.ICMS.AliquotaCredito = "12", "18", "40", "2"
			r := CalcularItem(entrada(1, rg))
			// 90 * 1,4 * 18% - 90 * 12% = 11,88; dedução não é destaque nem crédito SN.
			if r.ICMS.ValorST != "11.88" || r.ICMS.Valor != "0.00" || r.ICMS.Base != "0.00" {
				t.Fatalf("ST %s: %+v", sit, r.ICMS)
			}
		})
	}
}

func TestCRT2UsaCST(t *testing.T) {
	rg := regra("00", "49")
	rg.ICMS.Aliquota = "18"
	r := CalcularItem(entrada(2, rg))
	if r.ICMS.Valor != "16.20" || len(r.Avisos) != 0 {
		t.Fatalf("CRT 2 usa CST para ICMS: %+v", r)
	}
	if r = CalcularItem(entrada(2, regra("102", "49"))); len(r.Avisos) == 0 {
		t.Fatal("CRT 2 não pode usar CSOSN")
	}
}

func TestSTRetidaPreservaAliquota(t *testing.T) {
	for _, sit := range []string{"60", "500"} {
		rg := regra(sit, "49")
		rg.ICMS.AliquotaST = "18"
		crt := 3
		if sit == "500" {
			crt = 1
		}
		e := entrada(crt, rg)
		e.RetencaoST = &RetencaoST{Base: "90", Aliquota: "18", Valor: "16.20", Substituto: "0"}
		r := CalcularItem(e)
		if r.ICMS.AliquotaST != "18.0000" || r.ICMS.BaseSTRetida != "90.00" || r.ICMS.ValorSTRetido != "16.20" {
			t.Fatalf("ST retida %s: %+v", sit, r.ICMS)
		}
	}
}

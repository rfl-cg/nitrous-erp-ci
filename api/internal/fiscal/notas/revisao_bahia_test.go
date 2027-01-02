package notas

import (
	"encoding/json"
	"testing"
)

func TestRevisaoDIFALIsentaNasDuasUFs(t *testing.T) {
	rg := regra("40", "49")
	// Enquadramento explícito: o benefício foi confirmado nas duas UFs.
	if err := json.Unmarshal([]byte(`{"beneficio_difal":{"fundamento_legal":"Convênio aplicável confirmado pelo contador","isento_origem":true,"isento_destino":true}}`), &rg.ICMS); err != nil {
		t.Fatal(err)
	}
	for _, partilha := range []bool{false, true} {
		rg.ICMS.PartilhaInterestadual = partilha
		e := entrada(3, rg) // operação de R$ 90,00
		e.Interestadual, e.ConsumidorFinal, e.NaoContribuinte = true, true, true
		r := CalcularItem(e)
		if len(r.BloqueiosEmissao) != 0 || r.ICMS.Valor != "0.00" || (r.DIFAL != nil && r.DIFAL.ValorDestino != "0.00") {
			t.Fatalf("isenção em ambas as UFs: operação 90, ICMS 0, DIFAL 0: %+v", r)
		}
	}
}

func TestRevisaoSTRetidaVazia(t *testing.T) {
	for _, cst := range []string{"60", "500"} {
		crt := 3
		if cst == "500" {
			crt = 1
		}
		e := entrada(crt, regra(cst, "49"))
		e.RetencaoST = &RetencaoST{}
		if r := CalcularItem(e); len(r.BloqueiosEmissao) != 0 || r.ICMS.BaseSTRetida != "" || r.ICMS.ValorSTRetido != "" || r.ICMS.ValorSubstituto != "" || r.ICMS.AliquotaST != "" {
			t.Fatalf("%s: quatro textos vazios = ST retida não informada (grupo omitido, nunca zero): %+v", cst, r)
		}
		e.RetencaoST = &RetencaoST{Base: "90", Aliquota: "18"}
		if r := CalcularItem(e); len(r.BloqueiosEmissao) == 0 {
			t.Fatalf("%s: informação parcial da ST retida precisa bloquear: %+v", cst, r.ICMS)
		}
		e.RetencaoST = &RetencaoST{Base: "0", Aliquota: "0", Valor: "0", Substituto: "0"}
		if r := CalcularItem(e); len(r.BloqueiosEmissao) > 0 || r.ICMS.BaseSTRetida != "0.00" || r.ICMS.ValorSTRetido != "0.00" {
			t.Fatalf("%s: zero explícito deve ser preservado: %+v", cst, r)
		}
	}
}

func TestRevisaoDIFALBeneficiosEReducao(t *testing.T) {
	rg := regra("20", "49")
	rg.ICMS.Aliquota, rg.ICMS.Reducao = "12", "50"
	rg.ICMS.PartilhaInterestadual, rg.ICMS.AliquotaDestino, rg.ICMS.AliquotaFCP = true, "20.5", "2"
	rg.ICMS.BeneficioDIFAL = &BeneficioDIFAL{FundamentoLegal: "Benefício confirmado nas UFs", ReducaoDestino: "50", ReducaoFCP: "50"}
	e := entrada(3, rg)
	e.Interestadual, e.ConsumidorFinal, e.NaoContribuinte = true, true, true
	r := CalcularItem(e)
	// Operação 90; origem: base 45, ICMS 5,40; destino: base 45,
	// ICMS interno 9,23 - dedução teórica 90 * 12% = 10,80: DIFAL zero.
	// O benefício da origem não reduz a dedução. FCP 45 * 2% = 0,90.
	if len(r.BloqueiosEmissao) > 0 || r.ICMS.Base != "45.00" || r.ICMS.Valor != "5.40" || r.DIFAL == nil || r.DIFAL.Base != "45.00" || r.DIFAL.ValorDestino != "0.00" || r.DIFAL.BaseFCP != "45.00" || r.DIFAL.ValorFCP != "0.90" {
		t.Fatalf("redução nas duas UFs: %+v", r)
	}
	e.Regra.ICMS.BeneficioDIFAL.FundamentoLegal = ""
	if r = CalcularItem(e); len(r.BloqueiosEmissao) == 0 {
		t.Fatal("benefício sem fundamento legal não pode dispensar DIFAL")
	}
}

func TestRevisaoCSOSN900ComFCPProprioBloqueia(t *testing.T) {
	rg := regra("900", "49")
	rg.ICMS.Aliquota = "12"
	e := entrada(1, rg)
	if r := CalcularItem(e); len(r.BloqueiosEmissao) != 0 {
		t.Fatalf("CSOSN 900 sem FCP é válido: %+v", r.BloqueiosEmissao)
	}
	rg.ICMS.AliquotaFCP = "2"
	if r := CalcularItem(entrada(1, rg)); len(r.BloqueiosEmissao) == 0 {
		t.Fatal("FCP próprio no CSOSN 900 precisa bloquear já no cálculo")
	}
}

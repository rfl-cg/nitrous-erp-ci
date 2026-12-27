package notas

import (
	"encoding/json"
	"testing"
)

func TestDIFALNaoTransfereBeneficioDaOrigemAoDestino(t *testing.T) {
	for _, tc := range []struct {
		nome, cst, reducaoOrigem, reducaoDestino, reducaoFCP, icms, difal, fcp string
		isentoOrigem, isentoDestino                                            bool
	}{
		{nome: "normal", cst: "00", icms: "12.00", difal: "8.50", fcp: "2.00"},
		{nome: "isencao_so_origem", cst: "40", isentoOrigem: true, icms: "0.00", difal: "8.50", fcp: "2.00"},
		{nome: "reducao_50_so_origem", cst: "20", reducaoOrigem: "50", icms: "6.00", difal: "8.50", fcp: "2.00"},
		{nome: "reducao_25_so_destino", cst: "00", reducaoDestino: "25", icms: "12.00", difal: "3.38", fcp: "2.00"},
		{nome: "reducao_origem_50_destino_25", cst: "20", reducaoOrigem: "50", reducaoDestino: "25", icms: "6.00", difal: "3.38", fcp: "2.00"},
		{nome: "reducao_50_ambas_fcp_independente", cst: "20", reducaoOrigem: "50", reducaoDestino: "50", reducaoFCP: "50", icms: "6.00", difal: "0.00", fcp: "1.00"},
		{nome: "isencao_so_destino", cst: "00", isentoDestino: true, icms: "12.00", difal: "0.00", fcp: "2.00"},
		{nome: "isencao_ambas_fcp_nao_dispensado", cst: "40", isentoOrigem: true, isentoDestino: true, icms: "0.00", difal: "0.00", fcp: "2.00"},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			rg := regra(tc.cst, "49")
			rg.ICMS.Aliquota, rg.ICMS.AliquotaDestino, rg.ICMS.AliquotaFCP = "12", "20.5", "2"
			rg.ICMS.PartilhaInterestadual, rg.ICMS.Reducao = true, tc.reducaoOrigem
			if tc.nome != "normal" {
				rg.ICMS.BeneficioDIFAL = &BeneficioDIFAL{FundamentoLegal: "Benefício confirmado pelo contador nas UFs aplicáveis", IsentoOrigem: tc.isentoOrigem, IsentoDestino: tc.isentoDestino, ReducaoDestino: tc.reducaoDestino, ReducaoFCP: tc.reducaoFCP}
			}
			e := entrada(3, rg)
			e.Quantidade, e.ValorUnit, e.Desconto = dd("1"), dd("100"), dd("0")
			e.Interestadual, e.ConsumidorFinal, e.NaoContribuinte = true, true, true
			r := CalcularItem(e)
			if len(r.BloqueiosEmissao) > 0 || r.DIFAL == nil {
				t.Fatalf("operação 100, interestadual 12%%, destino 20,5%%: %+v", r)
			}
			if r.ICMS.Valor != tc.icms || r.DIFAL.ValorDestino != tc.difal || r.DIFAL.ValorFCP != tc.fcp {
				t.Fatalf("operação 100: ICMS %s (esperado %s), DIFAL %s (esperado %s), FCP %s (esperado %s)", r.ICMS.Valor, tc.icms, r.DIFAL.ValorDestino, tc.difal, r.DIFAL.ValorFCP, tc.fcp)
			}
			if r.DIFAL.AliquotaInterestadual != "12.0000" {
				t.Fatal("benefício de origem alterou a alíquota interestadual")
			}
		})
	}
}

func TestDIFALExcecaoLegalNaoViraFormulaGenerica(t *testing.T) {
	rg := regra("00", "49")
	rg.ICMS.Aliquota, rg.ICMS.AliquotaDestino, rg.ICMS.PartilhaInterestadual = "12", "20.5", true
	if err := json.Unmarshal([]byte(`{"beneficio_difal":{"fundamento_legal":"Ato específico informado pelo contador","excecao_legal":"Metodologia especial que exige implementação própria"}}`), &rg.ICMS); err != nil {
		t.Fatal(err)
	}
	e := entrada(3, rg)
	e.Interestadual, e.ConsumidorFinal, e.NaoContribuinte = true, true, true
	if r := CalcularItem(e); len(r.BloqueiosEmissao) == 0 || r.DIFAL != nil {
		t.Fatalf("exceção não suportada calculada pela regra geral: %+v", r)
	}
}

func TestDIFALExigeAliquotaInterestadualIntegral(t *testing.T) {
	for _, aliquota := range []string{"", "0", "6"} {
		rg := regra("40", "49")
		rg.ICMS.Aliquota, rg.ICMS.AliquotaDestino, rg.ICMS.PartilhaInterestadual = aliquota, "20.5", true
		rg.ICMS.BeneficioDIFAL = &BeneficioDIFAL{FundamentoLegal: "Isenção apenas na origem", IsentoOrigem: true}
		e := entrada(3, rg)
		e.Interestadual, e.ConsumidorFinal, e.NaoContribuinte = true, true, true
		if r := CalcularItem(e); len(r.BloqueiosEmissao) == 0 || r.DIFAL != nil {
			t.Fatalf("alíquota %q não representa a alíquota interestadual integral: %+v", aliquota, r)
		}
	}
}

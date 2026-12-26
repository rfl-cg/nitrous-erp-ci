package sefaz

import (
	"context"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/xmlfiscal"
	"strings"
	"testing"
)

func TestDIFALNA1510BloqueiaRascunhoLegado(t *testing.T) {
	n := notaTeste()
	n.Destino = 2
	n.Emitente.CRT = 3
	n.Itens[0].CFOP = "6102"
	n.Itens[0].Quantidade, n.Itens[0].ValorUnitario, n.Itens[0].ValorTotal = "10.0000", "10.0000000000", "100.00"
	n.Itens[0].ICMS = fiscal.ICMS{CST: "00", Base: "100.00", Aliquota: "12.0000", Valor: "12.00"}
	n.Totais.Produtos, n.Totais.Nota, n.Totais.BaseICMS, n.Totais.ICMS = "100.00", "100.00", "100.00", "12.00"
	n.Pagamentos[0].Valor = "100.00"
	n.Itens[0].DIFAL = &fiscal.DIFAL{Base: "100.00", BaseFCP: "100.00", AliquotaDestino: "20.5000", AliquotaInterestadual: "12.0000", AliquotaFCP: "2.0000", ValorDestino: "0.00", ValorFCP: "2.00"}
	if _, _, err := GerarXML(n); err == nil || !strings.Contains(err.Error(), "815") {
		t.Fatalf("base 100/20,5%% - base 100/12%% = 8,50; XML com zero deve bloquear: %v", err)
	}
	// A regra declara exceção para entrada e tolerância de um centavo.
	n.TipoOperacao = 0
	if _, _, err := GerarXML(n); err != nil {
		t.Fatalf("NA15-10 não se aplica à entrada: %v", err)
	}
	n.TipoOperacao = 1
	n.Itens[0].DIFAL.ValorDestino = "8.49"
	if _, _, err := GerarXML(n); err != nil {
		t.Fatalf("tolerância oficial de um centavo: %v", err)
	}
	n.Itens[0].DIFAL.ValorDestino = "8.48"
	if _, _, err := GerarXML(n); err == nil {
		t.Fatal("diferença superior a um centavo precisa bloquear")
	}
}

func TestDIFALIsencaoDestinoBaseZeroValidaSchema(t *testing.T) {
	exigeXMLLint(t)
	n := notaTeste()
	n.Destino, n.Emitente.CRT = 2, 3
	n.UF, n.CodigoMunicipio = "BA", "2927408"
	n.Emitente.Endereco.UF, n.Emitente.Endereco.CodigoMunicipio = "BA", "2927408"
	n.Itens[0].CFOP, n.Itens[0].ValorUnitario, n.Itens[0].ValorTotal = "6102", "100.00", "100.00"
	n.Itens[0].ICMS = fiscal.ICMS{CST: "00", Base: "100.00", Aliquota: "12.0000", Valor: "12.00"}
	n.Itens[0].DIFAL = &fiscal.DIFAL{Base: "0.00", BaseFCP: "100.00", AliquotaDestino: "20.5000", AliquotaInterestadual: "12.0000", AliquotaFCP: "2.0000", ValorDestino: "0.00", ValorFCP: "2.00"}
	n.Totais.BaseICMS, n.Totais.ICMS, n.Totais.Produtos, n.Totais.Nota = "100.00", "12.00", "100.00", "100.00"
	n.Pagamentos[0].Valor = "100.00"
	b, _, err := GerarXML(n)
	if err != nil {
		t.Fatal(err)
	}
	b, err = certificadoTeste(t).Assinar(b, "infNFe")
	if err != nil {
		t.Fatal(err)
	}
	if err = xmlfiscal.ValidarXSD(context.Background(), "schemas", "", "nfe_v4.00.xsd", b); err != nil {
		t.Fatal(err)
	}
}

func TestDIFALBaseUnicaEDuplaValidamSchemaComTotais(t *testing.T) {
	exigeXMLLint(t)
	for _, tc := range []struct{ nome, base, valor string }{
		{"base_unica", "100.00", "8.50"},
		{"base_dupla", "107.32", "7.32"}, // MG 18%: 100 x 0,88 / 0,82; 107,32 x 18% - 12
	} {
		t.Run(tc.nome, func(t *testing.T) {
			n := notaTeste()
			// X-57: o Simples (CRT 1) não leva ICMSUFDest; o teste de schema usa o regime normal com CST 40 (fora da NA15-10).
			n.Emitente.CRT = 3
			n.Itens[0].ICMS = fiscal.ICMS{CST: "40"}
			n.Destino = 2
			n.Itens[0].CFOP, n.Itens[0].ValorUnitario, n.Itens[0].ValorTotal = "6102", "100.00", "100.00"
			n.Itens[0].Quantidade = "1.0000"
			aliq := "20.5000"
			if tc.base != "100.00" {
				aliq = "18.0000"
			}
			n.Itens[0].DIFAL = &fiscal.DIFAL{Base: tc.base, BaseFCP: tc.base, AliquotaDestino: aliq, AliquotaInterestadual: "12.0000", AliquotaFCP: "0.0000", ValorDestino: tc.valor, ValorFCP: "0.00"}
			n.Totais.Produtos, n.Totais.Nota = "100.00", "100.00"
			n.Pagamentos[0].Valor = "100.00"
			b, _, err := GerarXML(n)
			if err != nil {
				t.Fatal(err)
			}
			for _, tag := range []string{"<vICMSUFDest>" + tc.valor + "</vICMSUFDest>", "<vFCPUFDest>0.00</vFCPUFDest>", "<vBCUFDest>" + tc.base + "</vBCUFDest>"} {
				if !strings.Contains(string(b), tag) {
					t.Fatalf("falta %s", tag)
				}
			}
			b, err = certificadoTeste(t).Assinar(b, "infNFe")
			if err != nil {
				t.Fatal(err)
			}
			if err = xmlfiscal.ValidarXSD(context.Background(), "schemas", "", "nfe_v4.00.xsd", b); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDIFALInterestadualInvalidaOuForaDeContextoBloqueia(t *testing.T) {
	n := notaTeste()
	n.Emitente.CRT = 3 // X-57: com CRT 1 o ICMSUFDest é barrado antes (TestDIFALSimplesNaoPodeTerICMSUFDest)
	n.Destino = 2
	n.Itens[0].CFOP = "6102"
	n.Itens[0].DIFAL = &fiscal.DIFAL{Base: "100.00", AliquotaDestino: "20.5000", AliquotaInterestadual: "6.0000", ValorDestino: "8.50", ValorFCP: "0.00"}
	if err := ValidarCalculoDIFAL(n); err == nil || !strings.Contains(err.Error(), "693") {
		t.Fatalf("pICMSInter fora de 4/7/12: %v", err)
	}
	n.Itens[0].DIFAL.AliquotaInterestadual = "12.0000"
	n.Destino = 1
	if err := ValidarCalculoDIFAL(n); err == nil || !strings.Contains(err.Error(), "695") {
		t.Fatalf("ICMSUFDest em operação interna: %v", err)
	}
}

// X-57 (a): emitente do Simples Nacional nunca leva ICMSUFDest.
func TestDIFALSimplesNaoPodeTerICMSUFDest(t *testing.T) {
	n := notaTeste() // CRT 1
	n.Destino = 2
	n.Itens[0].CFOP = "6102"
	n.Itens[0].DIFAL = &fiscal.DIFAL{Base: "100.00", AliquotaDestino: "20.5000", AliquotaInterestadual: "12.0000", ValorDestino: "8.50", ValorFCP: "0.00"}
	if err := ValidarCalculoDIFAL(n); err == nil || !strings.Contains(err.Error(), "Simples") {
		t.Fatalf("Simples com ICMSUFDest: %v", err)
	}
}

// Rejeição 697 (Resolução do Senado 13/2012): 4% só para importado (origens 1, 2, 3, 8).
func TestDIFALRejeicao697AliquotaPorOrigem(t *testing.T) {
	n := notaTeste()
	n.Emitente.CRT = 3
	n.Itens[0].ICMS = fiscal.ICMS{CST: "40"}
	n.Destino = 2
	n.Itens[0].DIFAL = &fiscal.DIFAL{Base: "100.00", AliquotaDestino: "20.5000", AliquotaInterestadual: "4.0000", ValorDestino: "8.50", ValorFCP: "0.00"}
	if err := ValidarCalculoDIFAL(n); err == nil || !strings.Contains(err.Error(), "697") {
		t.Fatalf("4%% com origem nacional: %v", err)
	}
	n.Itens[0].ICMS.Origem = 1
	if err := ValidarCalculoDIFAL(n); err != nil {
		t.Fatalf("4%% com origem importada: %v", err)
	}
	n.Itens[0].DIFAL.AliquotaInterestadual = "12.0000"
	if err := ValidarCalculoDIFAL(n); err == nil || !strings.Contains(err.Error(), "697") {
		t.Fatalf("12%% com origem importada: %v", err)
	}
}

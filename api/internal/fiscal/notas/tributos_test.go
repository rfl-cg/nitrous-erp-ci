package notas

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
)

func dd(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func entrada(crt int, r RegraTributacao) EntradaCalculo {
	return EntradaCalculo{CRT: crt, Regra: r, Quantidade: dd("2"), ValorUnit: dd("50"), Desconto: dd("10")}
}

func regra(icms, pis string) RegraTributacao {
	return RegraTributacao{ICMS: RegraICMS{Situacao: icms}, PIS: RegraPISCOFINS{Situacao: pis}, COFINS: RegraPISCOFINS{Situacao: pis}, IBSCBS: RegraIBSCBS{Situacao: "000"}}
}

func TestSimplesSemImposto(t *testing.T) {
	r := CalcularItem(entrada(1, regra("102", "49")))
	if r.ICMS.Valor != "0.00" || r.PIS.Valor != "0.00" || len(r.Avisos) != 0 {
		t.Fatalf("Simples CSOSN 102 não destaca imposto: %+v", r)
	}
	if !r.IBSCBS.Informativo || r.IBSCBS.ValorCBS != "0.00" {
		t.Fatalf("IBS/CBS no Simples é informativo: %+v", r.IBSCBS)
	}
}

func TestICMSNormal(t *testing.T) {
	rg := regra("00", "01")
	rg.ICMS.Aliquota, rg.ICMS.AliquotaFCP = "18", "2"
	rg.PIS.Aliquota, rg.COFINS.Aliquota = "0.65", "3"
	rg.IPI = RegraIPI{Situacao: "50", Aliquota: "5"}
	rg.TributosAprox = "13.45"
	r := CalcularItem(entrada(3, rg))
	// base = 100 - 10 = 90
	if r.ICMS.Base != "90.00" || r.ICMS.Valor != "16.20" || r.ICMS.ValorFCP != "1.80" {
		t.Fatalf("ICMS: %+v", r.ICMS)
	}
	if r.IPI == nil || r.IPI.Valor != "4.50" {
		t.Fatalf("IPI: %+v", r.IPI)
	}
	if r.PIS.Valor != "0.59" || r.COFINS.Valor != "2.70" {
		t.Fatalf("PIS/COFINS: %+v %+v", r.PIS, r.COFINS)
	}
	if r.TributosAprox != "13.45" { // 13,45% de 100
		t.Fatalf("tributos aproximados: %s", r.TributosAprox)
	}
}

func TestPISCOFINSSemICMSNaBase(t *testing.T) {
	rg := regra("00", "01")
	rg.ICMS.Aliquota, rg.PIS.Aliquota, rg.COFINS.Aliquota = "10", "1", "2"
	e := entrada(3, rg)
	e.ICMSForaBasePISCOFINS = true
	r := CalcularItem(e)
	// ICMS = 9; base PIS/COFINS = 81
	if r.PIS.Base != "81.00" || r.PIS.Valor != "0.81" || r.COFINS.Valor != "1.62" {
		t.Fatalf("base sem ICMS: %+v %+v", r.PIS, r.COFINS)
	}
}

func TestReducaoDeBaseEST(t *testing.T) {
	rg := regra("70", "49")
	rg.ICMS = RegraICMS{Situacao: "70", Aliquota: "18", Reducao: "10", MVA: "40", AliquotaST: "18"}
	r := CalcularItem(entrada(3, rg))
	// base própria = 90 * 0,9 = 81 ; ICMS = 14,58 ; base ST = 90 * 1,4 = 126 ; ST = 22,68 - 14,58 = 8,10
	if r.ICMS.Base != "81.00" || r.ICMS.Valor != "14.58" || r.ICMS.BaseST != "126.00" || r.ICMS.ValorST != "8.10" {
		t.Fatalf("ICMS com ST: %+v", r.ICMS)
	}
	tot := SomarTotais([]LinhaTotais{{Produtos: dd("100"), Desconto: dd("10"), Impostos: r}})
	if tot.Total.StringFixed(2) != "98.10" { // 100 - 10 + ST 8,10
		t.Fatalf("total: %s", tot.Total)
	}
}

func TestDiferimento(t *testing.T) {
	rg := regra("51", "49")
	rg.ICMS = RegraICMS{Situacao: "51", Aliquota: "20", Diferimento: "50"}
	r := CalcularItem(entrada(3, rg))
	if r.ICMS.Valor != "9.00" || r.ICMS.ValorDiferido != "9.00" { // 18 - 50%
		t.Fatalf("diferimento: %+v", r.ICMS)
	}
}

func TestCreditoSimples(t *testing.T) {
	rg := regra("101", "49")
	rg.ICMS.AliquotaCredito = "1.5"
	r := CalcularItem(entrada(1, rg))
	if r.ICMS.ValorCredito != "1.35" {
		t.Fatalf("crédito SN: %+v", r.ICMS)
	}
}

func TestRegimeIncompativel(t *testing.T) {
	r := CalcularItem(entrada(3, regra("102", "49")))
	if len(r.Avisos) == 0 || !strings.Contains(r.Avisos[0], "Simples") {
		t.Fatalf("esperava aviso de regime: %+v", r.Avisos)
	}
	r = CalcularItem(entrada(1, regra("00", "49")))
	if len(r.Avisos) == 0 || !strings.Contains(r.Avisos[0], "CSOSN") {
		t.Fatalf("esperava aviso de CST no Simples: %+v", r.Avisos)
	}
}

func TestIBSCBSNoRegimeNormal(t *testing.T) {
	rg := regra("00", "49")
	rg.IBSCBS = RegraIBSCBS{Situacao: "000", Classificacao: "000001", CBS: AliquotaIBS{Aliquota: "0.9"}, IBSEstadual: AliquotaIBS{Aliquota: "0.1"}}
	r := CalcularItem(entrada(3, rg))
	if r.IBSCBS.Informativo || r.IBSCBS.ValorCBS != "0.81" || r.IBSCBS.ValorIBSUF != "0.09" {
		t.Fatalf("IBS/CBS: %+v", r.IBSCBS)
	}
}

func TestEscolherRegraPorEstado(t *testing.T) {
	geral := regra("102", "49")
	sp := regra("500", "49")
	sp.UFs = []string{"SP"}
	got, ok := EscolherRegra([]RegraTributacao{geral, sp}, "SP", 1)
	if !ok || got.ICMS.Situacao != "500" {
		t.Fatalf("SP: %+v", got)
	}
	got, _ = EscolherRegra([]RegraTributacao{sp, geral}, "MG", 1)
	if got.ICMS.Situacao != "102" {
		t.Fatalf("MG deveria usar a regra geral: %+v", got)
	}
	if _, ok := EscolherRegra(nil, "SP", 3); ok {
		t.Fatal("sem regras não há escolha")
	}
}

func TestValidarRegra(t *testing.T) {
	f := apperr.Fields{}
	r := regra("999", "01")
	r.UFs = []string{"sp", "XX"}
	r.ICMS.Aliquota = "120"
	r.IPI.Situacao = "77"
	ValidarRegra(f, "regras[0]", &r)
	for _, k := range []string{"regras[0].ufs", "regras[0].icms.situacao", "regras[0].icms.aliquota", "regras[0].ipi.situacao"} {
		if _, ok := f[k]; !ok {
			t.Fatalf("faltou erro em %s: %v", k, f)
		}
	}
	f = apperr.Fields{}
	ok := regra("102", "49")
	ValidarRegra(f, "r", &ok)
	if len(f) != 0 {
		t.Fatalf("regra válida: %v", f)
	}
}

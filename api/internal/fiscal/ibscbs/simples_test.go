package ibscbs

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

func pd(s string) *decimal.Decimal { x := decimal.RequireFromString(s); return &x }

// Casos dourados do Simples Nacional: os mesmos de Teste_SimplesNacionalCalculoService (calculadora-rtc-simples-nacional),
// com a alíquota efetiva do PGDAS informada (IBS 1,25% e CBS 2,75%) e base 1000 salvo indicação.
func TestDouradosSimplesNacionalDaReceita(t *testing.T) {
	r := refTeste(t)
	crt1, crt2 := RegimeSimples{CRT: 1}, RegimeSimples{CRT: 2}
	tp2 := 2
	crt3p2 := RegimeSimples{CRT: 3, TpRegimeIBSCBS: &tp2}
	item := func(tp int, base string, gov int) ItemSimples {
		return ItemSimples{Numero: 1, Base: d(base), TpRBSN: tp, PIBSSN: pd("1.25"), PCBSSN: pd("2.75"), TpEnteGov: gov}
	}
	type caso struct {
		nome, data  string
		rs          RegimeSimples
		it          ItemSimples
		rbsn, vbc   string
		vIBS, ibsPS string
		vCBS, cbsPS string
		total       string
		pIBS, pCBS  string // vazio = não confere
		semIBS      bool
	}
	casos := []caso{
		{"01 CRT1 tpRBSN 1", "2027-03-10", crt1, item(1, "1000", 0), "1000.00", "1000.00", "12.50", "0", "27.50", "0", "40.00", "", "", false},
		{"02 IS fora da receita (950; HALF_EVEN 11,875→11,88 e 26,125→26,12)", "2027-03-10", crt1, item(1, "950", 0), "950.00", "950.00", "11.88", "0", "26.12", "0", "38.00", "", "", false},
		{"03 tpRBSN 5 = metade da receita", "2027-03-10", crt1, item(5, "1000", 0), "1000.00", "500.00", "6.25", "0", "13.75", "0", "20.00", "", "", false},
		{"04 tpRBSN 4 exportação indireta: tudo pendente/suspenso", "2027-03-10", crt1, item(4, "1000", 0), "1000.00", "1000.00", "0", "12.50", "0", "27.50", "0.00", "", "", false},
		{"05 tpRBSN 2 zero", "2027-03-10", crt1, item(2, "1000", 0), "1000.00", "0.00", "0", "0", "0", "0", "0.00", "", "", false},
		{"06 tpRBSN 3 zero", "2027-03-10", crt1, item(3, "1000", 0), "1000.00", "0.00", "0", "0", "0", "0", "0.00", "", "", false},
		{"07 tpRBSN 9 zero", "2027-03-10", crt1, item(9, "1000", 0), "1000.00", "0.00", "0", "0", "0", "0", "0.00", "", "", false},
		{"08 tpRBSN 0 não é receita", "2027-03-10", crt1, item(0, "1000", 0), "0.00", "0.00", "0", "0", "0", "0", "0.00", "", "", false},
		{"09 CRT2: sem campos de IBS", "2027-03-10", crt2, item(1, "1000", 0), "1000.00", "1000.00", "", "", "27.50", "0", "27.50", "", "", true},
		{"10 CRT2 tpRBSN 4: CBS suspensa", "2027-03-10", crt2, item(4, "1000", 0), "1000.00", "1000.00", "", "", "0", "27.50", "0.00", "", "", true},
		{"11 CRT3 tpReg 2 tpRBSN 1: tudo pendente/suspenso", "2027-03-10", crt3p2, item(1, "1000", 0), "1000.00", "1000.00", "0", "12.50", "0", "27.50", "0.00", "", "", false},
		{"12 CRT3 tpReg 2 tpRBSN 5: metade pendente", "2027-03-10", crt3p2, item(5, "1000", 0), "1000.00", "500.00", "0", "6.25", "0", "13.75", "0.00", "", "", false},
		{"13 CRT3 tpReg 2 tpRBSN 4: tudo zero (literal da NT)", "2027-03-10", crt3p2, item(4, "1000", 0), "1000.00", "1000.00", "0", "0", "0", "0", "0.00", "", "", false},
		{"14 compra gov União: IBS vai para a CBS", "2027-03-10", crt1, item(1, "1000", 1), "1000.00", "1000.00", "0", "0", "40.00", "0", "40.00", "0", "4.00", false},
		{"15 compra gov Estado, fator 0,10 (2029)", "2029-06-01", crt1, item(1, "1000", 2), "1000.00", "1000.00", "15.25", "0", "24.75", "0", "40.00", "1.525", "2.475", false},
		{"16 compra gov DF, fator 1,00 (2033)", "2033-06-01", crt1, item(1, "1000", 3), "1000.00", "1000.00", "40.00", "0", "0", "0", "40.00", "4.00", "0", false},
		{"17 compra gov Município, fator 0 (2027)", "2027-06-01", crt1, item(1, "1000", 4), "1000.00", "1000.00", "12.50", "0", "27.50", "0", "40.00", "1.25", "2.75", false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			res, err := r.CalcularSimples(c.rs, c.data, c.it)
			if err != nil || !res.Calculado {
				t.Fatalf("%v %+v", err, res)
			}
			ig := func(nome string, got decimal.Decimal, quer string) {
				t.Helper()
				if quer != "" && !got.Equal(d(quer)) {
					t.Errorf("%s = %s, quer %s", nome, got, quer)
				}
			}
			ig("vRBSNitem", res.VRBSNItem, c.rbsn)
			ig("vBC", res.VBC, c.vbc)
			if c.semIBS {
				if res.GeraIBS {
					t.Error("CRT 2 não gera IBS")
				}
			} else {
				ig("vIBSSN", res.VIBSSN, c.vIBS)
				ig("vIBSPendSusp", res.VIBSPendSusp, c.ibsPS)
			}
			ig("vCBSSN", res.VCBSSN, c.vCBS)
			ig("vCBSPendSusp", res.VCBSPendSusp, c.cbsPS)
			ig("totalItem", res.TotalItem, c.total)
			ig("pIBSSN", res.PIBSSN, c.pIBS)
			ig("pCBSSN", res.PCBSSN, c.pCBS)
		})
	}
}

func TestSimplesRegimesForaDoEscopoERegularSoReceita(t *testing.T) {
	r := refTeste(t)
	// Antes de 2027 não há cálculo do Simples (VSN-019).
	if _, err := r.CalcularSimples(RegimeSimples{CRT: 1}, "2026-11-23", ItemSimples{Base: d("100"), TpRBSN: 1, PIBSSN: pd("1"), PCBSSN: pd("1")}); err == nil || !strings.Contains(err.Error(), "VSN-019") {
		t.Fatalf("2026 devia estar fora do escopo: %v", err)
	}
	// CRT 3 sem tpRegimeIBSCBS não é do Simples.
	if g := r.RegimeApuracao(RegimeSimples{CRT: 3}, "2027-03-10"); g != nil {
		t.Fatalf("CRT 3 sem tag: %+v", g)
	}
	// CRT 1 que optou pelo regime regular (tpRegimeIBSCBS = 1): só a receita bruta, sem tributos.
	um := 1
	res, err := r.CalcularSimples(RegimeSimples{CRT: 1, TpRegimeIBSCBS: &um}, "2027-03-10", ItemSimples{Base: d("1000"), TpRBSN: 1, PIBSSN: pd("1"), PCBSSN: pd("1")})
	if err != nil || res.Calculado || !res.VRBSNItem.Equal(d("1000")) || res.Motivo == "" {
		t.Fatalf("regime regular: %+v %v", res, err)
	}
}

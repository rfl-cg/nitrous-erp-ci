package condicoes

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// FuzzGerar: qualquer condição e total, por mais estranhos, nunca derrubam o cálculo; quando Gerar aceita, as
// parcelas somam exatamente o total, todas são positivas, e os percentuais fecham 100.
func FuzzGerar(f *testing.F) {
	f.Add("100.00", "50", "50", "0", uint8(0), uint8(0), 30, 0, int64(0))
	f.Add("0.03", "33.33", "33.33", "5", uint8(1), uint8(1), 0, 1, int64(1))
	f.Add("1000000000000", "33.333333", "66.666667", "10", uint8(2), uint8(2), 31, 12, int64(20000))
	f.Add("-1", "100", "0", "0", uint8(0), uint8(0), -5, -3, int64(-1))
	f.Add("10", "1e100", "-1e100", "0", uint8(0), uint8(0), 1<<30, 1<<30, int64(1)<<40)
	f.Fuzz(func(t *testing.T, totalS, p1S, p2S, descS string, base, ajuste uint8, dias, meses int, emissaoDias int64) {
		total, e1 := decimal.NewFromString(totalS)
		p1, e2 := decimal.NewFromString(p1S)
		p2, e3 := decimal.NewFromString(p2S)
		desc, e4 := decimal.NewFromString(descS)
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
			return
		}
		// expoentes absurdos só pelo teste de tamanho: Mul/Div de 1e1000000000 é problema do decimal, não da regra
		for _, d := range []decimal.Decimal{total, p1, p2, desc} {
			if e := d.Exponent(); e > 60 || e < -60 {
				return
			}
		}
		bases := []string{BaseEmissao, BaseFimMes, BaseDiaFixo, ""}
		ajustes := []string{AjusteManter, AjusteProximoDiaUtil, AjusteDiaUtilAnterior, "", "x"}
		c := Cond{
			DescontoPct: desc, DescontoDias: dias, DescontoParcelas: []string{DescTodas, DescMarcadas}[ajuste%2],
			Ajuste: ajustes[int(ajuste)%len(ajustes)], UF: []string{"", "BA", "SP", "ZZ"}[int(base)%4],
			Parcelas: []ParcelaCond{
				{Numero: 1, Base: bases[int(base)%len(bases)], Dias: dias, Meses: meses, Percentual: p1, ComDesconto: true},
				{Numero: 2, Base: bases[int(base/4)%len(bases)], Dias: dias / 2, Meses: meses / 2, Percentual: p2},
			},
		}
		emissao := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(emissaoDias%40000))
		ger, err := Gerar(c, total, emissao)
		if err != nil {
			return
		}
		soma := decimal.Zero
		pct := decimal.Zero
		for i, g := range ger {
			if !g.Valor.IsPositive() {
				t.Fatalf("parcela %d sem valor positivo: %s", i+1, g.Valor)
			}
			if g.Numero != i+1 {
				t.Fatalf("numeração fora de ordem: %d", g.Numero)
			}
			if g.DescontoPct.IsNegative() {
				t.Fatalf("desconto negativo na parcela %d", i+1)
			}
			soma, pct = soma.Add(g.Valor), pct.Add(g.Percentual)
		}
		if !soma.Equal(total) {
			t.Fatalf("parcelas somam %s e o total é %s", soma, total)
		}
		if !pct.Equal(decimal.NewFromInt(100)) {
			t.Fatalf("percentuais somam %s", pct)
		}
	})
}

// FuzzDescontoDe: o desconto por antecipação nunca é negativo nem passa da base.
func FuzzDescontoDe(f *testing.F) {
	f.Add("100.00", "5", int64(10), int64(5))
	f.Add("0.01", "100", int64(0), int64(0))
	f.Add("-5", "150", int64(-3), int64(3))
	f.Fuzz(func(t *testing.T, baseS, pctS string, ate, pago int64) {
		base, e1 := decimal.NewFromString(baseS)
		pct, e2 := decimal.NewFromString(pctS)
		if e1 != nil || e2 != nil {
			return
		}
		for _, d := range []decimal.Decimal{base, pct} {
			if e := d.Exponent(); e > 60 || e < -60 {
				return
			}
		}
		d0 := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
		v := DescontoDe(base, pct, d0.AddDate(0, 0, int(ate%40000)), d0.AddDate(0, 0, int(pago%40000)))
		if v.IsNegative() && !base.IsNegative() && !pct.IsNegative() {
			t.Fatalf("desconto negativo: %s (base %s, %s%%)", v, base, pct)
		}
		// base em centavos, como todo valor de parcela: o arredondamento do desconto não pode passar dela
		if pct.LessThanOrEqual(decimal.NewFromInt(100)) && base.IsPositive() && base.Equal(base.Round(2)) && v.GreaterThan(base) {
			t.Fatalf("desconto %s passa da base %s", v, base)
		}
	})
}

// TestGerarMuitosDiasTerminaRapido: vencimento e desconto a bilhões de dias, ajuste de dia útil incluído.
func TestGerarMuitosDiasTerminaRapido(t *testing.T) {
	ini := time.Now()
	for _, aj := range []string{AjusteProximoDiaUtil, AjusteDiaUtilAnterior} {
		c := Cond{Ajuste: aj, UF: "BA", DescontoPct: decimal.NewFromInt(5), DescontoDias: 1 << 30, Parcelas: []ParcelaCond{
			{Numero: 1, Base: BaseEmissao, Dias: 1 << 30, Percentual: decimal.NewFromInt(100)}}}
		_, _ = Gerar(c, decimal.NewFromInt(10), time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
	}
	if d := time.Since(ini); d > 5*time.Second {
		t.Errorf("%s", d)
	}
}

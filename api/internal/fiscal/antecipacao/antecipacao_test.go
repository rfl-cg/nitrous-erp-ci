package antecipacao

import (
	"nitrous/api/internal/platform/br"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestCalcular(t *testing.T) {
	entrada := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	base := Entrada{UFLoja: "BA", UFOrigem: "SP", Base: d("1000"), Entrada: entrada}
	// SP → BA: 7%. (20,5% − 7%) × 1000 = 135,00.
	r := Calcular(base)
	if !r.Aplicavel || r.Interestadual.String() != "7" || r.ICMSDestacado.String() != "70" || r.Apurado.String() != "135" || r.Devido.String() != "135" {
		t.Fatalf("SP: %+v", r)
	}
	if r.Competencia.Format("2006-01") != "2026-11" || r.Vencimento.Format("2006-01-02") != "2026-12-25" || r.CodigoReceita != "2175" {
		t.Fatalf("prazo/código: %v %v %s", r.Competencia, r.Vencimento, r.CodigoReceita)
	}
	// Origem 12% (PE → BA): (20,5% − 12%) × 1000 = 85,00.
	e := base
	e.UFOrigem = "PE"
	if r := Calcular(e); r.Apurado.String() != "85" {
		t.Fatalf("PE: %+v", r)
	}
	// ME/EPP (Simples) com 20% de redução no prazo: 135 × 0,8 = 108,00.
	e = base
	e.SimplesLoja = true
	if r := Calcular(e); r.Apurado.String() != "135" || r.Devido.String() != "108" || r.ReducaoPct.String() != "20" {
		t.Fatalf("ME/EPP: %+v", r)
	}
	// ICMS destacado informado (fornecedor do Simples: sem destaque) → deduz zero.
	zero := decimal.Zero
	e = base
	e.ICMSDestacado = &zero
	if r := Calcular(e); r.Apurado.String() != "205" {
		t.Fatalf("sem destaque: %+v", r)
	}
	// Importado (origem 1): 4%.
	e = base
	e.OrigemMercadoria = 1
	if r := Calcular(e); r.Interestadual.String() != "4" || r.Apurado.String() != "165" {
		t.Fatalf("importado: %+v", r)
	}
	// Casos fora da regra.
	for nome, mut := range map[string]func(*Entrada){
		"mesma UF":      func(e *Entrada) { e.UFOrigem = "BA" },
		"sem origem":    func(e *Entrada) { e.UFOrigem = "" },
		"base zero":     func(e *Entrada) { e.Base = decimal.Zero },
		"outra UF":      func(e *Entrada) { e.UFLoja = "SP" },
		"destaque alto": func(e *Entrada) { x := d("500"); e.ICMSDestacado = &x },
	} {
		e := base
		mut(&e)
		if r := Calcular(e); r.Aplicavel || r.Motivo == "" {
			t.Errorf("%s: %+v", nome, r)
		}
	}
}

func TestVencimento(t *testing.T) {
	for entrada, esperado := range map[string]string{"2026-12-31": "2027-01-25", "2026-01-31": "2026-02-25", "2026-06-01": "2026-07-25"} {
		ent, _ := time.Parse("2006-01-02", entrada)
		if got := Vencimento(ent, "BA").Format("2006-01-02"); got != esperado {
			t.Errorf("%s: %s, esperado %s", entrada, got, esperado)
		}
	}
}

func TestSituacaoExcluida(t *testing.T) {
	for sit, esperado := range map[string]bool{"60": true, "40": true, "500": true, "00": false, "20": false, "102": false} {
		if SituacaoExcluida("BA", sit) != esperado {
			t.Errorf("%s: esperado %v", sit, esperado)
		}
	}
	if SituacaoExcluida("SP", "60") {
		t.Error("UF sem regra não exclui nada")
	}
}

// FIX-01: a Entrada é uma data civil (coluna date / «AAAA-MM-DD» lido por br.DataISO, meia-noite UTC), por isso o mês sai em UTC. Os casos
// são os do dia 30/11 e da virada do ano: nenhum pode cair no mês seguinte nem deslocar o vencimento.
func TestCompetenciaEVencimentoPelaDataCivil(t *testing.T) {
	casos := []struct{ entrada, competencia, vencimento string }{
		{"2026-11-30", "2026-11-01", "2026-12-25"},
		{"2026-12-01", "2026-12-01", "2027-01-25"},
		{"2026-12-31", "2026-12-01", "2027-01-25"},
		{"2027-01-01", "2027-01-01", "2027-02-25"},
		{"2028-02-29", "2028-02-01", "2028-03-25"},
		{"2026-01-31", "2026-01-01", "2026-02-25"},
	}
	for _, c := range casos {
		e, ok := br.DataISO(c.entrada)
		if !ok {
			t.Fatal(c.entrada)
		}
		if got := Competencia(e).Format("2006-01-02"); got != c.competencia {
			t.Errorf("competência de %s: %s, esperado %s", c.entrada, got, c.competencia)
		}
		if got := Vencimento(e, "BA").Format("2006-01-02"); got != c.vencimento {
			t.Errorf("vencimento de %s: %s, esperado %s", c.entrada, got, c.vencimento)
		}
	}
	// competência gravada na coluna date volta como meia-noite UTC e fecha no mesmo mês
	antiga := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	if got := Competencia(antiga); !got.Equal(antiga) {
		t.Errorf("competência regravada: %v", got)
	}
}

package br

import (
	"testing"
	"time"
)

func TestFeriados(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 12, 0, 0, 0, time.UTC) }
	for _, tc := range []struct {
		quando  time.Time
		uf      string
		feriado bool
	}{
		{d(2026, 4, 3), "BA", true},  // Sexta-feira Santa 2026 (Páscoa em 5/4)
		{d(2027, 3, 26), "BA", true}, // Sexta-feira Santa 2027 (Páscoa em 28/3)
		{d(2026, 7, 2), "BA", true},
		{d(2026, 7, 2), "SP", false},
		{d(2026, 11, 20), "SP", true},
		{d(2023, 11, 20), "SP", false}, // antes da Lei 14.759/2023
		{d(2026, 2, 17), "BA", false},  // Carnaval é ponto facultativo
		{d(2026, 12, 25), "BA", true},
	} {
		if Feriado(tc.quando, tc.uf) != tc.feriado {
			t.Errorf("%s %s: esperava %v", tc.quando.Format("2006-01-02"), tc.uf, tc.feriado)
		}
	}
}

func TestProximoDiaUtilEPrazoContingencia(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	// sexta 2026-11-27 às 15h: o próximo dia útil é segunda 30/11, e o prazo vai até o fim dele.
	got := FimDoProximoDiaUtil(time.Date(2026, 11, 27, 15, 0, 0, 0, loc), "BA")
	if want := time.Date(2026, 11, 30, 23, 59, 59, 0, loc); !got.Equal(want) {
		t.Fatalf("sexta: %v", got)
	}
	// quarta 1/7/2026: 2/7 é feriado na BA, então vence na sexta 3/7; em SP vence na quinta 2/7.
	if got := FimDoProximoDiaUtil(time.Date(2026, 7, 1, 10, 0, 0, 0, loc), "BA"); got.Day() != 3 {
		t.Fatalf("BA 2 de julho: %v", got)
	}
	if got := FimDoProximoDiaUtil(time.Date(2026, 7, 1, 10, 0, 0, 0, loc), "SP"); got.Day() != 2 {
		t.Fatalf("SP: %v", got)
	}
	// véspera de Sexta-feira Santa (quinta 2/4/2026) → próximo dia útil é segunda 6/4.
	if got := FimDoProximoDiaUtil(time.Date(2026, 4, 2, 9, 0, 0, 0, loc), "BA"); got.Day() != 6 {
		t.Fatalf("Sexta Santa: %v", got)
	}
	// sábado 28/11 → segunda 30/11.
	if got := FimDoProximoDiaUtil(time.Date(2026, 11, 28, 9, 0, 0, 0, loc), "BA"); got.Day() != 30 {
		t.Fatalf("sábado: %v", got)
	}
}

func TestDiaUtilNoDia(t *testing.T) {
	// 25/11/2026 é quarta; 25/10/2026 é domingo → segunda 26/10.
	if d := DiaUtilNoDia(2026, time.October, 25, "BA", time.UTC); d.Day() != 26 {
		t.Fatal(d)
	}
	if d := DiaUtilNoDia(2026, time.November, 25, "BA", time.UTC); d.Day() != 25 {
		t.Fatal(d)
	}
}

func TestDiaUtilAnteriorOuIgual(t *testing.T) {
	dia := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	if got := DiaUtilAnteriorOuIgual(dia(time.December, 24), "BA"); got.Day() != 24 {
		t.Errorf("quinta útil fica: %v", got)
	}
	if got := DiaUtilAnteriorOuIgual(dia(time.December, 25), "BA"); got.Day() != 24 { // Natal
		t.Errorf("Natal antecipa: %v", got)
	}
	if got := DiaUtilAnteriorOuIgual(dia(time.October, 25), "BA"); got.Day() != 23 { // domingo
		t.Errorf("domingo antecipa para sexta: %v", got)
	}
	if got := DiaUtilAnteriorOuIgual(dia(time.July, 2), "BA"); got.Day() != 1 { // feriado da Bahia, quinta
		t.Errorf("2 de julho na BA antecipa: %v", got)
	}
}

package br

import (
	"testing"
	"time"
)

func TestLimitesDoMes(t *testing.T) {
	utc := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	casos := []struct {
		nome     string
		em       time.Time
		ini, fim time.Time
	}{
		{"virada de mês (31/01)", utc(2026, 1, 31), utc(2026, 1, 1), utc(2026, 1, 31)},
		{"fevereiro comum", utc(2026, 2, 10), utc(2026, 2, 1), utc(2026, 2, 28)},
		{"ano bissexto", utc(2028, 2, 10), utc(2028, 2, 1), utc(2028, 2, 29)},
		{"31/12", utc(2026, 12, 31), utc(2026, 12, 1), utc(2026, 12, 31)},
		{"30 dias", utc(2026, 4, 1), utc(2026, 4, 1), utc(2026, 4, 30)},
	}
	for _, c := range casos {
		ini, fim := MesDe(c.em)
		if !ini.Equal(c.ini) || !fim.Equal(c.fim) || ini.Location() != time.UTC || fim.Location() != time.UTC {
			t.Errorf("%s: %v %v", c.nome, ini, fim)
		}
		// o resultado é o mesmo que as contas à mão que o helper substituiu
		if !fim.Equal(InicioMes(c.em).AddDate(0, 1, -1)) || !fim.Equal(time.Date(c.em.Year(), c.em.Month()+1, 0, 0, 0, 0, 0, time.UTC)) {
			t.Errorf("%s: fim difere da conta à mão", c.nome)
		}
	}
}

// 23:59 de 31/12 em Brasília já é 01/01 em UTC: quem parte de um instante converte para Brasília e fica em dezembro.
func TestLimitesDoMesNaVirada2359(t *testing.T) {
	inst := time.Date(2026, 12, 31, 23, 59, 0, 0, Fuso) // 02:59 UTC de 01/01/2027
	if InicioMes(inst.UTC()).Month() != time.January {
		t.Fatal("em UTC o instante já é janeiro (premissa do teste)")
	}
	ini, fim := MesDe(inst.In(Fuso))
	if ini.Format(LayoutData) != "2026-12-01" || fim.Format(LayoutData) != "2026-12-31" || ini.Location() != Fuso {
		t.Fatalf("%v %v", ini, fim)
	}
	// data civil de coluna date (meia-noite UTC) lida como dia de Brasília: mesmo dia, outro fuso
	col := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	if got := InicioMesEm(col, Fuso); got.Format(LayoutData) != "2026-12-01" || got.Location() != Fuso {
		t.Fatal(got)
	}
	if got := FimMesEm(col, time.UTC); got.Format(LayoutData) != "2026-12-31" || got.Location() != time.UTC {
		t.Fatal(got)
	}
}

// Antes/depois por tipo de chamador (DUP-16): cada fórmula escrita à mão que o helper substituiu dá o mesmo instante.
func TestLimitesDoMesIguaisAsContasAMao(t *testing.T) {
	entradas := []time.Time{
		time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC),      // virada de mês
		time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),       // dia 1
		time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC),      // ano bissexto
		time.Date(2027, 2, 28, 0, 0, 0, 0, time.UTC),      // fevereiro comum
		time.Date(2026, 12, 31, 23, 59, 0, 0, Fuso),       // 23:59 de 31/12 em Brasília (já é 01/01 em UTC)
		time.Date(2026, 12, 31, 23, 59, 0, 0, Fuso).UTC(), // o mesmo instante, em UTC
	}
	tipos := []struct {
		nome string
		loc  func(t time.Time) *time.Location
	}{
		{"data civil em UTC (painel, financeiro, comissões)", func(time.Time) *time.Location { return time.UTC }},
		{"data civil em Brasília (concorrentes)", func(time.Time) *time.Location { return Fuso }},
		{"fuso do próprio valor (plataforma/custos, relatórios, contabilidade)", func(t time.Time) *time.Location { return t.Location() }},
	}
	for _, tp := range tipos {
		for _, e := range entradas {
			loc := tp.loc(e)
			antesIni := time.Date(e.Year(), e.Month(), 1, 0, 0, 0, 0, loc)
			antesFim := time.Date(e.Year(), e.Month()+1, 0, 0, 0, 0, 0, loc)
			if got := InicioMesEm(e, loc); !got.Equal(antesIni) || got.Location() != loc {
				t.Errorf("%s %v: início %v != %v", tp.nome, e, got, antesIni)
			}
			if got := FimMesEm(e, loc); !got.Equal(antesFim) || got.Location() != loc {
				t.Errorf("%s %v: fim %v != %v", tp.nome, e, got, antesFim)
			}
			// primeiro.AddDate(0, 1, -1) (painel, comissões, DRE, contabilidade) é o mesmo último dia
			if got := FimMesEm(e, loc); !got.Equal(antesIni.AddDate(0, 1, -1)) {
				t.Errorf("%s %v: AddDate(0, 1, -1) difere de FimMes", tp.nome, e)
			}
		}
	}
	// a forma sem fuso explícito mantém o fuso do valor
	for _, e := range entradas {
		if InicioMes(e).Location() != e.Location() || FimMes(e).Location() != e.Location() {
			t.Errorf("%v: fuso mudou", e)
		}
	}
}

func TestSomarMesesEDiaNoMes(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v }
	casos := []struct {
		de     string
		meses  int
		quando string
	}{
		{"2027-01-31", 1, "2027-02-28"},
		{"2028-01-31", 1, "2028-02-29"}, // bissexto
		{"2026-12-15", 1, "2027-01-15"},
		{"2026-03-31", -1, "2026-02-28"},
		{"2026-05-31", 12, "2027-05-31"},
		{"2026-08-31", 6, "2027-02-28"},
		{"2020-01-31", 1, "2020-02-29"},
		{"2021-01-31", 2, "2021-03-31"},
		{"2020-11-30", 3, "2021-02-28"},
	}
	for _, c := range casos {
		if g := SomarMeses(d(c.de), c.meses).Format("2006-01-02"); g != c.quando {
			t.Errorf("SomarMeses(%s, %d) = %s, esperava %s", c.de, c.meses, g, c.quando)
		}
	}
	if g := DiaNoMes(2027, time.February, 31).Format("2006-01-02"); g != "2027-02-28" {
		t.Errorf("DiaNoMes(31 em fevereiro) = %s", g)
	}
	if g := DiaNoMes(2027, time.March, 15).Format("2006-01-02"); g != "2027-03-15" {
		t.Errorf("DiaNoMes(15 em março) = %s", g)
	}
}

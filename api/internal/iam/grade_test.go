package iam

import (
	"strings"
	"testing"
	"time"
)

func faixa(g string, dia, h, m int) bool {
	return g[dia*GradeFaixas+(h*60+m)/30] == '1'
}

func TestGradeDeLegadoMeiaHoraSemArredondar(t *testing.T) {
	// seg a sex, 08:30 às 18:00, almoço 12:00 às 13:00
	g := GradeDeLegado(8*60+30, 12*60, 13*60, 18*60, 0b0111110)
	if !GradeValida(g) {
		t.Fatalf("grade inválida: %q", g)
	}
	casos := []struct {
		dia, h, m int
		want      bool
	}{
		{1, 8, 0, false}, {1, 8, 29, false}, {1, 8, 30, true}, {1, 11, 59, true}, {1, 12, 0, false}, {1, 12, 59, false},
		{1, 13, 0, true}, {1, 17, 59, true}, {1, 18, 0, false}, {0, 10, 0, false}, {6, 10, 0, false}, {5, 10, 0, true},
	}
	for _, c := range casos {
		if got := faixa(g, c.dia, c.h, c.m); got != c.want {
			t.Errorf("dia %d %02d:%02d = %v, esperava %v", c.dia, c.h, c.m, got, c.want)
		}
	}
}

func TestGradeLegadoSemprePadrao(t *testing.T) {
	g := GradeDeLegado(0, 12*60, 12*60, 23*60+59, 127)
	if g != GradeSempre {
		t.Fatalf("o padrão antigo (00:00 às 23:59, todos os dias) deve virar a grade cheia")
	}
	e, ia, fa, sa, dias := GradeLegado(g)
	if e != "00:00" || ia != "12:00" || fa != "12:00" || sa != "23:59" || dias != 127 {
		t.Fatalf("resumo = %s %s %s %s %d", e, ia, fa, sa, dias)
	}
}

// Horário antigo em meia hora -> grade -> resumo -> grade não muda nada.
func TestGradeIdaEVolta(t *testing.T) {
	g := GradeDeLegado(8*60+30, 12*60, 13*60+30, 17*60+30, 0b0111110)
	e, ia, fa, sa, dias := GradeLegado(g)
	if e != "08:30" || ia != "12:00" || fa != "13:30" || sa != "17:30" || dias != 0b0111110 {
		t.Fatalf("resumo = %s %s %s %s %b", e, ia, fa, sa, dias)
	}
	min := func(s string) int { h, m := 0, 0; _, _ = fmtSscan(s, &h, &m); return h*60 + m }
	if g2 := GradeDeLegado(min(e), min(ia), min(fa), min(sa), dias); g2 != g {
		t.Fatalf("ida e volta mudou a grade")
	}
}

func fmtSscan(s string, h, m *int) (int, error) {
	p := strings.SplitN(s, ":", 2)
	*h = int(p[0][0]-'0')*10 + int(p[0][1]-'0')
	*m = int(p[1][0]-'0')*10 + int(p[1][1]-'0')
	return 2, nil
}

func TestGradeMinutosForaDaMeiaHoraArredondamParaDentro(t *testing.T) {
	g := GradeDeLegado(8*60+15, 0, 0, 17*60+45, 0b0000010)
	if faixa(g, 1, 8, 0) || !faixa(g, 1, 8, 30) { // 08:00 começa antes da entrada: fora; 08:30 dentro
		t.Errorf("entrada 08:15 deveria abrir só a partir de 08:30")
	}
	if !faixa(g, 1, 17, 0) || faixa(g, 1, 17, 30) { // a faixa 17:30 passa da saída 17:45: fora
		t.Errorf("saída 17:45 deveria fechar a faixa 17:30")
	}
}

func TestGradeVirandoANoite(t *testing.T) {
	b := []byte(strings.Repeat("0", GradeTotal))
	for f := 44; f < 48; f++ { // sábado 22:00 às 24:00
		b[6*GradeFaixas+f] = '1'
	}
	for f := 0; f < 4; f++ { // domingo 00:00 às 02:00
		b[f] = '1'
	}
	g := string(b)
	loc := time.FixedZone("BRT", -3*3600)
	sab := time.Date(2026, 11, 28, 23, 40, 0, 0, loc)
	if !GradePermite(g, sab) || !GradePermite(g, sab.Add(30*time.Minute)) || GradePermite(g, sab.Add(2*time.Hour+30*time.Minute)) {
		t.Fatalf("a janela de sábado 22h a domingo 02h deve atravessar a meia-noite")
	}
	fim, ok := GradeFimDaJanela(g, sab)
	if !ok || !fim.Equal(time.Date(2026, 11, 29, 2, 0, 0, 0, loc)) {
		t.Fatalf("fim da janela = %v %v", fim, ok)
	}
	if _, ok := GradeFimDaJanela(GradeSempre, sab); ok {
		t.Fatalf("grade sempre aberta não tem fim")
	}
	if _, ok := GradeFimDaJanela(g, sab.Add(5*time.Hour)); ok {
		t.Fatalf("fora da janela não tem fim")
	}
}

func TestGradeVazia(t *testing.T) {
	g := strings.Repeat("0", GradeTotal)
	e, _, _, sa, dias := GradeLegado(g)
	if e != "00:00" || sa != "00:01" || dias != 0 || GradePermite(g, time.Now()) {
		t.Fatalf("grade vazia: %s %s %d", e, sa, dias)
	}
	if GradeValida(g[1:]) || GradeValida(g[:335]+"2") {
		t.Fatalf("grade inválida aceita")
	}
}

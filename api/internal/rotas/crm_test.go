package rotas

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSugerirFrequenciaPeloHistorico(t *testing.T) {
	casos := []struct {
		n, span int
		quer    string
	}{
		{0, 0, "mensal"}, {1, 0, "mensal"}, // sem histórico: o mais leve
		{5, 28, "semanal"},   // a cada 7 dias
		{4, 30, "semanal"},   // a cada 10 dias
		{4, 42, "quinzenal"}, // a cada 14 dias
		{3, 40, "quinzenal"}, // a cada 20 dias
		{3, 60, "mensal"},    // a cada 30 dias
	}
	for _, c := range casos {
		if got := sugerirFrequencia(c.n, c.span); got != c.quer {
			t.Errorf("n=%d span=%d: %s, esperado %s", c.n, c.span, got, c.quer)
		}
	}
}

func TestSegundaDe(t *testing.T) {
	for _, d := range []string{"2026-11-16", "2026-11-18", "2026-11-22"} { // segunda, quarta e domingo da mesma semana
		if got := fmtData(segundaDe(dataDe(d))); got != "2026-11-16" {
			t.Errorf("%s: segunda %s", d, got)
		}
	}
	if got := fmtData(segundaDe(time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC))); got != "2026-11-23" {
		t.Errorf("segunda: %s", got)
	}
}

func TestMelhorPosicaoEntreDuasParadas(t *testing.T) {
	norte := func(m float64) *Ponto { return &Ponto{Lat: -12.97 + m/111200, Lng: -38.50} }
	id := func() uuid.UUID { return uuid.New() }
	ps := []paradaOrd{{id: id(), ponto: norte(0)}, {id: id(), ponto: norte(1000)}}
	if got := melhorPosicao(ps, *norte(500)); got != 1 {
		t.Errorf("no meio: %d, esperado 1", got)
	}
	if got := melhorPosicao(ps, *norte(2000)); got != 2 {
		t.Errorf("depois da última: %d, esperado 2", got)
	}
	// a primeira já foi feita: o cliente novo não entra antes dela
	ps[0].feita = true
	if got := melhorPosicao(ps, *norte(-300)); got < 1 {
		t.Errorf("antes da visita feita: %d", got)
	}
	// sem nenhum ponto no mapa: no fim
	if got := melhorPosicao([]paradaOrd{{id: id()}, {id: id()}}, *norte(10)); got != 2 {
		t.Errorf("sem pontos: %d", got)
	}
}

func TestLinkWhatsApp(t *testing.T) {
	casos := map[[2]string]string{
		{"(71) 98888-7777", ""}:   "https://wa.me/5571988887777",
		{"", "7133334444"}:        "https://wa.me/557133334444",
		{"+55 71 98888-7777", ""}: "https://wa.me/5571988887777",
		{"", ""}:                  "",
		{"123", ""}:               "",
	}
	for in, quer := range casos {
		if got := linkWhatsApp(in[0], in[1]); got != quer {
			t.Errorf("%v: %q, esperado %q", in, got, quer)
		}
	}
}

package sincronia

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
)

func TestLerCursor(t *testing.T) {
	ate := "2026-12-01T10:00:00.123456789Z"
	id := uuid.New()
	apos := "2026-12-01T09:00:00Z|" + id.String()
	casos := []struct {
		nome         string
		sinc         bool
		ate, apos    string
		erros        []string
		temAte       bool
		primeira     bool
		aposTsValido bool
	}{
		{"sem sincronizar ignora tudo", false, "lixo", "lixo", nil, false, false, false},
		{"sem sincronizar com apos vazio é primeira", false, "", "", nil, false, true, false},
		{"primeira página sem ate", true, "", "", nil, false, true, false},
		{"primeira página com ate", true, ate, "", nil, true, true, false},
		{"página seguinte válida", true, ate, apos, nil, true, false, true},
		{"ate inválido", true, "ontem", "", []string{"ate"}, true, true, false},
		{"apos sem barra", true, ate, "2026-12-01T09:00:00Z", []string{"apos"}, true, false, false},
		{"apos com uuid ruim", true, ate, "2026-12-01T09:00:00Z|nao-e-uuid", []string{"apos"}, true, false, false},
		{"apos com data ruim", true, ate, "hoje|" + id.String(), []string{"apos"}, true, false, false},
		{"apos sem ate", true, "", apos, []string{"apos"}, false, false, true},
		{"ate e apos inválidos", true, "x", "y", []string{"ate", "apos"}, true, false, false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			campos := apperr.Fields{}
			cur := LerCursor(c.sinc, c.ate, c.apos, campos)
			if len(campos) != len(c.erros) {
				t.Fatalf("campos com erro = %v, esperava %v", campos, c.erros)
			}
			for _, e := range c.erros {
				if campos[e] == "" {
					t.Errorf("faltou erro em %q: %v", e, campos)
				}
			}
			if cur.Primeira != c.primeira {
				t.Errorf("Primeira = %v", cur.Primeira)
			}
			if (cur.Ate != nil) != c.temAte {
				t.Errorf("Ate = %v, temAte esperado %v", cur.Ate, c.temAte)
			}
			if c.aposTsValido && (cur.AposTs.IsZero() || cur.AposID != id) {
				t.Errorf("apos não foi lido: %v %v", cur.AposTs, cur.AposID)
			}
		})
	}
}

func TestProximoELerCursorIdaEVolta(t *testing.T) {
	id := uuid.New()
	locais := []string{"UTC", "America/Sao_Paulo", "Asia/Tokyo"}
	for _, l := range locais {
		loc, err := time.LoadLocation(l)
		if err != nil {
			t.Skipf("sem tzdata %s: %v", l, err)
		}
		ts := time.Date(2026, 12, 4, 15, 30, 45, 123456789, loc)
		prox := Proximo(ts, id)
		ate := "2026-12-04T20:00:00Z"
		campos := apperr.Fields{}
		cur := LerCursor(true, ate, prox, campos)
		if len(campos) != 0 {
			t.Fatalf("%s: %v (cursor %q)", l, campos, prox)
		}
		if !cur.AposTs.Equal(ts) || cur.AposID != id {
			t.Errorf("%s: voltou %v %v, esperava %v %v", l, cur.AposTs, cur.AposID, ts, id)
		}
		if cur.Primeira {
			t.Errorf("%s: página seguinte não é primeira", l)
		}
	}
	if got := Proximo(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), id); got != "2026-01-02T03:04:05Z|"+id.String() {
		t.Errorf("formato inesperado: %q", got)
	}
}

func TestSegundos(t *testing.T) {
	if got := segundos(Folga); got != "10 seconds" {
		t.Errorf("segundos(Folga) = %q", got)
	}
	if got := segundos(FolgaCega); got != "600 seconds" {
		t.Errorf("segundos(FolgaCega) = %q", got)
	}
}

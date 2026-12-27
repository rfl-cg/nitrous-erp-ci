package br

import (
	"reflect"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// DUP-262: só segue para o filtro a data que o ParseData aceita; a recusada volta vazia e marca o campo dela.
func TestPeriodoAceito(t *testing.T) {
	casos := []struct {
		de, ate, querDe, querAte string
		campos                   apperr.Fields
	}{
		{"", "", "", "", apperr.Fields{}},
		{"2026-11-01", "", "2026-11-01", "", apperr.Fields{}},
		{"", "2026-11-30", "", "2026-11-30", apperr.Fields{}},
		{"2026-11-01", "2026-11-30", "2026-11-01", "2026-11-30", apperr.Fields{}},
		{"01/11/2026", "2026-11-30", "", "2026-11-30", apperr.Fields{"de": MsgDataInvalida}},
		{"2026-11-01", "2026-11-31", "2026-11-01", "", apperr.Fields{"ate": MsgDataInvalida}},
		{"x", " 2026-11-30", "", "", apperr.Fields{"de": MsgDataInvalida, "ate": MsgDataInvalida}},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		de, ate := PeriodoAceito(f, c.de, c.ate)
		if de != c.querDe || ate != c.querAte || !reflect.DeepEqual(f, c.campos) {
			t.Errorf("PeriodoAceito(%q, %q) = %q, %q, %v", c.de, c.ate, de, ate, f)
		}
	}
}

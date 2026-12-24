package db

import "testing"

func TestDirecao(t *testing.T) {
	if got := Direcao(true); got != "DESC" {
		t.Errorf("Direcao(true) = %q, queria DESC", got)
	}
	if got := Direcao(false); got != "ASC" {
		t.Errorf("Direcao(false) = %q, queria ASC", got)
	}
}

func TestDirecaoDe(t *testing.T) {
	for in, want := range map[string]string{"desc": "DESC", "DESC": "DESC", "Desc": "DESC", "asc": "ASC", "ASC": "ASC", "": "ASC", "x": "ASC", "desc; DROP TABLE x": "ASC", " desc": "ASC"} {
		if got := DirecaoDe(in); got != want {
			t.Errorf("DirecaoDe(%q) = %q, queria %q", in, got, want)
		}
	}
}

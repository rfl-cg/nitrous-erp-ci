package num

import (
	"testing"

	"github.com/google/uuid"
)

// DUP-129: Val, ValOu, Ptr e IgualPtr dão a mesma resposta das cópias que substituíram, inclusive para nil.
func TestValEValOu(t *testing.T) {
	txt, id, ligado := "oi", uuid.New(), true
	var nuloTxt *string
	var nuloID *uuid.UUID
	var nuloBool *bool

	if Val(nuloTxt) != "" || Val(&txt) != "oi" || Str(nuloTxt) != "" || Str(&txt) != "oi" {
		t.Error("Val/Str de texto")
	}
	if Val(nuloID) != uuid.Nil || Val(&id) != id {
		t.Error("Val de UUID")
	}
	if Val(nuloBool) || !Val(&ligado) {
		t.Error("Val de bool")
	}
	outro := uuid.New()
	if ValOu(nuloID, outro) != outro || ValOu(&id, outro) != id {
		t.Error("ValOu de UUID")
	}
	if ValOu(nuloTxt, "padrão") != "padrão" || ValOu(&txt, "padrão") != "oi" {
		t.Error("ValOu de texto")
	}
	vazio := ""
	if ValOu(&vazio, "padrão") != "" {
		t.Error("ValOu não troca o valor vazio de um ponteiro não nil")
	}
}

func TestPtr(t *testing.T) {
	n := 3
	p := Ptr(n)
	if p == nil || *p != 3 {
		t.Fatalf("Ptr(3) = %v", p)
	}
	n = 9
	if *p != 3 {
		t.Error("Ptr deve apontar para uma cópia")
	}
	if p2 := Ptr(n); p2 == p {
		t.Error("cada chamada devolve um ponteiro novo")
	}
	if p := Ptr(false); p == nil || *p {
		t.Error("Ptr(false)")
	}
	if p := Ptr(uuid.Nil); p == nil || *p != uuid.Nil {
		t.Error("Ptr do UUID zerado não é nil")
	}
}

func TestIgualPtr(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	a2 := a
	casos := []struct {
		nome string
		x, y *uuid.UUID
		quer bool
	}{
		{"nil e nil", nil, nil, true},
		{"nil e valor", nil, &a, false},
		{"valor e nil", &a, nil, false},
		{"mesmo valor, ponteiros diferentes", &a, &a2, true},
		{"valores diferentes", &b, &c, false},
		{"nil e UUID zerado", nil, Ptr(uuid.Nil), false},
	}
	for _, c := range casos {
		if got := IgualPtr(c.x, c.y); got != c.quer {
			t.Errorf("%s: %v, queria %v", c.nome, got, c.quer)
		}
	}
	s1, s2 := "a", "a"
	if !IgualPtr(&s1, &s2) || IgualPtr(&s1, Ptr("b")) || IgualPtr[string](nil, &s1) || !IgualPtr[string](nil, nil) {
		t.Error("IgualPtr de texto")
	}
	t1, f1 := true, false
	if IgualPtr(&t1, &f1) || !IgualPtr(&t1, Ptr(true)) || IgualPtr[bool](nil, &f1) {
		t.Error("IgualPtr de bool")
	}
}

func TestIDsEMapaOuVazio(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	id := func(v uuid.UUID) uuid.UUID { return v }
	if IDs(nil, id) == nil {
		t.Fatal("lista vazia virou NULL")
	}
	if got := IDs([]uuid.UUID{b, a, b}, id); len(got) != 3 || got[0] != b || got[1] != a || got[2] != b {
		t.Fatal(got)
	}
	if MapaOuVazio(nil) == nil || MapaOuVazio(map[string]any{"x": 1})["x"] != 1 {
		t.Fatal("campos extras incorretos")
	}
}

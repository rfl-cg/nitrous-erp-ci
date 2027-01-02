package db

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
)

func TestIDFiltro(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	for _, c := range []struct {
		entrada string
		ok      bool
		erro    bool
	}{
		{id.String(), true, false},
		{"  " + id.String() + " ", true, false},
		{"", false, false},
		{"   ", false, false},
		{"todas", false, false}, // sentinela declarada
		{"abc", false, true},
		{"sem", false, true}, // só é sentinela quando quem chama declara
		{id.String()[:20], false, true},
	} {
		f := apperr.Fields{}
		got, ok := IDFiltro(f, "pessoa_id", c.entrada, TodasAsLojas)
		if ok != c.ok || (f["pessoa_id"] != "") != c.erro || (ok && got != id) {
			t.Errorf("IDFiltro(%q) = %v, %v, erros %v", c.entrada, got, ok, f)
		}
	}
}

func TestIDsFiltro(t *testing.T) {
	a, b := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	f := apperr.Fields{}
	if got := IDsFiltro(f, "ids", a.String()+", "+b.String()+","); !slices.Equal(got, []uuid.UUID{a, b}) || f.Err() != nil {
		t.Fatalf("lista válida: %v %v", got, f)
	}
	if got := IDsFiltro(f, "ids", ""); len(got) != 0 || f.Err() != nil {
		t.Fatalf("lista vazia: %v %v", got, f)
	}
	for _, so := range []string{",", " , ,", " "} {
		if got := IDsFiltro(f, "ids", so); !slices.Equal(got, []uuid.UUID{uuid.Nil}) || f.Err() != nil {
			t.Fatalf("só separadores %q não pode virar lista sem filtro: %v %v", so, got, f)
		}
	}
	if IDsFiltro(f, "ids", a.String()+",abc"); f["ids"] != MsgIDFiltro {
		t.Fatalf("um pedaço ruim precisa ser recusado: %v", f)
	}
}

func TestNumeroEOpcaoFiltro(t *testing.T) {
	f := apperr.Fields{}
	if n, ok := NumeroFiltro(f, "numero", " 42 "); !ok || n != 42 {
		t.Fatalf("número: %d %v", n, ok)
	}
	if _, ok := NumeroFiltro(f, "numero", ""); ok || f.Err() != nil {
		t.Fatalf("vazio não filtra nem erra: %v", f)
	}
	OpcaoFiltro(f, "situacao", "", "a", "b")
	OpcaoFiltro(f, "situacao", "b", "a", "b")
	if f.Err() != nil {
		t.Fatalf("opção válida: %v", f)
	}
	NumeroFiltro(f, "numero", "12a")
	OpcaoFiltro(f, "situacao", "c", "a", "b")
	if f["numero"] != MsgNumeroFiltro || f["situacao"] != "Valor inválido. Use a, b." {
		t.Fatalf("erros: %v", f)
	}
}

// Um id ilegível não entra no WHERE, e quem chama recebe o campo (pelo nome da coluna, sem o apelido) para recusar o pedido.
func TestAddIDsDevolveOsCamposInvalidos(t *testing.T) {
	c := &Condicoes{}
	f := c.AddIDs(ColID{Col: "l.pessoa_id", ID: "abc"}, ColID{Col: "l.origem_id", ID: ""})
	if f["pessoa_id"] != MsgIDFiltro || len(f) != 1 || len(c.Onde) != 0 || f.Err() == nil {
		t.Fatalf("campos %v, onde %v", f, c.Onde)
	}
}

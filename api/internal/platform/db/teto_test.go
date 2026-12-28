package db

import (
	"context"
	"testing"
)

func TestTeto(t *testing.T) {
	for _, c := range []struct {
		n, teto int
		corta   bool
		len     int
	}{{2, 3, false, 2}, {3, 3, false, 3}, {4, 3, true, 3}, {5, 0, false, 5}} {
		l := make([]int, c.n)
		out, cortou := Teto(l, c.teto)
		if cortou != c.corta || len(out) != c.len {
			t.Errorf("n=%d teto=%d: cortou=%v len=%d", c.n, c.teto, cortou, len(out))
		}
	}
}

func TestTetoListaMarcaOSinal(t *testing.T) {
	ctx, s := ComSinalTeto(context.Background())
	if out := TetoLista(ctx, "x", []int{1, 2, 3}, 3); len(out) != 3 || s.Truncada() || s.Cabecalho() != "" || s.Aviso() != "" {
		t.Fatal("no teto exato não corta")
	}
	if out := TetoLista(ctx, "x", []int{1, 2, 3, 4}, 3); len(out) != 3 || !s.Truncada() || s.Cabecalho() != "3" {
		t.Fatal("acima do teto corta e marca")
	}
	if s.Aviso() != "Exibindo apenas os primeiros 3 registros (há mais): refine os filtros." {
		t.Fatal(s.Aviso())
	}
	TetoLista(context.Background(), "sem sinal", []int{1, 2}, 1) // não pode entrar em pânico
}

// Duas listas cortadas na mesma chamada, em tetos diferentes: o cabeçalho e o aviso dizem o menor, em qualquer ordem.
func TestSinalTetoGuardaOMenor(t *testing.T) {
	for _, tetos := range [][2]int{{200, 1000}, {1000, 200}} {
		ctx, s := ComSinalTeto(context.Background())
		for _, teto := range tetos {
			TetoLista(ctx, "x", make([]int, teto+1), teto)
		}
		if s.Cabecalho() != "200" || s.Aviso() != "Exibindo apenas os primeiros 200 registros (há mais): refine os filtros." {
			t.Fatalf("%v: cabeçalho %q, aviso %q", tetos, s.Cabecalho(), s.Aviso())
		}
	}
}

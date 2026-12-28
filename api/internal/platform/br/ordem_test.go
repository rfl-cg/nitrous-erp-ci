package br

import (
	"cmp"
	"slices"
	"testing"
)

func TestCompararNomeOrdemDoPortugues(t *testing.T) {
	nomes := []string{"Édson", "bruno", "Zeca", "Ana", "álvaro", "Çelso", "zé", "Cida"}
	slices.SortFunc(nomes, CompararNome)
	quer := []string{"álvaro", "Ana", "bruno", "Çelso", "Cida", "Édson", "zé", "Zeca"}
	if !slices.Equal(nomes, quer) {
		t.Fatalf("ordem = %v, queria %v", nomes, quer)
	}
}

func TestCompararTextoIgnoraAcentoECaixa(t *testing.T) {
	casos := []struct {
		a, b string
		quer int
	}{
		{"Loja", "loja", 0},
		{"Ação", "acao", 0},
		{"Álvaro", "Zé", -1},
		{"Zé", "Álvaro", 1},
		{"bruno", "Zeca", -1},
		{"", "a", -1},
		{"10", "9", -1},
	}
	for _, c := range casos {
		if got := CompararTexto(c.a, c.b); got != c.quer {
			t.Errorf("CompararTexto(%q, %q) = %d, queria %d", c.a, c.b, got, c.quer)
		}
	}
}

func TestCompararNomeDesempataPeloOriginal(t *testing.T) {
	if CompararNome("Ana", "Ana") != 0 {
		t.Fatal("iguais devem empatar")
	}
	if CompararNome("Ana", "ana") == 0 || CompararNome("Ana", "ana") != -CompararNome("ana", "Ana") {
		t.Fatal("só a caixa difere: o desempate tem que ser total e simétrico")
	}
	if CompararNome("Jose", "José") == 0 {
		t.Fatal("só o acento difere: o desempate tem que ser total")
	}
}

// O caminho só ASCII (sem alocar) tem que dar o mesmo resultado que a comparação com acento tirado.
func TestCompararTextoCaminhoASCIIIgualAoCompleto(t *testing.T) {
	textos := []string{"", "a", "A", "ab", "Ab", "aB", "abc", "ABC", "Zeca", "zeca", "zé", "ze", "ZÉ", "z", "Z0", "z9", "Çelso", "celso", "Ñandú", "nandu", "é", "é", "é", "a b", "a-b", "a1", "aé", "ae", "AÉ"}
	for _, a := range textos {
		for _, b := range textos {
			quer := cmp.Compare(dobra(a), dobra(b))
			if got := CompararTexto(a, b); got != quer {
				t.Errorf("CompararTexto(%q, %q) = %d, queria %d", a, b, got, quer)
			}
		}
	}
}

func TestCompararTextoAcentoCombinante(t *testing.T) {
	if CompararTexto("é", "é") != 0 || CompararTexto("Ñandú", "nandu") != 0 || CompararTexto("Çelso", "Celso") != 0 {
		t.Fatal("acento combinante (NFD) e pré-composto têm que empatar com a letra sem acento")
	}
	if CompararTexto("Ñ", "O") >= 0 || CompararTexto("", "") != 0 {
		t.Fatal("«Ñ» vem antes de «O» e vazio empata com vazio")
	}
}

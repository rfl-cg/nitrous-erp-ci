package segredo

import (
	"strings"
	"testing"
)

// ROB-80: o anel é montado (e o erro escolhido) em ordem crescente do id da chave; antes a ordem do `map` era sorteada.
func TestNovoAnelErroSempreDaMenorChave(t *testing.T) {
	boa := chaveAleatoria(t)
	for range 100 {
		chaves := map[byte][]byte{1: boa, 3: []byte("curta"), 5: []byte("curta"), 7: []byte("curta"), 9: boa}
		_, err := NovoAnel(1, chaves)
		if err == nil || !strings.Contains(err.Error(), "chave de id 3:") {
			t.Fatalf("erro = %v, quer o da chave de id 3", err)
		}
	}
	// o id 0 sempre vence as chaves curtas de id maior, porque o menor id é visto primeiro
	for range 100 {
		_, err := NovoAnel(1, map[byte][]byte{0: boa, 2: []byte("curta"), 4: []byte("curta")})
		if err == nil || !strings.Contains(err.Error(), "id 0") {
			t.Fatalf("erro = %v, quer o do id 0", err)
		}
	}
}

func TestDerivarMantemTodasAsChavesDoAnel(t *testing.T) {
	c, err := NovoAnel(2, map[byte][]byte{1: chaveAleatoria(t), 2: chaveAleatoria(t), 3: chaveAleatoria(t), 4: chaveAleatoria(t)})
	if err != nil {
		t.Fatal(err)
	}
	for range 100 {
		d, err := c.Derivar("nitrous-teste")
		if err != nil {
			t.Fatal(err)
		}
		if len(d.anel) != 4 || d.atual != 2 {
			t.Fatalf("anel derivado = %d chaves, atual %d", len(d.anel), d.atual)
		}
	}
}

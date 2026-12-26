package db

import (
	"fmt"
	"math"
	"testing"
)

// janelaAntiga é a regra que as listas escreviam à mão (LIMIT %d OFFSET %d com (page-1)*per).
func janelaAntiga(page, per, padrao, teto int) string {
	if per <= 0 || (teto > 0 && per > teto) {
		per = padrao
	}
	if page <= 0 {
		page = 1
	}
	return fmt.Sprintf(" LIMIT %d OFFSET %d", per, (page-1)*per)
}

func TestJanelaIgualAoLiteralAntigo(t *testing.T) {
	for _, teto := range []int{0, 100, 200, 500} {
		for _, page := range []int{-3, 0, 1, 2, 7} {
			for _, per := range []int{-1, 0, 1, 25, 100, 501, 1000} {
				got := NovaJanela(page, per, 20, teto).SQL()
				if want := janelaAntiga(page, per, 20, teto); got != want {
					t.Errorf("page=%d per=%d teto=%d: %q, esperado %q", page, per, teto, got, want)
				}
			}
		}
	}
}

func TestJanelaPadroesETetos(t *testing.T) {
	if j := NovaJanela(0, 0, 25, 500); j != (Janela{1, 25}) {
		t.Fatalf("%+v", j)
	}
	if j := NovaJanela(2, 501, 50, 500); j != (Janela{2, 50}) {
		t.Fatalf("acima do teto vira o padrão: %+v", j)
	}
	if j := NovaJanela(2, 500, 50, 500); j.Per != 500 || j.Offset() != 500 {
		t.Fatalf("no teto vale: %+v", j)
	}
	if j := NovaJanela(3, 5000, 50, 0); j.Per != 5000 {
		t.Fatalf("teto 0 = sem teto: %+v", j)
	}
}

func TestJanelaPaginaEnormeNaoEstoura(t *testing.T) {
	j := NovaJanela(math.MaxInt, 500, 25, 500)
	if o := j.Offset(); o <= 0 {
		t.Fatalf("offset negativo ou zero: %d", o)
	}
	if got := (Janela{Page: 1, Per: 0}).Offset(); got != 0 {
		t.Fatalf("%d", got)
	}
}

// TestJanelaFamiliasDaLimpeza confere, para cada família de lista trocada em DUP-32b, que o fragmento novo é igual ao
// literal antigo com o padrão e o teto próprios dela (estoque 500, vendas 200, funcionários sem teto, campo 100/500).
func TestJanelaFamiliasDaLimpeza(t *testing.T) {
	familias := []struct {
		nome         string
		padrao, teto int
	}{
		{"estoque", 20, 500},
		{"vendas", 20, 200},
		{"funcionarios", 20, 0},
		{"campo", 100, 500},
		// DUP-32c: financeiro e fiscal.
		{"financeiro-200", 20, 200},
		{"financeiro-500", 20, 500},
		{"extrato-linhas", 50, 200},
		{"cartoes", 50, 0},
		// DUP-32d: o resto das listas.
		{"fixo-25-200", 25, 200},
		{"fixo-25-sem-teto", 25, 0},
		{"fixo-25-100", 25, 100},
		{"fixo-25-500", 25, 500},
		{"fixo-50-200", 50, 200},
		{"fixo-50-100", 50, 100},
		{"fixo-50-sem-teto", 50, 0},
		{"fixo-100-500", 100, 500},
		{"fixo-20-sem-teto", 20, 0},
	}
	for _, f := range familias {
		for _, page := range []int{0, 1, 2} {
			for _, per := range []int{0, 25, f.teto + 1, 1000} {
				got := NovaJanela(page, per, f.padrao, f.teto).SQL()
				want := janelaAntiga(page, per, f.padrao, f.teto)
				if got != want {
					t.Errorf("%s page=%d per=%d: %q != %q", f.nome, page, per, got, want)
				}
			}
		}
	}
}

// janelaAntigaParam é o par (SQL, args) que as listas montavam com `LIMIT $n OFFSET $n+1` e (page-1)*per.
func janelaAntigaParam(page, per, padrao, teto, pos int) (string, []any) {
	if per <= 0 || (teto > 0 && per > teto) {
		per = padrao
	}
	if page <= 0 {
		page = 1
	}
	return fmt.Sprintf(" LIMIT $%d OFFSET $%d", pos, pos+1), []any{per, (page - 1) * per}
}

func TestJanelaSQLParamIgualAoAntigo(t *testing.T) {
	for _, pos := range []int{1, 7} {
		for _, teto := range []int{0, 200, 500} {
			for _, page := range []int{-1, 0, 1, 3} {
				for _, per := range []int{0, 10, 201, 501} {
					gs, ga := NovaJanela(page, per, 20, teto).SQLParam(pos)
					ws, wa := janelaAntigaParam(page, per, 20, teto, pos)
					if gs != ws || fmt.Sprint(ga) != fmt.Sprint(wa) {
						t.Errorf("pos=%d teto=%d page=%d per=%d: %q %v != %q %v", pos, teto, page, per, gs, ga, ws, wa)
					}
				}
			}
		}
	}
}

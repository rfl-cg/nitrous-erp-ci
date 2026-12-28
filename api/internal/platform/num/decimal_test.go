package num

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Cópias antigas (DUP-25), mantidas só aqui para provar que a troca não mudou a saída nas entradas de borda.
func decComVirgulaAntigo(s string) decimal.Decimal { // conversa, fiscal/notas, contabilidade
	d, err := decimal.NewFromString(strings.ReplaceAll(strings.TrimSpace(s), ",", "."))
	if err != nil {
		return decimal.Zero
	}
	return d
}

func decEstritoAntigo(s string) decimal.Decimal { // ibscbs, pacote, painel, notasservico, iaresumo, carteira_risco
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero
	}
	return d
}

var entradasDec = []string{"", " ", "1,5", "1.5", "1.234,56", "1,234.56", "1,2,3", "lixo", "-3,25", " 7.5 ", "0", "1e3", "12abc", ",5", ".5", "1."}

func TestDecOuZero_IgualAsCopiasComVirgula(t *testing.T) {
	for _, in := range entradasDec {
		if a, b := DecOuZero(in), decComVirgulaAntigo(in); !a.Equal(b) {
			t.Errorf("DecOuZero(%q)=%s, cópia antiga=%s", in, a, b)
		}
	}
}

// Nas cópias estritas só mudam as entradas que antes viravam zero por espaço ou vírgula (dado de máquina não tem as duas).
func TestDecOuZero_ConcordaComAsEstritasNoQueElasAceitavam(t *testing.T) {
	for _, in := range entradasDec {
		antigo := decEstritoAntigo(in)
		if antigo.IsZero() && !strings.ContainsAny(in, ", ") {
			continue
		}
		if !antigo.IsZero() && !DecOuZero(in).Equal(antigo) {
			t.Errorf("DecOuZero(%q)=%s, estrita=%s", in, DecOuZero(in), antigo)
		}
	}
	if !DecOuZero(" 7.5 ").Equal(decimal.RequireFromString("7.5")) || !DecOuZero("1,5").Equal(decimal.RequireFromString("1.5")) {
		t.Fatal("espaço e vírgula devem ser aceitos")
	}
}

// DUP-207: os 30 pontos de `x, _ := decimal.NewFromString(texto)` que viraram DecOuZero leem coluna numeric ou JSON do sistema;
// para o que o sistema grava (sem espaço nem vírgula) o resultado é o de antes, inclusive para vazio e lixo (zero).
func TestDecOuZero_IgualANewFromStringDescartandoOErroNoQueOSistemaGrava(t *testing.T) {
	for _, in := range []string{"0", "12.50", "", "abc", "1.234", "-3.250", "1000000.000000", "0.0001"} {
		antigo, _ := decimal.NewFromString(in)
		if got := DecOuZero(in); !got.Equal(antigo) || got.String() != antigo.String() {
			t.Errorf("DecOuZero(%q)=%s, NewFromString descartando o erro=%s", in, got, antigo)
		}
	}
}

func TestUnicos(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	casos := []struct{ in, want []uuid.UUID }{
		{nil, []uuid.UUID{}}, {[]uuid.UUID{a}, []uuid.UUID{a}}, {[]uuid.UUID{b, a, b, c, a}, []uuid.UUID{b, a, c}},
	}
	for _, c := range casos {
		got := Unicos(c.in)
		if got == nil || len(got) != len(c.want) {
			t.Fatalf("Unicos(%v)=%v, esperava %v", c.in, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("Unicos(%v)=%v, esperava %v", c.in, got, c.want)
			}
		}
	}
	if s := Unicos([]string{"x", "y", "x"}); len(s) != 2 || s[0] != "x" || s[1] != "y" {
		t.Fatalf("Unicos genérico: %v", s)
	}
}

// DUP-183: vendas e relatórios trocaram `x, _ := decimal.NewFromString(texto)` por DecOuZero. O que o sistema grava (ponto decimal,
// vazio) dá o mesmo número de antes; só vírgula e espaço, que o sistema não grava, passam a ser lidos em vez de virar zero.
func TestDecOuZero_TabelaDoDUP183(t *testing.T) {
	casos := []struct {
		nome, in, quer string
		igualAoAntigo  bool // NewFromString dava o mesmo número
	}{
		{"ponto", "12.50", "12.50", true},
		{"ponto negativo", "-3.25", "-3.25", true},
		{"zero", "0", "0", true},
		{"vazio", "", "0", true},
		{"lixo", "lixo", "0", true},
		{"só espaços", "   ", "0", true},
		{"vírgula", "1,5", "1.5", false},
		{"espaços ao redor", " 7.5 ", "7.5", false},
		{"ponto e vírgula juntos é lixo", "1.234,56", "0", true},
	}
	for _, c := range casos {
		got := DecOuZero(c.in)
		if !got.Equal(decimal.RequireFromString(c.quer)) {
			t.Errorf("%s: DecOuZero(%q)=%s, quer %s", c.nome, c.in, got, c.quer)
		}
		antigo, _ := decimal.NewFromString(c.in)
		if c.igualAoAntigo != got.Equal(antigo) {
			t.Errorf("%s: igual ao NewFromString = %v, quer %v (antigo %s, novo %s)", c.nome, got.Equal(antigo), c.igualAoAntigo, antigo, got)
		}
	}
}

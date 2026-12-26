package estoque

import (
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
)

// TEST-115: repartirLotes (transferência em trânsito): o que o destino recebe, por lote, e o que fica na origem.

func lotesDe(ids []uuid.UUID, qtds ...string) []movimento.LoteQtd {
	out := make([]movimento.LoteQtd, len(qtds))
	for i, q := range qtds {
		out[i] = movimento.LoteQtd{LoteID: ids[i], Qtd: d(q)}
	}
	return out
}

func confereLotes(t *testing.T, nome string, got []movimento.LoteQtd, ids []uuid.UUID, quer ...string) {
	t.Helper()
	if len(got) != len(quer)/2 {
		t.Errorf("%s: %d lotes %+v, queria %d", nome, len(got), got, len(quer)/2)
		return
	}
	for i := range got {
		var idx int
		switch quer[2*i] {
		case "A":
			idx = 0
		case "B":
			idx = 1
		case "C":
			idx = 2
		}
		if got[i].LoteID != ids[idx] || !got[i].Qtd.Equal(d(quer[2*i+1])) {
			t.Errorf("%s: posição %d: lote %v qtd %s; queria %s %s", nome, i, got[i].LoteID, got[i].Qtd, quer[2*i], quer[2*i+1])
		}
	}
}

func TestRepartirLotes(t *testing.T) {
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	casos := []struct {
		nome        string
		lotes       []string
		qtd         string
		dentro, res []string // pares «lote, quantidade»
	}{
		{"corta no meio do segundo lote", []string{"5", "5"}, "7", []string{"A", "5", "B", "2"}, []string{"B", "3"}},
		{"exatamente o primeiro lote", []string{"5", "5"}, "5", []string{"A", "5"}, []string{"B", "5"}},
		{"exatamente o total", []string{"5", "5"}, "10", []string{"A", "5", "B", "5"}, nil},
		{"menos que o primeiro lote", []string{"5", "5"}, "2", []string{"A", "2"}, []string{"A", "3", "B", "5"}},
		{"quantidade zero: tudo fica no resto", []string{"5", "5"}, "0", nil, []string{"A", "5", "B", "5"}},
		{"acima do total: a sobra acompanha o último lote", []string{"5", "5"}, "12", []string{"A", "5", "B", "7"}, nil},
		{"três lotes, corta no terceiro", []string{"2", "3", "4"}, "6", []string{"A", "2", "B", "3", "C", "1"}, []string{"C", "3"}},
		{"fração", []string{"1.5", "1.5"}, "2.25", []string{"A", "1.5", "B", "0.75"}, []string{"B", "0.75"}},
		{"um lote só, acima", []string{"3"}, "4", []string{"A", "4"}, nil},
		{"lote com quantidade zero é ignorado", []string{"0", "5"}, "2", []string{"B", "2"}, []string{"B", "3"}},
	}
	for _, c := range casos {
		entrada := lotesDe(ids, c.lotes...)
		dentro, resto := repartirLotes(entrada, d(c.qtd))
		confereLotes(t, c.nome+" (dentro)", dentro, ids, c.dentro...)
		confereLotes(t, c.nome+" (resto)", resto, ids, c.res...)
		for i, q := range c.lotes { // a entrada não é alterada
			if !entrada[i].Qtd.Equal(d(q)) {
				t.Errorf("%s: a entrada mudou: %+v", c.nome, entrada)
			}
		}
	}
}

// Sem lotes guardados (produto sem controle de lote) a função devolve tudo vazio; a quantidade recebida entra no destino sem lote.
// Não é defeito: não há lote a quem atribuir a sobra, e Aplicar aceita a entrada sem lotes.
func TestRepartirLotesSemLotesNaoAtribuiNada(t *testing.T) {
	for _, q := range []string{"0", "5"} {
		dentro, resto := repartirLotes(nil, d(q))
		if len(dentro) != 0 || len(resto) != 0 {
			t.Errorf("qtd %s: dentro %+v resto %+v", q, dentro, resto)
		}
		dentro, resto = repartirLotes([]movimento.LoteQtd{}, d(q))
		if len(dentro) != 0 || len(resto) != 0 {
			t.Errorf("lista vazia, qtd %s: dentro %+v resto %+v", q, dentro, resto)
		}
	}
}

// Dentro + resto sempre soma o que estava guardado (quando a quantidade não passa do total).
func TestRepartirLotesConservaOTotal(t *testing.T) {
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	total := d("9")
	for _, q := range []string{"0", "0.5", "3", "4.25", "8.999", "9"} {
		dentro, resto := repartirLotes(lotesDe(ids, "3", "4", "2"), d(q))
		soma := decimal.Zero
		for _, l := range append(dentro, resto...) {
			soma = soma.Add(l.Qtd)
		}
		if !soma.Equal(total) {
			t.Errorf("qtd %s: dentro+resto = %s, queria %s", q, soma, total)
		}
		somaDentro := decimal.Zero
		for _, l := range dentro {
			somaDentro = somaDentro.Add(l.Qtd)
		}
		if !somaDentro.Equal(d(q)) {
			t.Errorf("qtd %s: dentro = %s", q, somaDentro)
		}
	}
}

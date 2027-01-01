package estoque

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// EST-06c: a regra da cobertura por classe e da lista de atrasados.
func TestCoberturaDeClassesEAtrasados(t *testing.T) {
	agora := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	dias := func(n int) *time.Time { d := agora.AddDate(0, 0, -n); return &d }
	cfg := CiclicaConfig{FreqADias: 30, FreqBDias: 90, FreqCDias: 180}
	linhas := []linhaCobertura{
		{id: uuid.New(), nome: "A no prazo", classe: "A", ultima: dias(10)},
		{id: uuid.New(), nome: "A atrasado", classe: "A", ultima: dias(40)},
		{id: uuid.New(), nome: "B no prazo", classe: "B", ultima: dias(80)},
		{id: uuid.New(), nome: "B nunca", classe: "B"},
		{id: uuid.New(), nome: "C no prazo", classe: "C", ultima: dias(170)},
		{id: uuid.New(), nome: "C atrasado", classe: "C", ultima: dias(200)},
		{id: uuid.New(), nome: "Sem classe nunca", classe: ""},
	}
	cs, atr := coberturaDe(linhas, cfg, agora)
	quer := map[string][4]int{"A": {2, 1, 1, 50}, "B": {2, 1, 1, 50}, "C": {3, 1, 2, 33}}
	for _, c := range cs {
		q := quer[c.Classe]
		if c.Itens != q[0] || c.NoPrazo != q[1] || c.Atrasados != q[2] || int(float64(c.NoPrazo)*100/float64(c.Itens)) != q[3] {
			t.Fatalf("classe %s: %+v", c.Classe, c)
		}
	}
	if len(atr) != 4 {
		t.Fatalf("atrasados: %d", len(atr))
	}
	// nunca contados primeiro (por nome), depois o mais antigo
	ordem := []string{"B nunca", "Sem classe nunca", "C atrasado", "A atrasado"}
	for i, n := range ordem {
		if atr[i].Nome != n {
			t.Fatalf("ordem %d: %s, queria %s", i, atr[i].Nome, n)
		}
	}
	if atr[0].DiasAtraso != nil || atr[2].DiasAtraso == nil || *atr[2].DiasAtraso != 20 || atr[3].Classe != "A" || *atr[3].DiasAtraso != 10 {
		t.Fatalf("dias de atraso: %+v", atr)
	}
	if atr[1].Classe != "C" || atr[1].Dias != 180 {
		t.Fatalf("sem classe conta como C: %+v", atr[1])
	}
}

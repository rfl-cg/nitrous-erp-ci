package estoque

import (
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// SEG-50: a janela é 6 ou 12 meses (0 = padrão). Outro valor era trocado por 12 sem avisar.
func TestMesesDoDesempenho(t *testing.T) {
	for pedido, quer := range map[int]int{0: 12, 6: 6, 12: 12} {
		if m, err := (FiltroDesempenho{Meses: pedido}).meses(); err != nil || m != quer {
			t.Errorf("meses %d: %d, %v; queria %d", pedido, m, err, quer)
		}
	}
	for _, n := range []int{-6, 1, 3, 7, 13, 24} {
		_, err := (FiltroDesempenho{Meses: n}).meses()
		if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindInvalid || e.Fields["meses"] != "Use 6 ou 12 meses." {
			t.Errorf("meses %d: %v, queria recusa", n, err)
		}
	}
}

func TestPesosDoDesempenhoSomam100(t *testing.T) {
	if pesoPrazo+pesoEntrega+pesoPreco+pesoDevolucao != 100 {
		t.Fatal("os pesos fixos da nota somam 100")
	}
	somaPesos := 0
	for _, p := range montarPesos(nil, nil, nil, nil) {
		somaPesos += p.Peso
	}
	if somaPesos != 100 {
		t.Fatalf("pesos na tela: %d", somaPesos)
	}
}

func TestNotaDeCriteriosReescalaOQueFalta(t *testing.T) {
	p100, p50 := 100.0, 50.0
	preco := 10.0
	dev := 0.0
	// prazo 10, entrega 5, preço 10, devolução 0: (400 + 150 + 200 + 0) / 100 = 7,5
	if n := notaDeCriterios(montarPesos(&p100, &p50, &preco, &dev)); n == nil || *n != 7.5 {
		t.Fatalf("nota completa: %v", n)
	}
	// sem preço (oculto) e sem devolução: (400 + 150) / 70
	if n := notaDeCriterios(montarPesos(&p100, &p50, nil, nil)); n == nil || *n != 7.9 {
		t.Fatalf("nota sem preço: %v", n)
	}
	if n := notaDeCriterios(montarPesos(nil, nil, nil, nil)); n != nil {
		t.Fatalf("sem nenhum critério não há nota: %v", *n)
	}
	if notaPreco(40) != 0 || notaPreco(-5) != 10 || notaPreco(10) != 5 || notaDevolucao(5) != 5 {
		t.Fatal("limites das notas de preço e devolução")
	}
}

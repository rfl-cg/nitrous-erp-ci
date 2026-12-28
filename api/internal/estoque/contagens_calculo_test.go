package estoque

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// LX-08: a diferença acima de 20 % do saldo ou de R$ 100 pede aprovação; saldo zero com diferença conta como grande.
func TestPrecisaAprovacao(t *testing.T) {
	casos := []struct {
		saldo, ajuste, custo string
		quer                 bool
	}{
		{"8", "0", "12", false},
		{"8", "-1", "12", false},      // 12,5 % e R$ 12
		{"10", "-2", "5", false},      // exatamente 20 %: não passa do limite
		{"10", "-3", "5", true},       // 30 %
		{"1000", "-5", "12", false},   // 0,5 % e R$ 60
		{"1000", "-9", "12", true},    // R$ 108 (mais de R$ 100), 0,9 %
		{"1000", "-8", "12.5", false}, // R$ 100 exatos: não passa
		{"0", "3", "1", true},         // sem saldo no sistema
		{"-2", "5", "1", true},
		{"50", "11", "1", true}, // 22 %
	}
	for _, c := range casos {
		if got := precisaAprovacao(d(c.saldo), d(c.ajuste), d(c.custo)); got != c.quer {
			t.Errorf("saldo %s ajuste %s custo %s: %v, queria %v", c.saldo, c.ajuste, c.custo, got, c.quer)
		}
	}
}

// Cada pessoa tem o seu total (substituir troca o dela); o do produto é a soma; recontagem ignora o que veio antes; a hora vale a da última leitura.
func TestConsolidarLeituras(t *testing.T) {
	item := uuid.New()
	ana, beto := uuid.New(), uuid.New()
	t0 := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	l := func(q string, quem uuid.UUID, modo string, min int) leituraRow {
		return leituraRow{id: uuid.New(), item: item, contado: &quem, nome: quem.String(), qtd: d(q), modo: modo, lida: t0.Add(time.Duration(min) * time.Minute)}
	}
	ls := []leituraRow{l("5", ana, "somar", 1), l("3", ana, "somar", 2), l("4", beto, "somar", 3), l("6", ana, "substituir", 4)}
	c := consolidar(ls, nil)[item]
	if !c.total.Equal(d("10")) || c.leituras != 4 || !c.ref.Equal(t0.Add(4*time.Minute)) {
		t.Fatalf("soma: %+v", c)
	}
	// recontagem pedida depois da 3ª leitura: só vale o que veio depois
	r := consolidar(ls, map[uuid.UUID]time.Time{item: t0.Add(3*time.Minute + time.Second)})[item]
	if !r.total.Equal(d("6")) || r.leituras != 1 {
		t.Fatalf("recontagem: %+v", r)
	}
	// ordem de chegada não importa: o envio sem sinal pode trazer as leituras fora de ordem
	inv := []leituraRow{ls[3], ls[2], ls[1], ls[0]}
	if x := consolidar(inv, nil)[item]; !x.total.Equal(d("10")) {
		t.Fatalf("fora de ordem: %+v", x)
	}
}

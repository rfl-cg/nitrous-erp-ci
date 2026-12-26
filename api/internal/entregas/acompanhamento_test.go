package entregas

import (
	"testing"
	"time"
)

func TestCalcularProgresso(t *testing.T) {
	p := calcularProgresso([]string{ParadaEntregue, ParadaEntregue, ParadaNaoEntregue, ParadaChegou, ParadaPendente, ParadaAdiada})
	if p.Total != 6 || p.Entregues != 2 || p.NaoEntregues != 1 || p.NoLocal != 1 || p.Adiadas != 1 || p.Pendentes != 3 || p.Percentual != 50 {
		t.Fatalf("progresso: %+v", p)
	}
	if z := calcularProgresso(nil); z.Total != 0 || z.Percentual != 0 {
		t.Fatalf("vazio: %+v", z)
	}
	if c := calcularProgresso([]string{ParadaEntregue, ParadaNaoEntregue}); c.Percentual != 100 || c.Pendentes != 0 {
		t.Fatalf("completa: %+v", c)
	}
}

func TestCalcularAtraso(t *testing.T) {
	saiu := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	em := func(min int) *time.Time { x := saiu.Add(time.Duration(min) * time.Minute); return &x }
	n := func(v int) *int { return &v }
	// a 2ª parada era para 9:30 e o entregador chegou 9:42: 12 min de atraso (vale a última alcançada)
	ps := []paradaTempo{
		{status: ParadaEntregue, etaMin: n(10), chegouEm: em(10), feitaEm: em(14)},
		{status: ParadaEntregue, etaMin: n(30), chegouEm: em(42), feitaEm: em(45)},
		{status: ParadaPendente, etaMin: n(50)},
	}
	if a := calcularAtraso(&saiu, ps); a == nil || *a != 12 {
		t.Fatalf("atraso: %v", a)
	}
	// sem «cheguei», vale a conclusão; adiantado dá negativo
	ps = []paradaTempo{{status: ParadaEntregue, etaMin: n(20), feitaEm: em(15)}}
	if a := calcularAtraso(&saiu, ps); a == nil || *a != -5 {
		t.Fatalf("adiantado: %v", a)
	}
	// sem saída, sem rota ou sem parada alcançada: nada a dizer
	if calcularAtraso(nil, ps) != nil || calcularAtraso(&saiu, []paradaTempo{{status: ParadaEntregue, chegouEm: em(5)}}) != nil || calcularAtraso(&saiu, []paradaTempo{{status: ParadaPendente, etaMin: n(5)}}) != nil {
		t.Fatal("deveria ser nulo")
	}
}

func TestLinhaDoTempo(t *testing.T) {
	prev := time.Date(2026, 12, 2, 9, 30, 0, 0, time.UTC)
	cheg, fim := prev.Add(12*time.Minute), prev.Add(15*time.Minute)
	ev := linhaDoTempo(ParadaEntregue, &prev, &cheg, &fim)
	if len(ev) != 3 || ev[0].Tipo != "prevista" || ev[0].Real || ev[1].Tipo != "chegou" || ev[2].Tipo != "entregue" || !ev[2].Real {
		t.Fatalf("linha do tempo: %+v", ev)
	}
	if ev := linhaDoTempo(ParadaPendente, nil, nil, nil); len(ev) != 0 {
		t.Fatalf("sem eventos: %+v", ev)
	}
}

func TestPreencherAviso(t *testing.T) {
	got := preencherAviso("Olá [nome_cliente]! Pedido [numero_venda] saiu.[previsao]", map[string]string{"nome_cliente": "Ana", "numero_venda": "12", "previsao": ""})
	if got != "Olá Ana! Pedido 12 saiu." {
		t.Fatalf("texto: %q", got)
	}
}

func TestPreencherAvisoNaoExpandeValores(t *testing.T) {
	got := preencherAviso("Oi [nome_cliente], saiu com [entregador].[previsao]", map[string]string{"nome_cliente": "[entregador]", "entregador": "Diego", "previsao": " [nome_empresa]"})
	if got != "Oi [entregador], saiu com Diego. [nome_empresa]" {
		t.Fatalf("expandiu valor: %q", got)
	}
}

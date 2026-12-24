package fakeestado_test

import (
	"sync"
	"testing"
	"time"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/conector/fakeestado"
)

type pedidoFalso struct {
	fakeestado.Registro
	Extra string
}

func novo(p conector.PedidoCanal) *pedidoFalso {
	return &pedidoFalso{Registro: fakeestado.NovoRegistro(p)}
}

// semTocar é o pedido da Tray: não marca a hora da alteração.
type semTocar struct{ p conector.PedidoCanal }

func (s *semTocar) Canal() *conector.PedidoCanal { return &s.p }

func TestAdicionarGuardaAOrdemETroca(t *testing.T) {
	var c fakeestado.Pedidos[*pedidoFalso]
	c.Adicionar(conector.PedidoCanal{ExtID: "B", Status: "novo"}, novo)
	c.Adicionar(conector.PedidoCanal{ExtID: "A"}, novo)
	c.Adicionar(conector.PedidoCanal{ExtID: "B", Status: "pago"}, novo) // troca, sem mudar a ordem
	if got := c.Ordem(); len(got) != 2 || got[0] != "B" || got[1] != "A" {
		t.Fatalf("ordem = %v", got)
	}
	if p, ok := c.Obter("B"); !ok || p.Status != "pago" {
		t.Fatalf("B = %+v %v", p, ok)
	}
	if p, ok := c.Obter("Z"); ok || p != nil {
		t.Fatalf("Z deveria não existir: %+v %v", p, ok)
	}
	c.Ordem()[0] = "x" // é cópia
	if c.Ordem()[0] != "B" {
		t.Fatal("Ordem deveria devolver uma cópia")
	}
}

func TestAdicionarAgoraPreencheACriacao(t *testing.T) {
	var c fakeestado.Pedidos[*pedidoFalso]
	antes := time.Now()
	c.AdicionarAgora(conector.PedidoCanal{ExtID: "A"}, novo)
	fixo := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	c.AdicionarAgora(conector.PedidoCanal{ExtID: "B", CriadoEm: fixo}, novo)
	c.Adicionar(conector.PedidoCanal{ExtID: "C"}, novo) // este não preenche
	a, _ := c.Obter("A")
	b, _ := c.Obter("B")
	cc, _ := c.Obter("C")
	if a.CriadoEm.Before(antes) || !a.Atualizado.Equal(a.CriadoEm) {
		t.Fatalf("A: criado %v atualizado %v", a.CriadoEm, a.Atualizado)
	}
	if !b.CriadoEm.Equal(fixo) || !b.Atualizado.Equal(fixo) {
		t.Fatalf("B: criado %v atualizado %v", b.CriadoEm, b.Atualizado)
	}
	if !cc.CriadoEm.IsZero() {
		t.Fatalf("C não deveria ganhar data: %v", cc.CriadoEm)
	}
}

func TestMudarStatus(t *testing.T) {
	var c fakeestado.Pedidos[*pedidoFalso]
	if c.MudarStatus("nao-existe", "pago") {
		t.Fatal("pedido que não existe deveria devolver false")
	}
	velho := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	c.Adicionar(conector.PedidoCanal{ExtID: "A", Status: "novo", CriadoEm: velho}, novo)
	if !c.MudarStatus("A", "pago") {
		t.Fatal("pedido existente deveria devolver true")
	}
	if p, _ := c.Obter("A"); p.Status != "pago" || !p.Atualizado.After(velho) {
		t.Fatalf("status/atualizado não mudaram: %+v", p)
	}
}

func TestMudarStatusSemMarcarAHora(t *testing.T) {
	var c fakeestado.Pedidos[*semTocar]
	c.Adicionar(conector.PedidoCanal{ExtID: "A", Status: "novo"}, func(p conector.PedidoCanal) *semTocar { return &semTocar{p} })
	if !c.MudarStatus("A", "pago") {
		t.Fatal("deveria devolver true")
	}
	if p, _ := c.Obter("A"); p.p.Status != "pago" {
		t.Fatalf("status = %q", p.p.Status)
	}
}

func TestZerarLimpaMapaEOrdem(t *testing.T) {
	var c fakeestado.Pedidos[*pedidoFalso]
	c.Adicionar(conector.PedidoCanal{ExtID: "A"}, novo)
	c.Zerar()
	if _, ok := c.Obter("A"); ok || len(c.Ordem()) != 0 {
		t.Fatalf("Zerar deveria limpar: %v", c.Ordem())
	}
	c.Adicionar(conector.PedidoCanal{ExtID: "B"}, novo) // continua usável
	if got := c.Ordem(); len(got) != 1 || got[0] != "B" {
		t.Fatalf("ordem = %v", got)
	}
}

func TestSemearZeraEIncluiNaOrdem(t *testing.T) {
	var (
		mu sync.Mutex
		c  fakeestado.Pedidos[*pedidoFalso]
	)
	incluir := func(p conector.PedidoCanal) { mu.Lock(); defer mu.Unlock(); c.Adicionar(p, novo) }
	incluir(conector.PedidoCanal{ExtID: "velho"})
	fakeestado.Semear(&mu, c.Zerar, incluir, []conector.PedidoCanal{{ExtID: "2"}, {ExtID: "1"}})
	if got := c.Ordem(); len(got) != 2 || got[0] != "2" || got[1] != "1" {
		t.Fatalf("ordem = %v", got)
	}
	if _, ok := c.Obter("velho"); ok {
		t.Fatal("Semear deveria apagar o que havia")
	}
}

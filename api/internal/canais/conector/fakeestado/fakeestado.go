// Pacote fakeestado reúne o estado que os servidores falsos de canal (shopifyfake, nuvemshopfake, shopeefake, trayfake, mlfake e
// conector/fake) têm em comum: o cadastro de pedidos, com a ordem de inclusão, e o semeador do contrato. É só infraestrutura de
// teste; nada aqui fala com um canal de verdade. Fica em canais/conector (e não em platform/) porque conhece conector.PedidoCanal.
//
// O cadastro não tem trava própria: o falso o guarda dentro do estado que a trava dele (mu) já protege, como os mapas que ele tinha.
package fakeestado

import (
	"sync"
	"time"

	"nitrous/api/internal/canais/conector"
)

// Item é o que o cadastro precisa saber de um pedido do falso: onde está o pedido neutro (para trocar o status).
type Item interface{ Canal() *conector.PedidoCanal }

// Registro é o pedido do falso na forma mais comum: o pedido neutro e o instante da última alteração. Os falsos que guardam
// mais (Desconto, Atributos) embutem um Registro e acrescentam os campos deles.
type Registro struct {
	conector.PedidoCanal
	Atualizado time.Time
}

// NovoRegistro monta o Registro de um pedido recém-cadastrado: o instante de atualização é o de criação.
func NovoRegistro(p conector.PedidoCanal) Registro {
	return Registro{PedidoCanal: p, Atualizado: p.CriadoEm}
}

// NovoPedido é o NovoRegistro por ponteiro, o novo de Pedidos[*Registro]: os falsos que não guardam nada além do pedido neutro
// (mlfake e conector/fake) usam o Registro direto, sem tipo próprio.
func NovoPedido(p conector.PedidoCanal) *Registro { r := NovoRegistro(p); return &r }

// Canal devolve o pedido neutro do registro (Item).
func (r *Registro) Canal() *conector.PedidoCanal { return &r.PedidoCanal }

// Tocar marca o instante da alteração (o que a listagem por data de atualização enxerga).
func (r *Registro) Tocar(t time.Time) { r.Atualizado = t }

// Pedidos é o cadastro de pedidos do falso, na ordem em que foram incluídos. T é o ponteiro para o pedido do falso (por exemplo
// *pedidoFalso). O valor zero é um cadastro vazio e pronto para uso.
type Pedidos[T Item] struct {
	m     map[string]T
	ordem []string
}

// Adicionar cadastra (ou troca) o pedido; novo monta o pedido do falso a partir do neutro. Trocar não muda a ordem.
func (c *Pedidos[T]) Adicionar(p conector.PedidoCanal, novo func(conector.PedidoCanal) T) {
	if c.m == nil {
		c.m = map[string]T{}
	}
	if _, ok := c.m[p.ExtID]; !ok {
		c.ordem = append(c.ordem, p.ExtID)
	}
	c.m[p.ExtID] = novo(p)
}

// AdicionarAgora é Adicionar para os canais cujo pedido sem data de criação nasce agora (o instante da inclusão).
func (c *Pedidos[T]) AdicionarAgora(p conector.PedidoCanal, novo func(conector.PedidoCanal) T) {
	if p.CriadoEm.IsZero() {
		p.CriadoEm = time.Now()
	}
	c.Adicionar(p, novo)
}

// Obter devolve o pedido (e se existe). Sem ele, o primeiro valor é o zero de T (nil, para ponteiro).
func (c *Pedidos[T]) Obter(id string) (T, bool) {
	p, ok := c.m[id]
	return p, ok
}

// Ordem devolve os ids na ordem de inclusão (uma cópia: o chamador pode ordenar à vontade).
func (c *Pedidos[T]) Ordem() []string { return append([]string(nil), c.ordem...) }

// MudarStatus troca o status (neutro) de um pedido já existente. Se o pedido sabe marcar a hora da alteração (Tocar, como o
// Registro), ela é marcada; o da Tray não sabe e fica como estava. Devolve false se o pedido não existe.
func (c *Pedidos[T]) MudarStatus(id, status string) bool {
	p, ok := c.m[id]
	if !ok {
		return false
	}
	p.Canal().Status = status
	if t, ok := any(p).(interface{ Tocar(time.Time) }); ok {
		t.Tocar(time.Now())
	}
	return true
}

// Zerar limpa o mapa e a ordem.
func (c *Pedidos[T]) Zerar() { c.m, c.ordem = nil, nil }

// Semear é o semeador do contrato (contrato.Mundo.SemearAnuncios e SemearPedidos): zera o cadastro sob a trava do falso e inclui
// os itens um a um com adicionar, que pega a trava sozinho.
func Semear[I any](mu sync.Locker, zerar func(), adicionar func(I), itens []I) {
	mu.Lock()
	zerar()
	mu.Unlock()
	for _, it := range itens {
		adicionar(it)
	}
}

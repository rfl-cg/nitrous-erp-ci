package frete

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// Cache guarda por pouco tempo o resultado de uma cotação para quem quiser (um provedor que limita as chamadas, como os Correios, o
// usa dentro do próprio Cotador): mesma conta, mesmos CEPs, peso e medidas não consultam o provedor outra vez. Só guarda cotação
// bem-sucedida; nunca guarda credencial. O service não cacheia por conta própria, para o Melhor Envio continuar a consultar sempre.
type Cache struct {
	mu  sync.Mutex
	ttl time.Duration
	max int
	m   map[string]entradaCache
	// Agora é o relógio (testes); nil = time.Now.
	Agora func() time.Time
}

type entradaCache struct {
	ops []Opcao
	ate time.Time
}

// NovoCache cria um cache com tempo de vida e teto de entradas. ttl <= 0 desliga.
func NovoCache(ttl time.Duration, max int) *Cache {
	return &Cache{ttl: ttl, max: max, m: map[string]entradaCache{}}
}

func (c *Cache) agora() time.Time {
	if c.Agora != nil {
		return c.Agora()
	}
	return time.Now()
}

func (c *Cache) Pegar(chave string) ([]Opcao, bool) {
	if c == nil || c.ttl <= 0 {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[chave]
	if !ok || !c.agora().Before(e.ate) {
		delete(c.m, chave)
		return nil, false
	}
	return append([]Opcao(nil), e.ops...), true
}

func (c *Cache) Guardar(chave string, ops []Opcao) {
	if c == nil || c.ttl <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	agora := c.agora()
	if len(c.m) >= c.max {
		for k, e := range c.m {
			if !agora.Before(e.ate) {
				delete(c.m, k)
			}
		}
		if len(c.m) >= c.max { // ainda cheio: recomeça (é só um atalho, nunca a verdade)
			c.m = map[string]entradaCache{}
		}
	}
	c.m[chave] = entradaCache{ops: append([]Opcao(nil), ops...), ate: agora.Add(c.ttl)}
}

// ChavePedido identifica o pedido de cotação (CEPs, peso, medidas, quantidades e seguro). O provedor acrescenta a conta.
func ChavePedido(p Pedido) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%s", p.CEPOrigem, p.CEPDestino)
	for _, v := range p.Volumes {
		fmt.Fprintf(&b, "|%s,%s,%s,%s,%d,%s", v.PesoKg, v.LarguraCm, v.AlturaCm, v.ComprimentoCm, v.Quantidade, v.Seguro)
	}
	return b.String()
}

// Package travas guarda travas em memória por chave: quem chega com a mesma chave espera na fila do processo, sem segurar
// conexão do banco. Serve para pôr na frente de uma trava advisory do Postgres, que prende uma conexão do pool enquanto
// espera: com N chamadas iguais ao mesmo tempo e um pool de N conexões, ninguém sobraria para o trabalho do vencedor.
package travas

import (
	"context"
	"sync"
)

type entrada struct {
	ch   chan struct{} // capacidade 1: cheio = trava tomada
	refs int
}

// PorChave é um conjunto de travas indexadas por texto. O valor zero está pronto para uso.
type PorChave struct {
	mu sync.Mutex
	m  map[string]*entrada
}

// Travar espera a vez da chave (ou o fim do ctx) e devolve a função que libera. A entrada some do mapa quando ninguém mais a usa.
func (p *PorChave) Travar(ctx context.Context, chave string) (func(), error) {
	p.mu.Lock()
	if p.m == nil {
		p.m = map[string]*entrada{}
	}
	e := p.m[chave]
	if e == nil {
		e = &entrada{ch: make(chan struct{}, 1)}
		p.m[chave] = e
	}
	e.refs++
	p.mu.Unlock()

	largar := func() {
		p.mu.Lock()
		if e.refs--; e.refs == 0 {
			delete(p.m, chave)
		}
		p.mu.Unlock()
	}
	select {
	case e.ch <- struct{}{}:
	case <-ctx.Done():
		largar()
		return nil, ctx.Err()
	}
	var uma sync.Once
	return func() {
		uma.Do(func() {
			<-e.ch
			largar()
		})
	}, nil
}

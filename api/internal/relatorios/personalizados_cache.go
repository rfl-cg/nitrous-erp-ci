package relatorios

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/token"
)

// Cache curto do cálculo dos relatórios personalizados: trocar de página (ou reabrir a tela) logo em seguida não refaz
// a consulta nem o motor. A chave inclui a empresa, o usuário e a permissão de custos, então um resultado nunca
// chega a quem não o pediria; a permissão da fonte é conferida antes de olhar o cache.
const (
	calculoTTL    = 30 * time.Second
	calculoMaximo = 32
)

type calculoPronto struct {
	filtros map[string]string
	out     saidaMotor
}

type calculoGuardado struct {
	calculoPronto
	em time.Time
}

type cacheCalculos struct {
	mu sync.Mutex
	m  map[string]calculoGuardado
}

func chaveCalculo(ctx context.Context, def DefPersonalizado, filtros map[string]string, ver, completo bool) string {
	if completo {
		return "" // exportação sempre calcula de novo
	}
	p, ok := authctx.From(ctx)
	if !ok {
		return ""
	}
	b, err := json.Marshal(struct {
		T, U string
		V    bool
		C    map[string]string // PERM-17: mudar a restrição de campos não pode servir o que foi calculado com a anterior
		D    DefPersonalizado
		F    map[string]string
	}{p.TenantID.String(), p.UserID.String() + p.LojasDe.String() + p.APIKeyID.String(), ver, p.Campos, def, filtros})
	if err != nil {
		return ""
	}
	return token.HashHexDe(b)
}

func (c *cacheCalculos) pegar(chave string) (calculoPronto, bool) {
	if chave == "" {
		return calculoPronto{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	g, ok := c.m[chave]
	if !ok || time.Since(g.em) > calculoTTL {
		delete(c.m, chave)
		return calculoPronto{}, false
	}
	return g.calculoPronto, true
}

func (c *cacheCalculos) guardar(chave string, v calculoPronto) {
	if chave == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]calculoGuardado{}
	}
	for k, g := range c.m {
		if time.Since(g.em) > calculoTTL {
			delete(c.m, k)
		}
	}
	for len(c.m) >= calculoMaximo {
		velho, quando := "", time.Now()
		for k, g := range c.m {
			if g.em.Before(quando) {
				velho, quando = k, g.em
			}
		}
		delete(c.m, velho)
	}
	c.m[chave] = calculoGuardado{v, time.Now()}
}

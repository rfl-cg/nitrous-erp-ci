package httpapi

import (
	"context"
	"sync/atomic"
)

// CD-19: o medidor conta os 503 como falha do sistema, menos os respondidos de propósito (recurso sem configuração, freio de carga).
// Quem responde um desses marca a requisição; a falha de infraestrutura nunca é marcada.

type chavePrevisto struct{}

// ComMarcaPrevisto prepara a requisição para receber a marca.
func ComMarcaPrevisto(ctx context.Context) (context.Context, *atomic.Bool) {
	b := &atomic.Bool{}
	return context.WithValue(ctx, chavePrevisto{}, b), b
}

// MarcarPrevisto diz que a indisponibilidade desta resposta é esperada. Sem a marca preparada, não faz nada.
func MarcarPrevisto(ctx context.Context) {
	if b, ok := ctx.Value(chavePrevisto{}).(*atomic.Bool); ok {
		b.Store(true)
	}
}

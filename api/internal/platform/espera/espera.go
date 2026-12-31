// Package espera é a pausa única que respeita o contexto: toda espera de código de produção (ritmo entre chamadas, recuo de nova
// tentativa) passa por aqui, para o desligamento do servidor não esperar um time.Sleep.
package espera

import (
	"context"
	"time"
)

// Dormir espera d ou até o contexto acabar; nesse caso devolve o erro do contexto. Com d <= 0 não espera: devolve ctx.Err()
// (nil enquanto o contexto vive).
func Dormir(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

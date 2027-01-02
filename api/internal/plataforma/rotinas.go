package plataforma

import (
	"context"
	"log/slog"

	"nitrous/api/internal/platform/jobs"
)

// umaVez roda f uma única vez, fora do caminho da subida. Erro ou pânico só vão para o log: a API sobe do mesmo jeito.
func umaVez(ctx context.Context, rotulo string, f func(context.Context) error) <-chan struct{} {
	pronto := make(chan struct{})
	jobs.Go(ctx, rotulo, func() {
		defer close(pronto)
		if err := jobs.Rodada(ctx, rotulo, f); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, rotulo, "err", err)
		}
	})
	return pronto
}

// juntar devolve um canal que fecha quando todos os canais fecharem.
func juntar(ctx context.Context, canais ...<-chan struct{}) <-chan struct{} {
	pronto := make(chan struct{})
	jobs.Go(ctx, "console: encerramento das rotinas", func() {
		defer close(pronto)
		for _, c := range canais {
			<-c
		}
	})
	return pronto
}

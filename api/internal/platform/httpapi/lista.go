package httpapi

import (
	"context"

	"nitrous/api/internal/platform/db"
)

// ListaOut é a saída de uma lista com teto fixo: o corpo segue o vetor de sempre (o web e o MCP não mudam) e o cabeçalho
// X-Lista-Truncada: <teto> diz que havia mais linhas do que o teto (o valor é o teto). Não leva o campo Status (veja ArquivoOut).
type ListaOut[T any] struct {
	Truncada string `header:"X-Lista-Truncada" doc:"O teto de linhas, quando a lista foi cortada e há mais; ausente quando veio completa"`
	Body     T
}

// ComTeto roda a chamada do service com um sinal de teto no contexto (db.TetoLista o preenche) e monta a saída com o cabeçalho.
func ComTeto[T any](ctx context.Context, f func(context.Context) (T, error)) (*ListaOut[T], error) {
	ctx, sinal := db.ComSinalTeto(ctx)
	v, err := f(ctx)
	if err != nil {
		return nil, Err(ctx, err)
	}
	return &ListaOut[T]{Truncada: sinal.Cabecalho(), Body: v}, nil
}

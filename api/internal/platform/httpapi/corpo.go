package httpapi

import "context"

// Corpo é a saída mais comum de um handler: só o corpo, sem cabeçalho nem status próprios (o Huma monta o esquema do campo
// Body, então o invólucro não aparece no OpenAPI). Para lista com teto, veja ListaOut; para arquivo, ArquivoOut.
type Corpo[T any] struct{ Body T }

// Ok devolve o resultado de uma chamada ao service como saída HTTP: o erro vira o problema RFC 9457 (Err) e o valor vira o corpo.
// Uso: `return httpapi.Ok(ctx, svc.Fazer(ctx, in.Body))`.
func Ok[T any](ctx context.Context, v T, err error) (*Corpo[T], error) {
	if err != nil {
		return nil, Err(ctx, err)
	}
	return &Corpo[T]{v}, nil
}

package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// ErroSavepoint é a falha do próprio savepoint (abrir, liberar ou desfazer), diferente do erro de `fn`: a transação de fora pode
// estar inutilizada, então o laço que importa linha por linha **não** conta como «erro da linha» e devolve (DUP-148). Mostra a
// mesma mensagem do erro de baixo e o expõe por `errors.As`/`errors.Is`.
type ErroSavepoint struct {
	Etapa string // «abrir», «liberar» ou «desfazer»
	Err   error
}

func (e *ErroSavepoint) Error() string { return e.Err.Error() }
func (e *ErroSavepoint) Unwrap() error { return e.Err }

// FalhaDoSavepoint diz se err traz uma falha do próprio savepoint (e não só o erro devolvido por `fn`).
func FalhaDoSavepoint(err error) bool {
	var e *ErroSavepoint
	return errors.As(err, &e)
}

// ComSavepoint roda fn num savepoint de tx (DUP-148): `tx.Begin`, fn(sp) e, sem erro, `Commit`; com erro, `Rollback` e devolve o
// erro de fn **como veio** (continua reconhecível por `errors.As`, `apperr.As`…), para quem chama decidir se é erro da linha ou
// geral. Só o que fn gravou some; a transação de fora continua usável e o contexto de empresa (RLS) vale dentro, porque o
// savepoint é da mesma conexão.
//
// Falha do próprio savepoint vem como *ErroSavepoint (veja FalhaDoSavepoint). Se o rollback falhar depois do erro de fn, devolve
// os dois (`errors.Join`): nada é calado. Se fn der pânico, o rollback roda e o pânico segue (sem recover: a pilha original e o
// `jobs.Proteger` de quem chama ficam intactos).
//
// Exemplo (laço que junta o erro de cada linha e segue):
//
//	err := db.ComSavepoint(ctx, tx, func(sp pgx.Tx) error { return gravar(ctx, sp, linha) })
//	if db.FalhaDoSavepoint(err) { return err }
//	if err != nil { erros = append(erros, erroDaLinha(err)); continue }
func ComSavepoint(ctx context.Context, tx pgx.Tx, fn func(sp pgx.Tx) error) error {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return &ErroSavepoint{Etapa: "abrir", Err: err}
	}
	fechado := false
	defer func() {
		if !fechado { // pânico (ou Goexit) em fn: desfaz e deixa seguir
			_ = sp.Rollback(ctx) // o pânico segue; um erro de rollback aqui não pode escondê-lo
		}
	}()
	if err := fn(sp); err != nil {
		fechado = true
		if rb := sp.Rollback(ctx); rb != nil {
			return errors.Join(err, &ErroSavepoint{Etapa: "desfazer", Err: rb})
		}
		return err
	}
	fechado = true
	if err := sp.Commit(ctx); err != nil {
		return &ErroSavepoint{Etapa: "liberar", Err: err}
	}
	return nil
}

package edicao

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Conferencia é o que quem desfaz uma ação exige do registro antes de apagar ou reverter. O service do módulo a chama na própria
// transação, depois das suas regras e antes de gravar; quem a escreve trava a linha.
type Conferencia func(context.Context, pgx.Tx) error

// ConferirTudo roda as conferências pedidas (nenhuma no uso normal das telas).
func ConferirTudo(ctx context.Context, tx pgx.Tx, conferencias []Conferencia) error {
	for _, c := range conferencias {
		if err := c(ctx, tx); err != nil {
			return err
		}
	}
	return nil
}

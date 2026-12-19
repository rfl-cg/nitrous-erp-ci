package db

import (
	"errors"

	"github.com/jackc/pgx/v5"
)

// Opcional lê uma linha que pode não existir (ROB-51). Sem linha (`pgx.ErrNoRows`) devolve `false, nil` e deixa os destinos com o
// valor zero (o padrão que o chamador já tolera); **qualquer outro erro** (contexto cancelado, timeout, `25P02` de transação
// abortada, coluna inexistente) é devolvido: ignorá-lo faria o fluxo seguir com dado falso e a próxima consulta da mesma
// transação falhar com uma mensagem sem relação. Use no lugar de `_ = tx.QueryRow(...).Scan(...)`.
func Opcional(row pgx.Row, destinos ...any) (achou bool, err error) {
	if err := row.Scan(destinos...); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

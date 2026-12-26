package db

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/busca"
)

// Buscar acrescenta a c o texto digitado numa lista, pelo motor único de busca (busca.Em): cada palavra, sem acento, em alguma das
// colunas e, quando a busca pelo texto acha pouco, também os parecidos (erro de digitação e som). Sem texto não filtra nada.
// de é o FROM (com os JOINs) das colunas e é constante do código.
func (c *Condicoes) Buscar(ctx context.Context, tx pgx.Tx, de string, cols busca.Colunas, q string) error {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil
	}
	termos := busca.Termos(q)
	parecidos, err := busca.SondaEm(ctx, tx, de, cols, q, termos)
	if err != nil {
		return err
	}
	var cond string
	cond, c.Args = busca.Em(cols, q, termos, parecidos, c.Args)
	c.Raw(cond)
	return nil
}

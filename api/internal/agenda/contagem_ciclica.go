package agenda

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// EST-06: a rodada da contagem cíclica (EST-01) é uma contagem aberta como as outras e já aparece na camada Estoque. Este arquivo só dá o
// título do estoquista: «Contar 25 itens da curva A». Contagem aberta que não é cíclica fica com o título de sempre.

// titulosCiclicos devolve o título de cada contagem cíclica entre as informadas.
func titulosCiclicos(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT contagem_id, count(*) FILTER (WHERE classe = 'A'), count(*) FILTER (WHERE classe = 'B'), count(*) FILTER (WHERE classe = 'C')
		FROM contagem_sugeridos WHERE contagem_id = ANY($1) GROUP BY contagem_id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var a, b, c int
		if err := rows.Scan(&id, &a, &b, &c); err != nil {
			return nil, err
		}
		out[id] = ResumoRodadaCiclica(a, b, c)
	}
	return out, rows.Err()
}

// ResumoRodadaCiclica escreve «Contar 25 itens da curva A» (ou «das curvas A e B») para a Agenda.
func ResumoRodadaCiclica(a, b, c int) string {
	n := a + b + c
	var curvas []string
	for _, x := range []struct {
		l string
		n int
	}{{"A", a}, {"B", b}, {"C", c}} {
		if x.n > 0 {
			curvas = append(curvas, x.l)
		}
	}
	itens := "itens"
	if n == 1 {
		itens = "item"
	}
	switch len(curvas) {
	case 0:
		return "Contar 0 itens"
	case 1:
		return fmt.Sprintf("Contar %d %s da curva %s", n, itens, curvas[0])
	}
	return fmt.Sprintf("Contar %d %s das curvas %s e %s", n, itens, strings.Join(curvas[:len(curvas)-1], ", "), curvas[len(curvas)-1])
}

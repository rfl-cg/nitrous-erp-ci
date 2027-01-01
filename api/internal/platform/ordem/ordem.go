// Package ordem dá ordem fixa às chaves de um `map` antes de um laço que grava, trava linhas, monta SQL ou escolhe o primeiro erro.
// Em Go a ordem de `for k := range m` é sorteada a cada chamada (ROB-78/ROB-79); o mesmo pedido não pode dar duas respostas.
// Chave que se ordena sozinha (texto, número) usa `slices.Sorted(maps.Keys(m))`; o uuid.UUID não é `cmp.Ordered`, por isso o helper abaixo.
package ordem

import (
	"bytes"
	"maps"
	"slices"

	"github.com/google/uuid"
)

// UUIDs devolve as chaves do mapa em ordem crescente dos bytes do uuid (a mesma ordem do texto canônico e a do `ORDER BY id` do Postgres).
func UUIDs[V any](m map[uuid.UUID]V) []uuid.UUID {
	return slices.SortedFunc(maps.Keys(m), func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
}

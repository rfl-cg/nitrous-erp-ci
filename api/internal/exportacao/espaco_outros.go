//go:build !linux

package exportacao

import "math"

// espacoLivre não sabe medir fora do Linux (a produção é Linux): não bloqueia.
func espacoLivre(string) (int64, error) { return math.MaxInt64, nil }

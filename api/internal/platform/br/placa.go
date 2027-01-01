package br

import "strings"

// Placa põe a placa de veículo em maiúsculas, sem espaço nem hífen («abc-1d23» vira «ABC1D23»). Não valida o formato.
func Placa(s string) string {
	return strings.NewReplacer("-", "", " ", "").Replace(strings.ToUpper(strings.TrimSpace(s)))
}

package num

import "strings"

// SemZeros tira os zeros à direita da parte decimal de um número em texto com ponto («12.0000» → «12», «0.5000» → «0.5»,
// «-1.2300» → «-1.23»). Sem ponto, o texto volta igual («100» continua «100»; vazio continua vazio). É a forma das colunas
// numeric lidas como texto (`fator::text`) antes de ir para a tela ou a API (DUP-91).
func SemZeros(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	return strings.TrimRight(strings.TrimRight(s, "0"), ".")
}

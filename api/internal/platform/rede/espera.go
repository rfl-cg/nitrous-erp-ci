package rede

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// maiorEsperaLida evita estouro na conta com um número absurdo; quem chama aplica o próprio teto.
const maiorEsperaLida = 365 * 24 * time.Hour

// EsperaDoRetryAfter lê o valor do cabeçalho Retry-After (RFC 9110: segundos ou data HTTP). Devolve false quando o cabeçalho não vem,
// não é legível ou já passou.
func EsperaDoRetryAfter(valor string, agora time.Time) (time.Duration, bool) {
	valor = strings.TrimSpace(valor)
	if s, err := strconv.Atoi(valor); err == nil {
		if s <= 0 {
			return 0, false
		}
		return time.Duration(min(s, int(maiorEsperaLida/time.Second))) * time.Second, true
	}
	if t, err := http.ParseTime(valor); err == nil && t.After(agora) {
		return min(t.Sub(agora), maiorEsperaLida), true
	}
	return 0, false
}

package db

import "strings"

// Direcao é a palavra de ordenação do SQL («DESC» ou «ASC») para um ORDER BY montado com texto: só estas duas entram na
// consulta, qualquer que seja a entrada (DUP-170). A lista que ordena escolhe a coluna de um mapa fechado e a direção aqui.
func Direcao(desc bool) string {
	if desc {
		return "DESC"
	}
	return "ASC"
}

// DirecaoDe é Direcao para a entrada em texto (`order=desc` da URL): «desc», sem diferenciar maiúsculas, é «DESC»;
// qualquer outra coisa, inclusive vazio, é «ASC».
func DirecaoDe(s string) string { return Direcao(strings.EqualFold(s, "desc")) }

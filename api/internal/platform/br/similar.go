package br

// Levenshtein é a distância de edição entre dois textos (inserir, apagar e trocar uma letra custam 1).
// Usada pela conciliação (texto do banco x lançamento) e pela detecção de cadastros duplicados.
func Levenshtein(a, b []rune) int {
	if len(a) == 0 || len(b) == 0 {
		return max(len(a), len(b))
	}
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			custo := 1
			if a[i-1] == b[j-1] {
				custo = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+custo)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// Semelhanca devolve de 0 a 1 o quanto dois textos se parecem pela distância de edição (1 = iguais).
func Semelhanca(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	n := max(len(ra), len(rb))
	if n == 0 {
		return 1
	}
	return 1 - float64(Levenshtein(ra, rb))/float64(n)
}

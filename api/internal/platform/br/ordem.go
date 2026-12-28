package br

import (
	"cmp"
	"strings"
)

// dobra deixa o texto sem acento e em minúsculas, para a ordem de nomes. Texto só ASCII pula a transformação (ordenar milhares de linhas).
func dobra(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return strings.ToLower(SemAcento(s))
		}
	}
	return strings.ToLower(s)
}

// CompararTexto compara dois textos na ordem do português (ROB-121): sem olhar acento nem caixa, então «Álvaro» vem antes de «Zé» e
// «bruno» antes de «Zeca». Devolve 0 quando só o acento ou a caixa diferem; quem precisa de ordem total usa CompararNome.
// É o lugar único para ordenar texto de nome: ninguém mais ordena nome por `<` de string nem por `cmp.Compare(strings.ToLower(...))`
// (comparam bytes: maiúscula antes de minúscula e letra acentuada depois do «z»).
// Fica em br, e não em texto, porque br já importa texto e SemAcento mora aqui.
func CompararTexto(a, b string) int {
	if r, ok := compararASCII(a, b); ok {
		return r
	}
	return cmp.Compare(dobra(a), dobra(b))
}

// compararASCII compara dois textos só ASCII sem alocar (relatório ordena milhares de linhas, e cada comparação chamaria ToLower).
// ok falso quando algum dos dois tem byte fora do ASCII: aí a comparação precisa tirar o acento.
func compararASCII(a, b string) (int, bool) {
	n := min(len(a), len(b))
	for i := 0; i < n; i++ {
		x, y := a[i], b[i]
		if x >= 0x80 || y >= 0x80 {
			return 0, false
		}
		if x != y {
			if 'A' <= x && x <= 'Z' {
				x += 'a' - 'A'
			}
			if 'A' <= y && y <= 'Z' {
				y += 'a' - 'A'
			}
			if x != y {
				return cmp.Compare(x, y), true
			}
		}
	}
	// O resto do texto mais longo pode ter acento; só é ASCII se for inteiro.
	for _, r := range []string{a[n:], b[n:]} {
		for i := 0; i < len(r); i++ {
			if r[i] >= 0x80 {
				return 0, false
			}
		}
	}
	return cmp.Compare(len(a), len(b)), true
}

// CompararNome é o CompararTexto com desempate pelo texto original (acento e caixa), para a lista sair sempre na mesma ordem.
func CompararNome(a, b string) int { return cmp.Or(CompararTexto(a, b), cmp.Compare(a, b)) }

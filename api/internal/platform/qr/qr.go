// Package qr gera QR Code (ISO/IEC 18004) em Go puro: modo byte, correção de erros M, versões 1 a 26 (até 1.059 bytes).
// Serve ao DANFSe, que é HTML sem script (o navegador não roda gerador nenhum) e precisa do QR da consulta pública.
package qr

import (
	"errors"
	"fmt"
	"strings"
)

// bloco descreve a divisão em blocos de Reed-Solomon do nível M de cada versão.
type bloco struct{ ec, n1, d1, n2, d2 int }

// Entradas das versões 11 a 26 das duas tabelas: qrcode-generator v1.5.2 (Kazuhiko Arase, MIT).
// blocosM[v-1] vale para a versão v, nível de correção M (ISO/IEC 18004, tabela 9).
var blocosM = []bloco{
	{10, 1, 16, 0, 0}, {16, 1, 28, 0, 0}, {26, 1, 44, 0, 0}, {18, 2, 32, 0, 0}, {24, 2, 43, 0, 0},
	{16, 4, 27, 0, 0}, {18, 4, 31, 0, 0}, {22, 2, 38, 2, 39}, {22, 3, 36, 2, 37}, {26, 4, 43, 1, 44},
	{30, 1, 50, 4, 51},
	{22, 6, 36, 2, 37},
	{22, 8, 37, 1, 38},
	{24, 4, 40, 5, 41},
	{24, 5, 41, 5, 42},
	{28, 7, 45, 3, 46},
	{28, 10, 46, 1, 47},
	{26, 9, 43, 4, 44},
	{26, 3, 44, 11, 45},
	{26, 3, 41, 13, 42},
	{26, 17, 42, 0, 0},
	{28, 17, 46, 0, 0},
	{28, 4, 47, 14, 48},
	{28, 6, 45, 14, 46},
	{28, 8, 47, 13, 48},
	{28, 19, 46, 4, 47},
}

// alinhamento[v-1] são as coordenadas centrais dos padrões de alinhamento da versão v.
var alinhamento = [][]int{{}, {6, 18}, {6, 22}, {6, 26}, {6, 30}, {6, 34}, {6, 22, 38}, {6, 24, 42}, {6, 26, 46}, {6, 28, 50},
	{6, 30, 54},
	{6, 32, 58},
	{6, 34, 62},
	{6, 26, 46, 66},
	{6, 26, 48, 70},
	{6, 26, 50, 74},
	{6, 30, 54, 78},
	{6, 30, 56, 82},
	{6, 30, 58, 86},
	{6, 34, 62, 90},
	{6, 28, 50, 72, 94},
	{6, 26, 50, 74, 98},
	{6, 30, 54, 78, 102},
	{6, 28, 54, 80, 106},
	{6, 32, 58, 84, 110},
	{6, 30, 58, 86, 114},
}

// Matriz é o QR Code: true = módulo escuro.
type Matriz [][]bool

func (b bloco) dados() int { return b.n1*b.d1 + b.n2*b.d2 }

// Gerar codifica o texto (bytes UTF-8) na menor versão em que cabe.
func Gerar(texto string) (Matriz, error) {
	return gerar(texto, -1)
}

func gerar(texto string, mascaraFixa int) (Matriz, error) {
	dados := []byte(texto)
	for v := 1; v <= len(blocosM); v++ {
		b := blocosM[v-1]
		bitsContagem := 8
		if v >= 10 {
			bitsContagem = 16
		}
		if 4+bitsContagem+8*len(dados) > 8*b.dados() {
			continue
		}
		cw := codificar(dados, v, b, bitsContagem)
		return montar(v, intercalar(cw, b), mascaraFixa), nil
	}
	return nil, errors.New("qr: texto grande demais")
}

func codificar(dados []byte, v int, b bloco, bitsContagem int) []byte {
	var bits []byte
	add := func(valor, n int) {
		for i := n - 1; i >= 0; i-- {
			bits = append(bits, byte(valor>>i&1))
		}
	}
	add(0b0100, 4)
	add(len(dados), bitsContagem)
	for _, c := range dados {
		add(int(c), 8)
	}
	total := 8 * b.dados()
	for i := 0; i < 4 && len(bits) < total; i++ {
		bits = append(bits, 0)
	}
	for len(bits)%8 != 0 {
		bits = append(bits, 0)
	}
	cw := make([]byte, 0, b.dados())
	for i := 0; i < len(bits); i += 8 {
		var x byte
		for j := 0; j < 8; j++ {
			x = x<<1 | bits[i+j]
		}
		cw = append(cw, x)
	}
	for pad := byte(0xEC); len(cw) < b.dados(); pad ^= 0xEC ^ 0x11 {
		cw = append(cw, pad)
	}
	return cw
}

// intercalar divide em blocos, calcula o Reed-Solomon de cada um e intercala dados e correção.
func intercalar(cw []byte, b bloco) []byte {
	var blocos, ecs [][]byte
	pos := 0
	gerador := geradorRS(b.ec)
	for i := 0; i < b.n1+b.n2; i++ {
		n := b.d1
		if i >= b.n1 {
			n = b.d2
		}
		d := cw[pos : pos+n]
		pos += n
		blocos = append(blocos, d)
		ecs = append(ecs, restoRS(d, gerador))
	}
	var out []byte
	for i := 0; i < b.d2 || i < b.d1; i++ {
		for _, d := range blocos {
			if i < len(d) {
				out = append(out, d[i])
			}
		}
	}
	for i := 0; i < b.ec; i++ {
		for _, e := range ecs {
			out = append(out, e[i])
		}
	}
	return out
}

var exp, log = tabelasGF()

func tabelasGF() (e [512]byte, l [256]int) {
	x := 1
	for i := 0; i < 255; i++ {
		e[i] = byte(x)
		l[x] = i
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x11D
		}
	}
	for i := 255; i < 512; i++ {
		e[i] = e[i-255]
	}
	return
}

func mulGF(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return exp[log[a]+log[b]]
}

func geradorRS(n int) []byte {
	g := []byte{1}
	for i := 0; i < n; i++ {
		prox := make([]byte, len(g)+1)
		for j, c := range g {
			prox[j] ^= c
			prox[j+1] ^= mulGF(c, exp[i])
		}
		g = prox
	}
	return g
}

func restoRS(dados, gerador []byte) []byte {
	r := make([]byte, len(gerador)-1)
	for _, d := range dados {
		f := d ^ r[0]
		copy(r, r[1:])
		r[len(r)-1] = 0
		for j := range r {
			r[j] ^= mulGF(gerador[j+1], f)
		}
	}
	return r
}

func montar(v int, cw []byte, mascaraFixa int) Matriz {
	n := 17 + 4*v
	novo := func() ([][]bool, [][]bool) {
		m := make([][]bool, n)
		f := make([][]bool, n)
		for i := range m {
			m[i], f[i] = make([]bool, n), make([]bool, n)
		}
		return m, f
	}
	base, fixo := novo()
	set := func(x, y int, escuro bool) {
		if x >= 0 && y >= 0 && x < n && y < n {
			base[y][x], fixo[y][x] = escuro, true
		}
	}
	localizador := func(cx, cy int) {
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				d := max(abs(dx), abs(dy))
				set(cx+dx, cy+dy, d != 4 && d != 2)
			}
		}
	}
	localizador(3, 3)
	localizador(n-4, 3)
	localizador(3, n-4)
	pos := alinhamento[v-1]
	for i, cy := range pos {
		for j, cx := range pos {
			if (i == 0 && j == 0) || (i == 0 && j == len(pos)-1) || (i == len(pos)-1 && j == 0) {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					d := max(abs(dx), abs(dy))
					set(cx+dx, cy+dy, d != 1)
				}
			}
		}
	}
	for i := 8; i < n-8; i++ {
		set(i, 6, i%2 == 0)
		set(6, i, i%2 == 0)
	}
	// áreas de formato e de versão: reservadas (preenchidas depois da máscara), sem apagar o que já é padrão fixo
	reservar := func(x, y int) {
		if !fixo[y][x] {
			set(x, y, false)
		}
	}
	for i := 0; i < 9; i++ {
		reservar(8, i)
		reservar(i, 8)
	}
	for i := 0; i < 8; i++ {
		reservar(n-1-i, 8)
		reservar(8, n-1-i)
	}
	set(8, n-8, true) // módulo escuro fixo
	if v >= 7 {
		for i := 0; i < 6; i++ {
			for j := 0; j < 3; j++ {
				reservar(i, n-11+j)
				reservar(n-11+j, i)
			}
		}
	}
	// o que já foi marcado como fixo e é reservado de formato/versão será preenchido depois; os dados vão no resto
	dados := make([][]bool, n)
	for i := range dados {
		dados[i] = make([]bool, n)
	}
	bit := 0
	for x := n - 1; x > 0; x -= 2 {
		if x == 6 {
			x--
		}
		for k := 0; k < n; k++ {
			y := k
			if (n-1-x)/2%2 == 0 {
				y = n - 1 - k
			}
			for _, xx := range []int{x, x - 1} {
				if fixo[y][xx] {
					continue
				}
				if bit < len(cw)*8 {
					dados[y][xx] = cw[bit/8]>>(7-bit%8)&1 == 1
				}
				bit++
			}
		}
	}
	melhor, melhorPontos := -1, 0
	var resultado [][]bool
	for mask := 0; mask < 8; mask++ {
		if mascaraFixa >= 0 && mask != mascaraFixa {
			continue
		}
		m := make([][]bool, n)
		for y := range m {
			m[y] = make([]bool, n)
			for x := range m[y] {
				if fixo[y][x] {
					m[y][x] = base[y][x]
				} else {
					m[y][x] = dados[y][x] != mascara(mask, x, y)
				}
			}
		}
		formato(m, n, mask)
		if v >= 7 {
			versao(m, n, v)
		}
		p := penalidade(m)
		if melhor < 0 || p < melhorPontos {
			melhor, melhorPontos, resultado = mask, p, m
		}
	}
	return resultado
}

func mascara(m, x, y int) bool {
	switch m {
	case 0:
		return (x+y)%2 == 0
	case 1:
		return y%2 == 0
	case 2:
		return x%3 == 0
	case 3:
		return (x+y)%3 == 0
	case 4:
		return (y/2+x/3)%2 == 0
	case 5:
		return x*y%2+x*y%3 == 0
	case 6:
		return (x*y%2+x*y%3)%2 == 0
	}
	return ((x+y)%2+x*y%3)%2 == 0
}

func bch(valor, gerador, bitsGerador int) int {
	r := valor
	for bitLen(r) >= bitsGerador {
		r ^= gerador << (bitLen(r) - bitsGerador)
	}
	return r
}

func bitLen(x int) int {
	n := 0
	for ; x > 0; x >>= 1 {
		n++
	}
	return n
}

// formato grava os 15 bits de formato (nível M = 00, máscara) nas duas cópias.
func formato(m [][]bool, n, mask int) {
	dados := 0<<3 | mask
	bits := (dados<<10 | bch(dados<<10, 0x537, 11)) ^ 0x5412
	b := func(i int) bool { return bits>>i&1 == 1 }
	for i := 0; i < 15; i++ {
		// cópia 1, ao redor do localizador superior esquerdo
		switch {
		case i < 6:
			m[i][8] = b(i)
		case i < 8:
			m[i+1][8] = b(i)
		case i == 8:
			m[8][7] = b(i)
		default:
			m[8][14-i] = b(i)
		}
		// cópia 2: coluna do localizador inferior esquerdo e linha do superior direito
		if i < 8 {
			m[8][n-1-i] = b(i)
		} else {
			m[n-15+i][8] = b(i)
		}
	}
	m[n-8][8] = true
}

func versao(m [][]bool, n, v int) {
	bits := v<<12 | bch(v<<12, 0x1F25, 13)
	for i := 0; i < 18; i++ {
		escuro := bits>>i&1 == 1
		m[i/3][n-11+i%3] = escuro
		m[n-11+i%3][i/3] = escuro
	}
}

func penalidade(m [][]bool) int {
	n := len(m)
	p := 0
	// regra 1: sequências de 5 ou mais módulos iguais
	for dir := 0; dir < 2; dir++ {
		for a := 0; a < n; a++ {
			corrida := 1
			for b := 1; b < n; b++ {
				x1, y1, x2, y2 := b, a, b-1, a
				if dir == 1 {
					x1, y1, x2, y2 = a, b, a, b-1
				}
				if m[y1][x1] == m[y2][x2] {
					corrida++
					if corrida == 5 {
						p += 3
					} else if corrida > 5 {
						p++
					}
				} else {
					corrida = 1
				}
			}
		}
	}
	// regra 2: blocos 2x2
	for y := 0; y < n-1; y++ {
		for x := 0; x < n-1; x++ {
			if m[y][x] == m[y][x+1] && m[y][x] == m[y+1][x] && m[y][x] == m[y+1][x+1] {
				p += 3
			}
		}
	}
	// regra 3: padrão parecido com o localizador (1:1:3:1:1) com 4 módulos claros de um lado
	padrao := []bool{true, false, true, true, true, false, true}
	claro := func(get func(i int) bool, ini int) bool {
		for i := 0; i < 4; i++ {
			if get(ini + i) {
				return false
			}
		}
		return true
	}
	for dir := 0; dir < 2; dir++ {
		for a := 0; a < n; a++ {
			get := func(i int) bool {
				if i < 0 || i >= n {
					return false
				}
				if dir == 0 {
					return m[a][i]
				}
				return m[i][a]
			}
			for i := 0; i+7 <= n; i++ {
				ok := true
				for k, v := range padrao {
					if get(i+k) != v {
						ok = false
						break
					}
				}
				if !ok {
					continue
				}
				if claro(get, i-4) {
					p += 40
				}
				if claro(get, i+7) {
					p += 40
				}
			}
		}
	}
	// regra 4: proporção de módulos escuros
	escuros := 0
	for _, l := range m {
		for _, c := range l {
			if c {
				escuros++
			}
		}
	}
	desvio := abs(escuros*100/(n*n) - 50)
	p += desvio / 5 * 10
	return p
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// SVG desenha a matriz (com a zona de silêncio de 4 módulos) como um <svg> de uma cor só, sem script.
func (m Matriz) SVG(tamanho int, rotulo string) string {
	n := len(m)
	var sb strings.Builder
	total := n + 8
	fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" shape-rendering="crispEdges" role="img" aria-label="%s"><rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, total, total, tamanho, tamanho, rotulo, total, total)
	for y, l := range m {
		for x := 0; x < n; {
			if !l[x] {
				x++
				continue
			}
			ini := x
			for x < n && l[x] {
				x++
			}
			fmt.Fprintf(&sb, "M%d %dh%dv1h-%dz", ini+4, y+4, x-ini, x-ini)
		}
	}
	sb.WriteString(`"/></svg>`)
	return sb.String()
}

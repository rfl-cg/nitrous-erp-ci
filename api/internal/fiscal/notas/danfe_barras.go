package notas

import (
	"strconv"
	"strings"

	"nitrous/api/internal/platform/br"
)

// Larguras dos símbolos 0–106, conforme o Code 128 de apps/web/src/lib/barcode.ts.
var largurasCode128 = strings.Fields("212222 222122 222221 121223 121322 131222 122213 122312 132212 221213 221312 231212 112232 122132 122231 113222 123122 123221 223211 221132 221231 213212 223112 312131 311222 321122 321221 312212 322112 322211 212123 212321 232121 111323 131123 131321 112313 132113 132311 211313 231113 231311 112133 112331 132131 113123 113321 133121 313121 211331 231131 213113 213311 213131 311123 311321 331121 312113 312311 332111 314111 221411 431111 111224 111422 121124 121421 141122 141221 112214 112412 122114 122411 142112 142211 241211 221114 413111 241112 134111 111242 121142 121241 114212 124112 124211 411212 421112 421211 212141 214121 412121 111143 111341 131141 114113 114311 411113 411311 113141 114131 311141 411131 211412 211214 211232 2331112")

func simbolosChave(chave string) []int {
	if len(chave) != 44 {
		return nil
	}
	simbolos := []int{105} // Start C: um símbolo por par de dígitos.
	soma := 105
	for i := 0; i < len(chave); i += 2 {
		if !br.DigitosExatos(chave[i:i+2], 2) {
			// Chaves alfanuméricas recebidas no XML: mesmo fallback B da impressão HTML.
			return simbolosChaveB(chave)
		}
		valor, _ := strconv.Atoi(chave[i : i+2])
		simbolos = append(simbolos, valor)
		soma += valor * (i/2 + 1)
	}
	return append(simbolos, soma%103, 106)
}

func simbolosChaveB(chave string) []int {
	simbolos := []int{104}
	soma := 104
	for i := range len(chave) {
		if chave[i] < '0' || (chave[i] > '9' && chave[i] < 'A') || chave[i] > 'Z' {
			return nil
		}
		valor := int(chave[i] - 32)
		simbolos = append(simbolos, valor)
		soma += valor * (i + 1)
	}
	return append(simbolos, soma%103, 106)
}

func (p *paginaDanfe) barras(chave string, x, y, largura float64) {
	simbolos := simbolosChave(chave)
	if len(simbolos) == 0 {
		return
	}
	modulo := largura / float64(11*len(simbolos)+2+20)
	x += 10 * modulo // área de silêncio à esquerda; a mesma área sobra à direita.
	for _, s := range simbolos {
		for i, dig := range largurasCode128[s] {
			w := float64(dig-'0') * modulo
			if i%2 == 0 {
				p.Rect(x, y, w, 13, "F")
			}
			x += w
		}
	}
}

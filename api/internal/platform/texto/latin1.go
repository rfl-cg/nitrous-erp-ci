package texto

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"
)

// Latin1 converte para ISO-8859-1, a codificação dos arquivos fiscais e contábeis (o SPED exige). O que não existe nele
// perde o acento (NFD) e, sem equivalente, vira «?». Quem já tem o texto em bytes UTF-8 chama esta função; quem lê
// Latin-1 usa DeLatin1, logo abaixo.
func Latin1(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		if r < 0x100 {
			out = append(out, byte(r))
			continue
		}
		var base byte = '?'
		d := norm.NFD.String(string(r))
		if r0, _ := utf8.DecodeRuneInString(d); r0 < 0x80 {
			base = byte(r0)
		}
		out = append(out, base)
	}
	return out
}

// Windows1252 converte para Windows-1252 (o leiaute do Domínio e da Alterdata, CON-07), que guarda também as aspas e os travessões
// tipográficos. Diferente de Latin1, o que não existe nele não perde o acento: vira «?», e o segundo valor conta quantos viraram.
func Windows1252(s string) ([]byte, int) {
	enc := charmap.Windows1252.NewEncoder()
	out := make([]byte, 0, len(s))
	trocados := 0
	for _, r := range s {
		b, err := enc.Bytes([]byte(string(r)))
		if err != nil || len(b) != 1 {
			out = append(out, '?')
			trocados++
			continue
		}
		out = append(out, b[0])
	}
	return out, trocados
}

// cp1252Alto cobre os bytes 0x80–0x9F do Windows-1252 (o resto do Latin-1 coincide com Unicode).
var cp1252Alto = map[byte]rune{
	0x80: '€', 0x82: '‚', 0x83: 'ƒ', 0x84: '„', 0x85: '…', 0x86: '†', 0x87: '‡', 0x88: 'ˆ', 0x89: '‰', 0x8A: 'Š', 0x8B: '‹', 0x8C: 'Œ', 0x8E: 'Ž',
	0x91: '‘', 0x92: '’', 0x93: '“', 0x94: '”', 0x95: '•', 0x96: '–', 0x97: '—', 0x98: '˜', 0x99: '™', 0x9A: 'š', 0x9B: '›', 0x9C: 'œ', 0x9E: 'ž', 0x9F: 'Ÿ',
}

// DeLatin1 devolve b (ISO 8859-1) em UTF-8. Com cp1252, os bytes 0x80–0x9F (menos os cinco sem uso) viram os caracteres do
// Windows-1252 («€», «“»…); sem ele, cada byte vira a runa de mesmo valor.
func DeLatin1(b []byte, cp1252 bool) string {
	var sb strings.Builder
	sb.Grow(len(b) + len(b)/8)
	for _, c := range b {
		if cp1252 {
			if r, ok := cp1252Alto[c]; ok {
				sb.WriteRune(r)
				continue
			}
		}
		sb.WriteRune(rune(c))
	}
	return sb.String()
}

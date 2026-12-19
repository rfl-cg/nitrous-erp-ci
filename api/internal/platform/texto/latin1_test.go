package texto

import (
	"bytes"
	"strings"
	"testing"
)

// DUP-110: Latin1 é a conversão única dos arquivos fiscais e contábeis (SPED). Os casos cobrem o que passa direto, o que
// perde o acento e o que vira «?».
func TestLatin1(t *testing.T) {
	casos := map[string]struct {
		in   string
		quer []byte
	}{
		"vazio":                {"", []byte{}},
		"ASCII":                {"Cliente 01", []byte("Cliente 01")},
		"acentos Latin-1":      {"ção", []byte{0xE7, 0xE3, 'o'}},
		"ő perde o acento":     {"ő", []byte{'o'}},
		"ș perde a vírgula":    {"ș", []byte{'s'}},
		"ł sem decomposição":   {"ł", []byte{'?'}},
		"euro sem equivalente": {"€", []byte{'?'}},
		"emoji":                {"a😀b", []byte{'a', '?', 'b'}},
	}
	for nome, c := range casos {
		if got := Latin1(c.in); !bytes.Equal(got, c.quer) {
			t.Errorf("%s: %q -> % x, quer % x", nome, c.in, got, c.quer)
		}
	}
}

// Gabarito do DUP-131: o decodificador único tem que dar o que as cópias do OFX e do planilha davam.
var cp1252Antigo = map[byte]rune{
	0x80: '€', 0x82: '‚', 0x83: 'ƒ', 0x84: '„', 0x85: '…', 0x86: '†', 0x87: '‡', 0x88: 'ˆ', 0x89: '‰', 0x8A: 'Š', 0x8B: '‹', 0x8C: 'Œ', 0x8E: 'Ž',
	0x91: '‘', 0x92: '’', 0x93: '“', 0x94: '”', 0x95: '•', 0x96: '–', 0x97: '—', 0x98: '˜', 0x99: '™', 0x9A: 'š', 0x9B: '›', 0x9C: 'œ', 0x9E: 'ž', 0x9F: 'Ÿ',
}

// deLatin1Antigo é o laço do OFX e do planilha (as duas cópias eram idênticas).
func deLatin1Antigo(b []byte) string {
	var sb strings.Builder
	for _, c := range b {
		if r, ok := cp1252Antigo[c]; ok {
			sb.WriteRune(r)
		} else {
			sb.WriteRune(rune(c))
		}
	}
	return sb.String()
}

func TestDeLatin1256Bytes(t *testing.T) {
	todos := make([]byte, 256)
	for i := range todos {
		todos[i] = byte(i)
	}
	if g, w := DeLatin1(todos, true), deLatin1Antigo(todos); g != w {
		t.Errorf("cp1252: saída difere do código antigo\n got %q\nwant %q", g, w)
	}
	if g := DeLatin1(todos, false); g != func() string {
		var sb strings.Builder
		for _, c := range todos {
			sb.WriteRune(rune(c))
		}
		return sb.String()
	}() {
		t.Errorf("latin1 puro: cada byte deve virar a runa de mesmo valor")
	}
	for _, c := range []struct {
		b      byte
		cp, lt rune
	}{{0x80, '€', 0x80}, {0x93, '“', 0x93}, {0x81, 0x81, 0x81}, {0xE7, 'ç', 'ç'}, {0x41, 'A', 'A'}} {
		if g := []rune(DeLatin1([]byte{c.b}, true)); len(g) != 1 || g[0] != c.cp {
			t.Errorf("cp1252 0x%02x = %q, quer %q", c.b, string(g), string(c.cp))
		}
		if g := []rune(DeLatin1([]byte{c.b}, false)); len(g) != 1 || g[0] != c.lt {
			t.Errorf("latin1 0x%02x = %q, quer %q", c.b, string(g), string(c.lt))
		}
	}
	if DeLatin1(nil, true) != "" {
		t.Error("vazio deve dar vazio")
	}
}

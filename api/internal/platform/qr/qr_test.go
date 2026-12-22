package qr

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// A matriz tem que ser idêntica à do qrcode-generator 1.5.2 (a lib que o app web já usa nos QR de proposta e Pix), para o mesmo texto:
// versão, dados, correção de erros, posição dos módulos, formato e versão. Um QR que sai diferente é um QR que o leitor pode não ler.
// A máscara escolhida pode diferir (a lib usa uma regra de penalidade antiga; a nossa é a da ISO), então basta que alguma das 8 máscaras
// dê a matriz idêntica. A escolha da máscara em si só afeta a legibilidade, não o conteúdo.
func TestMatrizIgualAReferencia(t *testing.T) {
	b, err := os.ReadFile("testdata/referencia.json")
	if err != nil {
		t.Fatal(err)
	}
	var casos []struct {
		Texto  string   `json:"texto"`
		Linhas []string `json:"linhas"`
	}
	if err := json.Unmarshal(b, &casos); err != nil {
		t.Fatal(err)
	}
	for _, c := range casos {
		igual := false
		for mask := 0; mask < 8 && !igual; mask++ {
			m, err := gerar(c.Texto, mask)
			if err != nil {
				t.Fatal(err)
			}
			if len(m) != len(c.Linhas) {
				t.Fatalf("%.20q: tamanho %d, esperado %d", c.Texto, len(m), len(c.Linhas))
			}
			igual = true
			for y, l := range c.Linhas {
				for x, ch := range l {
					if m[y][x] != (ch == '1') {
						igual = false
					}
				}
			}
		}
		if !igual {
			t.Fatalf("%.20q: nenhuma máscara reproduz a matriz da referência", c.Texto)
		}
	}
}

func TestTextoGrandeDemais(t *testing.T) {
	if _, err := Gerar(strings.Repeat("a", 1060)); err == nil {
		t.Fatal("1.060 bytes não cabem na versão 26-M")
	}
}

func TestSVG(t *testing.T) {
	m, _ := Gerar("https://www.nfse.gov.br/ConsultaPublica/?tpc=1&chave=1")
	s := m.SVG(96, "QR Code da consulta pública")
	if !strings.HasPrefix(s, "<svg ") || !strings.HasSuffix(s, "</svg>") || strings.Contains(s, "<script") || !strings.Contains(s, `aria-label="QR Code da consulta pública"`) {
		t.Fatalf("%.200s", s)
	}
}

// Matrizes de referência do qrcode-generator 1.5.2, em modo byte (M).
func TestMatrizQRLongo(t *testing.T) {
	for n, esperado := range map[int]string{
		214:  "d21b18fb5d0409bf32f0790fa620336334ceca09ae51f443cac74561bef803f5",
		1000: "63c4dd6b0188e185a19832f0f4c260133b58b166cdbb4515bdb2b2be0d1196c5",
	} {
		igual := false
		for mascara := 0; mascara < 8 && !igual; mascara++ {
			m, err := gerar(strings.Repeat("a", n), mascara)
			if err != nil {
				t.Fatal(err)
			}
			var bits strings.Builder
			for _, fila := range m {
				for _, escuro := range fila {
					if escuro {
						bits.WriteByte('1')
					} else {
						bits.WriteByte('0')
					}
				}
			}
			igual = fmt.Sprintf("%x", sha256.Sum256([]byte(bits.String()))) == esperado
		}
		if !igual {
			t.Fatalf("QR de %d bytes diverge da referência", n)
		}
	}
}

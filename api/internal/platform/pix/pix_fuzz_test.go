package pix

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// FuzzCampos: um BR Code colado de qualquer origem nunca derruba a leitura; o que ela aceita tem CRC que confere.
func FuzzCampos(f *testing.F) {
	bom, _ := BRCode(Cobranca{Chave: "+5511999998888", Valor: decimal.RequireFromString("12.50"), Nome: "Loja", Cidade: "Recife", TxID: "VENDA42", Descricao: "Pedido 42"})
	f.Add(bom)
	f.Add("000201")
	f.Add("6304ABCD")
	f.Add("0002ab6304")
	f.Add("00-1")
	f.Add(strings.Repeat("0099", 100) + "6304FFFF")
	f.Fuzz(func(t *testing.T, payload string) {
		if len(payload) > 64<<10 {
			return
		}
		campos, err := Campos(payload)
		if err != nil {
			return
		}
		crc, ok := campos["63"]
		if !ok || len(crc) != 4 {
			t.Fatalf("aceitou BR Code sem CRC: %q", payload)
		}
		if !strings.HasSuffix(payload, "6304"+crc) {
			t.Fatalf("o CRC não está no fim: %q", payload)
		}
	})
}

// FuzzNormalizarChave: nunca pânico; chave aceita volta no formato do Banco Central e normalizar de novo não muda.
func FuzzNormalizarChave(f *testing.F) {
	for _, tipo := range []string{TipoCPF, TipoCNPJ, TipoEmail, TipoTelefone, TipoAleatoria, "", "x"} {
		f.Add(tipo, "529.982.247-25")
		f.Add(tipo, "11.222.333/0001-81")
		f.Add(tipo, "Fulano@Nitrous.Test")
		f.Add(tipo, "(11) 99999-8888")
		f.Add(tipo, "123E4567-E12B-12D1-A456-426655440000")
		f.Add(tipo, "+55 0 0")
	}
	f.Fuzz(func(t *testing.T, tipo, chave string) {
		if len(chave) > 4096 {
			return
		}
		n, ok := NormalizarChave(tipo, chave)
		if !ok {
			return
		}
		if n == "" {
			t.Fatalf("chave aceita ficou vazia: %q (%s)", chave, tipo)
		}
		if tipo == TipoEmail && len(n) > 77 {
			t.Fatalf("e-mail com %d caracteres", len(n))
		}
		if tipo == TipoTelefone && (!strings.HasPrefix(n, "+55") || len(n) < 13 || len(n) > 14) {
			t.Fatalf("telefone fora do formato: %q", n)
		}
		n2, ok2 := NormalizarChave(tipo, n)
		if !ok2 || n2 != n {
			t.Fatalf("normalizar não é estável: %q -> %q -> %q (%v)", chave, n, n2, ok2)
		}
	})
}

func TestChaveGrandeTerminaRapido(t *testing.T) {
	for _, tipo := range []string{TipoCPF, TipoCNPJ, TipoEmail, TipoTelefone, TipoAleatoria} {
		ini := time.Now()
		NormalizarChave(tipo, strings.Repeat("0", 50<<20))
		if d := time.Since(ini); d > 5*time.Second {
			t.Errorf("%s: %s", tipo, d)
		}
	}
	ini := time.Now()
	_, _ = Campos(strings.Repeat("0000", 12<<20))
	if d := time.Since(ini); d > 5*time.Second {
		t.Errorf("Campos: %s", d)
	}
}

// TestCamposTamanhoComSinal: «00-1» e «00+9» passavam no Atoi e estouravam o corte do valor (pânico). Regressão do FuzzCampos.
func TestCamposTamanhoComSinal(t *testing.T) {
	for _, p := range []string{"00-1", "00+1abcd", "0002", "00-1" + strings.Repeat("0", 10), "00 1x", "6304-001"} {
		if _, err := Campos(p); err == nil {
			t.Errorf("%q deveria ser recusado", p)
		}
	}
}

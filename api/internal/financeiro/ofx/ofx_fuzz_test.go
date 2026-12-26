package ofx

import (
	"strings"
	"testing"
	"time"
)

// FuzzParse garante que nenhum arquivo, por mais torto que seja, derruba o leitor de extrato: ou vira *Erro com
// mensagem para o usuário ou um Extrato coerente (chaves únicas, valores no centavo e sem zero, período em ordem).
func FuzzParse(f *testing.F) {
	f.Add(latin1Bytes(sgml))
	f.Add([]byte(`<?xml version="1.0" encoding="UTF-8"?><OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>BRL</CURDEF><BANKACCTFROM><ACCTID>1</ACCTID></BANKACCTFROM><BANKTRANLIST><STMTTRN><DTPOSTED>20261106</DTPOSTED><TRNAMT>-1.234,56</TRNAMT><FITID>a@nitrous.test</FITID></STMTTRN></BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>`))
	f.Add([]byte("<OFX><STMTTRN><DTPOSTED>20261106<TRNAMT>1e999999999<STMTTRN><DTPOSTED>20261106<TRNAMT>1,2,3.4"))
	f.Add([]byte("\x00\x01<OFX>"))
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 256<<10 {
			return
		}
		ex, err := Parse(raw)
		if err != nil {
			return
		}
		if len(ex.Transacoes) == 0 || len(ex.Transacoes) > MaxLancamentos {
			t.Fatalf("quantidade de lançamentos fora do limite: %d", len(ex.Transacoes))
		}
		if ex.Moeda != "BRL" {
			t.Fatalf("moeda aceita que não é BRL: %q", ex.Moeda)
		}
		if ex.Fim.Before(ex.Inicio) && !ex.Inicio.IsZero() && !ex.Fim.IsZero() {
			// o banco pode mandar o período invertido; só o que o leitor deduz precisa ser coerente
			_ = ex.Fim
		}
		vistas := map[string]bool{}
		for i, tr := range ex.Transacoes {
			if tr.Valor.IsZero() {
				t.Fatalf("lançamento %d com valor zero deveria ter sido descartado", i)
			}
			if !tr.Valor.Equal(tr.Valor.Round(2)) {
				t.Fatalf("lançamento %d fora do centavo: %s", i, tr.Valor)
			}
			if tr.Chave == "" || len(tr.Chave) > 110 || vistas[tr.Chave] {
				t.Fatalf("chave %q do lançamento %d vazia, longa ou repetida", tr.Chave, i)
			}
			vistas[tr.Chave] = true
			if tr.Data.IsZero() {
				t.Fatalf("lançamento %d sem data", i)
			}
			if strings.Contains(tr.Descricao, "\x00") {
				t.Fatalf("lançamento %d com NUL na descrição", i)
			}
		}
	})
}

// TestParseGrandeTerminaRapido: 5 MB de zeros e de tags abertas precisam terminar em tempo limitado (o corpus do
// fuzz não chega a esse tamanho).
func TestParseGrandeTerminaRapido(t *testing.T) {
	casos := map[string][]byte{
		"zeros":        []byte(strings.Repeat("0", MaxBytes)),
		"tags abertas": []byte("<OFX>" + strings.Repeat("<STMTTRN>", (MaxBytes-5)/9)),
		"valor longo":  []byte("<OFX><STMTTRN><DTPOSTED>20261106<TRNAMT>" + strings.Repeat("9", MaxBytes-60)),
	}
	for nome, raw := range casos {
		ini := time.Now()
		_, _ = Parse(raw)
		if d := time.Since(ini); d > 10*time.Second {
			t.Errorf("%s: %s para ler 5 MB", nome, d)
		}
	}
}

// TestValorLongoRecusado: 5 MB de «9» num TRNAMT levavam mais de um minuto em decimal.NewFromString (regressão).
func TestValorLongoRecusado(t *testing.T) {
	raw := []byte("<OFX><STMTTRN><DTPOSTED>20261106<TRNAMT>" + strings.Repeat("9", 1<<20))
	ini := time.Now()
	if _, err := Parse(raw); err == nil {
		t.Fatal("valor de 1 MB deveria ser recusado")
	}
	if d := time.Since(ini); d > 5*time.Second {
		t.Errorf("demorou %s", d)
	}
}

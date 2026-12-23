package cnab

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

func diaT(a, m, d int) time.Time { return time.Date(a, time.Month(m), d, 0, 0, 0, 0, time.UTC) }

// barrasConvenio monta um código de arrecadação de 44 dígitos (identificador id, segmento seg) com o DV certo.
func barrasConvenio(seg, id string, valorCent string, livre string) string {
	sem := "8" + seg + id + strings.Repeat("0", 11-len(valorCent)) + valorCent + livre
	// sem tem 3 + 11 + 25 = 39+... completa para 43
	for len(sem) < 43 {
		sem += "0"
	}
	return sem[:3] + string(rune('0'+dvConvenio(id[0], sem))) + sem[3:]
}

func TestFatorIdaEVolta(t *testing.T) {
	ref := diaT(2026, 12, 2)
	casos := []time.Time{
		diaT(2025, 2, 21), // último fator antes do reinício, 9999
		diaT(2025, 2, 22), // recomeça em 1000 (FEBRABAN)
		diaT(2025, 2, 23),
		diaT(2026, 12, 2),
		diaT(2027, 3, 15),
		diaT(2031, 1, 1),
	}
	for _, v := range casos {
		f, err := Fator(v)
		if err != nil {
			t.Fatal(err)
		}
		n := int(f[0]-'0')*1000 + int(f[1]-'0')*100 + int(f[2]-'0')*10 + int(f[3]-'0')
		got, err := VencimentoDoFator(n, ref)
		if err != nil || got == nil || !got.Equal(v) {
			t.Errorf("vencimento %s: fator %s voltou %v (%v)", v.Format("2006-01-02"), f, got, err)
		}
	}
	if f, _ := Fator(diaT(2025, 2, 21)); f != "9999" {
		t.Errorf("21/02/2025 deveria ser 9999, veio %s", f)
	}
	if f, _ := Fator(diaT(2025, 2, 22)); f != "1000" {
		t.Errorf("22/02/2025 deveria recomeçar em 1000, veio %s", f)
	}
	if v, err := VencimentoDoFator(0, ref); v != nil || err != nil {
		t.Errorf("fator 0000 não tem data: %v %v", v, err)
	}
	if _, err := VencimentoDoFator(500, ref); err == nil {
		t.Error("fator abaixo de 1000 deveria falhar")
	}
}

func TestLerCodigoBanco(t *testing.T) {
	ref := diaT(2026, 12, 2)
	livre := "0000123456789012345678901"
	casos := []struct {
		nome  string
		venc  time.Time
		valor string
	}{
		{"antes do reinício", diaT(2025, 2, 21), "150.00"},
		{"depois do reinício", diaT(2025, 2, 22), "1234.56"},
		{"futuro (ciclo novo)", diaT(2027, 8, 10), "0.01"},
		{"passado recente", diaT(2026, 11, 20), "99999999.99"},
	}
	for _, c := range casos {
		valor := decimal.RequireFromString(c.valor)
		barras, err := CodigoBarras("341", c.venc, valor, livre)
		if err != nil {
			t.Fatal(c.nome, err)
		}
		linha, _ := LinhaDigitavel(barras)
		for _, entrada := range []string{barras, linha, br.Digits(linha), " " + linha + "\n"} {
			l, err := LerCodigo(entrada, ref)
			if err != nil {
				t.Fatalf("%s (%q): %v", c.nome, entrada, err)
			}
			if l.Tipo != "banco" || l.Banco != "341" || l.CodigoBarras != barras || l.Linha != linha {
				t.Errorf("%s: leitura %+v", c.nome, l)
			}
			if l.Vencimento == nil || !l.Vencimento.Equal(c.venc) {
				t.Errorf("%s: vencimento %v, queria %s", c.nome, l.Vencimento, c.venc.Format("2006-01-02"))
			}
			if l.Valor == nil || !l.Valor.Equal(valor) {
				t.Errorf("%s: valor %v, queria %s", c.nome, l.Valor, c.valor)
			}
		}
	}
}

func TestLerCodigoBancoSemValorNemData(t *testing.T) {
	// fator 0000 e valor zerado: boleto à vista com valor livre
	sem := "341" + "9" + "0000" + "0000000000" + "0000123456789012345678901"
	barras := sem[:4] + string(rune('0'+Mod11Barras(sem))) + sem[4:]
	l, err := LerCodigo(barras, diaT(2026, 12, 2))
	if err != nil {
		t.Fatal(err)
	}
	if l.Vencimento != nil || l.Valor != nil {
		t.Errorf("esperava sem data e sem valor: %+v", l)
	}
}

func TestLerCodigoBancoInvalidos(t *testing.T) {
	ref := diaT(2026, 12, 2)
	barras, _ := CodigoBarras("001", diaT(2026, 12, 20), decimal.RequireFromString("300.00"), "0000123456789012345678901")
	linha, _ := LinhaDigitavel(barras)
	d := br.Digits(linha)
	troca := func(s string, i int) string { // muda um dígito
		b := []byte(s)
		b[i] = '0' + (b[i]-'0'+1)%10
		return string(b)
	}
	casos := []struct{ nome, entrada, erro string }{
		{"vazio", "", "informe"},
		{"letras", "abc", "informe"},
		{"tamanho", d[:30], "dígitos"},
		{"dv do campo 1", troca(d, 9), "campo 1"},
		{"dv do campo 2", troca(d, 20), "campo 2"},
		{"dv do campo 3", troca(d, 31), "campo 3"},
		{"dv geral na linha", troca(d, 32), "verificador"},
		{"valor adulterado na linha", troca(d, 40), "verificador"},
		{"dv geral nas barras", troca(barras, 4), "verificador"},
		{"valor adulterado nas barras", troca(barras, 30), "verificador"},
		{"48 dígitos sem 8", "3" + d, "começa com 8"},
	}
	for _, c := range casos {
		_, err := LerCodigo(c.entrada, ref)
		if err == nil || !strings.Contains(err.Error(), c.erro) {
			t.Errorf("%s: erro %v, esperava conter %q", c.nome, err, c.erro)
		}
	}
}

func TestLerCodigoConvenio(t *testing.T) {
	ref := diaT(2026, 12, 2)
	casos := []struct {
		nome, seg, id string
		cent          string
		valor         string // vazio: sem valor
	}{
		{"energia mod10", "3", "6", "12345", "123.45"},
		{"energia mod11", "3", "8", "1000000", "10000.00"},
		{"saneamento mod 11 referência", "2", "9", "500", ""},
		{"telecom mod10 referência", "4", "7", "500", ""},
		{"tributo valor livre", "5", "6", "0", ""},
	}
	for _, c := range casos {
		barras := barrasConvenio(c.seg, c.id, c.cent, "00001234567890123456789")
		if len(barras) != 44 {
			t.Fatalf("%s: barras com %d dígitos", c.nome, len(barras))
		}
		linha := linhaConvenio(barras)
		if len(br.Digits(linha)) != 48 {
			t.Fatalf("%s: linha com %d dígitos", c.nome, len(br.Digits(linha)))
		}
		for _, entrada := range []string{barras, linha, br.Digits(linha)} {
			l, err := LerCodigo(entrada, ref)
			if err != nil {
				t.Fatalf("%s (%q): %v", c.nome, entrada, err)
			}
			if l.Tipo != "convenio" || l.CodigoBarras != barras || l.Segmento != c.seg || l.Banco != "" || l.Vencimento != nil {
				t.Errorf("%s: leitura %+v", c.nome, l)
			}
			switch {
			case c.valor == "" && l.Valor != nil:
				t.Errorf("%s: não devia ter valor, veio %s", c.nome, l.Valor)
			case c.valor != "" && (l.Valor == nil || l.Valor.StringFixed(2) != c.valor):
				t.Errorf("%s: valor %v, queria %s", c.nome, l.Valor, c.valor)
			}
		}
	}
}

func TestLerCodigoConvenioInvalidos(t *testing.T) {
	ref := diaT(2026, 12, 2)
	for _, id := range []string{"6", "8"} {
		barras := barrasConvenio("3", id, "12345", "00001234567890123456789")
		d := br.Digits(linhaConvenio(barras))
		troca := func(s string, i int) string {
			b := []byte(s)
			b[i] = '0' + (b[i]-'0'+1)%10
			return string(b)
		}
		casos := []struct{ nome, entrada, erro string }{
			{"dv do campo 1", troca(d, 11), "campo 1"},
			{"dv do campo 3", troca(d, 35), "campo 3"},
			{"dado alterado no campo 4", troca(d, 40), "campo 4"},
			{"dv geral nas barras", troca(barras, 3), "verificador"},
			{"valor alterado nas barras", troca(barras, 8), "verificador"},
			{"47 dígitos com 8", d[:47], "47 dígitos"},
		}
		for _, c := range casos {
			if _, err := LerCodigo(c.entrada, ref); err == nil || !strings.Contains(err.Error(), c.erro) {
				t.Errorf("id %s, %s: erro %v, esperava conter %q", id, c.nome, err, c.erro)
			}
		}
	}
	if _, err := LerCodigo("8"+"3"+"5"+strings.Repeat("0", 41), ref); err == nil {
		t.Error("identificador 5 deveria falhar")
	}
}

// Vetores públicos de boletos reais (testes do repositório github.com/mrmgomes/boleto-utils, MIT): conferem os módulos
// 10 e 11 e o fator contra uma implementação independente da nossa.
func TestLerCodigoVetoresPublicos(t *testing.T) {
	casos := []struct {
		nome, linha, barras, valor, venc string
		ref                              time.Time
		tipo, banco                      string
	}{
		{"Bradesco", "23790448095616862379336011058009740430000124020", "", "1240.20", "2008-11-01", diaT(2008, 10, 15), "banco", "237"},
		{"Caixa", "10492006506100010004200997263900989810000021403", "10499898100000214032006561000100040099726390", "214.03", "2022-05-10", diaT(2022, 5, 1), "banco", "104"},
		{"convênio 8386", "838600000050096000190009000801782309000343062712", "83860000005096000190000008017823000034306271", "509.60", "", diaT(2022, 5, 1), "convenio", ""},
		{"convênio 8463", "846300000003299902962024004101360008002006441147", "84630000000299902962020041013600000200644114", "29.99", "", diaT(2022, 5, 1), "convenio", ""},
		{"convênio 8582 (mod 11)", "858200000007572503282030560708202107539591904460", "85820000000572503282035607082021053959190446", "57.25", "", diaT(2022, 5, 1), "convenio", ""},
	}
	for _, c := range casos {
		l, err := LerCodigo(c.linha, c.ref)
		if err != nil {
			t.Fatalf("%s: %v", c.nome, err)
		}
		if l.Tipo != c.tipo || l.Banco != c.banco || l.Valor == nil || l.Valor.StringFixed(2) != c.valor {
			t.Errorf("%s: %+v", c.nome, l)
		}
		if c.barras != "" && l.CodigoBarras != c.barras {
			t.Errorf("%s: barras %s", c.nome, l.CodigoBarras)
		}
		if c.venc == "" && l.Vencimento != nil || c.venc != "" && (l.Vencimento == nil || l.Vencimento.Format("2006-01-02") != c.venc) {
			t.Errorf("%s: vencimento %v, queria %q", c.nome, l.Vencimento, c.venc)
		}
		// o código de barras de 44 dígitos lido dá o mesmo resultado
		if b, err := LerCodigo(l.CodigoBarras, c.ref); err != nil || b.CodigoBarras != l.CodigoBarras {
			t.Errorf("%s: leitura pelas barras: %v", c.nome, err)
		}
	}
}

package cnab

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// Santander, Caixa, Sicoob, Sicredi, Banrisul e Banco do Nordeste (F-06b). Os dígitos esperados foram calculados à
// parte, pela regra de cada banco (módulo 11 com pesos 2 a 9, pesos 3-1-9-7 do Sicoob, duplo dígito do Banrisul),
// e as posições dos registros estão escritas aqui à mão, independentes das tabelas de cada layout. Nenhum arquivo
// foi aceito por banco de verdade: veja a nota de homologação do Catalogo.

func cedenteSantander() Cedente {
	return Cedente{Nome: "Loja Exemplo Ltda", Documento: "11222333000181", Agencia: "1234", AgenciaDV: "5", Conta: "12345678", ContaDV: "9", Convenio: "1234567", Carteira: "101"}
}

func cedenteCaixa() Cedente {
	return Cedente{Nome: "Loja Exemplo Ltda", Documento: "11222333000181", Agencia: "1234", AgenciaDV: "3", Conta: "12345", ContaDV: "6", Convenio: "043210", Carteira: "RG"}
}

func cedenteSicoob() Cedente {
	return Cedente{Nome: "Loja Exemplo Ltda", Documento: "11222333000181", Agencia: "3001", AgenciaDV: "5", Conta: "123456", ContaDV: "7", Convenio: "1234567", Carteira: "1"}
}

func cedenteSicredi() Cedente {
	return Cedente{Nome: "Loja Exemplo Ltda", Documento: "11222333000181", Agencia: "0165", Conta: "12345", ContaDV: "6", Convenio: "12345", Variacao: "03", Carteira: "1"}
}

func cedenteBanrisul() Cedente {
	return Cedente{Nome: "Loja Exemplo Ltda", Documento: "11222333000181", Agencia: "1234", Conta: "1234567", ContaDV: "8", Convenio: "1234567890123", Carteira: "1"}
}

func cedenteBNB() Cedente {
	return Cedente{Nome: "Loja Exemplo Ltda", Documento: "11222333000181", Agencia: "0057", Conta: "123456", ContaDV: "7", Carteira: "21"}
}

type casoBanco struct {
	banco, formato string
	c              Cedente
}

func novosBancos() []casoBanco {
	return []casoBanco{
		{"033", "cnab240", cedenteSantander()}, {"104", "cnab240", cedenteCaixa()}, {"756", "cnab240", cedenteSicoob()},
		{"748", "cnab240", cedenteSicredi()}, {"041", "cnab400", cedenteBanrisul()}, {"004", "cnab400", cedenteBNB()},
	}
}

// fixaAnoSicredi deixa o ano do nosso número do Sicredi em 2026 durante o teste.
func fixaAnoSicredi(t *testing.T) {
	t.Helper()
	antes := agoraSicredi
	agoraSicredi = func() time.Time { return time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { agoraSicredi = antes })
}

func TestNossoNumeroECampoLivreDosNovosBancos(t *testing.T) {
	fixaAnoSicredi(t)
	caixa7 := cedenteCaixa()
	caixa7.Convenio = "1234567"
	for _, caso := range []struct {
		nome                     string
		banco, formato           string
		c                        Cedente
		seq                      int64
		arquivo, impresso, livre string
	}{
		{"Santander", "033", "cnab240", cedenteSantander(), 42, "0000000000426", "000000000042-6", "9123456700000000004260101"},
		{"Caixa, beneficiário de 6 dígitos (DV 5)", "104", "cnab240", cedenteCaixa(), 1, "14000000000000001", "14000000000000001-4", "0432105000100040000000014"},
		{"Caixa, beneficiário de 7 dígitos", "104", "cnab240", caixa7, 1, "14000000000000001", "14000000000000001-4", "1234567000100040000000014"},
		{"Sicoob, seq 1", "756", "cnab240", cedenteSicoob(), 1, "00000011", "0000001-1", "1300101123456700000011001"},
		{"Sicoob, seq 42", "756", "cnab240", cedenteSicoob(), 42, "00000423", "0000042-3", "1300101123456700000423001"},
		{"Sicredi, byte 2", "748", "cnab240", cedenteSicredi(), 1, "262000017", "26/200001-7", "1126200001701650312345109"},
		{"Sicredi, byte 3 depois de 99.999", "748", "cnab240", cedenteSicredi(), 100000, "263000010", "26/300001-0", ""},
		{"Banrisul, seq 1", "041", "cnab400", cedenteBanrisul(), 1, "0000000183", "00000001-83", "2112345678901000000014042"},
		{"Banrisul, seq 12345678", "041", "cnab400", cedenteBanrisul(), 12345678, "1234567825", "12345678-25", ""},
		{"Nordeste, seq 1", "004", "cnab400", cedenteBNB(), 1, "00000019", "0000001-9", "0057012345670000001921000"},
		{"Nordeste, seq 42", "004", "cnab400", cedenteBNB(), 42, "00000426", "0000042-6", ""},
	} {
		l, err := Obter(caso.banco, caso.formato)
		if err != nil {
			t.Fatal(err)
		}
		n, err := l.NossoNumero(caso.c, caso.seq)
		if err != nil {
			t.Fatalf("%s: %v", caso.nome, err)
		}
		if n.Arquivo != caso.arquivo || n.Impresso != caso.impresso || n.Sequencial != caso.seq {
			t.Errorf("%s: nosso número %+v, esperado %s e %s", caso.nome, n, caso.arquivo, caso.impresso)
		}
		if caso.livre != "" {
			livre, err := l.CampoLivre(caso.c, n)
			if err != nil || livre != caso.livre || len(livre) != 25 {
				t.Errorf("%s: campo livre %q (%v), esperado %q", caso.nome, livre, err, caso.livre)
			}
		}
		if l.ChaveNosso(n.Arquivo) != l.ChaveNosso(strings.TrimLeft(n.Arquivo, "0")) {
			t.Errorf("%s: a chave do nosso número muda com os zeros à esquerda", caso.nome)
		}
	}
}

func TestDigitosDosNovosBancos(t *testing.T) {
	// módulo 11 com resto 0 e 1 virando 0 (Santander, Caixa, Sicredi, Nordeste)
	for entrada, esperado := range map[string]int{"000000000042": 6, "14000000000000001": 4, "043210": 5, "0000001": 9, "0000042": 6} {
		if got := mod11Zero(entrada, 9); got != esperado {
			t.Errorf("mod11Zero(%s) = %d, esperado %d", entrada, got, esperado)
		}
	}
	// resto 0 e 1 dão 0 e resto 10 dá 1 ("0" tem resto 0; "6" soma 12, resto 1; "5" soma 10, resto 10)
	if mod11Zero("0", 9) != 0 || mod11Zero("6", 9) != 0 || mod11Zero("5", 9) != 1 {
		t.Error("regra do resto 0, 1 e 10")
	}
	// Sicoob: pesos 3, 1, 9, 7
	for _, c := range []struct {
		coop, cli string
		seq       int64
		dv        int
	}{{"3001", "1234567", 1, 1}, {"3001", "1234567", 42, 3}, {"0001", "1", 1, 0}} {
		if got := dvSicoob(c.coop, c.cli, c.seq); got != c.dv {
			t.Errorf("dvSicoob(%s, %s, %d) = %d, esperado %d", c.coop, c.cli, c.seq, got, c.dv)
		}
	}
	// Banrisul: o primeiro dígito é o módulo 10; resto 1 no módulo 11 soma 1 ao primeiro e refaz
	for campo, esperado := range map[string]string{"00000001": "83", "12345678": "25", "99999999": "88"} {
		if got := duploDigitoBanrisul(campo); got != esperado {
			t.Errorf("duploDigitoBanrisul(%s) = %s, esperado %s", campo, got, esperado)
		}
	}
	// qualquer campo: dois dígitos, e o segundo confere com o módulo 11 do campo mais o primeiro
	for i := 0; i < 200; i++ {
		campo := zeros(itoaN(i*37+11), 8)
		dd := duploDigitoBanrisul(campo)
		if len(dd) != 2 {
			t.Fatalf("duplo dígito de %s: %q", campo, dd)
		}
		r := resto11(campo+dd[:1], 7)
		if want := map[bool]int{true: 0, false: 11 - r}[r <= 1]; int(dd[1]-'0') != want {
			t.Fatalf("duplo dígito de %s = %s: segundo dígito deveria ser %d", campo, dd, want)
		}
	}
}

func itoaN(n int) string {
	if n == 0 {
		return "0"
	}
	var s string
	for ; n > 0; n /= 10 {
		s = string(rune('0'+n%10)) + s
	}
	return s
}

func TestEmitirBoletoDosNovosBancos(t *testing.T) {
	fixaAnoSicredi(t)
	for _, caso := range novosBancos() {
		l, err := Obter(caso.banco, caso.formato)
		if err != nil {
			t.Fatal(err)
		}
		b, err := Emitir(l, caso.c, 7, dia("2026-12-10"), decimal.RequireFromString("1250.90"))
		if err != nil {
			t.Fatalf("%s: %v", caso.banco, err)
		}
		if len(b.CodigoBarras) != 44 || len(b.LinhaDigitavel) != 54 || !ValidarBarras(b.CodigoBarras) || !strings.HasPrefix(b.CodigoBarras, caso.banco+"9") {
			t.Fatalf("%s: boleto inválido %+v", caso.banco, b)
		}
		fator, _ := Fator(dia("2026-12-10"))
		if b.CodigoBarras[5:9] != fator || b.CodigoBarras[9:19] != "0000125090" || b.CodigoBarras[19:] != b.CampoLivre {
			t.Fatalf("%s: fator, valor e campo livre no código de barras: %q", caso.banco, b.CodigoBarras)
		}
		if m := l.ValidarCedente(caso.c); len(m) != 0 {
			t.Fatalf("%s: configuração de exemplo recusada: %v", caso.banco, m)
		}
	}
	// o limite da numeração vira erro, não número truncado
	l, _ := Obter("004", "cnab400")
	if _, err := l.NossoNumero(cedenteBNB(), 10000000); err == nil {
		t.Fatal("Nordeste: sequencial além de 7 dígitos deveria dar erro")
	}
	l, _ = Obter("748", "cnab240")
	if _, err := l.NossoNumero(cedenteSicredi(), 8*99999+1); err == nil {
		t.Fatal("Sicredi: sequencial além do limite deveria dar erro")
	}
}

func TestValidarCedenteDosNovosBancos(t *testing.T) {
	ruim := func(banco, formato string, mut func(c *Cedente), campo string) {
		t.Helper()
		var base Cedente
		for _, caso := range novosBancos() {
			if caso.banco == banco {
				base = caso.c
			}
		}
		mut(&base)
		l, _ := Obter(banco, formato)
		if m := l.ValidarCedente(base); m[campo] == "" {
			t.Errorf("%s: esperava erro em %q, veio %v", banco, campo, m)
		}
	}
	ruim("033", "cnab240", func(c *Cedente) { c.Carteira = "102" }, "carteira")
	ruim("033", "cnab240", func(c *Cedente) { c.Convenio = "12345678" }, "convenio")
	ruim("033", "cnab240", func(c *Cedente) { c.Agencia = "12345" }, "conta_bancaria_id")
	ruim("104", "cnab240", func(c *Cedente) { c.Carteira = "SR" }, "carteira")
	ruim("104", "cnab240", func(c *Cedente) { c.Convenio = "12345" }, "convenio")
	ruim("104", "cnab240", func(c *Cedente) { c.AgenciaDV = "" }, "conta_bancaria_id")
	ruim("756", "cnab240", func(c *Cedente) { c.AgenciaDV = " " }, "conta_bancaria_id")
	ruim("756", "cnab240", func(c *Cedente) { c.Carteira = "3" }, "carteira")
	ruim("756", "cnab240", func(c *Cedente) { c.Convenio = "" }, "convenio")
	ruim("748", "cnab240", func(c *Cedente) { c.Variacao = "" }, "variacao")
	ruim("748", "cnab240", func(c *Cedente) { c.Convenio = "123456" }, "convenio")
	ruim("041", "cnab400", func(c *Cedente) { c.Convenio = "123456789" }, "convenio")
	ruim("041", "cnab400", func(c *Cedente) { c.Carteira = "R" }, "carteira")
	ruim("004", "cnab400", func(c *Cedente) { c.Carteira = "31" }, "carteira")
	ruim("004", "cnab400", func(c *Cedente) { c.Agencia = "57" }, "conta_bancaria_id")
	// o Santander aceita o código de transmissão em Variação, só com números
	l, _ := Obter("033", "cnab240")
	c := cedenteSantander()
	c.Variacao = "ABC"
	if m := l.ValidarCedente(c); m["variacao"] == "" {
		t.Error("Santander: código de transmissão com letras deveria dar erro")
	}
}

func TestEscopoDosNovosBancos(t *testing.T) {
	// numeração por código do beneficiário (Santander, Caixa, Banrisul) ou por cooperativa e código (Sicoob, Sicredi)
	a, b := cedenteSantander(), cedenteSantander()
	b.Agencia, b.Conta, b.Carteira = "9999", "87654321", "201"
	if a.Escopo("033") != b.Escopo("033") || a.Escopo("033") != "033/1234567" {
		t.Errorf("Santander: %q e %q", a.Escopo("033"), b.Escopo("033"))
	}
	if cedenteCaixa().Escopo("104") != "104/43210" || cedenteBanrisul().Escopo("041") != "041/1234567890123" {
		t.Errorf("Caixa e Banrisul: %q, %q", cedenteCaixa().Escopo("104"), cedenteBanrisul().Escopo("041"))
	}
	if cedenteSicoob().Escopo("756") != "756/3001/1234567" || cedenteSicredi().Escopo("748") != "748/165/12345" {
		t.Errorf("Sicoob e Sicredi: %q, %q", cedenteSicoob().Escopo("756"), cedenteSicredi().Escopo("748"))
	}
	c2 := cedenteSicoob()
	c2.Agencia = "3002"
	if c2.Escopo("756") == cedenteSicoob().Escopo("756") {
		t.Error("Sicoob: outra cooperativa precisa de outra numeração")
	}
	// o Nordeste segue agência, conta e carteira
	if cedenteBNB().Escopo("004") != "004/57/123456/21" {
		t.Errorf("Nordeste: %q", cedenteBNB().Escopo("004"))
	}
}

func TestCatalogoDosNovosBancos(t *testing.T) {
	formatos := map[string]string{"033": "cnab240", "104": "cnab240", "756": "cnab240", "748": "cnab240", "041": "cnab400", "004": "cnab400"}
	segundo := map[string]string{"748": "cnab400"} // o Sicredi tem os dois layouts
	for _, b := range Catalogo() {
		f, novo := formatos[b.Codigo]
		if !novo {
			continue
		}
		if b.Codigo == "748" {
			if len(b.Formatos) != 2 || b.Formatos[0] != "cnab240" || b.Formatos[1] != "cnab400" || b.Homologado {
				t.Errorf("%s: %+v", b.Nome, b)
			}
			if l, err := Obter("748", segundo["748"]); err != nil || l.Formato() != "cnab400" {
				t.Errorf("Sicredi 400: %v", err)
			}
			continue
		}
		if len(b.Formatos) != 1 || b.Formatos[0] != f || b.Homologado || !strings.Contains(b.Observacao, "sem homologação") {
			t.Errorf("%s: %+v", b.Nome, b)
		}
		if fs := Formatos(b.Codigo); len(fs) != 1 || fs[0] != f {
			t.Errorf("%s: formatos %v", b.Nome, fs)
		}
		l, err := Obter(b.Codigo, f)
		if err != nil || l.Banco().Codigo != b.Codigo || l.Formato() != f {
			t.Errorf("%s: %v", b.Nome, err)
		}
		if _, err := Obter(b.Codigo, map[string]string{"cnab240": "cnab400", "cnab400": "cnab240"}[f]); err == nil {
			t.Errorf("%s: o outro formato não existe", b.Nome)
		}
	}
	// só o HSBC continua sem layout
	for _, b := range Catalogo() {
		if (len(b.Formatos) == 0) != (b.Codigo == "399") {
			t.Errorf("%s: formatos %v", b.Nome, b.Formatos)
		}
	}
}

// ---- remessa ----

type conferencia struct {
	linha, ini, fim int // linha 0 = header de arquivo
	esperado        string
}

func gerarNovo(t *testing.T, caso casoBanco, numTitulos int) []linhaN {
	t.Helper()
	fixaAnoSicredi(t)
	l, _ := Obter(caso.banco, caso.formato)
	arq, err := l.GerarRemessa(Remessa{Cedente: caso.c, Numero: 12, Geracao: time.Date(2026, 11, 9, 14, 30, 5, 0, time.UTC), Titulos: titulosDeTeste(l, caso.c)[:numTitulos]})
	if err != nil {
		t.Fatalf("%s: %v", caso.banco, err)
	}
	return linhasDe(arq)
}

func conferir(t *testing.T, banco string, ls []linhaN, cs []conferencia) {
	t.Helper()
	for _, c := range cs {
		if got := linha(ls[c.linha].texto).pos(c.ini, c.fim); got != c.esperado {
			t.Errorf("%s linha %d posições %d-%d: %q, esperado %q", banco, c.linha+1, c.ini, c.fim, got, c.esperado)
		}
	}
}

func TestRemessa240DosNovosBancos(t *testing.T) {
	// 3 boletos: header de arquivo, header de lote, 3 × (P, Q, R), trailer de lote e de arquivo
	branco := func(n int) string { return strings.Repeat(" ", n) }
	zero := func(n int) string { return strings.Repeat("0", n) }
	tabela := map[string][]conferencia{
		"033": {
			{0, 1, 8, "03300000"}, {0, 9, 16, branco(8)}, {0, 17, 32, "2011222333000181"}, {0, 33, 47, "123400001234567"}, {0, 73, 102, "LOJA EXEMPLO LTDA" + branco(13)},
			{0, 103, 117, "BANCO SANTANDER"}, {0, 143, 151, "109112026"}, {0, 152, 157, branco(6)}, {0, 158, 166, "000012040"}, {0, 167, 171, branco(5)},
			{1, 1, 8, "03300011"}, {1, 9, 16, "R01  030"}, {1, 18, 33, "2011222333000181"}, {1, 34, 53, branco(20)}, {1, 54, 68, "123400001234567"},
			{1, 184, 199, "0000001209112026"},
			{2, 14, 17, "P 01"}, {2, 18, 22, "12345"}, {2, 23, 32, "0123456789"}, {2, 33, 42, "0123456789"}, {2, 45, 57, "0000000000019"}, {2, 58, 62, "512  "},
			{2, 63, 69, "5110/1 "}, {2, 78, 100, "10122026000000000059025"}, {2, 101, 106, "00000 "}, {2, 107, 109, "02N"}, {2, 118, 141, "211122026000000000100000"},
			{2, 221, 229, "105300000"}, {2, 230, 240, branco(11)},
			{3, 14, 14, "Q"}, {3, 18, 33, "2098765432000110"}, {3, 34, 53, "MERCADO EXEMPLO LTDA"},
			{4, 14, 14, "R"}, {4, 66, 89, "211122026000000000000200"}, {4, 100, 139, branco(40)},
		},
		"104": {
			{0, 1, 8, "10400000"}, {0, 18, 32, "211222333000181"}, {0, 33, 52, zero(20)}, {0, 53, 58, "012343"}, {0, 59, 72, "04321000000000"},
			{0, 103, 125, "CAIXA ECONOMICA FEDERAL"}, {0, 143, 151, "109112026"}, {0, 158, 171, "00001210100000"}, {0, 192, 207, "REMESSA-PRODUCAO"},
			{1, 9, 16, "R0100060"}, {1, 34, 53, "04321000000000000000"}, {1, 54, 59, "012343"}, {1, 60, 73, "04321000000000"}, {1, 184, 199, "0000001209112026"},
			{2, 14, 17, "P 01"}, {2, 18, 29, "012343043210"}, {2, 30, 39, zero(10)}, {2, 40, 57, "014000000000000001"}, {2, 58, 62, "11220"},
			{2, 63, 77, "5110/1" + branco(9)}, {2, 78, 85, "10122026"}, {2, 101, 109, "000000" + "02N"}, {2, 118, 141, "211122026000000000000100"},
			{2, 221, 240, "105" + "2" + "000" + "09" + zero(10) + " "},
			{3, 14, 14, "Q"}, {4, 14, 14, "R"}, {4, 66, 89, "211122026000000000000200"},
		},
		"756": {
			{0, 1, 8, "75600000"}, {0, 18, 32, "211222333000181"}, {0, 33, 52, branco(20)}, {0, 53, 72, "03001500000012345670"}, {0, 103, 108, "SICOOB"},
			{0, 143, 151, "109112026"}, {0, 158, 171, "00001208100000"},
			{1, 9, 16, "R01  040"}, {1, 34, 53, branco(20)}, {1, 54, 72, "0300150000001234567"}, {1, 184, 199, "0000001209112026"},
			{2, 14, 17, "P 01"}, {2, 18, 37, "0300150000001234567 "}, {2, 38, 57, "000000001101014" + branco(5)}, {2, 58, 62, "10 22"},
			{2, 63, 77, "5110/1" + branco(9)}, {2, 101, 109, "00000 02N"}, {2, 118, 141, "211122026000000000000100"}, {2, 221, 229, "105" + "0" + branco(3) + "09"},
			{4, 66, 89, "211122026000000000000200"},
		},
		"748": {
			{0, 1, 8, "74800000"}, {0, 33, 52, branco(20)}, {0, 53, 72, "00165 0000000123456 "}, {0, 103, 109, "SICREDI"}, {0, 158, 171, "00001208101600"},
			{1, 9, 16, "R01  040"}, {1, 54, 72, "00165 0000000123456"},
			{2, 14, 17, "P 01"}, {2, 18, 37, "00165 0000000123456 "}, {2, 38, 57, "262000017" + branco(11)}, {2, 58, 62, "11122"},
			{2, 63, 77, "5110/1" + branco(9)}, {2, 109, 109, "N"}, {2, 118, 141, "1" + "11122026" + "000000000000020"},
			{2, 221, 240, "105" + "1" + "060" + "09" + zero(10) + " "},
			{4, 66, 89, "211122026000000000000200"},
		},
	}
	// o P do Sicredi usa o valor da mora por dia (0,20) e baixa em 60 dias; os mesmos pontos de cada banco conferem abaixo
	for _, caso := range novosBancos() {
		if caso.formato != "cnab240" {
			continue
		}
		ls := gerarNovo(t, caso, 3)
		if len(ls) != 2+9+2 {
			t.Fatalf("%s: %d linhas, esperado 13", caso.banco, len(ls))
		}
		for _, ln := range ls {
			if len(ln.texto) != 240 {
				t.Fatalf("%s: linha %d tem %d posições", caso.banco, ln.n, len(ln.texto))
			}
		}
		if len(tabela[caso.banco]) == 0 {
			t.Fatalf("%s sem conferência", caso.banco)
		}
		conferir(t, caso.banco, ls, tabela[caso.banco])
		// a numeração dos registros e o código do movimento valem em todos os segmentos
		for i, esperado := range []string{"00001", "00002", "00003", "00004", "00005", "00006", "00007", "00008", "00009"} {
			if l := linha(ls[2+i].texto); l.pos(9, 13) != esperado || l.pos(8, 8) != "3" || l.pos(16, 17) != "01" || l.pos(14, 14) != string("PQR"[i%3]) {
				t.Errorf("%s: segmento %d: %q", caso.banco, i+1, l.pos(1, 17))
			}
		}
		// trailer de lote: 11 registros (header do lote, 9 segmentos, trailer) e 3 boletos, 6.313,88
		tl := linha(ls[11].texto)
		if tl.pos(8, 8) != "5" || tl.pos(18, 23) != "000011" || tl.pos(24, 29) != "000003" || tl.pos(30, 46) != "00000000000631388" {
			t.Errorf("%s trailer de lote: %q", caso.banco, tl.pos(1, 46))
		}
	}
}

func TestRemessa240CaixaComBeneficiarioDeSeteDigitos(t *testing.T) {
	c := cedenteCaixa()
	c.Convenio = "1234567"
	ls := gerarNovo(t, casoBanco{"104", "cnab240", c}, 1)
	conferir(t, "104", ls, []conferencia{
		{0, 59, 72, "12345670000000"}, {0, 164, 166, "107"},
		{1, 14, 16, "067"}, {1, 34, 53, "1234567" + strings.Repeat("0", 13)}, {1, 60, 73, strings.Repeat("0", 14)},
		{2, 24, 37, "12345670000000"}, {2, 40, 57, "014000000000000001"},
	})
}

func TestRemessa240BaixaEProtestoSemSegmentoRNosNovosBancos(t *testing.T) {
	fixaAnoSicredi(t)
	for _, caso := range novosBancos() {
		if caso.formato != "cnab240" {
			continue
		}
		l, _ := Obter(caso.banco, caso.formato)
		ts := titulosDeTeste(l, caso.c)[:2]
		ts[0].Movimento, ts[1].Movimento = Baixa, Protesto
		arq, err := l.GerarRemessa(Remessa{Cedente: caso.c, Numero: 1, Titulos: ts})
		if err != nil {
			t.Fatal(err)
		}
		ls := linhasDe(arq)
		if len(ls) != 2+4+2 || linha(ls[2].texto).pos(16, 17) != "02" || linha(ls[4].texto).pos(16, 17) != "09" {
			t.Fatalf("%s: %d linhas, baixa e protesto sem segmento R", caso.banco, len(ls))
		}
	}
}

func TestRemessaDosNovosBancosRecusaValorQueNaoCabe(t *testing.T) {
	fixaAnoSicredi(t)
	for _, caso := range novosBancos() {
		l, _ := Obter(caso.banco, caso.formato)
		ts := titulosDeTeste(l, caso.c)[:1]
		ts[0].Valor = decimal.RequireFromString("10000000000000.00")
		if _, err := l.GerarRemessa(Remessa{Cedente: caso.c, Numero: 1, Titulos: ts}); err == nil {
			t.Errorf("%s: valor que estoura a largura deveria dar erro, nunca truncar", caso.banco)
		}
		if _, err := l.GerarRemessa(Remessa{Cedente: caso.c, Numero: 1}); err == nil {
			t.Errorf("%s: remessa sem boletos deveria dar erro", caso.banco)
		}
	}
}

func TestRemessa400BanrisulENordeste(t *testing.T) {
	branco := func(n int) string { return strings.Repeat(" ", n) }
	tabela := map[string][]conferencia{
		"041": {
			{0, 1, 9, "01REMESSA"}, {0, 27, 39, "1234567890123"}, {0, 47, 76, "LOJA EXEMPLO LTDA" + branco(13)}, {0, 77, 87, "041BANRISUL"}, {0, 95, 100, "091126"}, {0, 395, 400, "000001"},
			{1, 1, 1, "1"}, {1, 18, 30, "1234567890123"}, {1, 38, 62, "5110/1" + branco(19)}, {1, 63, 72, "0000000183"}, {1, 108, 110, "101"}, {1, 111, 120, "5110/1" + branco(4)},
			{1, 121, 126, "101226"}, {1, 127, 142, "0000000059025041"}, {1, 148, 160, "08N09112609" + "18"}, {1, 161, 173, "0000000000020"}, {1, 219, 234, "0298765432000110"},
			{1, 235, 254, "MERCADO EXEMPLO LTDA"}, {1, 275, 290, "RUA EXEMPLO, 100"}, {1, 322, 334, "02000" + "01001000"}, {1, 335, 351, "SAO PAULO" + branco(6) + "SP"}, {1, 370, 371, "05"}, {1, 395, 400, "000002"},
			{4, 1, 1, "9"}, {4, 28, 40, "0000000631388"}, {4, 395, 400, "000005"},
		},
		"004": {
			{0, 1, 26, "01REMESSA01COBRANCA" + branco(7)}, {0, 27, 40, "00570001234567"}, {0, 47, 76, "LOJA EXEMPLO LTDA" + branco(13)}, {0, 77, 94, "004B.DO NORDESTE" + branco(2)}, {0, 95, 100, "091126"}, {0, 395, 400, "000001"},
			{1, 1, 1, "1"}, {1, 18, 33, "0057000123456702"}, {1, 63, 70, "00000019"}, {1, 71, 80, "0000000000"}, {1, 108, 110, "401"}, {1, 121, 126, "101226"}, {1, 127, 142, "0000000059025004"},
			{1, 148, 150, "01N"}, {1, 151, 156, "091126"}, {1, 161, 173, "0000000000020"}, {1, 219, 234, "0298765432000110"}, {1, 235, 254, "MERCADO EXEMPLO LTDA"},
			{1, 315, 334, "CENTRO" + branco(6) + "01001000"}, {1, 335, 351, "SAO PAULO" + branco(6) + "SP"}, {1, 392, 394, "050"}, {1, 395, 400, "000002"},
			{4, 1, 1, "9"}, {4, 395, 400, "000005"},
		},
	}
	fixaAnoSicredi(t)
	for _, caso := range novosBancos() {
		if caso.formato != "cnab400" {
			continue
		}
		l, _ := Obter(caso.banco, caso.formato)
		arq, err := l.GerarRemessa(Remessa{Cedente: caso.c, Numero: 3, Geracao: dia("2026-11-09"), Titulos: titulosDeTeste(l, caso.c)})
		if err != nil {
			t.Fatal(err)
		}
		ls := linhasDe(arq)
		if len(ls) != 5 {
			t.Fatalf("%s: %d linhas, esperado 5", caso.banco, len(ls))
		}
		for i, ln := range ls {
			if len(ln.texto) != 400 || linha(ln.texto).pos(395, 400) != "00000"+itoa(i+1) {
				t.Fatalf("%s: linha %d com %d posições e sequência %q", caso.banco, ln.n, len(ln.texto), linha(ln.texto).pos(395, 400))
			}
		}
		conferir(t, caso.banco, ls, tabela[caso.banco])
	}
	// baixa e protesto: o detalhe leva a ocorrência 02 e 09 e nenhum dos dois pede multa ou protesto de novo
	for _, caso := range novosBancos() {
		if caso.formato != "cnab400" {
			continue
		}
		l, _ := Obter(caso.banco, caso.formato)
		ts := titulosDeTeste(l, caso.c)[:2]
		ts[0].Movimento, ts[1].Movimento = Baixa, Protesto
		arq, err := l.GerarRemessa(Remessa{Cedente: caso.c, Numero: 1, Titulos: ts})
		if err != nil {
			t.Fatal(err)
		}
		ls := linhasDe(arq)
		if len(ls) != 4 || linha(ls[1].texto).pos(109, 110) != "02" || linha(ls[2].texto).pos(109, 110) != "09" {
			t.Fatalf("%s: baixa e protesto: %d linhas", caso.banco, len(ls))
		}
		if caso.banco == "041" && (linha(ls[1].texto).pos(157, 160) != "0000" || linha(ls[1].texto).pos(370, 371) != "  ") {
			t.Fatalf("041: a baixa não leva protesto nem multa: %q", linha(ls[1].texto).pos(157, 160))
		}
	}
}

// ---- retorno: o arquivo é montado com as posições do manual, escritas aqui à mão ----

type retorno240Caso struct {
	banco string
	cab   func(h *registro) // conta de cobrança no header
	t     func(tt *registro, nosso string)
	u     func(u *registro)
}

func casosRetorno240() []retorno240Caso {
	padraoU := func(u *registro) {
		u.valor(18, 32, decimal.RequireFromString("1.50"))
		u.valor(33, 47, decimal.RequireFromString("0.25"))
		u.valor(78, 92, decimal.RequireFromString("591.50"))
		u.data240(138, 145, dia("2026-12-11"))
		u.data240(146, 153, dia("2026-12-12"))
	}
	return []retorno240Caso{
		{"033", func(h *registro) { h.alfa(33, 47, "123450123456789") }, func(tt *registro, n string) {
			tt.alfa(18, 21, "1234")
			tt.alfa(23, 31, "012345678")
			tt.alfa(41, 53, n)
			tt.alfa(55, 69, "5110/1")
			tt.data240(70, 77, dia("2026-12-10"))
			tt.valor(78, 92, decimal.RequireFromString("590.25"))
			tt.alfa(101, 125, "5110/1")
			tt.valor(194, 208, decimal.RequireFromString("2.10"))
			tt.alfa(209, 218, "AB")
		}, padraoU},
		{"104", func(h *registro) { h.alfa(53, 57, "01234"); h.alfa(59, 65, "0432100") }, func(tt *registro, n string) {
			tt.alfa(39, 56, n)
			tt.alfa(59, 69, "5110/1")
			tt.data240(74, 81, dia("2026-12-10"))
			tt.valor(82, 96, decimal.RequireFromString("590.25"))
			tt.alfa(106, 130, "5110/1")
			tt.valor(199, 213, decimal.RequireFromString("2.10"))
			tt.alfa(214, 223, "AB")
		}, padraoU},
		{"756", func(h *registro) { h.alfa(53, 57, "03001"); h.alfa(59, 70, "000000123456") }, func(tt *registro, n string) {
			tt.alfa(38, 47, n)
			tt.alfa(59, 73, "5110/1")
			tt.data240(74, 81, dia("2026-12-10"))
			tt.valor(82, 96, decimal.RequireFromString("590.25"))
			tt.alfa(106, 130, "5110/1")
			tt.valor(199, 213, decimal.RequireFromString("2.10"))
			tt.alfa(214, 223, "AB")
		}, padraoU},
		{"748", func(h *registro) { h.alfa(53, 57, "00165"); h.alfa(59, 70, "000000012345") }, func(tt *registro, n string) {
			tt.alfa(38, 57, n)
			tt.alfa(59, 73, "5110/1")
			tt.data240(74, 81, dia("2026-12-10"))
			tt.valor(82, 96, decimal.RequireFromString("590.25"))
			tt.alfa(106, 130, "5110/1")
			tt.valor(199, 213, decimal.RequireFromString("2.10"))
			tt.alfa(214, 223, "AB")
		}, padraoU},
	}
}

func (c retorno240Caso) arquivo(ocs ...[2]string) []byte {
	var out []string
	h := novoRegistro(240)
	h.alfa(1, 3, c.banco)
	h.alfa(8, 8, "0")
	h.alfa(73, 102, "Loja Exemplo")
	h.alfa(143, 143, "2")
	h.data240(144, 151, dia("2026-11-12"))
	h.num(158, 163, 5)
	c.cab(h)
	out = append(out, h.String())
	seq := 0
	for _, o := range ocs {
		seq++
		tt := novoRegistro(240)
		cabSegmento(tt, c.banco, seq, "T", o[0])
		c.t(tt, o[1])
		out = append(out, tt.String())
		seq++
		u := novoRegistro(240)
		cabSegmento(u, c.banco, seq, "U", o[0])
		c.u(u)
		out = append(out, u.String())
	}
	ta := novoRegistro(240)
	ta.alfa(1, 3, c.banco)
	ta.alfa(4, 7, "9999")
	ta.alfa(8, 8, "9")
	out = append(out, ta.String())
	return []byte(strings.Join(out, "\r\n") + "\r\n")
}

func TestLerRetorno240DosNovosBancos(t *testing.T) {
	// o nosso número como o banco devolve no retorno e a chave que casa com o boleto emitido
	nossos := map[string][2]string{
		"033": {"0000000000426", "426"},
		"104": {"140000000000000014", "14000000000000001"}, // 17 dígitos e o dígito verificador
		"756": {"0000000011", "11"},
		"748": {"262000017", "262000017"},
	}
	for _, caso := range casosRetorno240() {
		l, _ := Obter(caso.banco, "cnab240")
		n := nossos[caso.banco]
		ret, err := l.LerRetorno(caso.arquivo([2]string{"06", n[0]}, [2]string{"02", n[0]}, [2]string{"03", n[0]}, [2]string{"77", n[0]}))
		if err != nil {
			t.Fatalf("%s: %v", caso.banco, err)
		}
		if ret.Banco != caso.banco || ret.Formato != "cnab240" || ret.Numero != 5 || ret.Empresa != "LOJA EXEMPLO" || len(ret.Registros) != 4 {
			t.Fatalf("%s retorno: %+v", caso.banco, ret)
		}
		liq := ret.Registros[0]
		if liq.Tipo != OcLiquidada || l.ChaveNosso(liq.NossoNumero) != n[1] || liq.SeuNumero != "5110/1" || !liq.ValorTitulo.Equal(decimal.RequireFromString("590.25")) ||
			!liq.ValorPago.Equal(decimal.RequireFromString("591.50")) || !liq.Juros.Equal(decimal.RequireFromString("1.50")) || !liq.Desconto.Equal(decimal.RequireFromString("0.25")) || !liq.Tarifa.Equal(decimal.RequireFromString("2.10")) ||
			liq.DataOcorrencia.Format("2006-01-02") != "2026-12-11" || liq.DataCredito.Format("2006-01-02") != "2026-12-12" || liq.Vencimento.Format("2006-01-02") != "2026-12-10" || liq.Motivo != "AB" {
			t.Fatalf("%s liquidação: %+v", caso.banco, liq)
		}
		if ret.Registros[1].Tipo != OcConfirmada || ret.Registros[2].Tipo != OcRejeitada || ret.Registros[3].Tipo != OcOutra {
			t.Fatalf("%s ocorrências: %+v", caso.banco, ret.Registros)
		}
		// a chave do retorno é a do boleto emitido (nosso número do arquivo de remessa)
		if l.ChaveNosso(liq.NossoNumero) != l.ChaveNosso(n[1]) {
			t.Fatalf("%s: chave", caso.banco)
		}
		// remessa não é retorno, e o retorno de outro banco é recusado
		rem := novoRegistro(240)
		rem.alfa(1, 3, caso.banco)
		rem.alfa(8, 8, "0")
		rem.alfa(143, 143, "1")
		if _, err := l.LerRetorno([]byte(rem.String() + "\r\n")); err == nil || !strings.Contains(err.Error(), "remessa") {
			t.Fatalf("%s: remessa lida como retorno: %v", caso.banco, err)
		}
		outro := "001"
		if caso.banco == "001" {
			outro = "033"
		}
		arq := caso.arquivo([2]string{"06", n[0]})
		if _, err := l.LerRetorno([]byte(outro + string(arq[3:]))); err == nil || !strings.Contains(err.Error(), outro) {
			t.Fatalf("%s: arquivo de outro banco: %v", caso.banco, err)
		}
		// segmento T sem o U e linha com tamanho errado
		semU := strings.Join(strings.Split(strings.TrimSpace(string(arq)), "\r\n")[:2], "\r\n") + "\r\n"
		if _, err := l.LerRetorno([]byte(semU)); err == nil {
			t.Fatalf("%s: T sem U deveria dar erro", caso.banco)
		}
		if _, err := l.LerRetorno([]byte(strings.Replace(string(arq), "\r\n", "X\r\n", 2))); err == nil {
			t.Fatalf("%s: linha de 241 posições deveria dar erro", caso.banco)
		}
	}
}

func TestOcorrenciasDeCadaBancoNoRetorno240(t *testing.T) {
	for _, c := range []struct {
		banco, cod string
		tipo       Ocorrencia
	}{
		{"033", "17", OcLiquidada}, {"033", "25", OcProtestada}, {"033", "10", OcOutra}, {"033", "26", OcOutra},
		{"104", "46", OcLiquidada}, {"104", "44", OcOutra}, {"104", "47", OcOutra}, {"104", "25", OcProtestada}, {"104", "15", OcOutra},
		{"756", "15", OcOutra}, {"756", "50", OcOutra}, {"756", "45", OcOutra}, {"756", "17", OcLiquidada}, {"756", "09", OcBaixada},
		{"748", "15", OcOutra}, {"748", "17", OcLiquidada}, {"748", "09", OcBaixada}, {"748", "25", OcProtestada},
	} {
		for _, caso := range casosRetorno240() {
			if caso.banco != c.banco {
				continue
			}
			l, _ := Obter(caso.banco, "cnab240")
			ret, err := l.LerRetorno(caso.arquivo([2]string{c.cod, "1"}))
			if err != nil || len(ret.Registros) != 1 || ret.Registros[0].Tipo != c.tipo {
				t.Errorf("%s código %s: %v %+v, esperado %s", c.banco, c.cod, err, ret.Registros, c.tipo)
			}
		}
	}
}

// Sicoob, Sicredi e Santander leem o retorno com o mesmo mapa de ocorrências (DUP-182): o conteúdo fica fixado aqui.
func TestOcorrenciasRegistradaCompartilhadaPorSicoobSicrediESantander(t *testing.T) {
	esperado := map[string]defOcorrencia{
		"02": {OcConfirmada, "Entrada confirmada"},
		"03": {OcRejeitada, "Entrada rejeitada"},
		"06": {OcLiquidada, "Liquidação"},
		"09": {OcBaixada, "Baixa"},
		"17": {OcLiquidada, "Liquidação após baixa ou título não registrado"},
		"19": {OcProtestada, "Confirmação do recebimento da instrução de protesto"},
		"23": {OcProtestada, "Remessa a cartório"},
		"25": {OcProtestada, "Protestado e baixado"},
	}
	if !reflect.DeepEqual(ocorrenciasRegistrada, esperado) {
		t.Errorf("ocorrenciasRegistrada = %+v, esperado %+v", ocorrenciasRegistrada, esperado)
	}
	for nome, p := range map[string]perfil240{"sicoob": perfilSicoob, "sicredi": perfilSicredi, "santander": perfilSantander} {
		if !reflect.DeepEqual(p.ocorrencias, esperado) {
			t.Errorf("%s: ocorrências %+v, esperado o mapa compartilhado", nome, p.ocorrencias)
		}
	}
	// Caixa mantém o próprio mapa (códigos 46 e sem 17)
	if _, ok := perfilCaixa.ocorrencias["46"]; !ok || reflect.DeepEqual(perfilCaixa.ocorrencias, esperado) {
		t.Error("a Caixa deveria manter o próprio mapa de ocorrências")
	}
}

func TestConferirCedenteDoRetornoDosNovosBancos(t *testing.T) {
	cedentes := map[string]Cedente{"033": cedenteSantander(), "104": cedenteCaixa(), "756": cedenteSicoob(), "748": cedenteSicredi()}
	for _, caso := range casosRetorno240() {
		l, _ := Obter(caso.banco, "cnab240")
		ret, err := l.LerRetorno(caso.arquivo([2]string{"06", "1"}))
		if err != nil {
			t.Fatal(err)
		}
		c := cedentes[caso.banco]
		if err := ConferirCedente(ret, c); err != nil {
			t.Errorf("%s: conta certa recusada: %v", caso.banco, err)
		}
		outra := c
		outra.Agencia = "9876"
		if err := ConferirCedente(ret, outra); err == nil {
			t.Errorf("%s: retorno de outra agência foi aceito", caso.banco)
		}
		if caso.banco == "104" {
			outra = c
			outra.Convenio = "043211"
			if err := ConferirCedente(ret, outra); err == nil {
				t.Error("104: retorno de outro beneficiário foi aceito")
			}
			sete := c
			sete.Convenio = "0432100" // o mesmo campo lido como código de 7 dígitos
			if err := ConferirCedente(ret, sete); err != nil {
				t.Errorf("104: beneficiário de 7 dígitos recusado: %v", err)
			}
		} else {
			outra = c
			outra.Conta = "99999"
			if err := ConferirCedente(ret, outra); err == nil {
				t.Errorf("%s: retorno de outra conta foi aceito", caso.banco)
			}
		}
	}
	// Santander sem nenhum título no arquivo: agência e conta saem do header
	ret, err := layout240("033").LerRetorno(casosRetorno240()[0].arquivo())
	if err != nil || ret.Agencia != "1234" || len(ret.Registros) != 0 {
		t.Fatalf("Santander vazio: %+v %v", ret, err)
	}
}

// layout240 devolve o layout CNAB 240 do banco, para os testes.
func layout240(banco string) Layout {
	l, err := Obter(banco, "cnab240")
	if err != nil {
		panic(err)
	}
	return l
}

func retorno400Banco(banco, nome string, nosso, motivo [2]int, cab func(h *registro), ocs ...[2]string) []byte {
	var out []string
	h := novoRegistro(400)
	h.alfa(1, 1, "0")
	h.alfa(2, 2, "2")
	h.alfa(3, 9, "RETORNO")
	h.alfa(47, 76, "Loja Exemplo")
	h.alfa(77, 79, banco)
	h.alfa(80, 94, nome)
	h.data400(95, 100, dia("2026-12-12"))
	cab(h)
	h.num(395, 400, 1)
	out = append(out, h.String())
	for i, o := range ocs {
		d := novoRegistro(400)
		d.alfa(1, 1, "1")
		d.alfa(nosso[0], nosso[1], o[1])
		d.alfa(109, 110, o[0])
		d.data400(111, 116, dia("2026-12-11"))
		d.alfa(117, 126, "5110/1")
		d.data400(147, 152, dia("2026-12-10"))
		d.valor(153, 165, decimal.RequireFromString("590.25"))
		d.valor(176, 188, decimal.RequireFromString("2.10"))
		d.valor(241, 253, decimal.RequireFromString("0.25"))
		d.valor(254, 266, decimal.RequireFromString("591.50"))
		d.valor(267, 279, decimal.RequireFromString("1.50"))
		if motivo[0] > 0 {
			d.alfa(motivo[0], motivo[1], "AB")
		}
		d.num(395, 400, int64(i+2))
		out = append(out, d.String())
	}
	tr := novoRegistro(400)
	tr.alfa(1, 1, "9")
	tr.num(395, 400, int64(len(ocs)+2))
	out = append(out, tr.String())
	return []byte(strings.Join(out, "\n") + "\n")
}

func TestLerRetorno400BanrisulENordeste(t *testing.T) {
	for _, caso := range []struct {
		banco, nome string
		nosso       [2]int
		motivo      [2]int
		nossoTxt    string
		chave       string
		cab         func(h *registro)
		c           Cedente
		credito     string
		tipos       map[string]Ocorrencia
	}{
		{"041", "BANRISUL", [2]int{63, 72}, [2]int{383, 392}, "0000000183", "183", func(h *registro) { h.alfa(27, 39, "1234567890123") }, cedenteBanrisul(), "0001-01-01",
			map[string]Ocorrencia{"06": OcLiquidada, "15": OcLiquidada, "02": OcConfirmada, "03": OcRejeitada, "09": OcBaixada, "10": OcBaixada, "25": OcBaixada, "19": OcProtestada, "07": OcOutra, "12": OcOutra}},
		{"004", "B.DO NORDESTE", [2]int{63, 70}, [2]int{0, 0}, "00000019", "19", func(h *registro) { h.alfa(27, 30, "0057"); h.alfa(33, 39, "0123456") }, cedenteBNB(), "2026-12-11",
			map[string]Ocorrencia{"06": OcLiquidada, "07": OcLiquidada, "08": OcLiquidada, "02": OcConfirmada, "51": OcRejeitada, "09": OcBaixada, "15": OcBaixada, "10": OcProtestada, "52": OcOutra, "12": OcOutra}},
	} {
		l, _ := Obter(caso.banco, "cnab400")
		var ocs [][2]string
		for cod := range caso.tipos {
			ocs = append(ocs, [2]string{cod, caso.nossoTxt})
		}
		ret, err := l.LerRetorno(retorno400Banco(caso.banco, caso.nome, caso.nosso, caso.motivo, caso.cab, ocs...))
		if err != nil {
			t.Fatalf("%s: %v", caso.banco, err)
		}
		if len(ret.Registros) != len(ocs) || ret.Empresa != "LOJA EXEMPLO" || ret.Formato != "cnab400" {
			t.Fatalf("%s: %+v", caso.banco, ret)
		}
		for _, r := range ret.Registros {
			if r.Tipo != caso.tipos[r.Codigo] {
				t.Errorf("%s código %s: %s, esperado %s", caso.banco, r.Codigo, r.Tipo, caso.tipos[r.Codigo])
			}
			if l.ChaveNosso(r.NossoNumero) != caso.chave || r.SeuNumero != "5110/1" || !r.ValorTitulo.Equal(decimal.RequireFromString("590.25")) || !r.ValorPago.Equal(decimal.RequireFromString("591.50")) ||
				!r.Juros.Equal(decimal.RequireFromString("1.50")) || !r.Desconto.Equal(decimal.RequireFromString("0.25")) || !r.Tarifa.Equal(decimal.RequireFromString("2.10")) || r.DataOcorrencia.Format("2006-01-02") != "2026-12-11" ||
				r.Vencimento.Format("2006-01-02") != "2026-12-10" {
				t.Fatalf("%s: %+v", caso.banco, r)
			}
			if r.DataCredito.Format("2006-01-02") != caso.credito {
				t.Errorf("%s: data de crédito %s, esperado %s", caso.banco, r.DataCredito.Format("2006-01-02"), caso.credito)
			}
			if caso.motivo[0] > 0 && r.Motivo != "AB" {
				t.Errorf("%s: motivo %q", caso.banco, r.Motivo)
			}
		}
		if err := ConferirCedente(ret, caso.c); err != nil {
			t.Errorf("%s: conta certa recusada: %v", caso.banco, err)
		}
		outra := caso.c
		outra.Convenio, outra.Agencia = "9999999999999", "9999"
		if err := ConferirCedente(ret, outra); err == nil {
			t.Errorf("%s: retorno de outra conta foi aceito", caso.banco)
		}
		// banco diferente, tamanho errado e arquivo de remessa
		if _, err := l.LerRetorno(retorno400Banco("237", "BRADESCO", caso.nosso, caso.motivo, caso.cab, [2]string{"06", "1"})); err == nil {
			t.Errorf("%s: retorno de outro banco foi aceito", caso.banco)
		}
		if _, err := l.LerRetorno([]byte(strings.Replace(string(retorno400Banco(caso.banco, caso.nome, caso.nosso, caso.motivo, caso.cab, [2]string{"06", "1"})), "\n", "X\n", 1))); err == nil {
			t.Errorf("%s: header de 401 posições deveria dar erro", caso.banco)
		}
		rem, _ := l.GerarRemessa(Remessa{Cedente: caso.c, Numero: 1, Titulos: titulosDeTeste(l, caso.c)[:1]})
		if _, err := l.LerRetorno(rem); err == nil || !strings.Contains(err.Error(), "remessa") {
			t.Errorf("%s: remessa lida como retorno: %v", caso.banco, err)
		}
	}
}

func TestSicredi400(t *testing.T) {
	fixaAnoSicredi(t)
	l, err := Obter("748", "cnab400")
	if err != nil {
		t.Fatal(err)
	}
	c := cedenteSicredi()
	// a numeração é a mesma do 240
	n, err := l.NossoNumero(c, 1)
	l240, _ := Obter("748", "cnab240")
	n2, _ := l240.NossoNumero(c, 1)
	if err != nil || n != n2 || n.Arquivo != "262000017" {
		t.Fatalf("nosso número: %+v %v", n, err)
	}
	if m := l.ValidarCedente(c); len(m) != 0 {
		t.Fatalf("configuração: %v", m)
	}
	if c.Escopo("748") != "748/165/12345" {
		t.Fatal("escopo")
	}
	arq, err := l.GerarRemessa(Remessa{Cedente: c, Numero: 3, Geracao: dia("2026-11-09"), Titulos: titulosDeTeste(l, c)})
	if err != nil {
		t.Fatal(err)
	}
	ls := linhasDe(arq)
	if len(ls) != 5 {
		t.Fatalf("%d linhas", len(ls))
	}
	for i, ln := range ls {
		if len(ln.texto) != 400 || linha(ln.texto).pos(395, 400) != "00000"+itoa(i+1) {
			t.Fatalf("linha %d: %d posições, sequência %q", ln.n, len(ln.texto), linha(ln.texto).pos(395, 400))
		}
	}
	branco := func(n int) string { return strings.Repeat(" ", n) }
	conferir(t, "748/400", ls, []conferencia{
		{0, 1, 31, "01REMESSA01COBRANCA" + branco(7) + "12345"}, {0, 32, 45, "11222333000181"}, {0, 77, 94, "748SICREDI" + branco(8)}, {0, 95, 102, "20261109"},
		{0, 111, 117, "0000003"}, {0, 391, 394, "2.00"},
		{1, 1, 4, "1AAA"}, {1, 17, 19, "AAA"}, {1, 48, 56, "262000017"}, {1, 63, 70, "20261109"}, {1, 72, 74, "N B"}, {1, 93, 96, "0200"},
		{1, 109, 110, "01"}, {1, 111, 120, "5110/1" + branco(4)}, {1, 121, 126, "101226"}, {1, 127, 139, "0000000059025"}, {1, 149, 160, "AN09112606" + "05"},
		{1, 161, 173, "0000000000020"}, {1, 219, 234, "2098765432000110"}, {1, 235, 254, "MERCADO EXEMPLO LTDA"}, {1, 327, 334, "01001000"},
		{4, 1, 10, "9" + "1" + "748" + "12345"[:5]},
	})
	// baixa e protesto
	ts := titulosDeTeste(l, c)[:2]
	ts[0].Movimento, ts[1].Movimento = Baixa, Protesto
	arq, err = l.GerarRemessa(Remessa{Cedente: c, Numero: 1, Titulos: ts})
	if err != nil {
		t.Fatal(err)
	}
	ls = linhasDe(arq)
	if len(ls) != 4 || linha(ls[1].texto).pos(109, 110) != "02" || linha(ls[2].texto).pos(109, 110) != "09" || linha(ls[1].texto).pos(157, 160) != "0000" || linha(ls[1].texto).pos(93, 96) != "0000" {
		t.Fatalf("baixa e protesto: %d linhas", len(ls))
	}
	// retorno
	cab := func(h *registro) { h.alfa(27, 31, "12345"); h.alfa(32, 45, "11222333000181") }
	tipos := map[string]Ocorrencia{"06": OcLiquidada, "15": OcLiquidada, "17": OcLiquidada, "02": OcConfirmada, "03": OcRejeitada, "24": OcRejeitada, "09": OcBaixada, "10": OcBaixada, "19": OcProtestada, "23": OcProtestada, "27": OcOutra}
	var ocs [][2]string
	for cod := range tipos {
		ocs = append(ocs, [2]string{cod, "262000017"})
	}
	arqRet := retorno400Banco("748", "SICREDI", [2]int{48, 62}, [2]int{319, 328}, func(h *registro) {
		cab(h)
		h.alfa(95, 102, "20261212") // a data do Sicredi é AAAAMMDD
	}, ocs...)
	// o crédito fica em 329-336 (AAAAMMDD)
	linhasRet := strings.Split(string(arqRet), "\n")
	for i := 1; i < len(linhasRet)-2; i++ {
		linhasRet[i] = linhasRet[i][:328] + "20261212" + linhasRet[i][336:]
	}
	ret, err := l.LerRetorno([]byte(strings.Join(linhasRet, "\n")))
	if err != nil {
		t.Fatal(err)
	}
	if len(ret.Registros) != len(ocs) || ret.Data.Format("2006-01-02") != "2026-12-12" || ret.Convenio != "12345" {
		t.Fatalf("retorno: %+v", ret)
	}
	for _, r := range ret.Registros {
		if r.Tipo != tipos[r.Codigo] || l.ChaveNosso(r.NossoNumero) != "262000017" || r.SeuNumero != "5110/1" || !r.ValorPago.Equal(decimal.RequireFromString("591.50")) ||
			r.DataCredito.Format("2006-01-02") != "2026-12-12" || r.Motivo != "AB" || !r.Tarifa.Equal(decimal.RequireFromString("2.10")) {
			t.Fatalf("registro %s: %+v", r.Codigo, r)
		}
	}
	if err := ConferirCedente(ret, c); err != nil {
		t.Fatal(err)
	}
	outra := c
	outra.Convenio = "54321"
	if err := ConferirCedente(ret, outra); err == nil {
		t.Fatal("retorno de outro beneficiário foi aceito")
	}
	if _, err := l.LerRetorno(retorno400Banco("341", "BANCO ITAU SA", [2]int{48, 62}, [2]int{319, 328}, cab, [2]string{"06", "1"})); err == nil {
		t.Fatal("retorno de outro banco foi aceito")
	}
	rem, _ := l.GerarRemessa(Remessa{Cedente: c, Numero: 1, Titulos: titulosDeTeste(l, c)[:1]})
	if _, err := l.LerRetorno(rem); err == nil || !strings.Contains(err.Error(), "remessa") {
		t.Fatalf("remessa lida como retorno: %v", err)
	}
}

func TestCabecalho400(t *testing.T) {
	dataFixa := time.Date(2026, 11, 9, 14, 30, 5, 0, time.UTC)
	for _, servico := range []bool{true, false} {
		h, agora := cabecalho400(Remessa{Geracao: dataFixa}, servico)
		if !agora.Equal(dataFixa) {
			t.Errorf("servico=%v: com data a geração deve ser a do pedido, veio %v", servico, agora)
		}
		l := linha(h.String())
		if len(l) != 400 || l.pos(1, 9) != "01REMESSA" {
			t.Errorf("servico=%v: posições 1-9: %q (tamanho %d)", servico, l.pos(1, 9), len(l))
		}
		esperado := strings.Repeat(" ", 17)
		if servico {
			esperado = "01COBRANCA" + strings.Repeat(" ", 7)
		}
		if got := l.pos(10, 26); got != esperado {
			t.Errorf("servico=%v: posições 10-26: %q, esperado %q", servico, got, esperado)
		}
	}
	antes := time.Now()
	_, agora := cabecalho400(Remessa{}, true)
	if agora.Before(antes) || time.Since(agora) > time.Minute {
		t.Errorf("sem data a geração deve ser a hora corrente, veio %v", agora)
	}
	if dataGeracao(Remessa{Geracao: dataFixa}) != dataFixa {
		t.Error("dataGeracao ignorou a data do pedido")
	}
}

func TestZerosDetalhe400(t *testing.T) {
	d := novoRegistro(400)
	zerosDetalhe400(d)
	if got := linha(d.String()).pos(180, 218); got != strings.Repeat("0", 39) {
		t.Errorf("posições 180-218: %q", got)
	}
}

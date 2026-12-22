package ofx

import (
	"errors"
	"strings"
	"testing"
)

// SGML antigo, como os bancos brasileiros geram: valores sem tag de fechamento e acentos em Latin-1.
const sgml = `OFXHEADER:100
DATA:OFXSGML
VERSION:102
SECURITY:NONE
ENCODING:USASCII
CHARSET:1252
COMPRESSION:NONE
OLDFILEUID:NONE
NEWFILEUID:NONE

<OFX>
<SIGNONMSGSRSV1><SONRS><STATUS><CODE>0<SEVERITY>INFO</STATUS><DTSERVER>20261108120000[-3:BRT]<LANGUAGE>POR<FI><ORG>Banco Exemplo<FID>999</FI></SONRS></SIGNONMSGSRSV1>
<BANKMSGSRSV1><STMTTRNRS><TRNUID>1<STATUS><CODE>0<SEVERITY>INFO</STATUS>
<STMTRS><CURDEF>BRL
<BANKACCTFROM><BANKID>0999<BRANCHID>1234<ACCTID>00056789-0<ACCTTYPE>CHECKING</BANKACCTFROM>
<BANKTRANLIST><DTSTART>20261101000000[-3:BRT]<DTEND>20261107000000[-3:BRT]
<STMTTRN><TRNTYPE>CREDIT<DTPOSTED>20261106000000[-3:BRT]<TRNAMT>2500.00<FITID>20261106001<CHECKNUM>0001<MEMO>PIX RECEBIDO CLIENTE EXEMPLO LTDA 11.222.333/0001-81</STMTTRN>
<STMTTRN><TRNTYPE>DEBIT<DTPOSTED>20261105000000[-3:BRT]<TRNAMT>-842,30<FITID>20261105002<MEMO>D@E@BITO AUTOM@A@TICO ENERGIA &amp; LUZ</STMTTRN>
<STMTTRN><TRNTYPE>FEE<DTPOSTED>20261107<TRNAMT>-39.90<FITID>20261107003<NAME>TARIFA<MEMO>PACOTE DE SERVICOS</STMTTRN>
<STMTTRN><TRNTYPE>OTHER<DTPOSTED>20261107<TRNAMT>0.00<FITID>20261107004<MEMO>SALDO</STMTTRN>
</BANKTRANLIST>
<LEDGERBAL><BALAMT>1617.80<DTASOF>20261107</LEDGERBAL>
</STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>
`

func latin1Bytes(s string) []byte {
	return []byte(strings.NewReplacer("@E@", string([]byte{201}), "@A@", string([]byte{193})).Replace(s))
}

func TestSGMLLatin1(t *testing.T) {
	ex, err := Parse(latin1Bytes(sgml))
	if err != nil {
		t.Fatal(err)
	}
	if ex.Formato != "sgml" || ex.Moeda != "BRL" || ex.Banco != "Banco Exemplo" || ex.BancoID != "0999" || ex.Agencia != "1234" || ex.ContaOFX != "00056789-0" {
		t.Fatalf("cabeçalho: %+v", ex)
	}
	if ex.Inicio.Format("2006-01-02") != "2026-11-01" || ex.Fim.Format("2006-01-02") != "2026-11-07" {
		t.Fatalf("período: %v a %v", ex.Inicio, ex.Fim)
	}
	if ex.SaldoFinal == nil || ex.SaldoFinal.StringFixed(2) != "1617.80" || ex.SaldoData.Format("2006-01-02") != "2026-11-07" {
		t.Fatalf("saldo: %v", ex.SaldoFinal)
	}
	if len(ex.Transacoes) != 3 || ex.Descartadas != 1 {
		t.Fatalf("transações: %d, descartadas %d", len(ex.Transacoes), ex.Descartadas)
	}
	a, b, c := ex.Transacoes[0], ex.Transacoes[1], ex.Transacoes[2]
	if a.Valor.StringFixed(2) != "2500.00" || a.FITID != "20261106001" || a.Documento != "0001" || a.Data.Format("2006-01-02") != "2026-11-06" || !strings.Contains(a.Descricao, "11.222.333/0001-81") {
		t.Fatalf("crédito: %+v", a)
	}
	if b.Valor.StringFixed(2) != "-842.30" || b.Descricao != "DÉBITO AUTOMÁTICO ENERGIA & LUZ" {
		t.Fatalf("débito com acento e vírgula decimal: %+v", b)
	}
	if c.Descricao != "TARIFA · PACOTE DE SERVICOS" || c.Valor.StringFixed(2) != "-39.90" {
		t.Fatalf("NAME + MEMO: %+v", c)
	}
}

const xml = `<?xml version="1.0" encoding="UTF-8"?>
<?OFX OFXHEADER="200" VERSION="211" SECURITY="NONE" OLDFILEUID="NONE" NEWFILEUID="NONE"?>
<OFX>
 <SIGNONMSGSRSV1><SONRS><STATUS><CODE>0</CODE><SEVERITY>INFO</SEVERITY></STATUS><DTSERVER>20261108</DTSERVER><LANGUAGE>POR</LANGUAGE></SONRS></SIGNONMSGSRSV1>
 <BANKMSGSRSV1><STMTTRNRS><TRNUID>0</TRNUID><STMTRS><CURDEF>BRL</CURDEF>
  <BANKACCTFROM><BANKID>077</BANKID><ACCTID>123456</ACCTID><ACCTTYPE>CHECKING</ACCTTYPE></BANKACCTFROM>
  <BANKTRANLIST><DTSTART>20261101</DTSTART><DTEND>20261130</DTEND>
   <STMTTRN><TRNTYPE>CREDIT</TRNTYPE><DTPOSTED>20261103120000</DTPOSTED><TRNAMT>1803.63</TRNAMT><FITID>A1</FITID><MEMO>TED RECEBIDA MERCADO EXEMPLO LTDA</MEMO></STMTTRN>
   <STMTTRN><TRNTYPE>CREDIT</TRNTYPE><DTPOSTED>20261103120000</DTPOSTED><TRNAMT>10.00</TRNAMT><FITID>A1</FITID><MEMO>PIX AÇÃO</MEMO></STMTTRN>
   <STMTTRN><TRNTYPE>DEBIT</TRNTYPE><DTPOSTED>20261104</DTPOSTED><TRNAMT>-5.50</TRNAMT><MEMO>COMPRA</MEMO></STMTTRN>
   <STMTTRN><TRNTYPE>DEBIT</TRNTYPE><DTPOSTED>20261104</DTPOSTED><TRNAMT>-5.50</TRNAMT><MEMO>COMPRA</MEMO></STMTTRN>
  </BANKTRANLIST>
 </STMTRS></STMTTRNRS></BANKMSGSRSV1>
</OFX>`

func TestXML(t *testing.T) {
	ex, err := Parse([]byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	if ex.Formato != "xml" || ex.ContaOFX != "123456" || ex.SaldoFinal != nil || len(ex.Transacoes) != 4 {
		t.Fatalf("%+v", ex)
	}
	if ex.Transacoes[1].Descricao != "PIX AÇÃO" {
		t.Fatalf("UTF-8: %q", ex.Transacoes[1].Descricao)
	}
	// FITID repetido e linhas idênticas sem FITID continuam distintos (e estáveis) na reimportação
	chaves := map[string]bool{}
	for _, tr := range ex.Transacoes {
		if chaves[tr.Chave] {
			t.Fatalf("chave repetida %q", tr.Chave)
		}
		chaves[tr.Chave] = true
	}
	if ex.Transacoes[0].Chave != "A1" || ex.Transacoes[1].Chave != "A1#2" {
		t.Fatalf("chaves: %q %q", ex.Transacoes[0].Chave, ex.Transacoes[1].Chave)
	}
	if !strings.HasPrefix(ex.Transacoes[2].Chave, "h:") || !strings.HasSuffix(ex.Transacoes[3].Chave, "#2") {
		t.Fatalf("sem FITID: %q %q", ex.Transacoes[2].Chave, ex.Transacoes[3].Chave)
	}
	outra, _ := Parse([]byte(xml))
	for i := range ex.Transacoes {
		if ex.Transacoes[i].Chave != outra.Transacoes[i].Chave {
			t.Fatalf("chave instável na linha %d", i)
		}
	}
}

func TestUTF8SemCabecalhoDeCharset(t *testing.T) {
	arq := strings.Replace(sgml, "CHARSET:1252", "CHARSET:NONE", 1)
	arq = strings.NewReplacer("@E@", "É", "@A@", "Á").Replace(arq)
	ex, err := Parse([]byte(arq))
	if err != nil {
		t.Fatal(err)
	}
	if ex.Transacoes[1].Descricao != "DÉBITO AUTOMÁTICO ENERGIA & LUZ" {
		t.Fatalf("%q", ex.Transacoes[1].Descricao)
	}
}

func TestRejeita(t *testing.T) {
	casos := map[string]struct {
		arq    []byte
		trecho string
	}{
		"vazio":           {nil, "vazio"},
		"não é ofx":       {[]byte("data;valor\n01/11/2026;10,00\n"), "não parece ser um extrato OFX"},
		"pdf":             {[]byte("%PDF-1.4\x00\x00\x00"), "não parece ser um extrato OFX"},
		"sem lançamentos": {[]byte("<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>BRL<BANKTRANLIST></BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>"), "nenhuma movimentação"},
		"dólar":           {[]byte(strings.Replace(xml, "<CURDEF>BRL", "<CURDEF>USD", 1)), "BRL"},
		"duas contas":     {[]byte(strings.Replace(xml, "</STMTTRNRS>", "</STMTTRNRS><STMTTRNRS><STMTRS><CURDEF>BRL</CURDEF><BANKACCTFROM><ACCTID>999</ACCTID></BANKACCTFROM></STMTRS></STMTTRNRS>", 1)), "mais de uma conta"},
		"sem data":        {[]byte(strings.Replace(xml, "<DTPOSTED>20261104</DTPOSTED>", "", 1)), "sem data"},
		"valor ruim":      {[]byte(strings.Replace(xml, "<TRNAMT>-5.50</TRNAMT>", "<TRNAMT>abc</TRNAMT>", 1)), "Valor inválido"},
		"erro do banco":   {[]byte(strings.Replace(xml, "<SEVERITY>INFO", "<SEVERITY>ERROR", 1)), "erro"},
		"grande":          {[]byte("<OFX>" + strings.Repeat("x", MaxBytes)), "MB"},
	}
	for nome, c := range casos {
		_, err := Parse(c.arq)
		var e *Erro
		if !errors.As(err, &e) && err == nil {
			t.Fatalf("%s: deveria falhar", nome)
		}
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(c.trecho)) {
			t.Fatalf("%s: erro %v, esperava %q", nome, err, c.trecho)
		}
	}
}

func TestValor(t *testing.T) {
	for in, esperado := range map[string]string{"1.234,56": "1234.56", "1,234.56": "1234.56", "-10": "-10.00", "-0,5": "-0.50", " 7.1 ": "7.10"} {
		d, err := valor(in)
		if err != nil || d.StringFixed(2) != esperado {
			t.Fatalf("%q → %v %v (esperava %s)", in, d, err, esperado)
		}
	}
}

// O leitor não usa um parser XML: DOCTYPE e entidades externas são só texto e nunca são resolvidos (sem XXE).
func TestSemXXE(t *testing.T) {
	arq := `<?xml version="1.0"?><!DOCTYPE OFX [<!ENTITY xxe SYSTEM "file:///etc/passwd"><!ENTITY bomba "aaaaaaaaaa">]>
<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>BRL</CURDEF><BANKACCTFROM><ACCTID>1</ACCTID></BANKACCTFROM><BANKTRANLIST>
<STMTTRN><TRNTYPE>DEBIT</TRNTYPE><DTPOSTED>20261102</DTPOSTED><TRNAMT>-1.00</TRNAMT><FITID>X</FITID><MEMO>&xxe;&bomba;</MEMO></STMTTRN></BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>`
	ex, err := Parse([]byte(arq))
	if err != nil {
		t.Fatal(err)
	}
	d := ex.Transacoes[0].Descricao
	if strings.Contains(d, "root:") || strings.Contains(d, "aaaa") {
		t.Fatalf("entidade foi expandida: %q", d)
	}
}

// Valor menor que um centavo arredonda para zero e é descartado como as demais linhas zeradas (achado do fuzz, lote 34);
// o que passa do centavo para cima sai arredondado ao centavo.
func TestValorMenorQueUmCentavoEDescartado(t *testing.T) {
	raw := []byte("<OFX><STMTTRN><DTPOSTED>20261106<TRNAMT>,001<FITID>a</STMTTRN><STMTTRN><DTPOSTED>20261106<TRNAMT>-0.004<FITID>b</STMTTRN><STMTTRN><DTPOSTED>20261106<TRNAMT>0,015<FITID>c</STMTTRN>")
	ex, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(ex.Transacoes) != 1 || ex.Descartadas != 2 || ex.Transacoes[0].FITID != "c" || ex.Transacoes[0].Valor.StringFixed(2) != "0.02" {
		t.Fatalf("transações %+v, descartadas %d", ex.Transacoes, ex.Descartadas)
	}
	if _, err := Parse([]byte("<OFX><STMTTRN><DTPOSTED>20261106<TRNAMT>,001")); err == nil {
		t.Fatal("arquivo só com valor abaixo do centavo deveria ser recusado como «só valor zero»")
	}
}

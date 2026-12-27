package cnab

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func dia(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

// Vetor conhecido da documentação de cobrança do Banco do Brasil: valor R$ 1,00, fator 3737.
const (
	vetorBarras = "00193373700000001000500940144816060680935031"
	vetorLinha  = "00190.50095 40144.816069 06809.350314 3 37370000000100"
)

func TestDigitosVetorConhecido(t *testing.T) {
	if !ValidarBarras(vetorBarras) {
		t.Fatal("o dígito geral do vetor conhecido não confere")
	}
	l, err := LinhaDigitavel(vetorBarras)
	if err != nil || l != vetorLinha {
		t.Fatalf("linha digitável: %q (%v), esperado %q", l, err, vetorLinha)
	}
	venc := baseFator.AddDate(0, 0, 3737)
	b, err := CodigoBarras("001", venc, decimal.RequireFromString("1.00"), vetorBarras[19:])
	if err != nil || b != vetorBarras {
		t.Fatalf("código de barras: %q (%v), esperado %q", b, err, vetorBarras)
	}
	// dígitos de cada campo da linha digitável
	for campo, esperado := range map[string]int{"001905009": 5, "4014481606": 9, "0680935031": 4} {
		if got := Mod10(campo); got != esperado {
			t.Fatalf("Mod10(%s) = %d, esperado %d", campo, got, esperado)
		}
	}
	// qualquer alteração derruba o dígito geral
	if ValidarBarras(vetorBarras[:10] + "9" + vetorBarras[11:]) {
		t.Fatal("código adulterado passou na validação")
	}
}

func TestMod11BarrasRegraDoUm(t *testing.T) {
	// 0, 10 e 11 viram 1; os demais restos viram 11 - resto
	visto := map[int]bool{}
	for i := 0; i < 400 && len(visto) < 9; i++ {
		s := strings.Repeat("0", 40) + string(rune('0'+i/100%10)) + string(rune('0'+i/10%10)) + string(rune('0'+i%10))
		d := Mod11Barras(s)
		if d < 1 || d > 9 {
			t.Fatalf("dígito %d fora de 1..9", d)
		}
		visto[d] = true
	}
	if Mod11Barras("0000") != 1 { // soma 0 → 11 → 1
		t.Fatalf("Mod11Barras(0000) = %d", Mod11Barras("0000"))
	}
}

func TestFatorDeVencimento(t *testing.T) {
	casos := map[string]string{
		"2000-07-03": "1000", // primeiro fator
		"2025-02-21": "9999", // último antes da virada
		"2025-02-22": "1000", // o contador recomeça
		"2025-02-23": "1001",
		"2026-12-31": "1000",
	}
	// 2026-12-31 está 677 dias depois de 2025-02-22 → 1677
	casos["2026-12-31"] = "1677"
	for d, esperado := range casos {
		got, err := Fator(dia(d))
		if err != nil || got != esperado {
			t.Errorf("Fator(%s) = %q (%v), esperado %q", d, got, err, esperado)
		}
	}
	if _, err := Fator(dia("1999-01-01")); err == nil {
		t.Fatal("vencimento anterior a 03/07/2000 deveria dar erro")
	}
}

func TestCentavosSemFloat(t *testing.T) {
	if s, err := Centavos(decimal.RequireFromString("1234.56"), 10); err != nil || s != "0000123456" {
		t.Fatalf("Centavos = %q (%v)", s, err)
	}
	if _, err := Centavos(decimal.RequireFromString("1.005"), 10); err == nil {
		t.Fatal("fração de centavo deveria dar erro")
	}
	if _, err := Centavos(decimal.RequireFromString("100000000.00"), 10); err == nil {
		t.Fatal("estouro de largura deveria dar erro")
	}
	if _, err := Centavos(decimal.RequireFromString("-1"), 10); err == nil {
		t.Fatal("valor negativo deveria dar erro")
	}
}

func cedenteBB() Cedente {
	return Cedente{Nome: "Loja Exemplo Ltda", Documento: "11222333000181", Agencia: "1234", AgenciaDV: "5", Conta: "12345678", ContaDV: "X",
		Convenio: "1234567", Carteira: "17", Variacao: "019"}
}

func cedenteBradesco() Cedente {
	return Cedente{Nome: "Loja Exemplo Ltda", Documento: "11222333000181", Agencia: "1234", AgenciaDV: "6", Conta: "1234567", ContaDV: "8", Convenio: "4567890", Carteira: "09"}
}

func cedenteItau() Cedente {
	return Cedente{Nome: "Loja Exemplo Ltda", Documento: "11222333000181", Agencia: "0057", Conta: "72040", ContaDV: "3", Carteira: "109"}
}

func TestNossoNumeroPorBanco(t *testing.T) {
	// BB: convênio + sequencial de 10 dígitos, sem dígito
	l, _ := Obter("001", "cnab240")
	n, err := l.NossoNumero(cedenteBB(), 42)
	if err != nil || n.Arquivo != "12345670000000042" || n.Impresso != n.Arquivo || n.DV != "" {
		t.Fatalf("BB: %+v %v", n, err)
	}
	cl, err := l.CampoLivre(cedenteBB(), n)
	if err != nil || cl != "000000"+"12345670000000042"+"17" || len(cl) != 25 {
		t.Fatalf("campo livre BB: %q (%v)", cl, err)
	}
	if _, err := l.NossoNumero(cedenteBB(), 10000000000); err == nil {
		t.Fatal("BB deveria recusar sequencial acima de 10 dígitos")
	}

	// Bradesco: módulo 11 base 7 sobre carteira + nosso número; resto 1 vira P e resto 0 vira 0
	b, _ := Obter("237", "cnab400")
	for seq, dv := range map[int64]string{1: "1", 2: "P", 3: "8", 7: "0"} {
		n, err := b.NossoNumero(cedenteBradesco(), seq)
		if err != nil || n.DV != dv || len(n.Arquivo) != 11 || !strings.HasSuffix(n.Impresso, "-"+dv) || !strings.HasPrefix(n.Impresso, "09/") {
			t.Fatalf("Bradesco seq %d: %+v (%v), dígito esperado %s", seq, n, err, dv)
		}
	}
	n, _ = b.NossoNumero(cedenteBradesco(), 3)
	cl, _ = b.CampoLivre(cedenteBradesco(), n)
	if cl != "1234"+"09"+"00000000003"+"1234567"+"0" || len(cl) != 25 {
		t.Fatalf("campo livre Bradesco: %q", cl)
	}

	// Itaú: módulo 10 sobre agência + conta + carteira + nosso número
	i, _ := Obter("341", "cnab400")
	n, err = i.NossoNumero(cedenteItau(), 12345678)
	if err != nil || n.Arquivo != "12345678" || n.DV != "2" || n.Impresso != "109/12345678-2" {
		t.Fatalf("Itaú: %+v (%v)", n, err)
	}
	cl, _ = i.CampoLivre(cedenteItau(), n)
	if cl != "109"+"12345678"+"2"+"0057"+"72040"+"3"+"000" || len(cl) != 25 {
		t.Fatalf("campo livre Itaú: %q", cl)
	}
	// carteira sem agência e conta no cálculo (126): só carteira + nosso número
	c := cedenteItau()
	c.Carteira = "126"
	n, _ = i.NossoNumero(c, 12345678)
	if n.DV != itoa(Mod10("12612345678")) {
		t.Fatalf("Itaú 126: %+v", n)
	}
}

func itoa(n int) string { return string(rune('0' + n)) }

func TestEmitirBoletoCompleto(t *testing.T) {
	for _, caso := range []struct {
		banco, formato string
		c              Cedente
	}{{"001", "cnab240", cedenteBB()}, {"237", "cnab400", cedenteBradesco()}, {"341", "cnab400", cedenteItau()}} {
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
		if b.CodigoBarras[5:9] != fator || b.CodigoBarras[9:19] != "0000125090" {
			t.Fatalf("%s: fator e valor no código de barras: %q", caso.banco, b.CodigoBarras[5:19])
		}
	}
}

func TestCatalogoEBancosPendentes(t *testing.T) {
	cat := Catalogo()
	if len(cat) != 10 {
		t.Fatalf("a referência lista 10 bancos, o catálogo tem %d", len(cat))
	}
	for _, b := range cat {
		if b.Homologado {
			t.Fatalf("%s marcado como homologado sem arquivo real", b.Nome)
		}
		if len(b.Formatos) == 0 {
			if _, err := Obter(b.Codigo, "cnab240"); err == nil || !strings.Contains(err.Error(), "ainda não tem layout") {
				t.Fatalf("%s deveria estar pendente: %v", b.Nome, err)
			}
		}
	}
	if _, err := Obter("999", "cnab240"); err == nil {
		t.Fatal("banco desconhecido deveria dar erro")
	}
	if fs := Formatos("001"); len(fs) != 1 || fs[0] != "cnab240" {
		t.Fatalf("formatos do BB: %v", fs)
	}
}

func titulosDeTeste(l Layout, c Cedente) []Titulo {
	var ts []Titulo
	for i, v := range []string{"590.25", "1803.63", "3920.00"} {
		n, _ := l.NossoNumero(c, int64(i+1))
		ts = append(ts, Titulo{Nosso: n, SeuNumero: "5110/" + itoa(i+1), Vencimento: dia("2026-12-10").AddDate(0, 0, i), Emissao: dia("2026-11-09"), Valor: decimal.RequireFromString(v),
			Especie: "DM", MoraPct: decimal.RequireFromString("1.00"), MultaPct: decimal.RequireFromString("2.00"), Instrucao1: "Não receber após o vencimento", Instrucao2: "Cobrar juros e multa de mora",
			DiasProtesto: 5, Movimento: Entrada,
			Pagador: Pagador{Nome: "Mercado Exemplo Ltda", Documento: "98765432000110", Endereco: "Rua Exemplo, 100", Bairro: "Centro", CEP: "01001-000", Cidade: "São Paulo", UF: "SP"}})
	}
	return ts
}

func TestRemessa240BB(t *testing.T) {
	l, _ := Obter("001", "cnab240")
	c := cedenteBB()
	arq, err := l.GerarRemessa(Remessa{Cedente: c, Numero: 12, Geracao: time.Date(2026, 11, 9, 14, 30, 5, 0, time.UTC), Titulos: titulosDeTeste(l, c)})
	if err != nil {
		t.Fatal(err)
	}
	ls := linhasDe(arq)
	// header arquivo + header lote + 3 × (P, Q, R) + trailer lote + trailer arquivo
	if len(ls) != 2+9+2 {
		t.Fatalf("%d linhas, esperado 13", len(ls))
	}
	for _, ln := range ls {
		if len(ln.texto) != 240 {
			t.Fatalf("linha %d tem %d posições", ln.n, len(ln.texto))
		}
	}
	h := linha(ls[0].texto)
	if h.pos(1, 3) != "001" || h.pos(8, 8) != "0" || h.pos(143, 143) != "1" || h.pos(144, 151) != "09112026" || h.pos(158, 163) != "000012" ||
		h.texto(33, 52) != "001234567001417019" || h.pos(19, 32) != "11222333000181" || h.texto(73, 102) != "LOJA EXEMPLO LTDA" {
		t.Fatalf("header de arquivo: %q", h)
	}
	lote := linha(ls[1].texto)
	if lote.pos(8, 8) != "1" || lote.pos(9, 9) != "R" || lote.pos(184, 191) != "00000012" {
		t.Fatalf("header de lote: %q", lote)
	}
	p := linha(ls[2].texto)
	if p.pos(14, 14) != "P" || p.pos(16, 17) != "01" || p.pos(9, 13) != "00001" || p.texto(38, 57) != "12345670000000001" ||
		p.pos(78, 85) != "10122026" || p.pos(86, 100) != "000000000059025" || p.pos(118, 118) != "2" || p.pos(127, 141) != "000000000000100" ||
		p.pos(221, 221) != "1" || p.pos(222, 223) != "05" {
		t.Fatalf("segmento P: %q", p)
	}
	q := linha(ls[3].texto)
	if q.pos(14, 14) != "Q" || q.pos(9, 13) != "00002" || q.pos(18, 18) != "2" || q.pos(19, 33) != "098765432000110" ||
		q.texto(34, 73) != "MERCADO EXEMPLO LTDA" || q.pos(129, 136) != "01001000" || q.texto(137, 151) != "SAO PAULO" || q.pos(152, 153) != "SP" {
		t.Fatalf("segmento Q: %q", q)
	}
	r := linha(ls[4].texto)
	if r.pos(14, 14) != "R" || r.pos(66, 66) != "2" || r.pos(67, 74) != "11122026" || r.pos(75, 89) != "000000000000200" || r.texto(100, 139) != "NAO RECEBER APOS O VENCIMENTO" {
		t.Fatalf("segmento R: %q", r)
	}
	tl := linha(ls[len(ls)-2].texto)
	// 590,25 + 1803,63 + 3920,00 = 6313,88
	if tl.pos(8, 8) != "5" || tl.pos(18, 23) != "000011" || tl.pos(24, 29) != "000003" || tl.pos(30, 46) != "00000000000631388" {
		t.Fatalf("trailer de lote: %q", tl)
	}
	ta := linha(ls[len(ls)-1].texto)
	if ta.pos(8, 8) != "9" || ta.pos(4, 7) != "9999" || ta.pos(18, 23) != "000001" || ta.pos(24, 29) != "000013" {
		t.Fatalf("trailer de arquivo: %q", ta)
	}
}

func TestRemessa240BaixaEProtestoSemSegmentoR(t *testing.T) {
	l, _ := Obter("001", "cnab240")
	c := cedenteBB()
	ts := titulosDeTeste(l, c)[:2]
	ts[0].Movimento, ts[1].Movimento = Baixa, Protesto
	arq, err := l.GerarRemessa(Remessa{Cedente: c, Numero: 1, Titulos: ts})
	if err != nil {
		t.Fatal(err)
	}
	ls := linhasDe(arq)
	if len(ls) != 2+4+2 {
		t.Fatalf("%d linhas, esperado 8 (sem segmento R)", len(ls))
	}
	if linha(ls[2].texto).pos(16, 17) != "02" || linha(ls[4].texto).pos(16, 17) != "09" {
		t.Fatal("códigos de movimento de baixa e protesto")
	}
}

func TestRemessaRecusaValorQueNaoCabe(t *testing.T) {
	l, _ := Obter("001", "cnab240")
	c := cedenteBB()
	ts := titulosDeTeste(l, c)[:1]
	ts[0].Valor = decimal.RequireFromString("10000000000000.00")
	if _, err := l.GerarRemessa(Remessa{Cedente: c, Numero: 1, Titulos: ts}); err == nil {
		t.Fatal("valor que estoura a largura deveria dar erro, nunca truncar")
	}
	if _, err := l.GerarRemessa(Remessa{Cedente: c, Numero: 1}); err == nil {
		t.Fatal("remessa sem boletos deveria dar erro")
	}
}

func TestRemessa400BradescoEItau(t *testing.T) {
	for _, caso := range []struct {
		banco string
		c     Cedente
	}{{"237", cedenteBradesco()}, {"341", cedenteItau()}} {
		l, _ := Obter(caso.banco, "cnab400")
		arq, err := l.GerarRemessa(Remessa{Cedente: caso.c, Numero: 3, Geracao: dia("2026-11-09"), Titulos: titulosDeTeste(l, caso.c)})
		if err != nil {
			t.Fatal(err)
		}
		ls := linhasDe(arq)
		esperado := 5
		if caso.banco == "341" { // no Itaú a multa vai num registro tipo 2 depois de cada detalhe
			esperado = 8
		}
		if len(ls) != esperado {
			t.Fatalf("%s: %d linhas, esperado %d", caso.banco, len(ls), esperado)
		}
		for i, ln := range ls {
			if len(ln.texto) != 400 || linha(ln.texto).pos(395, 400) != "00000"+itoa(i+1) {
				t.Fatalf("%s: linha %d com %d posições e sequência %q", caso.banco, ln.n, len(ln.texto), linha(ln.texto).pos(395, 400))
			}
		}
		h := linha(ls[0].texto)
		if h.pos(1, 9) != "01REMESSA" || h.pos(12, 19) != "COBRANCA" || h.pos(77, 79) != caso.banco || h.pos(95, 100) != "091126" {
			t.Fatalf("%s header: %q", caso.banco, h)
		}
		d := linha(ls[1].texto)
		if d.pos(1, 1) != "1" || d.pos(109, 110) != "01" || d.pos(121, 126) != "101226" || d.pos(127, 139) != "0000000059025" ||
			d.pos(219, 220) != "02" || d.pos(221, 234) != "98765432000110" || !strings.HasPrefix(d.texto(235, 264), "MERCADO EXEMPLO LTDA") {
			t.Fatalf("%s detalhe: %q", caso.banco, d)
		}
		// juros de mora do dia: 590,25 × 1% / 30 = 0,20
		if d.pos(161, 173) != "0000000000020" {
			t.Fatalf("%s mora por dia: %q", caso.banco, d.pos(161, 173))
		}
		if tr := linha(ls[len(ls)-1].texto); tr.pos(1, 1) != "9" {
			t.Fatalf("%s trailer: %q", caso.banco, tr)
		}
	}
}

// ---- retorno: monta o arquivo do banco pelas mesmas posições que o leitor usa ----

func retorno240(banco string, ocs ...[2]string) []byte {
	var out []string
	h := novoRegistro(240)
	h.alfa(1, 3, banco)
	h.alfa(8, 8, "0")
	h.alfa(73, 102, "Loja Exemplo")
	h.alfa(143, 143, "2")
	h.data240(144, 151, dia("2026-11-12"))
	h.num(158, 163, 5)
	out = append(out, h.String())
	seq := 0
	for _, o := range ocs {
		seq++
		tt := novoRegistro(240)
		cabSegmento(tt, banco, seq, "T", o[0])
		tt.alfa(38, 57, o[1])
		tt.alfa(106, 130, "5110/1")
		tt.data240(74, 81, dia("2026-12-10"))
		tt.valor(82, 96, decimal.RequireFromString("590.25"))
		tt.valor(199, 213, decimal.RequireFromString("2.10"))
		tt.alfa(214, 223, "AB")
		out = append(out, tt.String())
		seq++
		u := novoRegistro(240)
		cabSegmento(u, banco, seq, "U", o[0])
		u.valor(18, 32, decimal.RequireFromString("1.50"))
		u.valor(33, 47, decimal.RequireFromString("0.25"))
		u.valor(78, 92, decimal.RequireFromString("591.50"))
		u.data240(138, 145, dia("2026-12-11"))
		u.data240(146, 153, dia("2026-12-12"))
		out = append(out, u.String())
	}
	ta := novoRegistro(240)
	ta.alfa(1, 3, banco)
	ta.alfa(4, 7, "9999")
	ta.alfa(8, 8, "9")
	out = append(out, ta.String())
	return []byte(strings.Join(out, "\r\n") + "\r\n")
}

func TestLerRetorno240(t *testing.T) {
	l, _ := Obter("001", "cnab240")
	ret, err := l.LerRetorno(retorno240("001", [2]string{"06", "12345670000000001"}, [2]string{"02", "12345670000000002"}, [2]string{"03", "12345670000000003"}, [2]string{"77", "12345670000000004"}))
	if err != nil {
		t.Fatal(err)
	}
	if ret.Banco != "001" || ret.Numero != 5 || len(ret.Registros) != 4 || ret.Empresa != "LOJA EXEMPLO" {
		t.Fatalf("retorno: %+v", ret)
	}
	liq := ret.Registros[0]
	if liq.Tipo != OcLiquidada || liq.NossoNumero != "12345670000000001" || liq.SeuNumero != "5110/1" || !liq.ValorTitulo.Equal(decimal.RequireFromString("590.25")) ||
		!liq.ValorPago.Equal(decimal.RequireFromString("591.50")) || !liq.Juros.Equal(decimal.RequireFromString("1.50")) || !liq.Desconto.Equal(decimal.RequireFromString("0.25")) || !liq.Tarifa.Equal(decimal.RequireFromString("2.10")) ||
		liq.DataOcorrencia.Format("2006-01-02") != "2026-12-11" || liq.DataCredito.Format("2006-01-02") != "2026-12-12" || liq.Vencimento.Format("2006-01-02") != "2026-12-10" {
		t.Fatalf("liquidação: %+v", liq)
	}
	if ret.Registros[1].Tipo != OcConfirmada || ret.Registros[2].Tipo != OcRejeitada || ret.Registros[2].Motivo != "AB" || ret.Registros[3].Tipo != OcOutra {
		t.Fatalf("ocorrências: %+v", ret.Registros)
	}
	if l.ChaveNosso(liq.NossoNumero) != l.ChaveNosso("12345670000000001") || l.ChaveNosso("0012") != "12" {
		t.Fatal("chave do nosso número")
	}
}

func TestLerRetornoRecusaArquivoErrado(t *testing.T) {
	l, _ := Obter("001", "cnab240")
	// remessa não é retorno
	rem, _ := l.GerarRemessa(Remessa{Cedente: cedenteBB(), Numero: 1, Titulos: titulosDeTeste(l, cedenteBB())})
	if _, err := l.LerRetorno(rem); err == nil || !strings.Contains(err.Error(), "remessa") {
		t.Fatalf("remessa lida como retorno: %v", err)
	}
	// banco diferente
	if _, err := l.LerRetorno(retorno240("237", [2]string{"06", "1"})); err == nil || !strings.Contains(err.Error(), "banco 237") {
		t.Fatalf("banco diferente: %v", err)
	}
	// 400 posições num layout 240
	b, _ := Obter("237", "cnab400")
	rem400, _ := b.GerarRemessa(Remessa{Cedente: cedenteBradesco(), Numero: 1, Titulos: titulosDeTeste(b, cedenteBradesco())})
	if _, err := l.LerRetorno(rem400); err == nil {
		t.Fatal("CNAB 400 lido como 240 deveria dar erro")
	}
	if _, err := l.LerRetorno([]byte("lixo")); err == nil {
		t.Fatal("arquivo inválido deveria dar erro")
	}
	if _, err := l.LerRetorno(nil); err == nil {
		t.Fatal("arquivo vazio deveria dar erro")
	}
}

func retorno400arq(banco, nome string, nosso [2]int, ocs ...[2]string) []byte {
	var out []string
	h := novoRegistro(400)
	h.alfa(1, 1, "0")
	h.alfa(2, 2, "2")
	h.alfa(3, 9, "RETORNO")
	h.alfa(47, 76, "Loja Exemplo")
	h.alfa(77, 79, banco)
	h.alfa(80, 94, nome)
	h.data400(95, 100, dia("2026-12-12"))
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
		d.data400(296, 301, dia("2026-12-12"))
		d.alfa(319, 328, "05")
		d.num(395, 400, int64(i+2))
		out = append(out, d.String())
	}
	t := novoRegistro(400)
	t.alfa(1, 1, "9")
	t.num(395, 400, int64(len(ocs)+2))
	out = append(out, t.String())
	return []byte(strings.Join(out, "\n") + "\n")
}

func TestLerRetorno400(t *testing.T) {
	for _, caso := range []struct {
		banco, nome string
		nosso       [2]int
		nossoTxt    string
	}{{"237", "BRADESCO", [2]int{71, 81}, "00000000001"}, {"341", "BANCO ITAU SA", [2]int{63, 70}, "00000001"}} {
		l, _ := Obter(caso.banco, "cnab400")
		ret, err := l.LerRetorno(retorno400arq(caso.banco, caso.nome, caso.nosso, [2]string{"06", caso.nossoTxt}, [2]string{"02", "2"}, [2]string{"03", "3"}))
		if err != nil {
			t.Fatalf("%s: %v", caso.banco, err)
		}
		if len(ret.Registros) != 3 {
			t.Fatalf("%s: %d registros", caso.banco, len(ret.Registros))
		}
		liq := ret.Registros[0]
		if liq.Tipo != OcLiquidada || l.ChaveNosso(liq.NossoNumero) != "1" || !liq.ValorTitulo.Equal(decimal.RequireFromString("590.25")) || !liq.ValorPago.Equal(decimal.RequireFromString("591.50")) ||
			!liq.Juros.Equal(decimal.RequireFromString("1.50")) || !liq.Desconto.Equal(decimal.RequireFromString("0.25")) || !liq.Tarifa.Equal(decimal.RequireFromString("2.10")) || liq.DataCredito.Format("2006-01-02") != "2026-12-12" ||
			liq.DataOcorrencia.Format("2006-01-02") != "2026-12-11" || liq.SeuNumero != "5110/1" {
			t.Fatalf("%s liquidação: %+v", caso.banco, liq)
		}
		if ret.Registros[1].Tipo != OcConfirmada || ret.Registros[2].Tipo != OcRejeitada {
			t.Fatalf("%s: %+v", caso.banco, ret.Registros)
		}
	}
	// retorno do Itaú lido pelo leitor do Bradesco: banco diferente
	b, _ := Obter("237", "cnab400")
	if _, err := b.LerRetorno(retorno400arq("341", "BANCO ITAU SA", [2]int{63, 70}, [2]string{"06", "1"})); err == nil {
		t.Fatal("banco diferente deveria dar erro")
	}
}

func TestValidarCedente(t *testing.T) {
	l, _ := Obter("001", "cnab240")
	if m := l.ValidarCedente(cedenteBB()); len(m) != 0 {
		t.Fatalf("cedente completo reprovado: %v", m)
	}
	c := cedenteBB()
	c.Convenio, c.Carteira, c.ContaDV, c.Documento = "123", "7", "", ""
	m := l.ValidarCedente(c)
	for _, campo := range []string{"convenio", "carteira", "conta_bancaria_id", "loja"} {
		if m[campo] == "" {
			t.Fatalf("faltou erro em %s: %v", campo, m)
		}
	}
	if m := (itau400{}).ValidarCedente(cedenteBB()); m["conta_bancaria_id"] == "" {
		t.Fatalf("Itaú exige agência de 4 e conta de 5 dígitos: %v", m)
	}
}

func TestRemessa400ProtestoEMulta(t *testing.T) {
	gerar := func(banco string, c Cedente, muda func(*Titulo)) []linhaN {
		t.Helper()
		l, _ := Obter(banco, "cnab400")
		ts := titulosDeTeste(l, c)[:1]
		muda(&ts[0])
		arq, err := l.GerarRemessa(Remessa{Cedente: c, Numero: 1, Geracao: dia("2026-11-09"), Titulos: ts})
		if err != nil {
			t.Fatal(err)
		}
		return linhasDe(arq)
	}
	nada := func(*Titulo) {}
	semNada := func(x *Titulo) { x.DiasProtesto, x.MultaPct = 0, decimal.Zero }

	// Bradesco: instrução 06 com os dias na segunda instrução; multa no próprio detalhe
	d := linha(gerar("237", cedenteBradesco(), nada)[1].texto)
	if d.pos(157, 158) != "06" || d.pos(159, 160) != "05" || d.pos(66, 66) != "2" || d.pos(67, 70) != "0200" {
		t.Fatalf("Bradesco com protesto e multa: instrução %q, dias %q, multa %q %q", d.pos(157, 158), d.pos(159, 160), d.pos(66, 66), d.pos(67, 70))
	}
	d = linha(gerar("237", cedenteBradesco(), semNada)[1].texto)
	if d.pos(157, 160) != "0000" || d.pos(66, 66) != "0" {
		t.Fatalf("Bradesco sem protesto: %q, multa %q", d.pos(157, 160), d.pos(66, 66))
	}

	// Itaú: instrução 09, prazo em 392-393 e multa no registro tipo 2
	ls := gerar("341", cedenteItau(), nada)
	if len(ls) != 4 {
		t.Fatalf("Itaú: %d linhas, esperado header, detalhe, multa e trailer", len(ls))
	}
	d = linha(ls[1].texto)
	if d.pos(157, 158) != "09" || d.pos(392, 393) != "05" {
		t.Fatalf("Itaú com protesto: instrução %q, prazo %q", d.pos(157, 158), d.pos(392, 393))
	}
	m := linha(ls[2].texto)
	if len(m) != 400 || m.pos(1, 1) != "2" || m.pos(2, 2) != "2" || m.pos(3, 10) != "11122026" || m.pos(11, 23) != "0000000000200" || m.pos(395, 400) != "000003" {
		t.Fatalf("registro de multa: %q", m)
	}
	if tr := linha(ls[3].texto); tr.pos(1, 1) != "9" || tr.pos(395, 400) != "000004" {
		t.Fatalf("trailer: %q", tr)
	}
	ls = gerar("341", cedenteItau(), semNada)
	if len(ls) != 3 || linha(ls[1].texto).pos(157, 158) != "00" {
		t.Fatalf("Itaú sem multa nem protesto: %d linhas, instrução %q", len(ls), linha(ls[1].texto).pos(157, 158))
	}
	// pedido de baixa não repete a multa nem a instrução de protesto
	ls = gerar("341", cedenteItau(), func(x *Titulo) { x.Movimento = Baixa })
	if len(ls) != 3 || linha(ls[1].texto).pos(157, 158) != "00" {
		t.Fatalf("Itaú, pedido de baixa: %d linhas, instrução %q", len(ls), linha(ls[1].texto).pos(157, 158))
	}
}

func TestEscopoPelaChaveDoBanco(t *testing.T) {
	bb := cedenteBB()
	outro := bb
	outro.Agencia, outro.Conta, outro.Carteira, outro.Variacao = "9999", "1", "18", "027"
	if bb.Escopo("001") != outro.Escopo("001") {
		t.Fatalf("BB: a numeração é do convênio, não da conta nem da carteira: %q != %q", bb.Escopo("001"), outro.Escopo("001"))
	}
	outro.Convenio = "7654321"
	if bb.Escopo("001") == outro.Escopo("001") {
		t.Fatal("BB: convênios diferentes têm numerações diferentes")
	}
	for banco, c := range map[string]Cedente{"237": cedenteBradesco(), "341": cedenteItau()} {
		x := c
		x.Agencia, x.Conta, x.Carteira, x.Convenio = "00"+c.Agencia, "000"+c.Conta, "0"+c.Carteira, "99"
		if c.Escopo(banco) != x.Escopo(banco) {
			t.Fatalf("%s: zeros à esquerda e convênio não mudam a numeração: %q != %q", banco, c.Escopo(banco), x.Escopo(banco))
		}
		for _, muda := range []func(*Cedente){func(y *Cedente) { y.Agencia = "9" }, func(y *Cedente) { y.Conta = "9" }, func(y *Cedente) { y.Carteira = "99" }} {
			y := c
			muda(&y)
			if c.Escopo(banco) == y.Escopo(banco) {
				t.Fatalf("%s: agência, conta e carteira separam a numeração: %q", banco, y.Escopo(banco))
			}
		}
	}
}

func TestConferirCedenteDoRetorno(t *testing.T) {
	// o header do retorno tem as mesmas posições do da remessa: troca só o que marca o arquivo como retorno
	header := func(banco, formato string, c Cedente) []byte {
		t.Helper()
		l, _ := Obter(banco, formato)
		arq, err := l.GerarRemessa(Remessa{Cedente: c, Numero: 1, Geracao: dia("2026-11-09"), Titulos: titulosDeTeste(l, c)[:1]})
		if err != nil {
			t.Fatal(err)
		}
		h := []byte(linhasDe(arq)[0].texto)
		if formato == "cnab240" {
			h[142] = '2'
		} else {
			copy(h[1:9], "2RETORNO")
		}
		return h
	}
	for _, caso := range []struct {
		banco, formato string
		c              Cedente
		muda           []func(*Cedente)
	}{
		{"001", "cnab240", cedenteBB(), []func(*Cedente){func(x *Cedente) { x.Agencia = "4321" }, func(x *Cedente) { x.Conta = "87654321" }, func(x *Cedente) { x.Convenio = "7654321" }}},
		{"237", "cnab400", cedenteBradesco(), []func(*Cedente){func(x *Cedente) { x.Convenio = "1111111" }}},
		{"341", "cnab400", cedenteItau(), []func(*Cedente){func(x *Cedente) { x.Agencia = "4321" }, func(x *Cedente) { x.Conta = "11111" }}},
	} {
		l, _ := Obter(caso.banco, caso.formato)
		ret, err := l.LerRetorno(header(caso.banco, caso.formato, caso.c))
		if err != nil {
			t.Fatalf("%s: %v", caso.banco, err)
		}
		if err := ConferirCedente(ret, caso.c); err != nil {
			t.Fatalf("%s: a própria conta foi recusada: %v", caso.banco, err)
		}
		// zeros à esquerda na configuração não fazem diferença
		z := caso.c
		z.Agencia, z.Conta, z.Convenio = "0"+z.Agencia, "0"+z.Conta, "0"+z.Convenio
		if err := ConferirCedente(ret, z); err != nil {
			t.Fatalf("%s: zeros à esquerda recusados: %v", caso.banco, err)
		}
		for i, muda := range caso.muda {
			x := caso.c
			muda(&x)
			if err := ConferirCedente(ret, x); err == nil || !strings.Contains(err.Error(), "outra conta") {
				t.Fatalf("%s, caso %d: deveria recusar: %v", caso.banco, i, err)
			}
		}
	}
	// header em branco nunca confere
	if err := ConferirCedente(Retorno{Identifica: []string{"conta"}}, Cedente{Conta: "0"}); err == nil {
		t.Fatal("conta em branco no arquivo deveria ser recusada")
	}
	if err := ConferirCedente(Retorno{}, cedenteItau()); err == nil {
		t.Fatal("layout que não identifica a conta deveria ser recusado")
	}
}

func TestMotivoDaRejeicaoPorBanco(t *testing.T) {
	marca := func(arq []byte, ini, fim int, s string) []byte {
		ls := strings.Split(string(arq), "\n")
		b := []byte(ls[1])
		copy(b[ini-1:fim], s)
		ls[1] = string(b)
		return []byte(strings.Join(ls, "\n"))
	}
	itau, _ := Obter("341", "cnab400")
	arq := retorno400arq("341", "BANCO ITAU SA", [2]int{63, 70}, [2]string{"03", "1"})
	ret, err := itau.LerRetorno(marca(marca(arq, 319, 328, "XXXXXXXXXX"), 378, 385, "AABBCCDD"))
	if err != nil || ret.Registros[0].Motivo != "AABBCCDD" {
		t.Fatalf("motivo do Itaú (378-385): %q (%v)", ret.Registros[0].Motivo, err)
	}
	brad, _ := Obter("237", "cnab400")
	ret, err = brad.LerRetorno(retorno400arq("237", "BRADESCO", [2]int{71, 81}, [2]string{"03", "1"}))
	if err != nil || ret.Registros[0].Motivo != "05" {
		t.Fatalf("motivo do Bradesco (319-328): %q (%v)", ret.Registros[0].Motivo, err)
	}
}

func TestLerRetornoRecusaArquivoTruncadoOuComValorInvalido(t *testing.T) {
	l, _ := Obter("001", "cnab240")
	linhas := strings.Split(string(retorno240("001", [2]string{"06", "1"}, [2]string{"06", "2"})), "\r\n")
	// tira o U do primeiro título: o seguinte é outro T
	semU := append(append([]string{}, linhas[:2]...), linhas[3:]...)
	if _, err := l.LerRetorno([]byte(strings.Join(semU, "\r\n"))); err == nil || !strings.Contains(err.Error(), "segmento U") {
		t.Fatalf("T sem U no meio do arquivo: %v", err)
	}
	// tira o U do último título: o arquivo acaba sem ele
	fim := append(append([]string{}, linhas[:4]...), linhas[5:]...)
	if _, err := l.LerRetorno([]byte(strings.Join(fim, "\r\n"))); err == nil || !strings.Contains(err.Error(), "segmento U") {
		t.Fatalf("T sem U no fim do arquivo: %v", err)
	}
	// valor com letras no CNAB 240
	ruim := append([]string{}, linhas...)
	b := []byte(ruim[2])
	copy(b[77:92], "00000000000ABCD")
	ruim[2] = string(b)
	if _, err := l.LerRetorno([]byte(strings.Join(ruim, "\r\n"))); err == nil || !strings.Contains(err.Error(), "não numérico") {
		t.Fatalf("valor não numérico no CNAB 240: %v", err)
	}
	// valor com letras no CNAB 400; em branco continua valendo zero
	it, _ := Obter("341", "cnab400")
	ls := strings.Split(string(retorno400arq("341", "BANCO ITAU SA", [2]int{63, 70}, [2]string{"06", "1"})), "\n")
	d := []byte(ls[1])
	copy(d[253:266], "ABC0000000000")
	ls[1] = string(d)
	if _, err := it.LerRetorno([]byte(strings.Join(ls, "\n"))); err == nil || !strings.Contains(err.Error(), "não numérico") {
		t.Fatalf("valor não numérico no CNAB 400: %v", err)
	}
	copy(d[253:266], "             ")
	ls[1] = string(d)
	ret, err := it.LerRetorno([]byte(strings.Join(ls, "\n")))
	if err != nil || !ret.Registros[0].ValorPago.IsZero() {
		t.Fatalf("valor em branco deveria ser zero: %v %+v", err, ret.Registros)
	}
}

func TestTextoSemAcentoEMaiusculo(t *testing.T) {
	r := novoRegistro(20)
	r.alfa(1, 10, "Café União–Ltda")
	if got := string(r.b[:10]); got != "CAFE UNIAO" {
		t.Fatalf("texto = %q", got)
	}
	r.num(11, 12, 100)
	if r.err == nil {
		t.Fatal("número que não cabe deveria dar erro")
	}
}

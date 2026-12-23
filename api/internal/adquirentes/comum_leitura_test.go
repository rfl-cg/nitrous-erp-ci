package adquirentes

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

// TEST-109: o leitor de posição fixa é comum à Rede, à Getnet e à Cielo; um erro aqui desloca todas as colunas do arquivo. Estes testes
// mostram onde ele recusa (Leitor.Err) e onde ele engole (devolve zero ou vazio sem avisar). Só relógio por parâmetro: nada de time.Now().

func TestLeituraCampo(t *testing.T) {
	for _, c := range []struct {
		nome     string
		l        string
		ini, fim int
		quer     string
	}{
		{"posições do meio", "abcdefghij", 3, 5, "cde"},
		{"uma posição só", "abcdefghij", 4, 4, "d"},
		{"linha inteira", "abcde", 1, 5, "abcde"},
		{"fim além da linha devolve o que houver", "abcde", 3, 99, "cde"},
		{"ini além do fim da linha", "abcde", 6, 9, ""},
		{"ini logo depois da última posição", "abcde", 6, 6, ""},
		{"linha vazia", "", 1, 3, ""},
		{"ini zero (manual conta de 1)", "abcde", 0, 3, ""},
		{"ini negativo", "abcde", -2, 3, ""},
		{"espaços nas pontas saem", "  ab  cd  ", 1, 10, "ab  cd"},
		{"campo só de espaços", "abc     xyz", 4, 8, ""},
		{"tabulação nas pontas sai", "\tab\t", 1, 4, "ab"},
		{"fim logo antes do ini devolve vazio", "abcdef", 4, 3, ""},
		{"fim zero com ini 1 devolve vazio", "abcdef", 1, 0, ""},
	} {
		if got := Campo(c.l, c.ini, c.fim); got != c.quer {
			t.Errorf("%s: Campo(%q, %d, %d) = %q, queria %q", c.nome, c.l, c.ini, c.fim, got, c.quer)
		}
	}
}

// Campo com fim < ini-1 devolve vazio, como já fazia com fim == ini-1 (ROB-120): antes, `l[ini-1:fim]` entrava em pânico.
func TestLeituraCampoFimMenorQueIniDevolveVazio(t *testing.T) {
	for _, c := range []struct{ ini, fim int }{{4, 3}, {4, 2}, {5, 1}, {3, 0}, {3, -1}} {
		if got := Campo("abcdefgh", c.ini, c.fim); got != "" {
			t.Errorf("Campo(.., %d, %d) = %q, queria vazio", c.ini, c.fim, got)
		}
	}
}

func TestLeituraDividir(t *testing.T) {
	const bom = "\xef\xbb\xbf"
	for _, c := range []struct {
		nome string
		in   string
		quer []string
	}{
		{"vazio", "", nil},
		{"CRLF", "a\r\nb\r\nc", []string{"a", "b", "c"}},
		{"LF", "a\nb\nc\n", []string{"a", "b", "c"}},
		{"mistura de CRLF e LF", "a\r\nb\nc\r\n", []string{"a", "b", "c"}},
		{"BOM na primeira linha", bom + "a\nb", []string{"a", "b"}},
		{"BOM numa linha só some com a linha", bom + "\na\n", []string{"a"}},
		{"BOM no meio do arquivo (regravado por concatenação)", "a\n" + bom + "b", []string{"a", "b"}},
		{"linhas só de espaço, tabulação e CR", "a\n   \n\t\n\r\nb", []string{"a", "b"}},
		{"linhas vazias seguidas", "a\n\n\n\nb", []string{"a", "b"}},
		{"espaços nas pontas das linhas ficam (o layout é de posição fixa)", "  a  \n b", []string{"  a  ", " b"}},
		{"CR no meio da linha não separa", "a\rb\nc", []string{"a\rb", "c"}},
		{"só CR como separador não divide (arquivo de Mac antigo)", "a\rb\rc", []string{"a\rb\rc"}},
	} {
		if got := Dividir(c.in); !reflect.DeepEqual(got, c.quer) {
			t.Errorf("%s: Dividir(%q) = %q, queria %q", c.nome, c.in, got, c.quer)
		}
	}
}

func TestLeituraInteiro(t *testing.T) {
	for _, c := range []struct {
		in   string
		quer int
	}{
		{"", 0},
		{"0", 0},
		{"007", 7},
		{"12345", 12345},
		{"12a", 0},
		{"a12", 0},
		{"1 2", 0},
		{" 12", 0},
		{"-12", 0},
		{"+12", 0},
		{"1.5", 0},
		{"١٢", 0}, // dígitos arábico-índicos não valem
		{"999999999999999999", 999999999999999999}, // 18 dígitos: cabe
	} {
		if got := Inteiro(c.in); got != c.quer {
			t.Errorf("Inteiro(%q) = %d, queria %d", c.in, got, c.quer)
		}
	}
}

// Inteiro com mais de 18 dígitos vale zero, como com o caractere que não é dígito (ROB-120): antes, `int` dava a volta em silêncio.
func TestLeituraInteiroMaisDe18DigitosVaiZero(t *testing.T) {
	if got := Inteiro(strings.Repeat("9", 18)); got != 999999999999999999 {
		t.Errorf("18 dígitos: %d, queria 999999999999999999", got)
	}
	for _, n := range []int{19, 20, 30} {
		if got := Inteiro(strings.Repeat("9", n)); got != 0 {
			t.Errorf("%d dígitos: %d, queria 0", n, got)
		}
	}
}

func TestLeituraDataAMDeDMA(t *testing.T) {
	for _, c := range []struct {
		nome         string
		fn           func(string) time.Time
		in           string
		ano, mes, di int // zero em tudo = data zero
	}{
		{"AMD válida", DataAMD, "20261125", 2026, 11, 25},
		{"DMA válida", DataDMA, "25112026", 2026, 11, 25},
		{"AMD ano bissexto", DataAMD, "20240229", 2024, 2, 29},
		{"DMA ano bissexto", DataDMA, "29022024", 2024, 2, 29},
		{"AMD 2000 é o primeiro ano que vale", DataAMD, "20000101", 2000, 1, 1},
		{"DMA ano 1999 vira zero", DataDMA, "31121999", 0, 0, 0},
		{"AMD ano 1999 vira zero", DataAMD, "19991231", 0, 0, 0},
		{"DMA «01011001» (ainda não enviado) vira zero", DataDMA, "01011001", 0, 0, 0},
		{"AMD «10010101» vira zero", DataAMD, "10010101", 0, 0, 0},
		{"DMA dia 30/02 vira zero", DataDMA, "30022026", 0, 0, 0},
		{"AMD dia 30/02 vira zero", DataAMD, "20260230", 0, 0, 0},
		{"DMA 29/02 em ano comum vira zero", DataDMA, "29022025", 0, 0, 0},
		{"DMA mês 13", DataDMA, "01132026", 0, 0, 0},
		{"DMA dia 00", DataDMA, "00112026", 0, 0, 0},
		{"DMA só zeros", DataDMA, "00000000", 0, 0, 0},
		{"AMD só zeros", DataAMD, "00000000", 0, 0, 0},
		{"vazio", DataDMA, "", 0, 0, 0},
		{"curto demais", DataDMA, "2511202", 0, 0, 0},
		{"longo demais", DataDMA, "251120261", 0, 0, 0},
		{"letras", DataDMA, "2511ABCD", 0, 0, 0},
		{"espaços ficam (quem lê tira antes, com Campo)", DataDMA, " 5112026", 0, 0, 0},
		{"DMA lido como AMD não passa de ano 25 (zero)", DataAMD, "25112026", 0, 0, 0},
	} {
		got := c.fn(c.in)
		if c.ano == 0 {
			if !got.IsZero() {
				t.Errorf("%s: %q deveria dar a data zero e deu %v", c.nome, c.in, got)
			}
			continue
		}
		a, m, d := got.Date()
		if a != c.ano || int(m) != c.mes || d != c.di || got.Location() != br.Local() || got.Hour() != 0 {
			t.Errorf("%s: %q = %v (queria %04d-%02d-%02d à meia-noite de Brasília)", c.nome, c.in, got, c.ano, c.mes, c.di)
		}
	}
}

func TestLeituraDataHora(t *testing.T) {
	for _, c := range []struct {
		nome     string
		dma, hms string
		quer     string // «AAAA-MM-DD HH:MM:SS» em Brasília; vazio = data zero
	}{
		{"data e hora válidas", "25112026", "143005", "2026-11-25 14:30:05"},
		{"meia-noite exata", "25112026", "000000", "2026-11-25 00:00:00"},
		{"último segundo do ano em Brasília", "31122026", "235959", "2026-12-31 23:59:59"},
		{"hora vazia dá meia-noite", "25112026", "", "2026-11-25 00:00:00"},
		{"hora curta dá meia-noite", "25112026", "1430", "2026-11-25 00:00:00"},
		{"hora longa dá meia-noite", "25112026", "1430051", "2026-11-25 00:00:00"},
		{"hora 25:00:00 cai na meia-noite (sem erro)", "25112026", "250000", "2026-11-25 00:00:00"},
		{"minuto 60 cai na meia-noite", "25112026", "126000", "2026-11-25 00:00:00"},
		{"segundo 60 cai na meia-noite", "25112026", "120060", "2026-11-25 00:00:00"},
		{"hora com letra cai na meia-noite", "25112026", "12:000", "2026-11-25 00:00:00"},
		{"hora 24:00:00 também cai na meia-noite", "25112026", "240000", "2026-11-25 00:00:00"},
		{"data inválida com hora boa dá zero", "30022026", "120000", ""},
		{"data de 1999 com hora boa dá zero", "25111999", "120000", ""},
		{"data vazia dá zero", "", "120000", ""},
	} {
		got := DataHora(c.dma, c.hms)
		if c.quer == "" {
			if !got.IsZero() {
				t.Errorf("%s: deveria dar a data zero e deu %v", c.nome, got)
			}
			continue
		}
		if s := got.In(br.Local()).Format("2006-01-02 15:04:05"); s != c.quer || got.IsZero() {
			t.Errorf("%s: DataHora(%q, %q) = %s, queria %s", c.nome, c.dma, c.hms, s, c.quer)
		}
	}
	// O instante é o de Brasília (UTC-3, sem horário de verão desde 2019), não o do servidor: 23:59:59 do dia 31 já é o dia 1º em UTC.
	if u := DataHora("31122026", "235959").UTC(); u.Format("2006-01-02 15:04:05") != "2027-01-01 02:59:59" {
		t.Errorf("em UTC o último segundo de Brasília é %s", u.Format("2006-01-02 15:04:05"))
	}
}

func TestLeituraLeitorValor(t *testing.T) {
	for _, c := range []struct {
		nome    string
		in      string
		quer    string
		comErro bool
	}{
		{"vazio vale zero e não é erro", "", "0", false},
		{"12345 é 123,45", "000000012345", "123.45", false},
		{"só zeros", "0000", "0", false},
		{"um dígito é um centavo", "1", "0.01", false},
		{"treze dígitos cheios", "9999999999999", "99999999999.99", false},
		{"muitos dígitos (mais que a coluna) ainda lê", "123456789012345678901234", "1234567890123456789012.34", false},
		{"letra no meio", "00001a45", "0", true},
		{"letra só", "ab", "0", true},
		{"sinal de menos (Rede e Getnet não têm sinal)", "-123", "0", true},
		{"sinal de mais", "+123", "0", true},
		{"ponto decimal", "1.23", "0", true},
		{"vírgula decimal", "1,23", "0", true},
		{"espaço no meio", "12 45", "0", true},
		{"espaço só", " ", "0", true},
	} {
		var r Leitor
		got := r.Valor("RV", "valor", c.in)
		if !got.Equal(dd(c.quer)) {
			t.Errorf("%s: Valor(%q) = %s, queria %s", c.nome, c.in, got, c.quer)
		}
		if (r.Err != nil) != c.comErro {
			t.Errorf("%s: Valor(%q) erro = %v, queria erro=%v", c.nome, c.in, r.Err, c.comErro)
		}
	}
}

// Posições impossíveis (fim < ini) num valor ou data do Leitor recusam o arquivo: nunca viram «sem valor» (zero) em silêncio (ROB-120).
func TestLeituraLeitorPosicoesImpossiveisRecusam(t *testing.T) {
	var v Leitor
	if got := v.V("0123456789", "RV", "valor", 5, 2); !got.IsZero() || v.Err == nil {
		t.Errorf("V com fim < ini: %s, erro %v; queria zero e erro", got, v.Err)
	}
	var d Leitor
	if got := d.D("0123456789", "RV", "data", 5, 2); !got.IsZero() || d.Err == nil {
		t.Errorf("D com fim < ini: %v, erro %v; queria zero e erro", got, d.Err)
	}
	var ok Leitor
	if got := ok.V("0123456789", "RV", "valor", 3, 5); !got.Equal(dd("2.34")) || ok.Err != nil {
		t.Errorf("V(3,5) = %s, erro %v; queria 2,34 sem erro", got, ok.Err)
	}
}

func TestLeituraLeitorSoOPrimeiroErroFica(t *testing.T) {
	var r Leitor
	r.Valor("RV", "valor bruto", "12x")
	primeiro := r.Err
	if primeiro == nil || !strings.Contains(primeiro.Error(), "registro RV com valor bruto inválido") {
		t.Fatalf("a mensagem deveria dizer o registro e o campo: %v", primeiro)
	}
	r.Valor("CV", "valor líquido", "zz")
	r.Data("CV", "data de crédito", "31022026")
	if r.Err != primeiro {
		t.Fatalf("Err foi trocado pelo erro seguinte: %v", r.Err)
	}
	// Depois do erro a leitura continua devolvendo valores (o arquivo todo será recusado por quem olha Err no fim).
	if got := r.Valor("RV", "valor", "000000012345"); !got.Equal(dd("123.45")) || r.Err != primeiro {
		t.Fatalf("depois do erro, Valor deveria seguir lendo: %s, err=%v", got, r.Err)
	}
	// Leitor novo, sem erro, não herda nada.
	var limpo Leitor
	limpo.Valor("RV", "valor", "100")
	limpo.Data("RV", "data", "00000000")
	if limpo.Err != nil {
		t.Fatalf("leitura boa não deveria dar erro: %v", limpo.Err)
	}
}

func TestLeituraLeitorData(t *testing.T) {
	for _, c := range []struct {
		nome    string
		in      string
		dia     int // dia de novembro de 2026; 0 = data zero
		comErro bool
	}{
		{"data boa", "25112026", 25, false},
		{"vazio vale zero e não é erro", "", 0, false},
		{"00000000 é «sem data»", "00000000", 0, false},
		{"zeros em qualquer quantidade", "000", 0, false},
		{"dia 30/02", "30022026", 0, true},
		{"mês 13", "01132026", 0, true},
		{"letras", "AAAAAAAA", 0, true},
		{"curta", "2511", 0, true},
		// ROB-117: «01011001» (ainda não enviado) é «sem data» no Leitor, como em DataDMA; qualquer outra data inválida recusa o arquivo.
		{"«01011001» (ainda não enviado) é «sem data»", "01011001", 0, false},
		{"01011002 não é o «ainda não enviado»", "01011002", 0, true},
		{"31139999 recusa o arquivo", "31139999", 0, true},
		{"ano 1999 recusa o arquivo", "31121999", 0, true},
	} {
		var r Leitor
		got := r.Data("RV", "data de crédito", c.in)
		if c.dia == 0 {
			if !got.IsZero() {
				t.Errorf("%s: Data(%q) deveria ser zero e é %v", c.nome, c.in, got)
			}
		} else if a, m, d := got.Date(); a != 2026 || m != time.November || d != c.dia {
			t.Errorf("%s: Data(%q) = %v", c.nome, c.in, got)
		}
		if (r.Err != nil) != c.comErro {
			t.Errorf("%s: Data(%q) erro = %v, queria erro=%v", c.nome, c.in, r.Err, c.comErro)
		}
	}
	var r Leitor
	r.Data("EEVC", "data de crédito", "99999999")
	if r.Err == nil || !strings.Contains(r.Err.Error(), "registro EEVC com data de crédito inválido") {
		t.Fatalf("a mensagem deveria dizer o registro e o campo: %v", r.Err)
	}
}

func TestLeituraLeitorVeDLeemDasPosicoesDaLinha(t *testing.T) {
	//        1234567890123456789012345678
	l := "RV000000012345 25112026  XX12a4"
	var r Leitor
	if v := r.V(l, "RV", "valor", 3, 14); !v.Equal(dd("123.45")) {
		t.Errorf("V = %s", v)
	}
	if d := r.D(l, "RV", "data", 16, 23); d.IsZero() || d.Day() != 25 || d.Month() != time.November {
		t.Errorf("D = %v", d)
	}
	if r.Err != nil {
		t.Fatalf("leituras boas não dão erro: %v", r.Err)
	}
	// Posições além da linha: Campo devolve vazio, que vale zero sem erro (o leitor engole linha curta).
	if v := r.V(l, "RV", "valor", 100, 110); !v.IsZero() || r.Err != nil {
		t.Errorf("linha curta em V: %s err=%v", v, r.Err)
	}
	if d := r.D(l, "RV", "data", 100, 107); !d.IsZero() || r.Err != nil {
		t.Errorf("linha curta em D: %v err=%v", d, r.Err)
	}
	// Valor de campo com lixo recusa.
	if v := r.V(l, "RV", "valor", 29, 31); !v.IsZero() || r.Err == nil {
		t.Errorf("«12a» em V deveria recusar: %s err=%v", v, r.Err)
	}
}

func TestLeituraUltimos4(t *testing.T) {
	for _, c := range []struct{ in, quer string }{
		{"4111111111111111", "1111"},
		{"1234", "1234"},
		{"  1234  ", "1234"},
		{"************5678", "5678"},
		{"411111******1111", "1111"},
		{"123", ""},
		{"", ""},
		{"   ", ""},
		{"12a4", ""},
		{"1234x", ""},
		{"4111 1111 1111 1111", "1111"},
		{"4111-1111-1111-111A", ""},
		{"ção1", ""}, // os 4 últimos bytes («ã», «o», «1») não são todos dígitos
		{"ç123", ""}, // os 4 últimos bytes cortam o «ç» no meio: o byte solto não é dígito
	} {
		if got := Ultimos4(c.in); got != c.quer {
			t.Errorf("Ultimos4(%q) = %q, queria %q", c.in, got, c.quer)
		}
	}
}

// TestLeituraFundirParcelasNasDuasOrdens junta captura e liquidação de uma venda em 3 parcelas, nas duas ordens.
func TestLeituraFundirParcelasNasDuasOrdens(t *testing.T) {
	cap3 := func() Transacao {
		return Transacao{Chave: "N", Capturada: true, NumParcelas: 3, Parcelas: []Parcela{
			{Numero: 1, Liquido: dd("30"), Previsao: dia(10)},
			{Numero: 2, Liquido: dd("30"), Previsao: dia(11)},
		}}
	}
	liq := func() Transacao {
		return Transacao{Chave: "N", Parcelas: []Parcela{
			{Numero: 2, Liquido: dd("29"), PagoEm: dia(25), Previsao: dia(2)}, // traz a data real; a previsão da captura fica
			{Numero: 3, Liquido: dd("28"), Previsao: dia(12)},                 // parcela nova: entra
			{Numero: 1, Liquido: dd("1")},                                     // sem PagoEm: não substitui
		}}
	}
	a := Fundir(cap3(), liq())
	b := Fundir(liq(), cap3())
	porNumero := func(t Transacao) map[int]Parcela {
		m := map[int]Parcela{}
		for _, p := range t.Parcelas {
			m[p.Numero] = p
		}
		return m
	}
	for nome, r := range map[string]Transacao{"captura primeiro": a, "liquidação primeiro": b} {
		m := porNumero(r)
		if len(r.Parcelas) != 3 || len(m) != 3 {
			t.Errorf("%s: esperava 3 parcelas, vieram %+v", nome, r.Parcelas)
			continue
		}
		if !m[1].Liquido.Equal(dd("30")) || !m[1].PagoEm.IsZero() {
			t.Errorf("%s: parcela 1 sem PagoEm não deveria ser trocada: %+v", nome, m[1])
		}
		if !m[2].Liquido.Equal(dd("29")) || !m[2].PagoEm.Equal(dia(25)) || !m[2].Previsao.Equal(dia(11)) {
			t.Errorf("%s: parcela 2 deveria trazer a liquidação mantendo a previsão da captura (dia 11): %+v", nome, m[2])
		}
		if !m[3].Liquido.Equal(dd("28")) || !m[3].Previsao.Equal(dia(12)) {
			t.Errorf("%s: parcela 3 deveria entrar: %+v", nome, m[3])
		}
		if !r.Capturada || r.NumParcelas != 3 {
			t.Errorf("%s: perdeu os dados da captura: %+v", nome, r)
		}
	}
	// Os mesmos números e valores nas duas ordens (a ordem das parcelas pode diferir: a captura vem primeiro).
	if !reflect.DeepEqual(porNumero(a), porNumero(b)) {
		t.Errorf("a ordem mudou o resultado:\n%+v\n%+v", a.Parcelas, b.Parcelas)
	}
}

func TestLeituraFundirEventosSomamEParcelaNovaEntra(t *testing.T) {
	a := Transacao{Chave: "N", Capturada: true, Eventos: []Evento{{Chave: "e1"}, {Chave: "e2"}}, Parcelas: []Parcela{{Numero: 1}}}
	b := Transacao{Chave: "N", Eventos: []Evento{{Chave: "e3"}}, Parcelas: []Parcela{{Numero: 2}}}
	r := Fundir(a, b)
	var chaves []string
	for _, e := range r.Eventos {
		chaves = append(chaves, e.Chave)
	}
	if fmt.Sprint(chaves) != "[e1 e2 e3]" || len(r.Parcelas) != 2 || r.Parcelas[0].Numero != 1 || r.Parcelas[1].Numero != 2 {
		t.Fatalf("eventos somam e a parcela nova entra no fim: %+v", r)
	}
	// Dois registros de liquidação sem captura, na mesma parcela e ambos com PagoEm: o segundo vence (e herda a previsão do primeiro).
	l1 := Transacao{Chave: "N", Parcelas: []Parcela{{Numero: 1, Liquido: dd("1"), PagoEm: dia(5), Previsao: dia(3)}}}
	l2 := Transacao{Chave: "N", Parcelas: []Parcela{{Numero: 1, Liquido: dd("2"), PagoEm: dia(6), Previsao: dia(4)}}}
	p := Fundir(l1, l2).Parcelas[0]
	if !p.Liquido.Equal(dd("2")) || !p.PagoEm.Equal(dia(6)) || !p.Previsao.Equal(dia(3)) {
		t.Fatalf("a última liquidação vence e mantém a previsão da primeira: %+v", p)
	}
}

// TestFundirEscreveNasParcelasDoPrimeiro fixa o efeito colateral que o comentário de captura() em fundir_test.go já avisa: a troca de
// parcela acontece no mesmo array de «a». Quem chama deve passar cópias.
func TestFundirEscreveNasParcelasDoPrimeiro(t *testing.T) {
	a := Transacao{Chave: "N", Capturada: true, Parcelas: []Parcela{{Numero: 1, Liquido: dd("30"), Previsao: dia(10)}}}
	b := Transacao{Chave: "N", Parcelas: []Parcela{{Numero: 1, Liquido: dd("29"), PagoEm: dia(25)}}}
	_ = Fundir(a, b)
	if !a.Parcelas[0].Liquido.Equal(dd("29")) {
		t.Fatalf("o array de parcelas de «a» deixou de ser compartilhado: %+v", a.Parcelas)
	}
}

package cadastros

import (
	"archive/zip"
	"bytes"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func xlsxDe(t *testing.T, montar func(x *excelize.File, aba string)) []byte {
	t.Helper()
	x := excelize.NewFile()
	defer x.Close()
	montar(x, "Sheet1")
	var buf bytes.Buffer
	if err := x.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Célula numérica do XLSX tem ponto decimal: 10.125 e 1.234 (kg) não são milhares. Texto continua no padrão brasileiro.
func TestLerXLSXNumeroDaCelulaNaoViraMilhar(t *testing.T) {
	data := xlsxDe(t, func(x *excelize.File, aba string) {
		for i, h := range []string{"Nome", "Custo", "Peso", "Texto", "Inteiro"} {
			c, _ := excelize.CoordinatesToCellName(i+1, 1)
			_ = x.SetCellStr(aba, c, h)
		}
		_ = x.SetCellStr(aba, "A2", "Item")
		_ = x.SetCellValue(aba, "B2", 10.125)
		_ = x.SetCellValue(aba, "C2", 1.234)
		_ = x.SetCellStr(aba, "D2", "1.234") // texto: milhar brasileiro
		_ = x.SetCellValue(aba, "E2", 25000)
		_ = x.SetCellStr(aba, "A4", "Depois de uma linha vazia") // a linha 3 não existe
		_ = x.SetCellValue(aba, "B4", 2.345)
		_ = x.SetCellStr(aba, "D4", "2.345")
	})
	rows, err := LerPlanilhaAte("p.xlsx", data, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("linhas: %v", rows)
	}
	if rows[1][1] != "10,125" || rows[1][2] != "1,234" || rows[1][3] != "1.234" || rows[1][4] != "25000" {
		t.Fatalf("linha 2: %v", rows[1])
	}
	if rows[2][1] != "2,345" || rows[2][3] != "2.345" {
		t.Fatalf("linha depois do vazio (o endereço da célula tem de acompanhar a linha): %v", rows[2])
	}
}

func TestLerXLSXDataDaCelula(t *testing.T) {
	data := xlsxDe(t, func(x *excelize.File, aba string) {
		_ = x.SetCellStr(aba, "A1", "Nascimento")
		est, _ := x.NewStyle(&excelize.Style{NumFmt: 14}) // formato de data do Excel (m/d/aa)
		_ = x.SetCellValue(aba, "A2", 46371.0)
		_ = x.SetCellStyle(aba, "A2", "A2", est)
	})
	rows, err := LerPlanilhaAte("p.xlsx", data, 100)
	if err != nil {
		t.Fatal(err)
	}
	iso, ok := DataDaPlanilha(rows[1][0])
	if !ok || iso != "2026-12-15" {
		t.Fatalf("célula %q → %q %v", rows[1][0], iso, ok)
	}
}

func TestDataDaPlanilha(t *testing.T) {
	for entrada, esperado := range map[string]string{
		"15/03/1990": "1990-03-15", "15-03-1990": "1990-03-15", "1990-03-15": "1990-03-15", "15/03/1990 10:30": "1990-03-15",
		"": "",
	} {
		iso, ok := DataDaPlanilha(entrada)
		if !ok || iso != esperado {
			t.Errorf("%q → %q %v, esperava %q", entrada, iso, ok, esperado)
		}
	}
	for _, ruim := range []string{"32/13/2026", "abc", "12345678"} {
		if _, ok := DataDaPlanilha(ruim); ok {
			t.Errorf("%q não é data", ruim)
		}
	}
}

func TestLerXLSXRecusaPlanilhaGrande(t *testing.T) {
	data := xlsxDe(t, func(x *excelize.File, aba string) {
		_ = x.SetCellStr(aba, "A1", "Nome")
		for i := 2; i <= 400; i++ {
			c, _ := excelize.CoordinatesToCellName(1, i)
			_ = x.SetCellStr(aba, c, fmt.Sprint("Item ", i))
		}
	})
	if _, err := LerPlanilhaAte("g.xlsx", data, 50); err == nil || !strings.Contains(err.Error(), "no máximo") {
		t.Fatalf("esperava recusa por excesso de linhas: %v", err)
	}
	if rows, err := LerPlanilhaAte("g.xlsx", data, 500); err != nil || len(rows) != 400 {
		t.Fatalf("dentro do limite: %d linhas, %v", len(rows), err)
	}
}

// Relatórios e exportações não podem carregar fórmulas: a célula que começa com = + - @ vira texto.
func TestToCSVNaoExecutaFormula(t *testing.T) {
	b, err := toCSV([]string{"Nome", "Valor"}, [][]string{
		{"=HYPERLINK(\"http://x\")", "-12,50"}, {"+cmd|' /C calc'!A0", "1.234,56"}, {"@SUM(A1)", "-"}, {"\t=1+1", "normal"}, {"-1+1", ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, perigo := range []string{";=HYPERLINK", "\n=HYPERLINK", "\n+cmd", "\n@SUM", "\n-1+1"} {
		if strings.Contains(s, perigo) {
			t.Errorf("fórmula solta no CSV (%q):\n%s", perigo, s)
		}
	}
	if !strings.Contains(s, `'=HYPERLINK`) || !strings.Contains(s, "'@SUM(A1)") || !strings.Contains(s, "'-1+1") {
		t.Errorf("faltou o prefixo de segurança:\n%s", s)
	}
	if !strings.Contains(s, ";-12,50\n") || !strings.Contains(s, ";1.234,56\n") { // número com sinal não é fórmula
		t.Errorf("número foi alterado:\n%s", s)
	}
}

// xlsxMinimo monta um .xlsx à mão (XML mínimo, strings inline): o excelize alocaria todas as colunas até XFD só para gravar
// a célula, estourando a memória do próprio teste. celulas(linha) devolve o XML das células da linha.
func xlsxMinimo(t testing.TB, linhas int, celulas func(linha int) string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	arq := func(nome, conteudo string) {
		w, err := zw.Create(nome)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(conteudo))
	}
	arq("[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`)
	arq("_rels/.rels", `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`)
	arq("xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets></workbook>`)
	arq("xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`)
	var sh strings.Builder
	sh.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for i := 1; i <= linhas; i++ {
		fmt.Fprintf(&sh, `<row r="%d">%s</row>`, i, celulas(i))
	}
	sh.WriteString(`</sheetData></worksheet>`)
	arq("xl/worksheets/sheet1.xml", sh.String())
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Planilha com uma célula em A e outra em XFD (coluna 16.384) em cada linha: o leitor não pode montar 16 mil colunas por linha.
func TestLerXLSXRecusaExcessoDeColunas(t *testing.T) {
	data := xlsxMinimo(t, 10001, func(linha int) string {
		return fmt.Sprintf(`<c r="A%d" t="inlineStr"><is><t>x</t></is></c><c r="XFD%d" t="inlineStr"><is><t>y</t></is></c>`, linha, linha)
	})
	t.Logf("arquivo de teste: %d KB", len(data)/1024)
	t0 := time.Now()
	_, err := LerPlanilhaAte("larga.xlsx", data, 10000)
	if err == nil || !strings.Contains(err.Error(), "colunas") {
		t.Fatalf("esperava recusa por excesso de colunas: %v", err)
	}
	if d := time.Since(t0); d > 5*time.Second {
		t.Errorf("a recusa demorou %v: o arquivo foi lido inteiro", d)
	}
}

func TestLerPlanilhaCortaAColunasVaziasNoFimSemGuardarALarguraToda(t *testing.T) {
	data := xlsxDe(t, func(x *excelize.File, aba string) {
		_ = x.SetCellStr(aba, "A1", "Nome")
		_ = x.SetCellStr(aba, "B1", "Valor")
		_ = x.SetCellStr(aba, "A2", "Item")
		_ = x.SetCellStr(aba, "B2", "1")
		_ = x.SetCellStr(aba, "ZZ2", "") // célula vazia lá longe: a linha vem larga do leitor
	})
	rows, err := LerPlanilhaAte("p.xlsx", data, 100)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range rows {
		if len(r) != 2 || cap(r) > 8 {
			t.Errorf("linha %d: len %d cap %d (a fatia tem de ser nova e do tamanho do conteúdo)", i, len(r), cap(r))
		}
	}
	// o mesmo no CSV
	csv := "Nome;Valor" + strings.Repeat(";", 5000) + "\nItem;1" + strings.Repeat(";", 5000) + "\n"
	rows, err = LerPlanilhaAte("p.csv", []byte(csv), 100)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range rows {
		if len(r) != 2 || cap(r) > 8 {
			t.Errorf("CSV, linha %d: len %d cap %d", i, len(r), cap(r))
		}
	}
	largo := "Nome" + strings.Repeat(";x", 300) + "\nItem\n"
	if _, err := LerPlanilhaAte("larga.csv", []byte(largo), 100); err == nil || !strings.Contains(err.Error(), "colunas") {
		t.Errorf("CSV com mais de 200 colunas preenchidas deve ser recusado: %v", err)
	}
}

// Ano de 2 dígitos: o século sai da data de referência, injetada para o teste não depender do dia em que roda.
func TestAnoDeDoisDigitosPorTipoDeData(t *testing.T) {
	ref := func(s string) time.Time {
		d, _ := time.Parse("2006-01-02", s)
		return d
	}
	casos := []struct {
		hoje, entrada, venc, nasc string
	}{
		{"2026-11-11", "10/01/27", "2027-01-10", "1927-01-10"}, // vencimento no ano que vem; ninguém nasce em 2027
		{"2026-11-11", "10/01/98", "1998-01-10", "1998-01-10"}, // 2098 passa de 50 anos à frente: é 1998
		{"2026-11-11", "15/03/65", "2065-03-15", "1965-03-15"},
		{"2026-11-11", "15/03/76", "2076-03-15", "1976-03-15"}, // 2076 é exatamente hoje + 50: ainda é 20aa
		{"2026-11-11", "15/03/77", "1977-03-15", "1977-03-15"}, // 2077 passa de hoje + 50
		{"2026-11-11", "15/03/20", "2020-03-15", "2020-03-15"},
		{"2026-11-11", "01/01/80", "1980-01-01", "1980-01-01"},
		{"2045-06-01", "10/01/95", "2095-01-10", "1995-01-10"}, // a janela anda com o relógio
		{"2045-06-01", "10/01/96", "1996-01-10", "1996-01-10"},
		{"2026-11-11", "15/03/1990", "1990-03-15", "1990-03-15"},     // ano de 4 dígitos não muda
		{"2026-11-11", "15-03-65", "2065-03-15", "1965-03-15"},       // traço também
		{"2026-11-11", "2027-01-10", "2027-01-10", "2027-01-10"},     // ISO não muda
		{"2026-11-11", "15/03/1927", "1927-03-15", "1927-03-15"},     // nascimento com 4 dígitos é o que está escrito
		{"2026-11-11", "10/01/2098", "2098-01-10", "2098-01-10"},     // idem para vencimento distante
		{"2026-11-11", "31/12/26 10:30", "2026-12-31", "1926-12-31"}, // com hora; nascimento compara a data inteira: 31/12/26 ainda não chegou
		{"2026-11-11", "11/11/26", "2026-11-11", "2026-11-11"},       // hoje não é futuro
		{"2026-11-11", "12/11/26", "2026-11-12", "1926-11-12"},       // amanhã é
	}
	for _, c := range casos {
		if iso, ok := dataDaPlanilha(c.entrada, false, ref(c.hoje)); !ok || iso != c.venc {
			t.Errorf("vencimento %q com hoje=%s: %q %v, esperava %q", c.entrada, c.hoje, iso, ok, c.venc)
		}
		if iso, ok := dataDaPlanilha(c.entrada, true, ref(c.hoje)); !ok || iso != c.nasc {
			t.Errorf("nascimento %q com hoje=%s: %q %v, esperava %q", c.entrada, c.hoje, iso, ok, c.nasc)
		}
	}
}

// Uma linha enorme de ";" (ou de qualquer coisa) não pode virar milhões de campos na memória: o csv.Reader montaria a linha
// inteira antes de devolvê-la. A recusa vem antes, e a memória alocada fica perto do tamanho do arquivo.
func TestCSVComLinhaGiganteEhRecusadoSemEstourarMemoria(t *testing.T) {
	for _, tam := range []int{5 << 20, 14 << 20} {
		for nome, conteudo := range map[string]string{
			"só ponto e vírgula": "Nome;Valor\n" + strings.Repeat(";", tam),
			"só vírgulas":        "Nome,Valor\n" + strings.Repeat(",", tam),
			"cabeçalho gigante":  strings.Repeat(";", tam) + "\nItem;1\n",
			"texto sem quebra":   "Nome;Valor\n" + strings.Repeat("a", tam),
		} {
			var antes, depois runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&antes)
			t0 := time.Now()
			_, err := LerPlanilhaAte("grande.csv", []byte(conteudo), 10000)
			dur := time.Since(t0)
			runtime.ReadMemStats(&depois)
			alocado := depois.TotalAlloc - antes.TotalAlloc
			if err == nil || !strings.Contains(err.Error(), "64 KB") {
				t.Errorf("%s (%d MB): esperava recusa por linha longa, veio %v", nome, tam>>20, err)
			}
			// o conteúdo já é uma string na memória e a conversão copia uma vez: perto de 2x o arquivo; o limite folgado é 6x
			if limite := uint64(6 * len(conteudo)); alocado > limite+(32<<20) {
				t.Errorf("%s (%d MB): %d MB alocados (limite %d MB)", nome, tam>>20, alocado>>20, (limite+(32<<20))>>20)
			}
			if dur > 3*time.Second {
				t.Errorf("%s (%d MB): a recusa levou %v", nome, tam>>20, dur)
			}
		}
	}
}

// Várias linhas normais continuam passando, com o limite de linhas aplicado enquanto lê.
func TestCSVGrandeComLinhasNormaisAindaEhLido(t *testing.T) {
	var b strings.Builder
	b.WriteString("Nome;Valor\n")
	for i := 0; i < 20000; i++ {
		fmt.Fprintf(&b, "Item %d;%d\n", i, i)
	}
	if rows, err := LerPlanilhaAte("ok.csv", []byte(b.String()), 25000); err != nil || len(rows) != 20001 {
		t.Fatalf("%d linhas, %v", len(rows), err)
	}
	if _, err := LerPlanilhaAte("ok.csv", []byte(b.String()), 10000); err == nil || !strings.Contains(err.Error(), "no máximo") {
		t.Fatalf("esperava recusa por excesso de linhas: %v", err)
	}
}

func TestSeguroCSVCRETelefone(t *testing.T) {
	b, _ := toCSV([]string{"Nome", "Fone"}, [][]string{{"\r=1+1", "+55 (75) 99104-9960"}, {"+cmd|x", "+1+1"}, {"@x", "-12,50"}, {"=1", "+5575991049960"}})
	s := string(b)
	for _, ok := range []string{";+55 (75) 99104-9960\n", ";+5575991049960\n", ";-12,50\n", "'+cmd|x", "'@x", "'=1", ";'+1+1\n"} {
		if !strings.Contains(s, ok) {
			t.Errorf("faltou %q em:\n%s", ok, s)
		}
	}
	if strings.Contains(s, "\"\r=") || strings.Contains(s, ";\r=") || strings.Contains(s, "\n\r=") {
		t.Errorf("CR inicial não foi tratado:\n%q", s)
	}
	if !strings.Contains(s, "'\r=1+1") {
		t.Errorf("esperava o apóstrofo antes do CR:\n%q", s)
	}
}

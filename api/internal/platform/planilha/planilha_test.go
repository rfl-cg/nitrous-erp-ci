package planilha

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestToCSVNaoExecutaFormulaENaoMudaOResultado(t *testing.T) {
	b, err := ToCSV([]string{"Nome", "Valor"}, [][]string{{"=1+1", "-12,50"}, {"@x", "+55 (75) 99104-9960"}, {"+cmd|x", "ok"}, {"\t=1", "a;b"}})
	if err != nil {
		t.Fatal(err)
	}
	// Saída idêntica à que cadastros e itens geravam antes da extração (BOM, ";" e aspa simples nas fórmulas).
	want := "\xEF\xBB\xBFNome;Valor\n'=1+1;-12,50\n'@x;+55 (75) 99104-9960\n'+cmd|x;ok\n'\t=1;\"a;b\"\n"
	if string(b) != want {
		t.Fatalf("csv mudou:\n%q\n%q", b, want)
	}
}

// casoFormula é uma linha de testdata/formula.json, a tabela que o teste de node de celulaCsv (apps/web/tests/csv.test.mjs)
// também lê: as duas regras de fórmula do CSV são uma só (DUP-77).
type casoFormula struct {
	Entrada string `json:"entrada"`
	Saida   string `json:"saida"`
}

func lerCasosFormula(t *testing.T) []casoFormula {
	t.Helper()
	b, err := os.ReadFile("testdata/formula.json")
	if err != nil {
		t.Fatal(err)
	}
	var casos []casoFormula
	if err := json.Unmarshal(b, &casos); err != nil {
		t.Fatal(err)
	}
	if len(casos) < 30 {
		t.Fatalf("tabela de casos curta demais: %d", len(casos))
	}
	return casos
}

func TestSeguroCSVTabelaComumComOWeb(t *testing.T) {
	for _, c := range lerCasosFormula(t) {
		if got := SeguroCSV([]string{c.Entrada})[0]; got != c.Saida {
			t.Errorf("SeguroCSV(%q) = %q, quer %q", c.Entrada, got, c.Saida)
		}
	}
}

// A importação tira o apóstrofo que a exportação pôs: todo caso da tabela volta igual.
func TestDesfazerSeguroCSVIdaEVolta(t *testing.T) {
	for _, c := range lerCasosFormula(t) {
		if got := DesfazerSeguroCSV(SeguroCSV([]string{c.Entrada})[0]); got != c.Entrada {
			t.Errorf("ida e volta de %q deu %q", c.Entrada, got)
		}
	}
	// Texto com apóstrofo que não protege fórmula fica como está.
	for _, s := range []string{"'", "'abc", "' Aluguel", "'12"} {
		if got := DesfazerSeguroCSV(s); got != s {
			t.Errorf("DesfazerSeguroCSV(%q) = %q", s, got)
		}
	}
}

func TestToXLSXAbreESoGuardaTexto(t *testing.T) {
	b, err := ToXLSX("Teste", []string{"A", "B"}, [][]string{{"=1+1", "x"}})
	if err != nil {
		t.Fatal(err)
	}
	x, err := excelize.OpenReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	rows, _ := x.GetRows("Teste")
	if len(rows) != 2 || rows[0][0] != "A" || rows[1][0] != "=1+1" || rows[1][1] != "x" {
		t.Fatalf("linhas: %v", rows)
	}
	if f, _ := x.GetCellFormula("Teste", "A2"); f != "" {
		t.Fatalf("a célula virou fórmula: %q", f)
	}
}

func TestToXLSXMuitasLinhasAbre(t *testing.T) {
	header := []string{"Nome", "Valor", "Obs"}
	linhas := make([][]string, 3000)
	for i := range linhas {
		linhas[i] = []string{fmt.Sprintf("Cliente %d ção", i), "-12,50", "=1+1"}
	}
	b, err := ToXLSX("Aba", header, linhas)
	if err != nil {
		t.Fatal(err)
	}
	x, err := excelize.OpenReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	rows, _ := x.GetRows("Aba")
	if len(rows) != 3001 || rows[0][2] != "Obs" || rows[3000][0] != "Cliente 2999 ção" || rows[1][1] != "-12,50" || rows[1][2] != "=1+1" {
		t.Fatalf("linhas: %d %v %v", len(rows), rows[0], rows[len(rows)-1])
	}
	if f, _ := x.GetCellFormula("Aba", "C2"); f != "" {
		t.Fatalf("virou fórmula: %q", f)
	}
	if w, _ := x.GetColWidth("Aba", "B"); w != 18 {
		t.Errorf("largura da coluna: %v", w)
	}
}

// Medição da exportação grande (50 mil × 16): go test -run Medicao -v. Só informa; não falha por tamanho.
func TestToXLSXMedicao50milX16(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	header := make([]string, 16)
	for i := range header {
		header[i] = fmt.Sprintf("Coluna %d", i)
	}
	linhas := make([][]string, 50000)
	for i := range linhas {
		l := make([]string, 16)
		for c := range l {
			l[c] = fmt.Sprintf("Valor %d-%d de teste", i, c)
		}
		linhas[i] = l
	}
	var antes, depois runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&antes)
	b, err := ToXLSX("Aba", header, linhas)
	runtime.ReadMemStats(&depois)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("50000x16: arquivo %.1f MB, alocado no total %.0f MB", float64(len(b))/1e6, float64(depois.TotalAlloc-antes.TotalAlloc)/1e6)
}

func TestToPDF(t *testing.T) {
	linhas := [][]string{}
	for i := 0; i < 120; i++ { // passa de uma página: o cabeçalho se repete
		linhas = append(linhas, []string{"João da Conceição " + strings.Repeat("longo ", 30), "R$ 1.234,56", "açaí"})
	}
	b, err := ToPDF("Relatório de teste", "01/12/2026 a 31/12/2026", []string{"Nome", "Valor", "Produto"}, linhas)
	if err != nil || !bytes.HasPrefix(b, []byte("%PDF")) {
		t.Fatalf("pdf: %v %q", err, b[:min(8, len(b))])
	}
	if bytes.Count(b, []byte("/Type /Page\n")) < 2 {
		t.Errorf("esperava mais de uma página")
	}
	vazio, err := ToPDF("Vazio", "", []string{"A"}, nil)
	if err != nil || !bytes.HasPrefix(vazio, []byte("%PDF")) {
		t.Fatalf("pdf vazio: %v", err)
	}
	outro, _ := ToPDF("Vazio", "", []string{"A"}, nil)
	if !bytes.Equal(vazio, outro) {
		t.Error("o mesmo conteúdo tem de gerar o mesmo PDF")
	}
}

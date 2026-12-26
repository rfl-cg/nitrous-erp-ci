// Package planilha gera CSV e XLSX de listas e relatórios. É o ponto único da proteção contra injeção de fórmula.
package planilha

import (
	"bytes"
	"encoding/csv"
	"io"
	"regexp"
	"strings"
	"unicode"

	"github.com/xuri/excelize/v2"

	"nitrous/api/internal/platform/texto"
)

// gatilhosFormula são os primeiros caracteres com que o Excel e o Calc começam uma fórmula.
const gatilhosFormula = "=+-@\t\r"

// EscritorCSV começa o CSV em buf: escreve o BOM (o Excel abre os acentos certos) e devolve o escritor com separador ";".
// O chamador escreve os registros, chama Flush no fim e lê buf. É o único escritor de CSV de exportação do sistema.
func EscritorCSV(buf *bytes.Buffer) *csv.Writer {
	return escritor(buf)
}

// escritor é o início comum do EscritorCSV (em memória) e do NovoCSV (em fluxo): BOM e separador ";".
func escritor(w io.Writer) *csv.Writer {
	_, _ = io.WriteString(w, texto.BOM)
	c := csv.NewWriter(w)
	c.Comma = ';'
	return c
}

// ToCSV gera o CSV (separador ";", com BOM para o Excel abrir os acentos certos).
func ToCSV(header []string, linhas [][]string) ([]byte, error) {
	var buf bytes.Buffer
	w := NovoCSV(&buf)
	_ = w.Linha(header)
	for _, l := range linhas {
		_ = w.Linha(l)
	}
	if err := w.Fechar(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// CSV escreve um CSV em fluxo (mesmo formato do ToCSV), para exportações grandes que não cabem na memória.
type CSV struct{ w *csv.Writer }

// NovoCSV começa o CSV em w: já escreve o BOM. Cada linha passa pela proteção contra injeção de fórmula (SeguroCSV).
func NovoCSV(w io.Writer) *CSV {
	return &CSV{w: escritor(w)}
}

// Linha escreve o cabeçalho ou uma linha de dados.
func (c *CSV) Linha(cels []string) error { return c.w.Write(SeguroCSV(cels)) }

// Fechar descarrega o que ficou no buffer e devolve o primeiro erro de escrita.
func (c *CSV) Fechar() error {
	c.w.Flush()
	return c.w.Error()
}

// As exceções e o gatilho são os mesmos de celulaCsv (apps/web/src/lib/csv.ts); a tabela de casos testdata/formula.json é
// lida pelos testes dos dois lados (DUP-77).
var (
	// reNumeral: número com ou sem sinal ("-12,50", "+3", "-1.234,56"): só dígitos, ponto e vírgula, com pelo menos um dígito.
	reNumeral = regexp.MustCompile(`^[+-]?[\d.,]*\d[\d.,]*$`)
	// reTelefone: telefone internacional ("+55 (75) 99104-9960"): "+" seguido só de dígitos, espaço, parênteses, ponto e hífen.
	reTelefone = regexp.MustCompile(`^\+[\d\t\n\f\r ().-]+$`)
)

// espacoJS é o \s do JavaScript (o do FORMULA de lib/csv.ts): unicode.IsSpace sem o U+0085 e com o U+FEFF.
func espacoJS(r rune) bool {
	return r == '\uFEFF' || (r != '\u0085' && unicode.IsSpace(r))
}

// precisaApostrofo diz se a célula ganha o apóstrofo: a planilha a leria como fórmula (começa com tab ou CR, ou com = + - @
// depois de espaços; « =HYPERLINK(…)» também roda no Excel), ou ela já começa com apóstrofos seguidos de uma fórmula («'=x»
// sai com dois apóstrofos e volta «'=x» na importação). Não olha as exceções de número e telefone de SeguroCSV: é o gatilho de SeguroTexto
// e de DesfazerSeguroCSV.
func precisaApostrofo(c string) bool {
	c = strings.TrimLeft(c, "'")
	if c == "" {
		return false
	}
	if c[0] == '\t' || c[0] == '\r' {
		return true
	}
	t := strings.TrimLeftFunc(c, espacoJS) // tab e CR são espaço: depois daqui sobram = + - @
	return t != "" && strings.IndexByte(gatilhosFormula, t[0]) >= 0
}

// SeguroCSV serve a exportações de listas e relatórios em CSV (ToCSV; o ToXLSX grava toda célula como texto): poupa número e telefone. SeguroTexto (csv.go) é a
// versão sem essas exceções, para arquivos contábeis e de-para, em que todo valor é texto e precisa voltar igual na importação.
// SeguroCSV protege contra injeção de fórmula (padrão OWASP "CSV Injection"): a célula que começa com = + - @ (mesmo depois
// de espaços, ou depois de apóstrofos), tab (\t) ou CR (\r) vira texto, com uma aspa simples na frente (o Excel e o Calc não a executam). Ficam como
// estão o número ("-12,50", "+3") e o telefone internacional ("+55 (75) 99104-9960"). A importação tira a aspa
// (DesfazerSeguroCSV).
func SeguroCSV(cels []string) []string {
	out := make([]string, len(cels))
	for i, c := range cels {
		out[i] = c
		if !precisaApostrofo(c) || reNumeral.MatchString(c) || reTelefone.MatchString(c) {
			continue
		}
		out[i] = "'" + c
	}
	return out
}

// ToXLSX gera uma planilha de uma aba, com o cabeçalho em negrito. Toda célula vai como texto (nunca como fórmula).
// Escreve em fluxo (StreamWriter): as linhas não ficam todas na memória, o que importa na exportação de 50 mil linhas.
func ToXLSX(aba string, header []string, linhas [][]string) ([]byte, error) {
	return XLSXComOrigem(aba, header, linhas, "")
}

func XLSXComOrigem(aba string, header []string, linhas [][]string, origem string) ([]byte, error) {
	x := excelize.NewFile()
	defer x.Close()
	if origem != "" && strings.EqualFold(aba, "Origem") {
		aba = "Dados"
	}
	x.SetSheetName("Sheet1", aba)
	if origem != "" {
		if _, err := x.NewSheet("Origem"); err != nil {
			return nil, err
		}
		if err := x.SetCellStr("Origem", "A1", origem); err != nil {
			return nil, err
		}
	}
	bold, err := x.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return nil, err
	}
	sw, err := x.NewStreamWriter(aba)
	if err != nil {
		return nil, err
	}
	if len(header) > 0 {
		if err := sw.SetColWidth(1, len(header), 18); err != nil {
			return nil, err
		}
	}
	linha := make([]any, len(header))
	for i, h := range header {
		linha[i] = excelize.Cell{StyleID: bold, Value: h}
	}
	if err := sw.SetRow("A1", linha); err != nil {
		return nil, err
	}
	for r, l := range linhas {
		row := make([]any, len(l))
		for c, v := range l {
			row[c] = v
		}
		cell, _ := excelize.CoordinatesToCellName(1, r+2)
		if err := sw.SetRow(cell, row); err != nil {
			return nil, err
		}
	}
	if err := sw.Flush(); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	err = x.Write(&buf)
	return buf.Bytes(), err
}

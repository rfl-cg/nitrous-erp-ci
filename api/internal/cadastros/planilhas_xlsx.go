package cadastros

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// Limites de descompactação do XLSX: um arquivo pequeno não pode expandir para gigabytes na memória (zip bomb).
const (
	xlsxLimiteTotal = 80 << 20
	xlsxLimiteXML   = 32 << 20
)

var (
	reDecimalLongo = regexp.MustCompile(`^-?\d+\.\d{9,}$`)
	reAmbiguo      = regexp.MustCompile(`^-?\d{1,3}\.\d{3}$`)
	reSerialData   = regexp.MustCompile(`^\d{5}(\.\d+)?$`)
)

// maxColunas: planilha com célula preenchida além da coluna 200 é recusada (uma célula em XFD faria o leitor montar 16.384
// colunas por linha, gigabytes de memória num arquivo de dezenas de KB).
const maxColunas = 200

type celulaXLSX struct{ linha, col, linhaPlanilha int }

var errMuitasColunas = apperr.InvalidMsg(fmt.Sprintf("A planilha tem células preenchidas além da coluna %d. Envie só as colunas que precisam migrar.", maxColunas))

// ajustarLinha tira as células vazias do fim da linha, copiando para uma fatia nova do tamanho do conteúdo (a original pode
// ter a largura inteira da planilha e não deve ficar retida), e recusa a linha com célula preenchida além de maxColunas.
func ajustarLinha(cols []string) ([]string, error) {
	fim := len(cols)
	for fim > 0 && strings.TrimSpace(cols[fim-1]) == "" {
		fim--
	}
	if fim > maxColunas {
		return nil, errMuitasColunas
	}
	out := make([]string, fim)
	copy(out, cols[:fim])
	return out, nil
}

// lerXLSX lê a primeira aba em fluxo (para no limite de linhas, sem carregar a planilha toda) e pelo valor bruto das células:
// número vem com ponto decimal e data vem como número de série. Células numéricas como 10.125 (que no texto brasileiro seriam
// milhar) são reescritas com vírgula decimal ("10,125"), para ninguém as confundir com texto; datas são lidas por DataDaPlanilha.
func lerXLSX(data []byte, maxLinhas int) ([][]string, error) {
	x, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: xlsxLimiteTotal, UnzipXMLSizeLimit: xlsxLimiteXML})
	if err != nil {
		return nil, apperr.InvalidMsg("Não foi possível abrir a planilha. Envie um arquivo .xlsx ou .csv (e, se for grande, divida em partes).")
	}
	defer x.Close()
	aba := x.GetSheetName(0)
	it, err := x.Rows(aba)
	if err != nil {
		return nil, apperr.InvalidMsg("Não foi possível abrir a planilha. Envie um arquivo .xlsx ou .csv.")
	}
	defer it.Close()
	var out [][]string
	var ambiguas []celulaXLSX
	vistas := 0
	//rowserr:ok it é o iterador de linhas do excelize (não é pgx.Rows); o erro de leitura vem de it.Columns dentro do laço
	for it.Next() {
		vistas++
		if vistas > 4*(maxLinhas+1)+100 {
			return nil, apperr.InvalidMsg(fmt.Sprintf("Envie no máximo %s linhas por vez.", br.MilharInt(maxLinhas)))
		}
		cols, err := it.Columns(excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, apperr.InvalidMsg("Não foi possível ler a planilha. Confira o arquivo.")
		}
		if cols, err = ajustarLinha(cols); err != nil {
			return nil, err
		}
		vazia := true
		for i, v := range cols {
			v = strings.TrimSpace(v)
			if reDecimalLongo.MatchString(v) { // 0.1+0.2 de uma fórmula: 0.30000000000000004
				if d, ok := num.Texto(v); ok {
					v = d.Round(8).String()
				}
			}
			if reAmbiguo.MatchString(v) {
				ambiguas = append(ambiguas, celulaXLSX{linha: len(out), col: i, linhaPlanilha: vistas})
			}
			cols[i] = v
			vazia = vazia && v == ""
		}
		if vazia {
			continue
		}
		if len(out) > maxLinhas+1 {
			return nil, apperr.InvalidMsg(fmt.Sprintf("Envie no máximo %s linhas por vez.", br.MilharInt(maxLinhas)))
		}
		out = append(out, cols)
	}
	if err := it.Error(); err != nil {
		return nil, apperr.InvalidMsg("Não foi possível ler a planilha. Confira o arquivo.")
	}
	for _, a := range ambiguas {
		if a.linha >= len(out) || a.col >= len(out[a.linha]) {
			continue
		}
		nome, _ := excelize.CoordinatesToCellName(a.col+1, a.linhaPlanilha)
		if t, err := x.GetCellType(aba, nome); err == nil && (t == excelize.CellTypeUnset || t == excelize.CellTypeNumber) {
			out[a.linha][a.col] = br.Virgula(out[a.linha][a.col])
		}
	}
	return out, nil
}

// DataDaPlanilha converte a data de uma célula em AAAA-MM-DD: dd/mm/aaaa, dd/mm/aa, dd-mm-aaaa, aaaa-mm-dd (com ou sem hora)
// e o número de série do Excel (datas do XLSX lidas pelo valor bruto). Ano de dois dígitos é 20aa (vencimento e competência:
// 10/01/27 é 2027), a menos que 20aa fique mais de 50 anos à frente de hoje (Brasília): aí é 19aa (10/01/98 é 1998).
// Vazio devolve ("", true); o que não for data, ("", false).
func DataDaPlanilha(s string) (string, bool) { return dataDaPlanilha(s, false, hojeBrasilia()) }

// DataNascimentoDaPlanilha é como DataDaPlanilha, mas o ano de dois dígitos que cairia depois de hoje é do século passado
// (em 2026, 15/03/65 é 1965 e 15/03/20 é 2020): ninguém nasce amanhã.
func DataNascimentoDaPlanilha(s string) (string, bool) {
	return dataDaPlanilha(s, true, hojeBrasilia())
}

// hojeBrasilia é a data de hoje no horário de Brasília (o servidor roda em UTC).
func hojeBrasilia() time.Time {
	t := br.HojeData()
	return t
}

// anoDeDoisDigitos decide o século do ano de dois dígitos em relação à data de referência (hoje).
// Nascimento compara a data inteira: em 11/11/2026, 31/12/26 é 1926 (20aa seria daqui a um mês), e 11/11/26 é hoje.
func anoDeDoisDigitos(yy int, mes time.Month, dia int, nascimento bool, hoje time.Time) int {
	ano := 2000 + yy
	if nascimento {
		if time.Date(ano, mes, dia, 0, 0, 0, 0, time.UTC).After(hoje) {
			ano -= 100
		}
		return ano
	}
	if ano > hoje.Year()+50 { // vencimento e competência: até 50 anos à frente
		ano -= 100
	}
	return ano
}

func dataDaPlanilha(s string, nascimento bool, hoje time.Time) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", true
	}
	if reSerialData.MatchString(s) {
		f, _ := strconv.ParseFloat(s, 64)
		if f >= 20000 && f <= 80000 {
			if t, err := excelize.ExcelDateToTime(f, false); err == nil {
				return t.Format("2006-01-02"), true
			}
		}
		return "", false
	}
	if i := strings.IndexAny(s, " T"); i > 0 {
		s = s[:i]
	}
	for _, c := range []struct {
		layout string
		curto  bool
	}{{"02/01/2006", false}, {"02-01-2006", false}, {"2006-01-02", false}, {"2/1/2006", false}, {"02/01/06", true}, {"02-01-06", true}} {
		t, err := time.Parse(c.layout, s)
		if err != nil {
			continue
		}
		if c.curto { // time.Parse leva 69-99 para 19aa e 00-68 para 20aa: o século sai da data de referência
			t = time.Date(anoDeDoisDigitos(t.Year()%100, t.Month(), t.Day(), nascimento, hoje), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		}
		return t.Format("2006-01-02"), true
	}
	return "", false
}

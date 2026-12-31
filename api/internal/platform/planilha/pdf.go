package planilha

import (
	"bytes"
	"strconv"

	"nitrous/api/internal/platform/pdfkit"
)

const (
	pdfMargem    = 10.0
	pdfAltLinha  = 6.0
	pdfMaxLinhas = 5000 // o PDF é um resumo para ler; o detalhe completo vai no XLSX/CSV
)

// ToPDF gera um PDF A4 em paisagem com a tabela: título, subtítulo opcional, cabeçalho repetido em cada página e numeração.
// Colunas dividem a largura em proporção ao conteúdo; texto maior que a célula é cortado com «…». Passa de pdfMaxLinhas, o fim é
// resumido numa linha avisando para usar o XLSX. A data de criação é fixa: o mesmo conteúdo gera o mesmo arquivo.
func ToPDF(titulo, subtitulo string, header []string, linhas [][]string) ([]byte, error) {
	return PDFComOrigem(titulo, subtitulo, header, linhas, "")
}

func PDFComOrigem(titulo, subtitulo string, header []string, linhas [][]string, origem string) ([]byte, error) {
	p := pdfkit.Nova("L", pdfMargem, true)
	marca := origem
	if origem == "" {
		origem = "Nitrous ERP"
	}
	p.SetAutoPageBreak(true, pdfMargem+4)
	p.SetCreationDate(pdfkit.DataFixa)
	p.SetModificationDate(pdfkit.DataFixa)
	p.SetTitle(p.Cod(titulo), false)
	p.SetFooterFunc(p.ComMarcaDagua(marca, p.Rodape(-9, [3]int{110, 118, 130},
		pdfkit.CelulaRodape{Alinhamento: "L", Texto: func(int) string { return origem }},
		pdfkit.CelulaRodape{Alinhamento: "R", Texto: func(n int) string { return "Página " + strconv.Itoa(n) }})))

	larguraUtil, _ := p.GetPageSize()
	larguraUtil -= 2 * pdfMargem
	larg := larguras(p, header, linhas, larguraUtil)

	cabecalho := func() {
		p.SetFont("Helvetica", "B", 8)
		p.SetFillColor(238, 240, 244)
		p.SetTextColor(23, 35, 51)
		for i, h := range header {
			p.CellFormat(larg[i], pdfAltLinha, p.Cod(cortar(p, h, larg[i]-2)), "B", 0, "L", true, 0, "")
		}
		p.Ln(pdfAltLinha)
	}
	p.AddPage()
	p.SetFont("Helvetica", "B", 15)
	p.SetTextColor(23, 35, 51)
	p.CellFormat(0, 8, p.Cod(titulo), "", 1, "L", false, 0, "")
	if subtitulo != "" {
		p.SetFont("Helvetica", "", 10)
		p.SetTextColor(91, 104, 119)
		p.CellFormat(0, 5, p.Cod(subtitulo), "", 1, "L", false, 0, "")
	}
	p.Ln(3)
	cabecalho()
	p.SetFont("Helvetica", "", 8)
	p.SetTextColor(23, 35, 51)
	for n, l := range linhas {
		if n >= pdfMaxLinhas {
			p.SetFont("Helvetica", "I", 8)
			p.CellFormat(0, pdfAltLinha, p.Cod("… e mais "+strconv.Itoa(len(linhas)-n)+" linhas. Use o arquivo XLSX ou CSV para consultar todos os registros."), "", 1, "L", false, 0, "")
			break
		}
		if p.GetY()+pdfAltLinha > 210-pdfMargem-4 {
			p.AddPage()
			cabecalho()
			p.SetFont("Helvetica", "", 8)
		}
		if n%2 == 1 {
			p.SetFillColor(248, 249, 251)
		}
		for i := range header {
			c := ""
			if i < len(l) {
				c = l[i]
			}
			p.CellFormat(larg[i], pdfAltLinha, p.Cod(cortar(p, c, larg[i]-2)), "", 0, "L", n%2 == 1, 0, "")
		}
		p.Ln(pdfAltLinha)
	}
	if len(linhas) == 0 {
		p.SetFont("Helvetica", "I", 9)
		p.CellFormat(0, 8, p.Cod("Nenhum registro para este filtro."), "", 1, "L", false, 0, "")
	}
	var buf bytes.Buffer
	if err := p.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// larguras divide a largura útil entre as colunas pelo maior texto de cada uma (com mínimo e máximo), olhando até 200 linhas.
func larguras(p *pdfkit.Pagina, header []string, linhas [][]string, total float64) []float64 {
	if len(header) == 0 {
		return nil
	}
	p.SetFont("Helvetica", "", 8)
	pesos := make([]float64, len(header))
	for i, h := range header {
		pesos[i] = p.GetStringWidth(h) + 4
	}
	for n, l := range linhas {
		if n >= 200 {
			break
		}
		for i := range header {
			if i < len(l) {
				if w := p.GetStringWidth(l[i]) + 4; w > pesos[i] {
					pesos[i] = w
				}
			}
		}
	}
	var soma float64
	for i, w := range pesos {
		if w > 70 {
			w = 70
		}
		if w < 14 {
			w = 14
		}
		pesos[i] = w
		soma += w
	}
	out := make([]float64, len(pesos))
	for i, w := range pesos {
		out[i] = w / soma * total
	}
	return out
}

// cortar encurta o texto com «…» para caber em w milímetros (a fonte já está escolhida).
func cortar(p *pdfkit.Pagina, s string, w float64) string {
	if p.GetStringWidth(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 1 && p.GetStringWidth(string(r)+"…") > w {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

package pdfkit

import "bytes"

// Folha é a folha A4 dos PDFs de documento (recibo, fatura, extrato da pessoa e relatório do titular): margens, texto em cp1252,
// linhas, pares «rótulo: valor» e tabela. Um desenho só para todos; cada documento só escolhe o que escrever. A data de criação é
// fixa (PDF reprodutível); quem precisa de outra chama P.SetCreationDate.
type Folha struct {
	P   *Pagina
	Cod func(string) string
}

// NovaFolha abre uma folha A4 em retrato com a margem dada (mm) e já na primeira página.
func NovaFolha(margem float64) *Folha {
	p := Nova("P", margem, true)
	p.SetCreationDate(DataFixa)
	p.AddPage()
	return &Folha{P: p, Cod: p.Cod}
}

// Linha escreve um parágrafo (estilo "", "B" ou "I"; tamanho e altura da linha em pt e mm).
func (f *Folha) Linha(estilo string, tam, alt float64, s string) {
	f.P.SetFont("Helvetica", estilo, tam)
	f.P.MultiCell(0, alt, f.Cod(s), "", "L", false)
}

// Par escreve «rótulo: valor» em duas colunas; sem valor, nada.
func (f *Folha) Par(rot, val string) {
	if val == "" {
		return
	}
	f.P.SetFont("Helvetica", "B", 10)
	f.P.CellFormat(48, 6, f.Cod(rot), "", 0, "L", false, 0, "")
	f.P.SetFont("Helvetica", "", 10)
	f.P.MultiCell(0, 6, f.Cod(val), "", "L", false)
}

// Coluna descreve uma coluna da tabela: largura em mm e alinhamento ("L" ou "R").
type Coluna struct {
	Titulo string
	Larg   float64
	Alinha string
}

// tabela desenha o cabeçalho e as linhas; repete o cabeçalho ao mudar de página. negrito[i] marca linhas de total.
func (f *Folha) Tabela(cols []Coluna, linhas [][]string, negrito []bool) {
	cab := func() {
		f.P.SetFillColor(238, 238, 240)
		f.P.SetFont("Helvetica", "B", 8.5)
		for _, c := range cols {
			f.P.CellFormat(c.Larg, 6.5, f.Cod(c.Titulo), "B", 0, c.Alinha, true, 0, "")
		}
		f.P.Ln(6.5)
	}
	cab()
	for i, l := range linhas {
		estilo := ""
		if negrito != nil && negrito[i] {
			estilo = "B"
		}
		if f.P.GetY() > 270 {
			f.P.AddPage()
			cab()
		}
		f.P.SetFont("Helvetica", estilo, 8.5)
		for j, c := range cols {
			f.P.CellFormat(c.Larg, 5.5, f.cabe(f.Cod(l[j]), c.Larg-1), "", 0, c.Alinha, false, 0, "")
		}
		f.P.Ln(5.5)
	}
}

// cabe corta com reticências o texto (já em cp1252) que passa da largura; a fonte já está definida.
func (f *Folha) cabe(s string, w float64) string {
	if f.P.GetStringWidth(s) <= w {
		return s
	}
	r := []byte(s)
	for len(r) > 1 && f.P.GetStringWidth(string(r)+"...") > w {
		r = r[:len(r)-1]
	}
	return string(r) + "..."
}

// Bytes fecha o documento.
func (f *Folha) Bytes() ([]byte, error) {
	var buf bytes.Buffer
	if err := f.P.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

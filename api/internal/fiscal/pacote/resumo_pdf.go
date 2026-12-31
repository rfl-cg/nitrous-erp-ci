package pacote

import (
	"bytes"
	"fmt"
	"time"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/pdfkit"
)

// resumoPDF é o resumo do mês em uma folha A4: quantas notas e quanto valem, por tipo, e os eventos. O detalhe de cada nota está no CSV.
func resumoPDF(empresa string, mes time.Time, lojas []LojaPacote, t totaisResumo, qtdXML, qtdEventos int, geradoEm time.Time) ([]byte, error) {
	p := pdfkit.Nova("P", 15, true)
	p.SetCreationDate(pdfkit.DataFixa) // PDF reprodutível
	p.AddPage()
	texto := func(estilo string, tam float64, w float64, alt float64, s string, alinha string) {
		p.SetFont("Helvetica", estilo, tam)
		p.CellFormat(w, alt, p.Cod(s), "", 0, alinha, false, 0, "")
	}
	linha := func(estilo string, tam float64, s string) {
		texto(estilo, tam, 0, 6, s, "L")
		p.Ln(6)
	}

	linha("B", 16, "Pacote do contador: resumo do mês")
	linha("", 11, mesPorExtenso(mes))
	linha("", 10, empresa)
	linha("", 9, "Gerado em "+br.DataHoraBREm(geradoEm))
	p.Ln(4)

	linha("B", 11, "Lojas")
	for _, l := range lojas {
		doc := br.FormatDoc(l.CNPJ)
		if doc != "" {
			doc = "  ·  " + doc
		}
		linha("", 10, l.Nome+doc)
	}
	p.Ln(4)

	cab := func(cols []string, larg []float64) {
		p.SetFillColor(238, 238, 240)
		p.SetFont("Helvetica", "B", 9)
		for i, c := range cols {
			al := "R"
			if i == 0 {
				al = "L"
			}
			p.CellFormat(larg[i], 7, p.Cod(c), "B", 0, al, true, 0, "")
		}
		p.Ln(7)
	}
	celulas := func(cols []string, larg []float64) {
		p.SetFont("Helvetica", "", 10)
		for i, c := range cols {
			al := "R"
			if i == 0 {
				al = "L"
			}
			p.CellFormat(larg[i], 7, p.Cod(c), "", 0, al, false, 0, "")
		}
		p.Ln(7)
	}

	linha("B", 11, "Notas emitidas")
	larg := []float64{50, 28, 28, 28, 46}
	cab([]string{"Tipo", "Autorizadas", "Canceladas", "Denegadas", "Valor autorizado (R$)"}, larg)
	for _, tipo := range []string{"NF-e", "NFC-e", "NFS-e"} {
		x := t.emitidas[tipo]
		celulas([]string{tipo, fmt.Sprint(x.autorizadas), fmt.Sprint(x.canceladas), fmt.Sprint(x.denegadas), br.Moeda(x.valor.StringFixed(2))}, larg)
	}
	p.Ln(5)

	linha("B", 11, "Notas recebidas")
	larg2 := []float64{50, 28, 74}
	cab([]string{"Tipo", "Quantidade", "Valor (R$)"}, larg2)
	celulas([]string{"NF-e recebidas", fmt.Sprint(t.recebidas.autorizadas), br.Moeda(t.recebidas.valor.StringFixed(2))}, larg2)
	p.Ln(5)

	linha("B", 11, "Eventos")
	larg3 := []float64{80, 40}
	cab([]string{"Evento", "Quantidade"}, larg3)
	celulas([]string{"Cancelamentos", fmt.Sprint(t.cancelamentos)}, larg3)
	celulas([]string{"Cartas de correção", fmt.Sprint(t.cartas)}, larg3)
	celulas([]string{"Inutilizações de numeração", fmt.Sprint(t.inutilizacoes)}, larg3)
	p.Ln(5)

	linha("", 10, fmt.Sprintf("No pacote: %d XML de notas e %d XML de eventos.", qtdXML, qtdEventos))
	p.SetTextColor(90, 90, 100)
	linha("", 9, "O detalhe de cada nota, com a chave de acesso e o arquivo, está no resumo em CSV (resumo.csv).")

	var b bytes.Buffer
	if err := p.Output(&b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func mesPorExtenso(t time.Time) string {
	s := nomeMes(t)
	return string(s[0]-32) + s[1:] // «outubro de 2026» → «Outubro de 2026» (a primeira letra é ASCII)
}

package estoque

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/pdfkit"
)

// pedidoDados é tudo o que o PDF do pedido de compra mostra ao fornecedor. Nada de custo interno, margem nem observação interna.
type pedidoDados struct {
	Empresa        string
	LojaNome       string
	LojaDoc        string
	LojaEndereco   string
	Numero         int64
	Emissao        string // AAAA-MM-DD
	Fornecedor     string
	FornecedorDoc  string
	PrazoEntrega   string // AAAA-MM-DD ou vazio
	Itens          []CompraItem
	TotalItens     string
	Frete          string
	FreteSoma      bool
	Desconto       string
	Total          string
	FormaPagamento string
	Parcelas       []Parcela
	Observacoes    string
	Mensagem       string
	GeradoEm       time.Time
}

func dataBR(s string) string {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return s
	}
	return t.Format("02/01/2006")
}

func numBR(s string) string { return strings.ReplaceAll(s, ".", ",") }

// pedidoPDF desenha o pedido de compra em A4 (sobre `platform/pdfkit`, como os demais PDFs do produto).
func pedidoPDF(d pedidoDados) ([]byte, error) {
	p := pdfkit.NovaA4(15, true)
	p.SetAutoPageBreak(true, 18)
	cod := p.Cod
	p.SetCreationDate(pdfkit.DataFixa) // PDF reprodutível
	p.SetTitle(cod(fmt.Sprintf("Pedido de compra nº %d", d.Numero)), true)
	p.AliasNbPages("")
	p.SetFooterFunc(p.Rodape(-12, [3]int{110, 110, 120}, pdfkit.CelulaRodape{Alinhamento: "C", Texto: func(pagina int) string {
		return fmt.Sprintf("%s · pedido de compra nº %d · página %d de {nb}", d.Empresa, d.Numero, pagina)
	}}))
	p.AddPage()
	p.SetTextColor(20, 20, 30)
	linha := func(estilo string, tam, alt float64, s string) {
		p.SetFont("Helvetica", estilo, tam)
		p.CellFormat(0, alt, cod(s), "", 1, "L", false, 0, "")
	}
	bloco := func(estilo string, tam, alt float64, s string) {
		p.SetFont("Helvetica", estilo, tam)
		p.MultiCell(0, alt, cod(s), "", "L", false)
	}

	linha("B", 11, 6, d.Empresa)
	linha("", 9, 4.5, strings.TrimSpace(d.LojaNome+"  "+d.LojaDoc))
	if d.LojaEndereco != "" {
		linha("", 9, 4.5, d.LojaEndereco)
	}
	p.Ln(3)
	linha("B", 16, 8, fmt.Sprintf("Pedido de compra nº %d", d.Numero))
	linha("", 10, 5, "Emitido em "+dataBR(d.Emissao))
	p.Ln(2)

	linha("B", 10, 5, "Fornecedor")
	forn := d.Fornecedor
	if d.FornecedorDoc != "" {
		forn += "  ·  " + br.FormatDoc(d.FornecedorDoc)
	}
	linha("", 10, 5, forn)
	p.Ln(1)
	linha("B", 10, 5, "Entregar em")
	linha("", 10, 5, strings.TrimSpace(d.LojaNome+" "+d.LojaEndereco))
	prazo := "a combinar"
	if d.PrazoEntrega != "" {
		prazo = dataBR(d.PrazoEntrega)
	}
	p.SetFont("Helvetica", "B", 10)
	p.CellFormat(36, 5, cod("Prazo de entrega:"), "", 0, "L", false, 0, "")
	p.SetFont("Helvetica", "", 10)
	p.CellFormat(0, 5, cod(prazo), "", 1, "L", false, 0, "")
	p.Ln(3)

	larg := []float64{74, 20, 14, 26, 18, 28}
	alin := []string{"L", "R", "L", "R", "R", "R"}
	cab := func() {
		p.SetFillColor(238, 238, 240)
		p.SetFont("Helvetica", "B", 9)
		for i, c := range []string{"Item", "Qtd.", "Un.", "Valor unit.", "Desc.", "Subtotal"} {
			p.CellFormat(larg[i], 7, cod(c), "B", 0, alin[i], true, 0, "")
		}
		p.Ln(7)
	}
	cab()
	p.SetFont("Helvetica", "", 9)
	for _, it := range d.Itens {
		nome := it.Nome
		if it.Detalhes != "" {
			nome += " (" + it.Detalhes + ")"
		}
		// o nome comprido quebra em linhas: a altura da linha acompanha
		linhas := p.SplitLines([]byte(cod(nome)), larg[0])
		h := float64(len(linhas)) * 4.6
		if h < 6 {
			h = 6
		}
		if p.GetY()+h > 297-18 {
			p.AddPage()
			cab()
			p.SetFont("Helvetica", "", 9)
		}
		x, y := p.GetX(), p.GetY()
		p.MultiCell(larg[0], 4.6, cod(nome), "", "L", false)
		p.SetXY(x+larg[0], y)
		cel := []string{numBR(it.Quantidade), it.Unidade, br.Moeda(it.CustoUnit), br.Moeda(it.Desconto), br.Moeda(it.Subtotal)}
		for i, c := range cel {
			p.CellFormat(larg[i+1], h, cod(c), "", 0, alin[i+1], false, 0, "")
		}
		p.SetXY(x, y+h)
	}
	p.Ln(3)

	total := func(rot, val string, forte bool) {
		est := ""
		if forte {
			est = "B"
		}
		p.SetFont("Helvetica", est, 10)
		p.CellFormat(150, 6, cod(rot), "", 0, "R", false, 0, "")
		p.CellFormat(30, 6, cod("R$ "+br.Moeda(val)), "", 1, "R", false, 0, "")
	}
	total("Itens", d.TotalItens, false)
	if br.Moeda(d.Frete) != "" && br.Moeda(d.Frete) != "0,00" {
		rot := "Frete (por conta do fornecedor, não soma)"
		if d.FreteSoma {
			rot = "Frete"
		}
		total(rot, d.Frete, false)
	}
	if br.Moeda(d.Desconto) != "" && br.Moeda(d.Desconto) != "0,00" {
		total("Desconto", d.Desconto, false)
	}
	total("Total do pedido", d.Total, true)
	p.Ln(3)

	linha("B", 10, 5, "Condições de pagamento")
	forma := "À vista"
	if d.FormaPagamento == "parcelado" {
		forma = "Parcelado"
	}
	linha("", 10, 5, forma)
	for _, pc := range d.Parcelas {
		txt := fmt.Sprintf("%dª parcela: %s · R$ %s", pc.Numero, dataBR(pc.Vencimento), br.Moeda(pc.Valor))
		if pc.Forma != "" {
			txt += " · " + pc.Forma
		}
		if pc.DescontoPct != nil && pc.DescontoAte != nil {
			txt += fmt.Sprintf(" · %s%% de desconto se pago até %s", numBR(*pc.DescontoPct), dataBR(*pc.DescontoAte))
		}
		linha("", 9, 4.6, txt)
	}
	if d.Observacoes != "" {
		p.Ln(3)
		linha("B", 10, 5, "Observações")
		bloco("", 9, 4.6, d.Observacoes)
	}
	if d.Mensagem != "" {
		p.Ln(3)
		linha("B", 10, 5, "Recado do comprador")
		bloco("", 9, 4.6, d.Mensagem)
	}
	var b bytes.Buffer
	if err := p.Output(&b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

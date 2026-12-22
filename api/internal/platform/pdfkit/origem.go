package pdfkit

import "math"

// MarcaDagua (PERM-18b, §13.5) faz toda folha aberta daqui em diante trazer o texto na diagonal, claro, por baixo do conteúdo. O
// texto diz quem tirou o documento, de que empresa e quando. Texto vazio não muda nada no arquivo. Chame antes do primeiro
// AddPage; vai só nos documentos internos, nunca no que é do cliente ou tem leiaute de lei (DANFE, DANFSe, DAMDFE, boleto, pedido).
func (p *Pagina) MarcaDagua(texto string) {
	if texto == "" {
		return
	}
	t := p.Cod(texto)
	p.SetHeaderFunc(func() {
		// o fpdf devolve a fonte e as cores depois do cabeçalho
		w, h := p.GetPageSize()
		p.SetFont("Helvetica", "B", 30)
		// encolhe para caber em 90% da diagonal (teorema de Pitágoras sobre a folha)
		diagonal := math.Hypot(w, h)
		if larg := p.GetStringWidth(t); larg > diagonal*0.9 {
			p.SetFontSize(30 * diagonal * 0.9 / larg)
		}
		larg := p.GetStringWidth(t)
		x, y := p.GetXY()
		p.SetTextColor(128, 128, 128)
		p.SetAlpha(0.14, "Normal")
		p.TransformBegin()
		p.TransformRotate(math.Atan2(h, w)*180/math.Pi, w/2, h/2)
		p.Text(w/2-larg/2, h/2, t)
		p.TransformEnd()
		p.SetAlpha(1, "Normal")
		p.SetXY(x, y)
	})
}

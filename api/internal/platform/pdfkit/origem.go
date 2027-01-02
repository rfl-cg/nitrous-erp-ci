package pdfkit

import "math"

// ComMarcaDagua (PERM-18b, §13.5) devolve o rodapé dado acrescido do texto na diagonal, claro, em toda folha: quem tirou o
// documento, de que empresa e quando. É desenhado no fim da folha, por cima das faixas e do zebrado (translúcido, a leitura
// continua). Texto vazio devolve o próprio rodapé, sem mudar nada no arquivo. Vai só nos documentos internos, nunca no que é do
// cliente ou tem leiaute de lei (DANFE, DANFSe, DAMDFE, boleto, pedido). Use em SetFooterFunc.
func (p *Pagina) ComMarcaDagua(texto string, rodape func()) func() {
	if texto == "" {
		return rodape
	}
	t := p.Cod(texto)
	return func() {
		rodape()
		// o fpdf devolve a fonte e as cores depois do rodapé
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
	}
}

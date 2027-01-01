package danfse

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/go-pdf/fpdf"

	"nitrous/api/internal/platform/pdfkit"
	"nitrous/api/internal/platform/token"
)

// PDF escreve o mesmo documento do HTML em PDF A4 (para anexar a e-mail), a partir do modelo de apresentação já formatado: nenhuma
// regra do DANFSe é repetida aqui. Leva a logomarca da loja (se houver) e o QR Code da consulta pública. Diferenças que restam em
// relação ao layout oficial da Receita (Folio) estão em docs/STATUS.md. Fonte padrão do PDF (Helvetica, cp1252).
func (d *Documento) PDF() ([]byte, error) {
	p := pdfkit.NovaA4(8, true)
	p.SetTitle("DANFSe "+d.Numero, false)
	d.escrever(p, "loja")
	return saidaPDF(p)
}

// PDFVarios junta os documentos num PDF só, cada um começando em uma folha nova (impressão em lote).
func PDFVarios(docs []*Documento) ([]byte, error) {
	p := pdfkit.NovaA4(8, true)
	p.SetTitle(fmt.Sprintf("DANFSe (%d notas)", len(docs)), false)
	for _, d := range docs {
		// o nome sai do conteúdo: a mesma logomarca entra uma vez só no arquivo
		d.escrever(p, "loja-"+token.HashHex(string(d.Logo))[:16])
	}
	return saidaPDF(p)
}

func saidaPDF(p *pdfkit.Pagina) ([]byte, error) {
	var b bytes.Buffer
	if err := p.Output(&b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// escrever acrescenta o documento ao PDF, a partir de uma folha nova.
func (d *Documento) escrever(p *pdfkit.Pagina, nomeLogo string) {
	cod := p.Cod
	p.AddPage()
	const largTotal = 194.0

	texto := p.Texto
	titulo := func(s string) {
		p.Ln(0.8)
		p.SetFont("Helvetica", "B", 7)
		p.SetTextColor(50, 50, 50)
		p.CellFormat(largTotal, 3.8, cod(strings.ToUpper(s)), "B", 1, "L", false, 0, "")
		p.Ln(0.5)
	}
	campos := func(cs []Campo) {
		const col = largTotal / 4
		for i := 0; i < len(cs); {
			// monta uma linha de até 4 colunas
			j, soma := i, 0
			for j < len(cs) {
				l := cs[j].Larg
				if l < 1 || l > 4 {
					l = 1
				}
				if soma+l > 4 {
					break
				}
				soma += l
				j++
			}
			if j == i {
				j = i + 1
			}
			linha := cs[i:j]
			// altura da linha = a do maior valor
			p.SetFont("Helvetica", "B", 7.5)
			maxLinhas := 1
			for _, c := range linha {
				l := c.Larg
				if l < 1 || l > 4 {
					l = 1
				}
				if n := len(p.SplitLines([]byte(cod(c.Valor)), col*float64(l)-2)); n > maxLinhas {
					maxLinhas = n
				}
			}
			alt := 2.7 + 3.2*float64(maxLinhas) + 0.4
			if p.GetY()+alt > 297-8 {
				p.AddPage()
			}
			x, y := p.GetX(), p.GetY()
			for _, c := range linha {
				l := c.Larg
				if l < 1 || l > 4 {
					l = 1
				}
				w := col * float64(l)
				p.SetXY(x, y)
				texto(5.8, "", 90, 2.7, w-2, c.Rotulo)
				p.SetXY(x, y+2.7)
				texto(7.5, "B", 0, 3.2, w-2, c.Valor)
				x += w
			}
			p.SetXY(p.GetX(), y+alt)
			p.SetX(8)
			i = j
		}
	}
	secao := func(s Secao) {
		titulo(s.Titulo)
		if s.Mensagem != "" {
			texto(8.5, "B", 40, 4, largTotal, s.Mensagem)
			return
		}
		campos(s.Campos)
	}

	const ladoQR = 24.0
	topo := p.GetY()
	larguraTexto := largTotal
	if len(d.QRMatriz) > 0 {
		larguraTexto = largTotal - ladoQR - 2
		p.QR(d.QRMatriz, 8+largTotal-ladoQR, topo, ladoQR)
	}
	if logo := p.Logo(nomeLogo, string(d.Logo)); logo != nil {
		h := min(13.0, 40*logo.Height()/logo.Width())
		p.ImageOptions(nomeLogo, 8, topo, 0, h, false, fpdf.ImageOptions{}, 0, "")
		p.SetY(topo + h + 1)
	}
	p.SetFont("Helvetica", "B", 14)
	p.SetTextColor(0, 0, 0)
	p.CellFormat(larguraTexto, 7, "DANFSe v1.02", "", 1, "L", false, 0, "")
	texto(8.5, "", 70, 4, larguraTexto, "Documento Auxiliar da NFS-e")
	sub := "Município emissor: " + d.Municipio
	if d.Ambiente != "" && d.Ambiente != "-" {
		sub += " · " + d.Ambiente
	}
	texto(8.5, "", 70, 4, larguraTexto, sub)
	for _, av := range []string{d.AvisoHomolog, d.AvisoSimulada} {
		if av != "" {
			texto(9, "B", 160, 4.5, larguraTexto, av)
		}
	}
	if d.Marca != "" {
		texto(11, "B", 160, 6, larguraTexto, d.Marca)
	}
	if d.QRURL != "" {
		texto(6.5, "", 90, 3.2, larguraTexto, "Consulta pública da NFS-e: "+d.QRURL)
	}
	if len(d.QRMatriz) > 0 && p.GetY() < topo+ladoQR {
		p.SetY(topo + ladoQR)
	}
	p.Ln(1)
	campos(d.Acesso)
	for _, s := range d.Partes {
		secao(s)
	}
	titulo("Serviço prestado")
	campos(d.Servico)
	secao(d.Municipal)
	secao(d.Federal)
	if d.IBSCBS != nil {
		secao(*d.IBSCBS)
	}
	titulo("Valor total da NFS-e")
	campos(d.Totais)
	titulo("Informações complementares")
	texto(7, "", 20, 3.2, largTotal, d.InfoCompl)
}

package catalogo

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/pdfkit"
	"nitrous/api/internal/platform/qr"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/vendas"
)

var brasilia = func() *time.Location {
	if l, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return l
	}
	return time.FixedZone("BRT", -3*3600)
}()

// PDFPorToken gera o PDF do catálogo do link (com o QR do próprio link). O PDF pronto fica 60 s em cache; no máximo 3 PDFs são
// montados ao mesmo tempo (acima disso, 429).
func (s *Service) PDFPorToken(ctx context.Context, token string) ([]byte, error) {
	a, err := s.abrir(ctx, token)
	if err != nil {
		return nil, err
	}
	chave := a.id.String() + ":pdf"
	if v, ok := s.cacheGet(chave); ok {
		return v.([]byte), nil
	}
	livre, err := s.vagaPDF(ctx)
	if err != nil {
		return nil, err
	}
	defer livre()
	c, err := s.publicoAberto(ctx, a, maxItensPDF)
	if err != nil {
		return nil, err
	}
	b, err := catalogoPDF(c, s.fotosParaPDF(ctx, c), s.link(strings.TrimSpace(token)))
	if err == nil {
		s.cachePut(chave, b)
	}
	return b, err
}

// PDF gera o PDF dos filtros dados (sem link, sem QR), direto da tela de Produtos.
func (s *Service) PDF(ctx context.Context, f CatalogoFiltros, comContato bool) ([]byte, error) {
	livre, err := s.vagaPDF(ctx)
	if err != nil {
		return nil, err
	}
	defer livre()
	c, err := s.Previa(ctx, f, comContato, maxItensPDF)
	if err != nil {
		return nil, err
	}
	return catalogoPDF(c, s.fotosParaPDF(ctx, c), "")
}

// fotosParaPDF reduz as fotos (JPEG de 160 px) com o mesmo cache de miniaturas do catálogo de campo (vendas.ServirMiniatura),
// fora da transação e com prazo: passados 8 s, as fotos que faltam ficam de fora. Foto que não abre também: o item sai sem imagem,
// nunca derruba o PDF. O tamanho do arquivo já é limitado no envio (5 MB por foto).
func (s *Service) fotosParaPDF(ctx context.Context, c CatalogoPublico) map[int][]byte {
	out := map[int][]byte{}
	if s.arquivos == nil {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, fotosPDFPrazo)
	defer cancel()
	for i, it := range c.Itens {
		if ctx.Err() != nil {
			break
		}
		if it.fotoKey == "" || it.FotoID == nil {
			continue
		}
		if m, _, err := vendas.ServirMiniatura(ctx, s.arquivos, *it.FotoID, it.fotoKey, 160, ""); err == nil && m != nil {
			out[i] = m
		}
	}
	return out
}

// catalogoPDF desenha o catálogo: cabeçalho (logomarca, empresa, tabela, contato e QR do link), itens agrupados por grupo, com foto,
// código, nome, unidade, preço e «disponível». fotos é indexado pela posição do item; link vazio = sem QR.
func catalogoPDF(c CatalogoPublico, fotos map[int][]byte, link string) ([]byte, error) {
	p := pdfkit.Nova("P", 12, true)
	p.SetAutoPageBreak(true, 14)
	p.SetCreationDate(c.GeradoEm)
	p.SetFooterFunc(p.Rodape(-10, [3]int{110, 110, 120}, pdfkit.CelulaRodape{Alinhamento: "C", Texto: func(folha int) string {
		return fmt.Sprintf("%s · Catálogo de produtos · página %d", c.Empresa, folha)
	}}))
	p.AddPage()

	x0, topo := 12.0, p.GetY()
	if logo := p.Logo("loja", c.logo); logo != nil {
		p.Figura("loja", x0, topo, min(14.0, 40*logo.Height()/logo.Width()))
		x0 += 44
	}
	p.SetXY(x0, topo)
	p.SetFont("Helvetica", "B", 16)
	p.CellFormat(0, 8, p.Cod(texto.Reticencias(c.Empresa, 45)), "", 1, "L", false, 0, "")
	linha := func(estilo string, tam float64, s string) {
		p.SetX(x0)
		p.SetFont("Helvetica", estilo, tam)
		p.CellFormat(0, 5, p.Cod(s), "", 1, "L", false, 0, "")
	}
	titulo := "Catálogo de produtos"
	if c.Nome != "" {
		titulo = c.Nome
	}
	linha("", 10, titulo)
	sub := "Preços de " + c.GeradoEm.In(brasilia).Format("02/01/2006")
	if c.Tabela != "" {
		sub = "Tabela " + c.Tabela + " · " + sub
	}
	if c.ValidoAte != nil {
		sub += " · válido até " + c.ValidoAte.In(brasilia).Format("02/01/2006")
	}
	linha("", 8.5, sub)
	if c.Contato != nil {
		ct := c.Contato.Nome
		if c.Contato.WhatsApp != "" {
			ct += " · WhatsApp " + formatarWhatsApp(c.Contato.WhatsApp)
		}
		linha("B", 9, ct)
	}
	if link != "" {
		if m, err := qr.Gerar(link); err == nil {
			p.QR(m, 172, topo-1, 28)
			p.SetXY(150, topo+26)
			p.SetFont("Helvetica", "", 7)
			p.SetTextColor(110, 110, 120)
			p.CellFormat(50, 3.5, p.Cod("Aponte a câmera para ver online"), "", 0, "R", false, 0, "")
			p.SetTextColor(0, 0, 0)
		}
	}
	p.SetY(max(p.GetY(), topo+30) + 2)

	larg := []float64{16, 24, 84, 14, 26, 22}
	cab := func() {
		p.SetFillColor(238, 238, 240)
		p.SetX(12)
		for i, t := range []string{"", "Código", "Produto", "Un.", "Preço", "Estoque"} {
			al := "L"
			if i >= 4 {
				al = "R"
			}
			p.Celula("B", 8.5, larg[i], 6.5, t, al, "", true, true)
		}
		p.Ln(6.5)
	}
	cab()
	const alt = 14.0
	grupoAtual := "\x00"
	for i, it := range c.Itens {
		if it.Grupo != grupoAtual {
			grupoAtual = it.Grupo
			if p.QuebraSe(255) {
				cab()
			}
			nome := it.Grupo
			if nome == "" {
				nome = "Sem grupo"
			}
			p.SetX(12)
			p.SetFillColor(250, 250, 252)
			p.Celula("B", 9.5, 186, 6.5, nome, "L", "", true, true)
			p.Ln(6.5)
		}
		if p.QuebraSe(268 - alt) {
			cab()
		}
		y := p.GetY()
		if b, ok := fotos[i]; ok {
			nomeImg := fmt.Sprintf("f%d", i)
			if img := p.Logo(nomeImg, "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(b)); img != nil {
				p.Figura(nomeImg, 13, y+1, min(12.0, 12*img.Height()/img.Width()))
			}
		}
		p.SetXY(12, y)
		p.Celula("", 9, larg[0], alt, "", "L", "B", false, false)
		p.Celula("", 9, larg[1], alt, it.Codigo, "L", "B", false, true)
		p.Celula("", 9, larg[2], alt, it.Nome, "L", "B", false, true)
		p.Celula("", 9, larg[3], alt, it.Unidade, "L", "B", false, true)
		preco := "Consulte"
		if it.Preco != "" {
			preco = "R$ " + br.Moeda(it.Preco)
		}
		p.Celula("B", 10, larg[4], alt, preco, "R", "B", false, true)
		disp := "Disponível"
		if !it.Disponivel {
			disp = "Indisponível"
			p.SetTextColor(150, 90, 0)
		}
		p.Celula("", 8.5, larg[5], alt, disp, "R", "B", false, true)
		p.SetTextColor(0, 0, 0)
		p.Ln(alt)
	}
	if len(c.Itens) == 0 {
		p.SetFont("Helvetica", "", 10)
		p.CellFormat(0, 8, p.Cod("Nenhum produto neste catálogo."), "", 1, "L", false, 0, "")
	}
	if c.Truncado {
		p.Ln(2)
		p.SetFont("Helvetica", "", 8.5)
		p.CellFormat(0, 5, p.Cod(fmt.Sprintf("Mostrando os %d primeiros de %d produtos. Veja todos no link do catálogo.", len(c.Itens), c.TotalItens)), "", 1, "L", false, 0, "")
	}
	p.SetFont("Helvetica", "", 7.5)
	p.SetTextColor(110, 110, 120)
	p.Ln(2)
	p.CellFormat(0, 4, p.Cod("Preços e disponibilidade sujeitos a alteração sem aviso."), "", 1, "L", false, 0, "")

	var out bytes.Buffer
	if err := p.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// formatarWhatsApp: 5511987654321 -> (11) 98765-4321.
func formatarWhatsApp(d string) string {
	if len(d) > 11 && d[:2] == "55" {
		d = d[2:]
	}
	switch len(d) {
	case 11:
		return fmt.Sprintf("(%s) %s-%s", d[:2], d[2:7], d[7:])
	case 10:
		return fmt.Sprintf("(%s) %s-%s", d[:2], d[2:6], d[6:])
	}
	return d
}

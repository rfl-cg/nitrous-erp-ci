// Package pdfkit reúne o que os documentos em PDF do Nitrous têm em comum sobre o fpdf: página A4 (retrato ou paisagem), tradutor
// cp1252 (as fontes padrão do PDF não são Unicode), data de criação fixa, rodapé, texto com quebra, QR Code a partir da matriz de
// platform/qr e logomarca vinda de um data URI. Todo PDF do produto nasce de Nova ou NovaA4: fpdf.New fora daqui reprova em
// platform/arqtest. O desenho de cada documento (tabelas, colunas, cabeçalhos) fica com o dono dele.
package pdfkit

import (
	"bytes"
	"encoding/base64"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"

	"nitrous/api/internal/platform/qr"
	"nitrous/api/internal/platform/texto"
)

// Pagina é um fpdf A4 em milímetros com o tradutor de texto para cp1252.
type Pagina struct {
	*fpdf.Fpdf
	Cod func(string) string
}

// DataFixa é a data de criação dos PDFs que precisam sair iguais a cada geração: o mesmo conteúdo, o mesmo arquivo.
var DataFixa = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// Nova cria o documento A4 em milímetros. orientacao é "P" (retrato) ou "L" (paisagem); a margem vale para os quatro lados e
// quebraAuto liga a quebra automática de página (a folga de baixo é a própria margem: SetAutoPageBreak muda, se precisar de outra).
// O catálogo sai ordenado: sem isso o fpdf grava as fontes na ordem sorteada do mapa e o mesmo PDF mudaria de bytes a cada geração.
// A margem interna das células fica a do fpdf; NovaA4 a fixa em 1 mm.
func Nova(orientacao string, margem float64, quebraAuto bool) *Pagina {
	p := fpdf.New(orientacao, "mm", "A4", "")
	p.SetAutoPageBreak(quebraAuto, margem)
	p.SetMargins(margem, margem, margem)
	p.SetCatalogSort(true)
	return &Pagina{p, p.UnicodeTranslatorFromDescriptor("cp1252")}
}

// NovaA4 cria o documento A4 retrato com margem uniforme e margem de célula de 1 mm. quebraAuto liga a quebra automática de página.
func NovaA4(margem float64, quebraAuto bool) *Pagina {
	p := Nova("P", margem, quebraAuto)
	p.SetCellMargin(1)
	return p
}

// CelulaRodape é um texto do rodapé: o alinhamento ("L", "C" ou "R") e o texto de cada página, pelo número dela.
type CelulaRodape struct {
	Alinhamento string
	Texto       func(pagina int) string
}

// Rodape devolve o corpo do rodapé para SetFooterFunc: Helvetica 8 na cor dada, a y mm do fim da folha (y negativo), com as
// células lado a lado na mesma linha, cada uma ocupando a largura útil (por isso o alinhamento). O fpdf restaura a cor do texto
// depois do rodapé; quem quiser deixá-la preta dentro do rodapé embrulha o corpo.
func (p *Pagina) Rodape(y float64, cor [3]int, celulas ...CelulaRodape) func() {
	return func() {
		esq, _, _, _ := p.GetMargins()
		p.SetY(y)
		p.SetFont("Helvetica", "", 8)
		p.SetTextColor(cor[0], cor[1], cor[2])
		for i, c := range celulas {
			if i > 0 {
				p.SetX(esq)
			}
			p.CellFormat(0, 5, p.Cod(c.Texto(p.PageNo())), "", 0, c.Alinhamento, false, 0, "")
		}
	}
}

// Texto escreve um parágrafo na posição atual: fonte, estilo, cinza (0 preto a 255 branco), altura da linha e largura.
func (p *Pagina) Texto(tam float64, estilo string, cinza int, alt, largura float64, s string) {
	p.SetFont("Helvetica", estilo, tam)
	p.SetTextColor(cinza, cinza, cinza)
	p.MultiCell(largura, alt, p.Cod(s), "", "L", false)
}

// QR desenha a matriz em (x, y) num quadrado de lado mm, com a zona de silêncio de 4 módulos dentro do lado.
func (p *Pagina) QR(m qr.Matriz, x, y, lado float64) {
	if len(m) == 0 {
		return
	}
	mod := lado / float64(len(m)+8)
	for i, fila := range m {
		for j, marcado := range fila {
			if marcado {
				p.Rect(x+float64(j+4)*mod, y+float64(i+4)*mod, mod, mod, "F")
			}
		}
	}
}

// Logo registra a logomarca de um data URI (PNG ou JPEG) sob o nome dado. Devolve nil se não houver ou se estiver danificada:
// uma logomarca ruim não impede a impressão do documento fiscal.
func (p *Pagina) Logo(nome, dataURI string) *fpdf.ImageInfoType {
	meta, b64, ok := strings.Cut(dataURI, ";base64,")
	if !ok {
		return nil
	}
	tipo := map[string]string{"data:image/png": "PNG", "data:image/jpeg": "JPG"}[meta]
	if tipo == "" {
		return nil
	}
	dados, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil
	}
	img := p.RegisterImageOptionsReader(nome, fpdf.ImageOptions{ImageType: tipo}, bytes.NewReader(dados))
	if p.Error() != nil {
		p.ClearError()
		return nil
	}
	return img
}

// Figura desenha a imagem registrada (veja Logo) em (x, y) com a altura h (mm) e a largura proporcional.
func (p *Pagina) Figura(nome string, x, y, h float64) {
	p.ImageOptions(nome, x, y, 0, h, false, fpdf.ImageOptions{}, 0, "")
}

// Celula escreve uma célula Helvetica na posição atual (sem quebrar linha). Texto maior que a célula é cortado com reticências
// (texto.Reticencias, na proporção de 2,3 caracteres por mm do corpo 9) quando corta é verdadeiro.
func (p *Pagina) Celula(estilo string, tam, w, alt float64, s, alinha, borda string, fundo, corta bool) {
	p.SetFont("Helvetica", estilo, tam)
	if corta {
		s = texto.Reticencias(s, int(w*2.3))
	}
	p.CellFormat(w, alt, p.Cod(s), borda, 0, alinha, fundo, 0, "")
}

// QuebraSe abre uma folha nova quando o y atual passou do limite. Devolve se abriu.
func (p *Pagina) QuebraSe(limite float64) bool {
	if p.GetY() > limite {
		p.AddPage()
		return true
	}
	return false
}

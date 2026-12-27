package notas

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/pdfkit"
	"nitrous/api/internal/platform/qr"
)

const margemDanfe = 5
const limiteDanfe = 292

type paginaDanfe struct {
	*fpdf.Fpdf
	fonte string
	cod   func(string) string
}

func novoPDF(fonte string) *paginaDanfe {
	k := pdfkit.NovaA4(margemDanfe, false)
	k.SetCreationDate(pdfkit.DataFixa) // PDF reprodutível
	return &paginaDanfe{k.Fpdf, fonte, k.Cod}
}

func (p *paginaDanfe) linhas(texto string, largura float64) [][]byte {
	texto = strings.ReplaceAll(texto, "\t", " ")
	linhas := p.SplitLines([]byte(p.cod(texto)), largura)
	if len(linhas) == 0 {
		return [][]byte{nil}
	}
	return linhas
}

// bloco escreve com quebra de linha. Devolve o y seguinte para manter as seções medidas.
func (p *paginaDanfe) bloco(x, y, w, passo, tamanho float64, estilo, alinhamento, texto string) float64 {
	p.SetFont(p.fonte, estilo, tamanho)
	for _, linha := range p.linhas(texto, w) {
		p.SetXY(x, y)
		p.CellFormat(w, passo, string(linha), "", 0, alinhamento, false, 0, "")
		y += passo
	}
	return y
}

func (p *paginaDanfe) logo(data string) *fpdf.ImageInfoType {
	return (&pdfkit.Pagina{Fpdf: p.Fpdf, Cod: p.cod}).Logo("loja", data)
}

func dataPDF(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return br.DataHoraBREm(t)
}

func dataOpcionalPDF(t *time.Time) string {
	if t == nil {
		return ""
	}
	return dataPDF(*t)
}

func enderecoPDF(p DanfeParte) string {
	var partes []string
	for _, s := range []string{p.Endereco, p.Bairro, strings.Trim(p.Municipio+"/"+p.UF, "/"), p.CEP} {
		if s != "" {
			partes = append(partes, s)
		}
	}
	return strings.Join(partes, " · ")
}

func decimalPDF(s string) string { return br.Virgula(s) }
func valorPDF(s string) string {
	n, _ := decimal.NewFromString(s)
	return decimalPDF(n.StringFixed(2))
}

// UX-20: quando a empresa configurou casas em Configurações › Gerais, unitário e quantidade do DANFE seguem essa
// precisão (sem mudar o XML enviado à SEFAZ); sem configuração, mantém exatamente o texto vindo da nota (decimalPDF).
// Reaproveita br.ReaisUnitario (mínimo 2, até casas, sem zeros além da 2ª) sem o prefixo «R$ », como as demais colunas.
func valorUnitPDF(s string, p num.Precisao) string {
	if p.Valores == nil {
		return decimalPDF(s)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	n, err := decimal.NewFromString(s)
	if err != nil {
		return decimalPDF(s)
	}
	return strings.Replace(br.ReaisUnitario(n, *p.Valores), "R$ ", "", 1)
}

func qtdPDF(s string, p num.Precisao) string {
	if p.Quantidades == nil {
		return decimalPDF(s)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	n, err := decimal.NewFromString(s)
	if err != nil {
		return decimalPDF(s)
	}
	casas := max(0, min(*p.Quantidades, 10))
	return br.Quantidade(n.Round(casas).String())
}

func avisoPDF(d Danfe) (faixa, marca string) {
	faixa, marca = d.Aviso, "SEM VALOR FISCAL"
	switch {
	case d.Status == "cancelada":
		marca = "NOTA CANCELADA"
	case d.Status == "denegada":
		marca = "USO DENEGADO"
	case strings.HasPrefix(d.Aviso, "EMITIDA EM CONTINGÊNCIA"):
		marca = "CONTINGÊNCIA"
	case d.Simulado:
		marca = "SIMULAÇÃO"
	case d.Ambiente == 2:
		marca = "HOMOLOGAÇÃO"
	}
	if faixa != "" && !strings.Contains(faixa, marca) && (d.Status == "cancelada" || d.Status == "denegada") {
		faixa = marca + " · " + faixa
	}
	return faixa, marca
}

type campoDanfe struct {
	l, v string
	w    float64
}

// campos desenha uma linha de caixas com altura comum, medida pela maior delas.
func (p *paginaDanfe) campos(y float64, campos ...campoDanfe) float64 {
	p.SetFont(p.fonte, "", 8)
	h := 9.0
	for _, c := range campos {
		h = max(h, 4+3.6*float64(len(p.linhas(c.v, c.w))))
	}
	x := float64(margemDanfe)
	for _, c := range campos {
		p.Rect(x, y, c.w, h, "D")
		p.bloco(x, y+0.2, c.w, 3.4, 6.5, "B", "L", c.l)
		p.bloco(x, y+4, c.w, 3.6, 8, "", "L", c.v)
		x += c.w
	}
	return y + h
}

func (p *paginaDanfe) secao(y float64, titulo string) float64 {
	return p.bloco(margemDanfe, y+1, 200, 4, 8, "B", "L", titulo)
}

func (p *paginaDanfe) cabecalhoA4(d Danfe, logo *fpdf.ImageInfoType, primeira bool) float64 {
	p.AddPage()
	y := float64(margemDanfe)
	faixa, marca := avisoPDF(d)
	if faixa != "" {
		p.SetTextColor(217, 217, 217)
		p.SetFont("Helvetica", "B", 41)
		w := p.GetStringWidth(p.cod(marca))
		p.TransformBegin()
		p.TransformRotate(34, 105, 149)
		p.Text(105-w/2, 149, p.cod(marca))
		p.TransformEnd()
		p.SetTextColor(0, 0, 0)
		y = p.bloco(5, y, 200, 4, 8.5, "B", "C", faixa) + 1
	}
	ref := fmt.Sprintf("Nº %09d · Série %d", d.Numero, d.Serie)
	if primeira {
		dest := ""
		if d.Destinatario != nil {
			dest = " · Destinatário: " + d.Destinatario.Nome
		}
		canhoto := fmt.Sprintf("Recebemos de %s os produtos e/ou serviços constantes da nota fiscal eletrônica indicada ao lado. Emissão: %s · Valor total: %s%s",
			d.Emitente.Nome, dataPDF(d.Emissao), "R$ "+br.Moeda(d.Totais.Total), dest)
		y = p.campos(y, campoDanfe{"", canhoto, 158}, campoDanfe{"NF-e", ref, 42})
		y = p.campos(y, campoDanfe{"Data de recebimento", "", 42}, campoDanfe{"Identificação e assinatura do recebedor", "", 158}) + 3
	}

	xEmit, wEmit := 5.0, 65.0
	if logo != nil {
		p.ImageOptions("loja", 7, y+2, 0, min(13, 17*logo.Height()/logo.Width()), false, fpdf.ImageOptions{}, 0, "")
		xEmit, wEmit = 25, 45
	}
	e := d.Emitente
	ye := p.bloco(xEmit, y+1, wEmit, 4, 9, "B", "L", e.Fantasia)
	ye = p.bloco(xEmit, ye, wEmit, 3.6, 8, "", "L", e.Nome)
	ye = p.bloco(xEmit, ye, wEmit, 3.2, 7, "", "L", enderecoPDF(e))
	ye = p.bloco(xEmit, ye, wEmit, 3.2, 7, "", "L", "CNPJ "+e.Documento+" · IE "+e.IE+" · "+e.Telefone)

	p.bloco(70, y+1, 45, 5, 14, "B", "C", "DANFE")
	p.bloco(70, y+7, 45, 3, 7, "", "C", "Documento Auxiliar da Nota Fiscal Eletrônica")
	p.bloco(70, y+14, 45, 3.5, 8, "", "C", fmt.Sprintf("0 - Entrada / 1 - Saída: %d", d.TipoOperacao))
	p.bloco(70, y+19, 45, 4, 9, "B", "C", ref)
	p.bloco(70, y+24, 45, 4, 8, "", "C", fmt.Sprintf("Folha %d/{nb}", p.PageNo()))

	p.bloco(115, y+0.5, 90, 4, 7, "B", "C", "CHAVE DE ACESSO")
	p.barras(d.Chave, 116, y+5, 88)
	p.bloco(115, y+18.5, 90, 4, 8, "B", "C", d.ChaveFormatada)
	p.bloco(115, y+23, 90, 3.2, 7, "", "C", "Consulta de autenticidade no portal nacional da NF-e www.nfe.fazenda.gov.br/portal ou no site da Sefaz autorizadora")
	h := max(32, ye-y+1)
	p.Rect(5, y, 65, h, "D")
	p.Rect(70, y, 45, h, "D")
	p.Rect(115, y, 90, h, "D")
	return y + h
}

func (p *paginaDanfe) identificacao(d Danfe, y float64) float64 {
	prot := strings.TrimSpace(d.Protocolo + "  " + dataOpcionalPDF(d.AutorizadaEm))
	y = p.campos(y, campoDanfe{"Natureza da operação", d.Natureza, 110}, campoDanfe{"Protocolo de autorização de uso", prot, 90})
	y = p.campos(y, campoDanfe{"Inscrição estadual", d.Emitente.IE, 50}, campoDanfe{"CNPJ", d.Emitente.Documento, 50}, campoDanfe{"Emissão", dataPDF(d.Emissao), 50}, campoDanfe{"Saída", dataOpcionalPDF(d.DataSaida), 50})
	if d.RTC != nil {
		y = p.campos(y, campoDanfe{"Código do Regime Tributário", d.RTC.CRT, 100}, campoDanfe{"Tipo de Regime de Apuração do IBS e da CBS", "", 100})
	}
	y = p.secao(y, "Destinatário / Remetente")
	dest := d.Destinatario
	if dest == nil {
		dest = &DanfeParte{Nome: "Consumidor não identificado"}
	}
	y = p.campos(y, campoDanfe{"Nome / Razão social", dest.Nome, 110}, campoDanfe{"CNPJ / CPF", dest.Documento, 45}, campoDanfe{"Inscrição estadual", dest.IE, 45})
	return p.campos(y, campoDanfe{"Endereço", enderecoPDF(*dest), 160}, campoDanfe{"Telefone", dest.Telefone, 40})
}

func (p *paginaDanfe) impostos(d Danfe, y float64) float64 {
	t := d.Totais
	if d.RTC == nil {
		y = p.secao(y, "Cálculo do imposto")
		y = p.campos(y, campoDanfe{"Base de cálculo do ICMS", valorPDF(t.BaseICMS), 40}, campoDanfe{"Valor do ICMS", valorPDF(t.ICMS), 40}, campoDanfe{"Base de cálculo do ICMS ST", valorPDF(t.BaseST), 40}, campoDanfe{"Valor do ICMS ST", valorPDF(t.ST), 40}, campoDanfe{"Valor dos produtos", valorPDF(t.Produtos), 40})
		y = p.campos(y, campoDanfe{"Valor do frete", valorPDF(t.Frete), 32}, campoDanfe{"Valor do seguro", valorPDF(t.Seguro), 32}, campoDanfe{"Desconto", valorPDF(t.Desconto), 32}, campoDanfe{"Outras despesas", valorPDF(t.Outras), 34}, campoDanfe{"Valor do IPI", valorPDF(t.IPI), 30}, campoDanfe{"Valor total da nota", valorPDF(t.Total), 40})
		if ibs := t.IBSCBS; ibs != nil {
			y = p.campos(y, campoDanfe{"IBS (UF + município)", valorPDF(ibs.IBS), 100}, campoDanfe{"CBS", valorPDF(ibs.CBS), 100})
		}
	} else {
		y = p.secao(y, "Total dos produtos e total da nota")
		y = p.campos(y, campoDanfe{"Valor dos produtos", valorPDF(t.Produtos), 40}, campoDanfe{"Valor do frete", valorPDF(t.Frete), 40}, campoDanfe{"Valor do seguro", valorPDF(t.Seguro), 40}, campoDanfe{"Desconto", valorPDF(t.Desconto), 40}, campoDanfe{"Outras despesas", valorPDF(t.Outras), 40})
		y = p.campos(y, campoDanfe{"Valor total da nota", valorPDF(t.Total), 200})
		y = p.secao(y, "Total do ICMS/IPI")
		y = p.campos(y, campoDanfe{"Base de cálculo do ICMS", valorPDF(t.BaseICMS), 40}, campoDanfe{"Valor do ICMS", valorPDF(t.ICMS), 40}, campoDanfe{"Base de cálculo do ICMS ST", valorPDF(t.BaseST), 40}, campoDanfe{"Valor do ICMS ST", valorPDF(t.ST), 40}, campoDanfe{"Valor do IPI", valorPDF(t.IPI), 40})
		for _, linha := range d.RTC.ICMSAdicional {
			y = p.camposRTC(y, linha, true)
		}
		y = p.secao(y, "Total do IBS/CBS/IS")
		campos := d.RTC.campos()
		for i := 0; i < len(campos); i += 4 {
			y = p.camposRTC(y, campos[i:i+4], true)
		}
		if len(d.RTC.ISSQN) > 0 {
			y = p.secao(y, "Cálculo do ISSQN")
			y = p.camposRTC(y, d.RTC.ISSQN, false)
		}
	}

	tr := d.Transporte
	y = p.secao(y, "Transportador / Volumes transportados")
	y = p.campos(y, campoDanfe{"Nome / Razão social", tr.Nome, 80}, campoDanfe{"Frete por conta", tr.Modalidade, 55}, campoDanfe{"CNPJ / CPF", tr.Documento, 35}, campoDanfe{"Inscrição estadual", tr.IE, 30})
	y = p.campos(y, campoDanfe{"Endereço", tr.Endereco, 100}, campoDanfe{"Município", tr.Municipio, 80}, campoDanfe{"UF", tr.UF, 20})
	if tr.Veiculo != "" || tr.Reboques != "" {
		y = p.campos(y, campoDanfe{"Veículo (placa / UF · RNTC)", tr.Veiculo, 80}, campoDanfe{"Reboques", tr.Reboques, 120})
	}
	if tr.Marca == "" && tr.Numeracao == "" {
		return p.campos(y, campoDanfe{"Quantidade", tr.Quantidade, 40}, campoDanfe{"Espécie", tr.Especie, 60}, campoDanfe{"Peso bruto", pesoImpresso(tr.PesoBruto), 50}, campoDanfe{"Peso líquido", pesoImpresso(tr.PesoLiquido), 50})
	}
	return p.campos(y, campoDanfe{"Quantidade", tr.Quantidade, 28}, campoDanfe{"Espécie", tr.Especie, 40}, campoDanfe{"Marca", tr.Marca, 46}, campoDanfe{"Numeração", tr.Numeracao, 34},
		campoDanfe{"Peso bruto", pesoImpresso(tr.PesoBruto), 26}, campoDanfe{"Peso líquido", pesoImpresso(tr.PesoLiquido), 26})
}

var colunasDanfe = []float64{13, 41, 13, 9, 9, 8, 13, 16, 14, 16, 13, 13, 10, 12}

func (p *paginaDanfe) linhaItem(y float64, valores []string, colunas []float64, titulo bool) float64 {
	estilo, tamanho := "", 7.0
	if titulo {
		estilo, tamanho = "B", 6.4
	}
	p.SetFont(p.fonte, estilo, tamanho)
	linhas := make([][][]byte, len(valores))
	h := 5.0
	for i, v := range valores {
		linhas[i] = p.linhas(v, colunas[i])
		h = max(h, 1.8+3.1*float64(len(linhas[i])))
	}
	if y+h > limiteDanfe {
		return y
	}
	x := float64(margemDanfe)
	for i, ll := range linhas {
		w := colunas[i]
		p.Rect(x, y, w, h, "D")
		align := "L"
		if i >= 6 || len(colunas) == 8 && i >= 2 {
			align = "R"
		}
		for j, linha := range ll {
			p.SetXY(x, y+0.9+float64(j)*3.1)
			p.CellFormat(w, 3.1, string(linha), "", 0, align, false, 0, "")
		}
		x += w
	}
	return y + h
}

func (p *paginaDanfe) a4(d Danfe) {
	p.SetLineWidth(0.18)
	logo := p.logo(d.Logo)
	nova := func() float64 { return p.cabecalhoA4(d, logo, false) }
	y := p.identificacao(d, p.cabecalhoA4(d, logo, true))
	if len(d.Pagamentos) > 0 {
		y = p.secao(y, "Fatura / Pagamento")
		for i := 0; i < len(d.Pagamentos); i += 3 {
			if y > 175 {
				y = p.secao(nova(), "Fatura / Pagamento (continuação)")
			}
			var campos []campoDanfe
			for _, pag := range d.Pagamentos[i:min(i+3, len(d.Pagamentos))] {
				campos = append(campos, campoDanfe{pag.Forma, "R$ " + br.Moeda(pag.Valor), 200.0 / 3})
			}
			y = p.campos(y, campos...)
		}
	}
	if y > 212 || d.RTC != nil && y > 154-13*float64(len(d.RTC.ICMSAdicional)) {
		y = nova()
	}
	y = p.impostos(d, y)
	colunas := colunasDanfe
	titulos := []string{"Código", "Descrição", "NCM", "CST", "CFOP", "Un.", "Qtd.", "Valor unit.", "Desconto", "Valor total", "BC ICMS", "ICMS", "% ICMS", "IPI / %"}
	if d.RTC != nil {
		colunas = []float64{39, 15, 15, 17, 16, 25, 35, 38}
		titulos = []string{"Descrição do produto / serviço", "CST / CFOP", "Qtd. / Un.", "Valor unit.", "Valor total", "Bases de cálculo", "Alíquotas", "Valor dos tributos"}
	}
	cabProdutos := func(y float64) float64 {
		return p.linhaItem(p.secao(y, "Dados dos produtos / serviços"), titulos, colunas, true)
	}
	if y > 269 || d.RTC != nil && y > 260 {
		y = nova()
	}
	y = cabProdutos(y)
	for _, it := range d.Itens {
		valores := []string{it.Codigo, it.Descricao, it.NCM, it.CST, it.CFOP, it.Unidade, qtdPDF(it.Quantidade, d.Precisao),
			valorUnitPDF(it.ValorUnit, d.Precisao), valorPDF(it.Desconto), valorPDF(it.ValorTotal), valorPDF(it.BaseICMS), valorPDF(it.ValorICMS), valorPDF(it.AliquotaICMS), valorPDF(it.ValorIPI) + " / " + valorPDF(it.AliquotaIPI)}
		if d.RTC != nil {
			valores = valoresItemRTC(it, d.Precisao)
		}
		prox := p.linhaItem(y, valores, colunas, false)
		if prox == y {
			y = cabProdutos(nova())
			prox = p.linhaItem(y, valores, colunas, false)
			if prox == y {
				p.SetError(fmt.Errorf("item %d excede a altura da página", it.Ordem))
				return
			}
		}
		y = prox
	}
	adicionais := func(titulo, texto string) {
		if texto == "" {
			return
		}
		p.SetFont(p.fonte, "", 8)
		ll := p.linhas(texto, 200)
		if y+9 > limiteDanfe {
			y = nova()
		}
		y = p.secao(y, titulo)
		for _, linha := range ll {
			if y+4 > limiteDanfe {
				y = p.secao(nova(), titulo+" (continuação)")
			}
			p.SetFont(p.fonte, "", 8)
			p.SetXY(5, y)
			p.CellFormat(200, 4, string(linha), "", 0, "L", false, 0, "")
			y += 4
		}
	}
	adicionais("Informações complementares", d.InfoComplementar)
	adicionais("Reservado ao fisco", d.InfoFisco)
	adicionais("NF-e referenciadas", strings.Join(d.Referenciadas, "\n"))
	for _, carta := range d.Cartas {
		adicionais(fmt.Sprintf("Carta de correção nº %d · %s", carta.Sequencia, dataPDF(carta.CriadoEm)), carta.Texto)
	}
	// O total de folhas fecha aqui: a garantia não é do DANFE e não pode mudar o «Folha n/N» dele (GAR-01).
	p.RegisterAlias("{nb}", strconv.Itoa(p.PageCount()))
	p.garantiaA4(d, y)
}

// garantiaA4 escreve a garantia no espaço que sobrou da última folha, se couber inteira; senão, numa página própria, sem o
// cabeçalho nem o número de folha do DANFE.
func (p *paginaDanfe) garantiaA4(d Danfe, y float64) {
	if len(d.Garantia) == 0 {
		return
	}
	p.SetFont(p.fonte, "", 8)
	var linhas [][]byte
	for _, l := range linhasGarantia(d.Garantia) {
		linhas = append(linhas, p.linhas(l, 200)...)
	}
	if y+8+4*float64(len(linhas)) <= limiteDanfe { // 8 mm: o traço e o título
		p.tracejada(5, y+2, 205)
		y = p.secao(y+3, TituloGarantiaDanfe)
	} else {
		p.AddPage()
		y = p.bloco(margemDanfe, margemDanfe, 200, 5, 10, "B", "L", TituloGarantiaDanfe)
		y = p.bloco(margemDanfe, y, 200, 4, 8, "", "L", fmt.Sprintf("NF-e nº %09d · Série %d · %s", d.Numero, d.Serie, d.Emitente.Nome)) + 2
	}
	for _, linha := range linhas {
		if y+4 > limiteDanfe {
			p.AddPage()
			y = margemDanfe
		}
		p.SetFont(p.fonte, "", 8)
		p.SetXY(margemDanfe, y)
		p.CellFormat(200, 4, string(linha), "", 0, "L", false, 0, "")
		y += 4
	}
}

// tracejada separa do documento o que não faz parte dele.
func (p *paginaDanfe) tracejada(x1, y, x2 float64) {
	p.SetDashPattern([]float64{1, 1}, 0)
	p.Line(x1, y, x2, y)
	p.SetDashPattern([]float64{}, 0)
}

func linhasGarantia(g []DanfeGarantia) []string {
	out := make([]string, len(g))
	for i, x := range g {
		out[i] = x.Descricao + ": válida até " + br.DataBR(x.Ate)
	}
	return out
}

func (p *paginaDanfe) cupom(d Danfe, matriz qr.Matriz) float64 {
	y := 3.0
	linha := func(texto, estilo, alin string) {
		y = p.bloco(3, y, 74, 3.6, 8, estilo, alin, texto)
	}
	centro := func(s string) { linha(s, "", "C") }
	separar := func() {
		y += 1
		p.Line(4, y, 76, y)
		y += 1
	}
	par := func(l, v, estilo string) {
		y = max(p.bloco(3, y, 46, 3.6, 8, estilo, "L", l), p.bloco(49, y, 28, 3.6, 8, estilo, "R", v))
	}
	e := d.Emitente
	nome := e.Fantasia
	if nome == "" {
		nome = e.Nome
	}
	linha(nome, "B", "C")
	centro("CNPJ " + e.Documento)
	centro(enderecoPDF(e))
	separar()
	linha("DANFE NFC-e", "B", "C")
	centro("Documento Auxiliar da Nota Fiscal de Consumidor Eletrônica")
	if d.Via != "" {
		linha(d.Via, "B", "C")
	}
	if faixa, _ := avisoPDF(d); faixa != "" {
		linha(faixa, "B", "C")
	}
	separar()
	for _, it := range d.Itens {
		linha(fmt.Sprintf("%d %s %s", it.Ordem, it.Codigo, it.Descricao), "", "L")
		par(qtdPDF(it.Quantidade, d.Precisao)+" "+it.Unidade+" × "+valorUnitPDF(it.ValorUnit, d.Precisao), valorPDF(it.ValorTotal), "")
	}
	separar()
	par("Qtd. total de itens", fmt.Sprint(len(d.Itens)), "")
	if valorPDF(d.Totais.Desconto) != "0,00" {
		par("Desconto", valorPDF(d.Totais.Desconto), "")
	}
	par("TOTAL R$", valorPDF(d.Totais.Total), "B")
	troco := decimal.Zero
	for _, pag := range d.Pagamentos {
		par(pag.Forma, valorPDF(pag.Valor), "")
		n, _ := decimal.NewFromString(pag.Troco)
		troco = troco.Add(n)
	}
	if troco.IsPositive() {
		par("Troco", valorPDF(troco.String()), "")
	}
	if valorPDF(d.Totais.Tributos) != "0,00" {
		linha("Tributos totais incidentes (Lei 12.741/12): R$ "+valorPDF(d.Totais.Tributos), "", "L")
	}
	if ibs := d.Totais.IBSCBS; ibs != nil && d.RTC == nil {
		linha("IBS: R$ "+valorPDF(ibs.IBS)+" · CBS: R$ "+valorPDF(ibs.CBS)+" (base R$ "+valorPDF(ibs.Base)+")", "", "L")
	}
	if rtc := d.RTC; rtc != nil {
		for _, c := range rtc.camposCupom() {
			if c.Valor != "" {
				par(c.Rotulo, valorPDF(c.Valor), "")
			}
		}
	}

	separar()
	centro(fmt.Sprintf("NFC-e nº %d · Série %d", d.Numero, d.Serie))
	centro(dataPDF(d.Emissao))
	if d.URLConsulta != "" {
		centro("Consulte pela chave de acesso em " + d.URLConsulta)
	}
	if d.ChaveFormatada != "" {
		p.SetFont("Courier", "B", 8)
		tamanho := min(8, 8*72/p.GetStringWidth(p.cod(d.ChaveFormatada)))
		y = p.bloco(3, y, 74, 4, tamanho, "B", "C", d.ChaveFormatada)
	}
	consumidor := "não identificado"
	if d.Destinatario != nil {
		consumidor = d.Destinatario.Nome + " " + d.Destinatario.Documento
	}
	centro("Consumidor: " + consumidor)
	if d.Protocolo != "" {
		centro("Protocolo de autorização: " + d.Protocolo)
		centro(dataOpcionalPDF(d.AutorizadaEm))
	}
	if len(matriz) > 0 {
		const lado = 38.0
		(&pdfkit.Pagina{Fpdf: p.Fpdf, Cod: p.cod}).QR(matriz, (80-lado)/2, y, lado)
		y += lado
	}
	if len(d.Garantia) > 0 {
		y += 2
		p.tracejada(2, y, 78)
		y += 1
		linha(TituloGarantiaDanfe, "B", "C")
		for _, l := range linhasGarantia(d.Garantia) {
			linha(l, "", "L")
		}
	}
	return y + 3
}

func renderizarDanfePDF(d Danfe) ([]byte, error) {
	var p *paginaDanfe
	if d.Modelo == NFCe {
		var matriz qr.Matriz
		if d.QRCode != "" {
			var err error
			matriz, err = qr.Gerar(d.QRCode)
			if err != nil {
				return nil, fmt.Errorf("QR da NFC-e: %w", err)
			}
		}
		vias := vias(d)
		p = novoPDF("Courier")
		p.AddPage()
		vias[0].Via = rotuloVia(d, 1)
		h := p.cupom(vias[0], matriz)
		if len(vias) > 1 {
			h += 4 // a linha da via
		}
		p = novoPDF("Courier")
		for i := range vias {
			vias[i].Via = rotuloVia(d, i+1)
			p.AddPageFormat("P", fpdf.SizeType{Wd: 80, Ht: math.Ceil(h)})
			p.cupom(vias[i], matriz)
		}
	} else {
		p = novoPDF("Helvetica")
		p.a4(d)
	}
	var b bytes.Buffer
	if err := p.Output(&b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// camposRTC mede também os rótulos longos dos quadros tributários.
func (p *paginaDanfe) camposRTC(y float64, campos []DanfeCampoRTC, decimal bool) float64 {
	w := 200.0 / float64(len(campos))
	p.SetFont(p.fonte, "B", 6.5)
	rotulo := 3.4
	for _, c := range campos {
		rotulo = max(rotulo, 3.4*float64(len(p.linhas(c.Rotulo, w))))
	}
	p.SetFont(p.fonte, "", 8)
	valor := 3.6
	for _, c := range campos {
		valor = max(valor, 3.6*float64(len(p.linhas(c.Valor, w))))
	}
	h := rotulo + valor + 2
	x := float64(margemDanfe)
	for _, c := range campos {
		v := c.Valor
		if decimal {
			v = decimalPDF(v)
		}
		p.Rect(x, y, w, h, "D")
		p.bloco(x, y+0.2, w, 3.4, 6.5, "B", "L", c.Rotulo)
		p.bloco(x, y+rotulo+0.7, w, 3.6, 8, "", "L", v)
		x += w
	}
	return y + h
}

// Os campos compartilham as três colunas tributárias do modelo retrato da NT.
func valoresItemRTC(it DanfeItem, prec num.Precisao) []string {
	desc := it.Descricao + "\n" + it.Codigo + " · NCM " + it.NCM
	bases := []DanfeCampoRTC{{"ICMS", it.BaseICMS}}
	aliquotas := []DanfeCampoRTC{{"ICMS", it.AliquotaICMS}, {"IPI", it.AliquotaIPI}}
	valores := []DanfeCampoRTC{{"ICMS", it.ValorICMS}, {"IPI", it.ValorIPI}}
	if r := it.RTC; r != nil {
		if r.Classificacao != "" {
			desc += "\ncClassTrib " + r.Classificacao
		}
		bases = append(bases, DanfeCampoRTC{"IBS/CBS", r.Base}, DanfeCampoRTC{"IS", r.BaseIS}, DanfeCampoRTC{"IPI", r.BaseIPI})
		aliquotas = append(aliquotas, DanfeCampoRTC{"IBS UF", r.AliqIBSUF}, DanfeCampoRTC{"IBS MUN", r.AliqIBSMun}, DanfeCampoRTC{"CBS", r.AliqCBS}, DanfeCampoRTC{"IS", r.AliqIS},
			DanfeCampoRTC{"IBS SN", r.AliqIBSSN}, DanfeCampoRTC{"CBS SN", r.AliqCBSSN})
		valores = append(valores, DanfeCampoRTC{"IBS UF", r.IBSUF}, DanfeCampoRTC{"IBS MUN", r.IBSMun}, DanfeCampoRTC{"CBS", r.CBS}, DanfeCampoRTC{"IS", r.IS},
			DanfeCampoRTC{"IBS SN", r.IBSSN}, DanfeCampoRTC{"CBS SN", r.CBSSN})
	}
	linhas := func(campos []DanfeCampoRTC, sufixo string) string {
		var out []string
		for _, c := range campos {
			if c.Valor != "" {
				out = append(out, c.Rotulo+" "+decimalPDF(c.Valor)+sufixo)
			}
		}
		return strings.Join(out, "\n")
	}
	return []string{desc, it.CST + "\n" + it.CFOP, qtdPDF(it.Quantidade, prec) + "\n" + it.Unidade,
		valorUnitPDF(it.ValorUnit, prec), valorPDF(it.ValorTotal), linhas(bases, ""), linhas(aliquotas, "%"), linhas(valores, "")}
}

// vias repete o DANFE NFC-e conforme Danfe.Vias. Em contingência offline na Bahia são duas, sempre completas: o RICMS-BA,
// art. 107-G, I, não admite a forma resumida.
func vias(d Danfe) []Danfe {
	n := max(1, d.Vias)
	out := make([]Danfe, n)
	for i := range out {
		out[i] = d
	}
	return out
}

func rotuloVia(d Danfe, i int) string {
	if d.Vias < 2 {
		return ""
	}
	if i == 1 {
		return "1ª VIA - CONSUMIDOR"
	}
	return "2ª VIA - ESTABELECIMENTO"
}

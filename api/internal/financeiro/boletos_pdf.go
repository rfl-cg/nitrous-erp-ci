package financeiro

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"nitrous/api/internal/financeiro/cnab"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/pdfkit"
)

// itfPadroes são os 10 dígitos do código «intercalado 2 de 5» (n = estreito, l = largo), o padrão do boleto.
var itfPadroes = [10]string{"nnlln", "lnnnl", "nlnnl", "llnnn", "nnlnl", "lnlnn", "nllnn", "nnnll", "lnnln", "nlnln"}

// larguraBarras devolve as larguras (em módulos) de cada elemento do código ITF, alternando barra e espaço, começando por barra.
func larguraBarras(codigo string) []int {
	larg := func(c byte) int {
		if c == 'l' {
			return 3
		}
		return 1
	}
	out := []int{1, 1, 1, 1} // início: barra, espaço, barra, espaço estreitos
	for i := 0; i+1 < len(codigo); i += 2 {
		a, b := itfPadroes[codigo[i]-'0'], itfPadroes[codigo[i+1]-'0']
		for k := 0; k < 5; k++ {
			out = append(out, larg(a[k]), larg(b[k]))
		}
	}
	return append(out, 3, 1, 1) // fim: barra larga, espaço e barra estreitos
}

func soDigitos(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// codigoBarrasValido confere os 44 dígitos e o dígito geral (posição 5, módulo 11 sobre os outros 43).
func codigoBarrasValido(c string) bool {
	return len(c) == 44 && soDigitos(c) && int(c[4]-'0') == cnab.Mod11Barras(c[:4]+c[5:])
}

// PDFBoleto desenha o boleto em PDF (A4) para o cliente: recibo do pagador e ficha de compensação com todos os campos do
// padrão, linha digitável, código de barras ITF (com margens de silêncio) e, quando houver, o Pix copia e cola. O aviso de «layout
// do banco ainda não conferido» NÃO vai neste PDF (é só da prévia interna do sistema). Recusa boleto sem código de barras
// de 44 dígitos com dígito geral correto.
func PDFBoleto(d BoletoDetalhe) ([]byte, error) {
	if !codigoBarrasValido(d.CodigoBarras) {
		return nil, errors.New("o código de barras do boleto não tem 44 dígitos válidos")
	}
	p := pdfkit.NovaA4(10, false)
	cod := p.Cod
	p.AddPage()
	p.SetDrawColor(0, 0, 0)
	p.SetLineWidth(0.2)
	texto := func(x, y, w, h, tam float64, estilo, alin, t string) {
		p.SetFont("Helvetica", estilo, tam)
		p.SetXY(x, y)
		p.CellFormat(w, h, cod(t), "", 0, alin, false, 0, "")
	}
	// caixa desenha um campo com rótulo pequeno e valor; o valor quebra de linha quando não cabe
	caixa := func(x, y, w, h float64, rotulo, valor string) {
		p.Rect(x, y, w, h, "D")
		texto(x, y, w, 3.6, 6, "", "L", rotulo)
		p.SetFont("Helvetica", "B", 8.5)
		p.SetXY(x, y+3.6)
		p.MultiCell(w, 3.8, cod(valor), "", "L", false)
	}
	moeda := "R$ " + br.Moeda(d.Valor)
	banco := d.Banco + "-" + d.BancoDV
	pagador := d.Pagador.Nome
	if d.Pagador.Documento != "" {
		pagador += "  -  CPF/CNPJ " + d.Pagador.Documento
	}
	endereco := strings.Join(naoVazios(d.Pagador.Endereco, d.Pagador.Cidade, d.Pagador.UF, d.Pagador.CEP), " - ")
	aceite := "N"
	if d.Aceite {
		aceite = "A"
	}

	// ---- recibo do pagador ----
	texto(10, 10, 100, 6, 11, "B", "L", d.BancoNome+"   "+banco)
	texto(110, 10, 90, 6, 9, "B", "R", "Recibo do pagador")
	caixa(10, 17, 120, 10, "Beneficiário", d.Cedente.Nome)
	caixa(130, 17, 70, 10, "CNPJ/CPF do beneficiário", d.Cedente.Documento)
	caixa(10, 27, 70, 10, "Agência / Código do beneficiário", d.Cedente.AgenciaConta)
	caixa(80, 27, 50, 10, "Nosso número", d.NossoNumero)
	caixa(130, 27, 35, 10, "Vencimento", br.DataBR(d.Vencimento))
	caixa(165, 27, 35, 10, "Valor do documento", moeda)
	caixa(10, 37, 190, 10, "Pagador", pagador)
	p.SetDashPattern([]float64{1.5, 1.5}, 0)
	p.Line(10, 52, 200, 52)
	p.SetDashPattern([]float64{}, 0)

	// ---- ficha de compensação ----
	texto(10, 55, 30, 8, 12, "B", "L", d.BancoNome)
	texto(62, 55, 20, 8, 14, "B", "C", banco)
	p.Rect(60, 55, 24, 8, "D")
	texto(86, 55, 114, 8, 11, "B", "R", d.LinhaDigitavel)
	caixa(10, 64, 140, 10, "Local de pagamento", d.LocalPagamento)
	caixa(150, 64, 50, 10, "Vencimento", br.DataBR(d.Vencimento))
	caixa(10, 74, 140, 10, "Beneficiário  -  CNPJ/CPF "+d.Cedente.Documento, d.Cedente.Nome)
	caixa(150, 74, 50, 10, "Agência / Código do beneficiário", d.Cedente.AgenciaConta)
	caixa(10, 84, 32, 10, "Data do documento", br.DataBR(d.Emissao))
	caixa(42, 84, 38, 10, "Nº do documento", d.NumeroDocumento)
	caixa(80, 84, 25, 10, "Espécie doc.", d.Especie)
	caixa(105, 84, 18, 10, "Aceite", aceite)
	caixa(123, 84, 27, 10, "Data processamento", br.DataBR(d.Emissao))
	caixa(150, 84, 50, 10, "Nosso número", d.NossoNumero)
	caixa(10, 94, 32, 10, "Uso do banco", "")
	caixa(42, 94, 25, 10, "Carteira", d.Carteira)
	caixa(67, 94, 25, 10, "Espécie", "R$")
	caixa(92, 94, 58, 10, "Quantidade / Valor", "")
	caixa(150, 94, 50, 10, "(=) Valor do documento", moeda)
	// instruções: texto quebrado dentro da caixa
	p.Rect(10, 104, 140, 38, "D")
	texto(10, 104, 140, 3.6, 6, "", "L", "Instruções (texto de responsabilidade do beneficiário)")
	y := 108.0
	p.SetFont("Helvetica", "", 8)
	for _, in := range d.Instrucoes {
		p.SetXY(10, y)
		p.MultiCell(140, 3.8, cod(in), "", "L", false)
		y = p.GetY() + 0.8
		if y > 138 {
			break
		}
	}
	for k, r := range []string{"(-) Desconto / Abatimento", "(+) Juros / Multa", "(=) Valor cobrado"} {
		caixa(150, 104+float64(k)*12.67, 50, 12.67, r, "")
	}
	caixa(10, 142, 190, 14, "Pagador", pagador+"\n"+endereco)
	caixa(10, 156, 190, 8, "Sacador / Avalista", "")
	texto(130, 164, 70, 4, 7, "", "R", "Autenticação mecânica - Ficha de compensação")

	// código de barras com margem de silêncio de 10 mm de cada lado
	w := larguraBarras(d.CodigoBarras)
	total := 0
	for _, m := range w {
		total += m
	}
	mod := 103.0 / float64(total)
	x := 20.0
	p.SetFillColor(0, 0, 0)
	for i, m := range w {
		if i%2 == 0 {
			p.Rect(x, 170, float64(m)*mod, 13, "F")
		}
		x += float64(m) * mod
	}
	if d.PixCopiaECola != "" {
		texto(10, 190, 190, 4, 7, "", "L", "Pix copia e cola")
		p.SetFont("Courier", "", 7.5)
		p.SetXY(10, 194)
		p.MultiCell(190, 3.6, cod(d.PixCopiaECola), "", "L", false)
	}
	var buf bytes.Buffer
	if err := p.Output(&buf); err != nil {
		return nil, fmt.Errorf("pdf do boleto: %w", err)
	}
	return buf.Bytes(), nil
}

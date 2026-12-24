package vendas

import (
	"bytes"
	"fmt"
	"strings"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/pdfkit"
	"nitrous/api/internal/platform/texto"
)

// pdfPedido monta o PDF (A4) do orçamento ou do pedido que vai por WhatsApp (CH): cabeçalho, cliente, itens, totais, parcelas e
// observações para o cliente. Sem custo, lucro, margem nem observações internas: só o que o cliente pode ver. Gerado de forma reprodutível.
//
// `casasValor` são as casas de valor de Configurações › Gerais (UX-20): o unitário sai com elas (mínimo 2); total e subtotal ficam em 2.
func pdfPedido(p Pedido, empresa string, casasValor int32) ([]byte, error) {
	f := pdfkit.Nova("P", 12, true)
	cod := f.Cod
	f.SetAutoPageBreak(true, 14)
	f.SetCreationDate(pdfkit.DataFixa)
	f.AddPage()
	cel := func(estilo string, tam, w, alt float64, s, al string, borda string) {
		f.SetFont("Helvetica", estilo, tam)
		f.CellFormat(w, alt, cod(s), borda, 0, al, false, 0, "")
	}
	linha := func(estilo string, tam float64, s string) {
		f.SetFont("Helvetica", estilo, tam)
		f.MultiCell(0, tam*0.5, cod(s), "", "L", false)
	}
	titulo := "Pedido"
	if p.Etapa == Orcamento {
		titulo = "Orçamento"
	}
	linha("B", 16, fmt.Sprintf("%s nº %d", titulo, p.Numero()))
	linha("", 10, empresa+" · "+p.LojaNome)
	data := p.DataVenda
	if p.Etapa == Orcamento {
		data = p.DataOrcamento
	}
	linha("", 9, "Data: "+br.DataBR(data)+vazioSe(p.ValidadeAte, "  ·  Válido até "+br.DataBR(p.ValidadeAte)))
	f.Ln(3)
	nome := p.ClienteNome
	if p.ClienteFantasia != "" {
		nome = p.ClienteFantasia
	}
	linha("B", 10, "Cliente: "+nome)
	if p.AosCuidados != "" {
		linha("", 9, "A/C: "+p.AosCuidados)
	}
	if p.VendedorNome != "" {
		linha("", 9, "Vendedor: "+p.VendedorNome)
	}
	if p.PrazoEntrega != "" {
		linha("", 9, "Prazo de entrega: "+p.PrazoEntrega)
	}
	if p.Introducao != "" {
		f.Ln(1)
		linha("", 9, p.Introducao)
	}
	f.Ln(3)

	larg := []float64{20, 78, 16, 12, 30, 30}
	cab := []string{"Código", "Descrição", "Qtd", "Un", "Unitário", "Subtotal"}
	f.SetFillColor(238, 238, 240)
	f.SetFont("Helvetica", "B", 8)
	for i, c := range cab {
		al := "R"
		if i < 2 {
			al = "L"
		}
		f.CellFormat(larg[i], 6.5, cod(c), "B", 0, al, true, 0, "")
	}
	f.Ln(6.5)
	for _, it := range p.Itens {
		desc := it.Nome
		if it.Variacao != "" {
			desc += " (" + it.Variacao + ")"
		}
		linhaTabela := []string{it.Codigo, texto.Reticencias(desc, 52), br.Quantidade(it.Quantidade), it.Unidade, br.ReaisUnitario(num.DecOuZero(it.ValorUnit), casasValor), brl(it.Subtotal)}
		for i, c := range linhaTabela {
			al := "R"
			if i < 2 {
				al = "L"
			}
			cel("", 8, larg[i], 5.5, c, al, "")
		}
		f.Ln(5.5)
		if it.Detalhes != "" {
			f.SetFont("Helvetica", "I", 7)
			f.SetX(12 + larg[0])
			f.MultiCell(larg[1]+larg[2]+larg[3]+larg[4]+larg[5], 3.6, cod(it.Detalhes), "", "L", false)
		}
	}
	f.Ln(3)
	totais := [][2]string{}
	if num.DecOuZero(p.Desconto).Sign() > 0 {
		totais = append(totais, [2]string{"Desconto", "- " + brl(p.Desconto)})
	}
	if num.DecOuZero(p.Frete).Sign() > 0 {
		totais = append(totais, [2]string{"Frete", brl(p.Frete)})
	}
	totais = append(totais, [2]string{"Total", brl(p.Total)})
	for i, t := range totais {
		est := ""
		if i == len(totais)-1 {
			est = "B"
		}
		f.SetX(12 + larg[0] + larg[1] + larg[2] + larg[3] - 12)
		cel(est, 10, 42, 6, t[0], "R", "")
		cel(est, 10, 30, 6, t[1], "R", "")
		f.Ln(6)
	}
	if len(p.Parcelas) > 0 {
		f.Ln(3)
		linha("B", 10, "Pagamento")
		for _, pc := range p.Parcelas {
			forma := vazioSe(pc.FormaNome, "  ·  "+pc.FormaNome)
			linha("", 9, fmt.Sprintf("%dª parcela: %s em %s%s", pc.Numero, brl(pc.Valor), br.DataBR(pc.Vencimento), forma))
		}
	}
	if strings.TrimSpace(p.Observacoes) != "" {
		f.Ln(3)
		linha("B", 10, "Observações")
		linha("", 9, p.Observacoes)
	}
	var b bytes.Buffer
	if err := f.Output(&b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func vazioSe(cond, saida string) string {
	if cond == "" {
		return ""
	}
	return saida
}

// brl formata uma quantia (texto decimal) em reais: R$ 1.234,56.
func brl(v string) string { return br.ReaisSinalAntes(num.DecOuZero(v)) }

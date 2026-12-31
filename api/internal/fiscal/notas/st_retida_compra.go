package notas

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/num"
)

// X-57 (c): revenda de mercadoria comprada com ICMS-ST retido.
//
// O produto cuja última compra (XML da NF-e do fornecedor) trouxe ICMS-ST sai com CST 60 (regime normal) ou
// CSOSN 500 (Simples Nacional), com vBCSTRet, pST, vICMSSubstituto e vICMSSTRet tirados do XML da compra.
// Fontes: Ajuste SINIEF 07/05 e MOC da NF-e (grupos ICMS60 e ICMSSN500); tributar de novo com CST 00 cobra o ICMS
// duas vezes (a ST já embute a margem da revenda), e a rejeição 938 («Não informada vBCSTRet, pST, vICMSSubstituto e vICMSSTRet», NT 2018.005) barra o CST 60 ou CSOSN 500 sem os
// campos de retenção quando o destinatário não é consumidor final (modelo 55, indFinal 0).
//
// Escolha de cálculo: vale a ÚLTIMA compra do produto com ST no XML (por data de emissão); se ela tem mais de uma linha do
// produto (por lote ou por item do XML), os valores unitários são a média ponderada pela quantidade comprada.
// O valor da nota é o unitário × a quantidade vendida. Compra sem XML, ou sem ST, não gera retenção.

// stRetidaOrigens: CST e CSOSN do fornecedor cujos campos de ST viram a retenção da revenda.
var (
	cstSTRetidaCompra = []string{"10", "60", "70", "201", "202", "203", "500"}
	// Situações do grupo que a retenção automática troca: tributação própria integral. CST 10/70/30 (substituto)
	// e 40/41/50/51/90 ficam como o grupo definiu.
	sitTrocaveisCST   = []string{"00", "20"}
	sitTrocaveisCSOSN = []string{"101", "102", "103"}
)

// retencaoUnitaria são os valores de ST retida de uma linha de compra, já divididos pela quantidade comprada.
type retencaoUnitaria struct{ base, valor, substituto, aliquota, quantidade decimal.Decimal }

// retencaoDoGrupoXML lê os campos de ST de um grupo ICMS da NF-e do fornecedor (folhas). ok = a linha traz ST.
//   - CST 60 / CSOSN 500: vBCSTRet, pST, vICMSSubstituto e vICMSSTRet já são os da retenção.
//   - CST 10/70 e CSOSN 201/202/203: o fornecedor foi o substituto; vBCST, pICMSST e vICMSST viram a retenção, e o
//     ICMS próprio do fornecedor (vICMS) é o substituto. No CSOSN o XML não traz vICMS (o crédito do Simples, vCredICMSSN, não é
//     ICMS próprio destacado): o substituto sai 0,00.
func retencaoDoGrupoXML(ic map[string]string) (base, aliquota, valor, substituto decimal.Decimal, ok bool) {
	sit := ic["CST"]
	if sit == "" {
		sit = ic["CSOSN"]
	}
	if !slices.Contains(cstSTRetidaCompra, sit) {
		return
	}
	if sit == "60" || sit == "500" {
		if _, tem := ic["vBCSTRet"]; !tem {
			return
		}
		return num.DecOuZero(ic["vBCSTRet"]), num.DecOuZero(ic["pST"]), num.DecOuZero(ic["vICMSSTRet"]), num.DecOuZero(ic["vICMSSubstituto"]), true
	}
	if !num.DecOuZero(ic["vICMSST"]).IsPositive() {
		return
	}
	return num.DecOuZero(ic["vBCST"]), num.DecOuZero(ic["pICMSST"]), num.DecOuZero(ic["vICMSST"]), num.DecOuZero(ic["vICMS"]), true
}

// mediaRetencao devolve os valores unitários médios (ponderados pela quantidade) das linhas; nil se não há linha com quantidade.
func mediaRetencao(linhas []retencaoUnitaria) *retencaoUnitaria {
	var total, base, valor, subst, aliq decimal.Decimal
	for _, l := range linhas {
		if !l.quantidade.IsPositive() {
			continue
		}
		total = total.Add(l.quantidade)
		base = base.Add(l.base.Mul(l.quantidade))
		valor = valor.Add(l.valor.Mul(l.quantidade))
		subst = subst.Add(l.substituto.Mul(l.quantidade))
		aliq = aliq.Add(l.aliquota.Mul(l.quantidade))
	}
	if !total.IsPositive() {
		return nil
	}
	return &retencaoUnitaria{base: base.Div(total), valor: valor.Div(total), substituto: subst.Div(total), aliquota: aliq.Div(total), quantidade: total}
}

// paraRetencao escala o unitário pela quantidade vendida e devolve o grupo do item da NF-e.
func (u retencaoUnitaria) paraRetencao(quantidade decimal.Decimal) *RetencaoST {
	return &RetencaoST{Base: num.S2(u.base.Mul(quantidade)), Aliquota: s4(u.aliquota), Valor: num.S2(u.valor.Mul(quantidade)), Substituto: num.S2(u.substituto.Mul(quantidade))}
}

// retencaoDaUltimaCompra olha a ÚLTIMA compra do produto que veio com XML (por data de emissão), com ou sem ST. Se ela não trouxe
// ST, não há retenção (e nunca se busca uma compra mais antiga com ST: o estoque atual pode ser o da compra sem ST).
// Os valores do XML da linha são divididos pela qCom da própria linha e depois pelo fator de conversão da compra (unidades de
// estoque por unidade comprada, `compra_itens.fator`), de modo que o unitário vale por unidade de estoque mesmo se a nota veio em
// caixa ou se só parte da linha foi recebida. nil quando não há compra com XML ou ela não tem ST.
func retencaoDaUltimaCompra(ctx context.Context, tx pgx.Tx, itemID uuid.UUID) (*retencaoUnitaria, error) {
	rows, err := tx.Query(ctx, `SELECT c.id, ci.n_item_xml, sum(ci.quantidade)::text, max(ci.fator)::text, coalesce(c.xml_nfe_origem, n.xml, '')
		FROM compra_itens ci JOIN compras c ON c.id = ci.compra_id
		LEFT JOIN notas_compras n ON n.chave = c.nfe_chave AND n.loja_id = c.loja_id AND n.tipo = 'nfe' AND n.deleted_at IS NULL
		WHERE ci.item_id = $1 AND ci.tipo = 'produto' AND ci.n_item_xml IS NOT NULL AND c.deleted_at IS NULL AND c.tipo = 'produto'
		  AND coalesce(c.xml_nfe_origem, n.xml, '') <> ''
		GROUP BY c.id, c.data_emissao, c.created_at, ci.n_item_xml, c.xml_nfe_origem, n.xml
		ORDER BY c.data_emissao DESC, c.created_at DESC, c.id, ci.n_item_xml LIMIT 100`, itemID)
	if err != nil {
		return nil, err
	}
	type linha struct {
		compra          uuid.UUID
		nItem           int
		qtd, fator, xml string
	}
	linhas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (linha, error) {
		var l linha
		return l, r.Scan(&l.compra, &l.nItem, &l.qtd, &l.fator, &l.xml)
	})
	if err != nil || len(linhas) == 0 {
		return nil, err
	}
	var achadas []retencaoUnitaria
	lidas := map[string]nfeLida{}
	for _, l := range linhas {
		if l.compra != linhas[0].compra {
			break // só a última compra com XML
		}
		nfe, ok := lidas[l.xml]
		if !ok {
			if nfe, err = lerNFeXML([]byte(l.xml)); err != nil {
				return nil, nil // XML ilegível na última compra: sem retenção, nunca uma compra mais antiga
			}
			lidas[l.xml] = nfe
		}
		for i, dt := range nfe.nfe.InfNFe.Det {
			if nfe.nItens[i] != l.nItem {
				continue
			}
			base, aliq, valor, subst, tem := retencaoDoGrupoXML(folhas(dt.Imposto.ICMS.Inner))
			qCom, fator, qtd := num.DecOuZero(dt.Prod.QCom), num.DecOuZero(l.fator), num.DecOuZero(l.qtd)
			if !fator.IsPositive() {
				fator = decimal.NewFromInt(1)
			}
			if tem && qCom.IsPositive() && qtd.IsPositive() {
				porUnidade := qCom.Mul(fator)
				achadas = append(achadas, retencaoUnitaria{base: base.Div(porUnidade), valor: valor.Div(porUnidade), substituto: subst.Div(porUnidade), aliquota: aliq, quantidade: qtd})
			}
		}
	}
	return mediaRetencao(achadas), nil
}

// situacaoRevendaSTRetida diz a situação que a retenção automática impõe e se ela vale para a situação atual do grupo.
func situacaoRevendaSTRetida(crt int, situacao string) (string, bool) {
	if crt == 1 {
		return "500", slices.Contains(sitTrocaveisCSOSN, situacao)
	}
	return "60", slices.Contains(sitTrocaveisCST, situacao)
}

// avisoSTRetidaTributadaDeNovo alerta o item comprado com ST retida que sai tributado outra vez (grupo que força o CST 00).
const avisoSTRetidaConsumidorFinal = "Este produto foi comprado com ICMS-ST retido, e a venda interestadual a consumidor final não contribuinte é emitida com DIFAL, sem a alteração automática para CST 60: o ICMS pode ser tributado em duplicidade. Confira o tratamento da ST já recolhida (ressarcimento) nessa operação."

// cfopRevendaSubstituivel diz se o CFOP é de revenda tributada (5102 interna, 6102 interestadual): só nele a troca automática vale.
func cfopRevendaSubstituivel(cfop string) bool { return cfop == "5102" || cfop == "6102" }

const avisoSTRetidaTributadaDeNovo = "Este produto foi comprado com ICMS-ST retido: tributar a revenda com CST 00 cobra o ICMS em duplicidade. Use CST 60 (CSOSN 500 no Simples) com os valores da compra; sem eles, a SEFAZ rejeita o CST 60 quando o destinatário não é consumidor final (rejeição 938)."

// cfopSTSubstituido troca o CFOP de revenda tributada pelo do contribuinte substituído com ST retida anteriormente.
// Fonte: tabela de CFOP do Convênio s/nº, de 15/12/1970 (redação do Ajuste SINIEF 07/01, Anexo): 5.405 «venda de mercadoria
// adquirida ou recebida de terceiros em operação com mercadoria sujeita ao regime de substituição tributária, na condição de
// contribuinte substituído»; 6.404 «venda de mercadoria sujeita ao regime de substituição tributária, cujo imposto já tenha
// sido retido anteriormente». O 6108 (interestadual a não contribuinte) não tem par de ST e nem chega aqui: a venda
// interestadual a consumidor final não contribuinte fica fora da troca automática.
func cfopSTSubstituido(cfop string) string {
	switch cfop {
	case "5102":
		return "5405"
	case "6102":
		return "6404"
	}
	return cfop
}

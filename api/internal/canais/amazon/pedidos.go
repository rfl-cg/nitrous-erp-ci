package amazon

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/br"
)

const (
	porPaginaPedidos = 100 // máximo do searchOrders
	dadosLista       = "BUYER,PROCEEDS,PROMOTION,FULFILLMENT,PACKAGES,TAX"
	dadosPedido      = "BUYER,RECIPIENT,PROCEEDS,PROMOTION,FULFILLMENT,PACKAGES,TAX"
	caminhoPedidos   = "/orders/2026-01-01/orders"
)

type dinheiro struct {
	Valor decimal.Decimal `json:"amount"`
}

// pedidoItemAmazon é o item do pedido (ver pedidoAmazon).
type pedidoItemAmazon struct {
	Qtd     int `json:"quantityOrdered"`
	Produto struct {
		Titulo string `json:"title"`
		SKU    string `json:"sellerSku"`
		Preco  struct {
			Unitario dinheiro `json:"unitPrice"`
		} `json:"price"`
	} `json:"product"`
	Receita struct {
		Quebras []struct {
			Tipo     string   `json:"type"`
			Subtotal dinheiro `json:"subtotal"`
			Detalhes []struct {
				Subtipo string   `json:"subtype"`
				Valor   dinheiro `json:"value"`
			} `json:"detailedBreakdowns"`
		} `json:"breakdowns"`
	} `json:"proceeds"`
	Promocao struct {
		Itens []struct {
			ID string `json:"promotionId"`
		} `json:"breakdowns"`
	} `json:"promotion"`
	Cancelamento struct {
		Pedido struct {
			Motivo string `json:"cancelReason"`
		} `json:"cancellationRequest"`
		Execucao struct {
			Motivo string `json:"cancelReason"`
		} `json:"cancellationExecution"`
	} `json:"cancellation"`
}

// pedidoAmazon é o pedido da Orders API v2026-01-01 (nomes conferidos no modelo oficial). Do comprador guardamos só o que a nota
// pede (LGPD): nome, documento, contato e endereço de entrega.
type pedidoAmazon struct {
	ID        conector.IDFlex `json:"orderId"`
	Criado    string          `json:"createdTime"`
	Programas []string        `json:"programs"`
	Comprador struct {
		Nome  string `json:"buyerName"`
		Email string `json:"buyerEmail"`
	} `json:"buyer"`
	Destinatario struct {
		Endereco struct {
			Nome      string `json:"name"`
			Linha1    string `json:"addressLine1"`
			Linha2    string `json:"addressLine2"`
			Cidade    string `json:"city"`
			Distrito  string `json:"districtOrCounty"`
			UF        string `json:"stateOrRegion"`
			CEP       string `json:"postalCode"`
			Telefone  string `json:"phone"`
			Detalhado struct {
				Rua    string `json:"streetName"`
				Numero string `json:"streetNumber"`
				Compl  string `json:"complement"`
				Bairro string `json:"neighborhood"`
			} `json:"extendedFields"`
		} `json:"deliveryAddress"`
	} `json:"recipient"`
	Receita struct {
		Quebras []struct {
			Tipo     string   `json:"type"`
			Subtotal dinheiro `json:"subtotal"`
		} `json:"breakdowns"`
	} `json:"proceeds"`
	Imposto struct {
		Registros []struct {
			Entidade string `json:"entityType"`
			Tipo     string `json:"taxRegistrationType"`
			Numero   string `json:"taxRegistrationNumber"`
		} `json:"taxRegistrations"`
		Nota struct {
			Status string `json:"invoiceStatus"`
		} `json:"taxInvoicing"`
	} `json:"tax"`
	Envio struct {
		Status string `json:"fulfillmentStatus"`
		Quem   string `json:"fulfilledBy"`
	} `json:"fulfillment"`
	Itens   []pedidoItemAmazon `json:"orderItems"`
	Pacotes []struct {
		Estado struct {
			Status string `json:"status"`
		} `json:"packageStatus"`
	} `json:"packages"`
	PedidosDeEnvio []struct {
		ID conector.IDFlex `json:"fulfillmentOrderId"`
	} `json:"fulfillmentOrders"`
}

// statusNeutro traduz a situação de envio da Amazon para o texto neutro do mapa de status dos canais. A Amazon não tem «pago»:
// PENDING é o pedido ainda sem pagamento autorizado (não baixa estoque) e UNSHIPPED é o pedido liberado para envio (pago).
func (p pedidoAmazon) statusNeutro() string {
	switch strings.ToUpper(p.Envio.Status) {
	case "PENDING_AVAILABILITY", "PENDING":
		return "aguardando_pagamento"
	case "UNSHIPPED", "PARTIALLY_SHIPPED":
		return "pago"
	case "SHIPPED":
		if len(p.Pacotes) > 0 {
			entregue := true
			for _, k := range p.Pacotes {
				entregue = entregue && strings.EqualFold(k.Estado.Status, "DELIVERED")
			}
			if entregue {
				return "entregue"
			}
		}
		return "enviado"
	case "CANCELLED", "UNFULFILLABLE":
		return "cancelado"
	}
	return strings.ToLower(p.Envio.Status)
}

func (p pedidoAmazon) paraNeutro() conector.PedidoCanal {
	criado, _ := time.Parse(time.RFC3339, p.Criado)
	out := conector.PedidoCanal{ExtID: string(p.ID), Status: p.statusNeutro(), CriadoEm: criado.UTC(), Comprador: strings.TrimSpace(p.Comprador.Nome)}
	if len(p.PedidosDeEnvio) > 0 {
		out.ExtEnvioID = string(p.PedidosDeEnvio[0].ID)
	}
	for _, q := range p.Receita.Quebras {
		if q.Tipo == "SHIPPING" {
			out.Frete = q.Subtotal.Valor
		}
	}
	var duvidas []string
	var brutoItens, liquidoItens decimal.Decimal
	for n, i := range p.Itens {
		qtd := decimal.NewFromInt(int64(i.Qtd))
		bruto := i.Produto.Preco.Unitario.Valor.Mul(qtd)
		desconto, duvida := i.descontoDoItem(bruto)
		if duvida != "" {
			duvidas = append(duvidas, fmt.Sprintf("item %d: %s", n+1, duvida))
		}
		liquido := bruto.Sub(desconto)
		brutoItens, liquidoItens = brutoItens.Add(bruto), liquidoItens.Add(liquido)
		preco := i.Produto.Preco.Unitario.Valor
		if i.Qtd > 0 && !desconto.IsZero() {
			preco = liquido.Div(qtd).Round(2) // preço unitário líquido: é o que a nota e o financeiro levam (2 casas)
			if !preco.Mul(qtd).Equal(liquido) {
				duvidas = append(duvidas, fmt.Sprintf("item %d: o valor líquido %s não é divisível em %d unidades de 2 casas", n+1, liquido.StringFixed(2), i.Qtd))
			}
		}
		out.Total = out.Total.Add(liquido)
		out.Itens = append(out.Itens, conector.ItemPedido{AnuncioExtID: strings.TrimSpace(i.Produto.SKU), SKU: strings.TrimSpace(i.Produto.SKU), Titulo: i.Produto.Titulo, Qtd: i.Qtd, Preco: preco})
		if out.MotivoCancel == "" {
			out.MotivoCancel = strings.TrimSpace(i.Cancelamento.Execucao.Motivo)
		}
		if out.MotivoCancel == "" {
			out.MotivoCancel = strings.TrimSpace(i.Cancelamento.Pedido.Motivo)
		}
	}
	// O subtotal ITEM do pedido (soma dos itens) precisa bater com os itens, brutos ou líquidos; senão o total não é confiável.
	for _, q := range p.Receita.Quebras {
		if q.Tipo == "ITEM" && !q.Subtotal.Valor.Equal(brutoItens) && !q.Subtotal.Valor.Equal(liquidoItens) {
			duvidas = append(duvidas, "a soma dos itens ("+liquidoItens.StringFixed(2)+") não confere com o subtotal dos itens do pedido ("+q.Subtotal.Valor.StringFixed(2)+")")
		}
	}
	if len(duvidas) > 0 {
		out.TotalIncerto = "O total do pedido não pôde ser confirmado na Amazon (" + strings.Join(duvidas, "; ") + "). Confira o pedido na Seller Central antes de emitir a nota."
	}
	return out
}

// descontoDoItem soma o desconto que a Amazon aplicou ao item (proceeds.breakdowns DISCOUNT, parcela ITEM do detalhe; o sinal não é
// garantido, vale o módulo). Devolve também o motivo da dúvida quando há promoção ou desconto sem o valor, ou o item sai com valor
// negativo ou o subtotal ITEM do item não é nem o bruto nem o líquido.
func (i pedidoItemAmazon) descontoDoItem(bruto decimal.Decimal) (decimal.Decimal, string) {
	var desconto, itemSub decimal.Decimal
	temDesconto, temItem, freteComDesconto := false, false, false
	for _, q := range i.Receita.Quebras {
		switch q.Tipo {
		case "ITEM":
			itemSub, temItem = q.Subtotal.Valor, true
		case "DISCOUNT":
			temDesconto = true
			achou := false
			for _, d := range q.Detalhes {
				switch d.Subtipo {
				case "ITEM":
					desconto, achou = desconto.Add(d.Valor.Valor.Abs()), true
				case "SHIPPING":
					achou = true // a parcela do produto não veio, mas há detalhe; a falta vira dúvida só se o frete não for o caso
					if !d.Valor.Valor.IsZero() {
						freteComDesconto = true
					}
				}
			}
			if !achou {
				return decimal.Zero, "a Amazon informa desconto sem o valor da parcela do produto"
			}
		}
	}
	if freteComDesconto { // não está confirmado se o SHIPPING do pedido já é líquido: melhor não emitir nota com frete errado
		return desconto, "a Amazon informa desconto sobre o frete e o frete líquido não é confirmado"
	}
	if len(i.Promocao.Itens) > 0 && !temDesconto {
		return decimal.Zero, "a Amazon informa promoção sem o valor do desconto"
	}
	liquido := bruto.Sub(desconto)
	switch {
	case liquido.IsNegative():
		return decimal.Zero, "o desconto excede o valor do item"
	case temItem && !itemSub.Equal(bruto) && !itemSub.Equal(liquido):
		return decimal.Zero, "o subtotal do item não confere com o preço e o desconto"
	}
	return desconto, ""
}

// detalhes acrescenta o comprador e o endereço (só no ObterPedido). O CPF/CNPJ vem do registro fiscal do comprador.
func (p pedidoAmazon) detalhes(out conector.PedidoCanal) conector.PedidoCanal {
	e := p.Destinatario.Endereco
	cli := conector.CompradorCanal{Nome: strings.TrimSpace(p.Comprador.Nome), Email: strings.TrimSpace(p.Comprador.Email), Telefone: strings.TrimSpace(e.Telefone)}
	if cli.Nome == "" {
		cli.Nome = strings.TrimSpace(e.Nome)
	}
	for _, r := range p.Imposto.Registros {
		if strings.EqualFold(r.Entidade, "BUYER") {
			cli.Documento = conector.DocumentoDoComprador(r.Numero)
			break
		}
	}
	switch {
	case len(cli.Documento) == 14:
		cli.Tipo = "PJ"
	case cli.Documento != "":
		cli.Tipo = "PF"
	}
	rua, num, compl, bairro := strings.TrimSpace(e.Detalhado.Rua), strings.TrimSpace(e.Detalhado.Numero), strings.TrimSpace(e.Detalhado.Compl), strings.TrimSpace(e.Detalhado.Bairro)
	if rua == "" { // sem os campos do Brasil, o endereço vem nas linhas livres
		rua, compl, bairro = strings.TrimSpace(e.Linha1), strings.TrimSpace(e.Linha2), strings.TrimSpace(e.Distrito)
	}
	cli.Endereco = conector.EnderecoCanal{CEP: br.Digits(e.CEP), Logradouro: rua, Numero: num, Complemento: compl, Bairro: bairro,
		Cidade: strings.TrimSpace(e.Cidade), UF: conector.UFDe("", e.UF)}
	out.Cliente, out.Detalhado = cli, true
	return out
}

// estadoNota diz o estado da nota do pedido: a Amazon espera a nota quando é NOT_FOUND ou ERRORED (invoiceStatus NOT_FOUND ou ERRORED). INVOICE_BY_AMAZON e
// NOT_REQUIRED dispensam a nota; PROCESSING e ACCEPTED já a têm.
func (p pedidoAmazon) estadoNota() string {
	for _, g := range p.Programas {
		if g == "INVOICE_BY_AMAZON" {
			return "NOT_REQUIRED"
		}
	}
	if s := strings.ToUpper(p.Imposto.Nota.Status); s != "" {
		return s
	}
	return "NOT_FOUND"
}

// ListarPedidos devolve os pedidos que a Amazon alterou desde «desde» (lastUpdatedAfter), só os que o vendedor despacha (FBM; os
// de FBA são da Amazon e não mexem no estoque do Nitrous). O cursor é o paginationToken, que vale sozinho nas páginas seguintes.
// O searchOrders tem cota baixa (0,0056 req/s, rajada 20): a consulta periódica pede 100 pedidos por chamada.
func (c *Conector) ListarPedidos(ctx context.Context, cr conector.Credencial, desde time.Time, cursor string) (conector.Pagina[conector.PedidoCanal], error) {
	q := url.Values{}
	if cursor != "" {
		q.Set("paginationToken", cursor)
	} else {
		if desde.IsZero() {
			desde = time.Now().Add(-30 * 24 * time.Hour) // a Amazon exige um dos dois filtros de data
		}
		q.Set("lastUpdatedAfter", desde.UTC().Format(time.RFC3339))
		q.Set("marketplaceIds", MarketplaceBR)
		q.Set("fulfilledBy", "MERCHANT")
		q.Set("maxResultsPerPage", "100")
		q.Set("includedData", dadosLista)
	}
	var busca struct {
		Pedidos   []pedidoAmazon `json:"orders"`
		Paginacao struct {
			Proximo string `json:"nextToken"`
		} `json:"pagination"`
	}
	if err := c.get(ctx, cr, caminhoPedidos+"?"+q.Encode(), &busca); err != nil {
		return conector.Pagina[conector.PedidoCanal]{}, err
	}
	out := conector.Pagina[conector.PedidoCanal]{Proximo: busca.Paginacao.Proximo}
	for _, p := range busca.Pedidos {
		out.Itens = append(out.Itens, p.paraNeutro())
	}
	return out, nil
}

func (c *Conector) pedidoBruto(ctx context.Context, cr conector.Credencial, id string) (pedidoAmazon, error) {
	var p pedidoAmazon
	if !conector.IDSeguro(id) {
		return p, &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "Pedido sem identificação na Amazon."}
	}
	var resp struct {
		Pedido pedidoAmazon `json:"order"`
	}
	err := c.get(ctx, cr, caminhoPedidos+"/"+url.PathEscape(id)+"?"+url.Values{"includedData": {dadosPedido}}.Encode(), &resp)
	return resp.Pedido, err
}

// ObterPedido busca um pedido (getOrder), com comprador e endereço de entrega.
func (c *Conector) ObterPedido(ctx context.Context, cr conector.Credencial, id string) (conector.PedidoCanal, error) {
	p, err := c.pedidoBruto(ctx, cr, id)
	if err != nil {
		return conector.PedidoCanal{}, err
	}
	return p.detalhes(p.paraNeutro()), nil
}

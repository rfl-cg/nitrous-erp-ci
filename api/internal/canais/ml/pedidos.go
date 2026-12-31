package ml

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/br"
)

type itemPedidoML struct {
	Item struct {
		ID                string  `json:"id"`
		Titulo            string  `json:"title"`
		VariationID       idFlex  `json:"variation_id"`
		SellerSKU         *string `json:"seller_sku"`
		SellerCustomField *string `json:"seller_custom_field"`
	} `json:"item"`
	Qtd     int             `json:"quantity"`
	Preco   decimal.Decimal `json:"unit_price"`
	TaxaVen decimal.Decimal `json:"sale_fee"` // tarifa de venda por unidade
}

type pedidoML struct {
	ID      idFlex          `json:"id"`
	PackID  idFlex          `json:"pack_id"`
	Status  string          `json:"status"`
	Criado  string          `json:"date_created"`
	Total   decimal.Decimal `json:"total_amount"`
	Comprad struct {
		Apelido string `json:"nickname"`
	} `json:"buyer"`
	Itens     []itemPedidoML `json:"order_items"`
	Pagamento []struct {
		ID         idFlex          `json:"id"`
		Status     string          `json:"status"`
		Frete      decimal.Decimal `json:"shipping_cost"`
		Aprovado   string          `json:"date_approved"`
		Transacao  decimal.Decimal `json:"transaction_amount"`
		Marketplac decimal.Decimal `json:"marketplace_fee"`
	} `json:"payments"`
	Shipping struct {
		ID    idFlex          `json:"id"`
		Custo decimal.Decimal `json:"cost"`
	} `json:"shipping"`
	Cancelamento struct {
		Motivo string `json:"reason"`
	} `json:"cancel_detail"`
}

// Status do pedido do Mercado Livre -> texto neutro. Os de envio (pronto para envio, enviado, entregue) vêm do recurso
// /shipments e entram com a CV-05.
var statusPedido = map[string]string{
	"paid": "pago", "confirmed": "confirmado", "payment_required": "aguardando_pagamento", "payment_in_process": "aguardando_pagamento",
	"partially_paid": "pago_parcial", "cancelled": "cancelado", "invalid": "invalido",
}

func (p pedidoML) paraNeutro() conector.PedidoCanal {
	st := strings.ToLower(strings.TrimSpace(p.Status))
	if v, ok := statusPedido[st]; ok {
		st = v
	}
	criado, _ := time.Parse(time.RFC3339, p.Criado)
	out := conector.PedidoCanal{ExtID: string(p.ID), ExtPackID: string(p.PackID), ExtEnvioID: string(p.Shipping.ID), Status: st, CriadoEm: criado.UTC(), Total: p.Total, Comprador: p.Comprad.Apelido,
		MotivoCancel: strings.TrimSpace(p.Cancelamento.Motivo)}
	for _, pg := range p.Pagamento {
		if pg.ID != "" {
			out.PagamentoIDs = append(out.PagamentoIDs, string(pg.ID))
		}
		if pg.Status == "approved" || pg.Status == "" {
			out.Frete = out.Frete.Add(pg.Frete)
			if t, err := time.Parse(time.RFC3339, pg.Aprovado); err == nil && (out.PagoEm.IsZero() || t.Before(out.PagoEm)) {
				out.PagoEm = t.UTC()
			}
		}
	}
	for _, i := range p.Itens {
		out.Comissao = out.Comissao.Add(i.TaxaVen.Mul(decimal.NewFromInt(int64(i.Qtd))))
		sku := ""
		if i.Item.SellerSKU != nil && strings.TrimSpace(*i.Item.SellerSKU) != "" {
			sku = strings.TrimSpace(*i.Item.SellerSKU)
		} else if i.Item.SellerCustomField != nil {
			sku = strings.TrimSpace(*i.Item.SellerCustomField)
		}
		out.Itens = append(out.Itens, conector.ItemPedido{AnuncioExtID: i.Item.ID, VariacaoExtID: string(i.Item.VariationID), SKU: sku, Titulo: i.Item.Titulo, Qtd: i.Qtd, Preco: i.Preco})
	}
	return out
}

// ListarPedidos devolve os pedidos do vendedor alterados desde «desde» (mais antigos primeiro), 50 por página; o cursor é o
// deslocamento (offset) da próxima página.
func (c *Conector) ListarPedidos(ctx context.Context, cr conector.Credencial, desde time.Time, cursor string) (conector.Pagina[conector.PedidoCanal], error) {
	id, err := c.vendedor(ctx, cr)
	if err != nil {
		return conector.Pagina[conector.PedidoCanal]{}, err
	}
	offset := 0
	if cursor != "" {
		if offset, err = strconv.Atoi(cursor); err != nil || offset < 0 {
			return conector.Pagina[conector.PedidoCanal]{}, &conector.ErrRegra{Codigo: "cursor", Msg: "Cursor de pedidos inválido."}
		}
	}
	q := url.Values{"seller": {id}, "sort": {"date_asc"}, "limit": {strconv.Itoa(porPaginaPedidos)}, "offset": {strconv.Itoa(offset)}}
	if !desde.IsZero() {
		q.Set("order.date_last_updated.from", desde.UTC().Format("2006-01-02T15:04:05.000-07:00"))
	}
	var busca struct {
		Resultados []pedidoML `json:"results"`
		Paginacao  struct {
			Total int `json:"total"`
		} `json:"paging"`
	}
	if err := c.get(ctx, cr, "/orders/search?"+q.Encode(), &busca); err != nil {
		return conector.Pagina[conector.PedidoCanal]{}, err
	}
	out := conector.Pagina[conector.PedidoCanal]{}
	for _, p := range busca.Resultados {
		out.Itens = append(out.Itens, p.paraNeutro())
	}
	if prox := offset + len(busca.Resultados); len(busca.Resultados) > 0 && prox < busca.Paginacao.Total {
		out.Proximo = strconv.Itoa(prox)
	}
	return out, nil
}

func (c *Conector) pedidoBruto(ctx context.Context, cr conector.Credencial, id string) (pedidoML, error) {
	var p pedidoML
	if strings.TrimSpace(id) == "" {
		return p, &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "Pedido sem identificação no Mercado Livre."}
	}
	err := c.get(ctx, cr, "/orders/"+url.PathEscape(id), &p)
	return p, err
}

// ObterPedido busca um pedido pelo id e, se há envio, o comprador e o endereço. Os dados de cobrança (CPF/CNPJ) vêm de
// /orders/{id}/billing_info e o endereço de /shipments/{id}; se algum deles não responde, o pedido volta sem o dado
// (o importador cria o cliente «consumidor» e marca a pendência), nunca falha o pedido por isso.
func (c *Conector) ObterPedido(ctx context.Context, cr conector.Credencial, id string) (conector.PedidoCanal, error) {
	p, err := c.pedidoBruto(ctx, cr, id)
	if err != nil {
		return conector.PedidoCanal{}, err
	}
	out := p.paraNeutro()
	out.Detalhado = true
	var cobr cobrancaML
	if err := c.get(ctx, cr, "/orders/"+url.PathEscape(id)+"/billing_info", &cobr); err == nil {
		out.Cliente = cobr.paraNeutro()
	} else if _, limite := err.(*conector.ErrLimite); limite {
		return conector.PedidoCanal{}, err
	} else if _, aut := err.(*conector.ErrAutenticacao); aut {
		return conector.PedidoCanal{}, err
	}
	if out.ExtEnvioID != "" {
		var env envioML
		if err := c.get(ctx, cr, "/shipments/"+url.PathEscape(out.ExtEnvioID), &env); err == nil {
			out.Cliente.Endereco = env.Destino.paraNeutro()
			if out.Cliente.Nome == "" {
				out.Cliente.Nome = strings.TrimSpace(env.Destino.Nome)
			}
			if out.Cliente.Telefone == "" {
				out.Cliente.Telefone = strings.TrimSpace(env.Destino.Telefone)
			}
			out.FreteVendedor = env.CustoVendedor()
		} else if _, limite := err.(*conector.ErrLimite); limite {
			return conector.PedidoCanal{}, err
		}
	}
	return out, nil
}

// cobrancaML é o /orders/{id}/billing_info: documento e nome de quem recebe a nota.
type cobrancaML struct {
	Cobranca struct {
		TipoDoc string `json:"doc_type"`
		Doc     string `json:"doc_number"`
	} `json:"billing_info"`
	Extras []struct {
		Tipo  string `json:"type"`
		Valor string `json:"value"`
	} `json:"additional_info"`
}

func (c cobrancaML) extra(tipo string) string {
	for _, e := range c.Extras {
		if strings.EqualFold(e.Tipo, tipo) {
			return strings.TrimSpace(e.Valor)
		}
	}
	return ""
}

func (c cobrancaML) paraNeutro() conector.CompradorCanal {
	doc := conector.DocumentoDoComprador(c.Cobranca.Doc)
	out := conector.CompradorCanal{Documento: doc}
	switch {
	case strings.EqualFold(c.Cobranca.TipoDoc, "CNPJ") || len(doc) == 14:
		out.Tipo = "PJ"
		out.Nome = c.extra("BUSINESS_NAME")
	case doc != "":
		out.Tipo = "PF"
	}
	if out.Nome == "" {
		out.Nome = strings.TrimSpace(c.extra("FIRST_NAME") + " " + c.extra("LAST_NAME"))
	}
	return out
}

// enderecoML é o endereço de entrega do /shipments/{id}.
type enderecoML struct {
	Nome     string `json:"receiver_name"`
	Telefone string `json:"receiver_phone"`
	CEP      string `json:"zip_code"`
	Rua      string `json:"street_name"`
	Numero   string `json:"street_number"`
	Compl    string `json:"comment"`
	Bairro   struct {
		Nome string `json:"name"`
	} `json:"neighborhood"`
	Cidade struct {
		Nome string `json:"name"`
	} `json:"city"`
	Estado struct {
		ID string `json:"id"` // BR-SP
	} `json:"state"`
}

func (e enderecoML) paraNeutro() conector.EnderecoCanal {
	uf := strings.TrimSpace(e.Estado.ID)
	if i := strings.LastIndex(uf, "-"); i >= 0 {
		uf = uf[i+1:]
	}
	return conector.EnderecoCanal{CEP: br.Digits(e.CEP), Logradouro: strings.TrimSpace(e.Rua), Numero: strings.TrimSpace(e.Numero), Complemento: strings.TrimSpace(e.Compl),
		Bairro: strings.TrimSpace(e.Bairro.Nome), Cidade: strings.TrimSpace(e.Cidade.Nome), UF: strings.ToUpper(uf)}
}

// envioML é o /shipments/{id}: o endereço de entrega e quanto o vendedor paga de frete (campo a confirmar no portal).
type envioML struct {
	Destino enderecoML `json:"receiver_address"`
	Custos  struct {
		Vendedor decimal.Decimal `json:"senders"`
	} `json:"costs"`
}

func (e envioML) CustoVendedor() decimal.Decimal { return e.Custos.Vendedor }

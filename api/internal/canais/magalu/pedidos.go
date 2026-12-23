package magalu

import (
	"cmp"
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/br"
)

// pedidoMagalu é o pedido de GET /seller/v1/orders[/{code}] (formato a confirmar: o portal não publica o esquema sem JavaScript).
// Do comprador guardamos só o que a nota pede (LGPD): nome, documento, contato mascarado e endereço de entrega.
type pedidoMagalu struct {
	Codigo     conector.IDFlex `json:"code"`
	Pacote     conector.IDFlex `json:"package_code"`
	Status     string          `json:"status"`
	Criado     string          `json:"created_at"`
	Pago       string          `json:"paid_at"`
	Total      decimal.Decimal `json:"total_amount"`    // mercadorias, sem o frete
	Frete      decimal.Decimal `json:"shipping_amount"` // pago pelo comprador
	Comissao   decimal.Decimal `json:"commission_amount"`
	Tarifa     decimal.Decimal `json:"fixed_fee_amount"`
	Cancelamen string          `json:"cancel_reason"`
	Cliente    struct {
		Nome      string `json:"name"`
		Documento string `json:"document"`
		TipoDoc   string `json:"document_type"`
		Email     string `json:"email"`
		Telefone  string `json:"phone"`
	} `json:"customer"`
	Entrega struct {
		ID            conector.IDFlex `json:"id"`
		CustoVendedor decimal.Decimal `json:"seller_cost"`
		Endereco      struct {
			CEP         string `json:"zip_code"`
			Logradouro  string `json:"street"`
			Numero      string `json:"number"`
			Complemento string `json:"complement"`
			Bairro      string `json:"district"`
			Cidade      string `json:"city"`
			UF          string `json:"state"`
		} `json:"address"`
	} `json:"delivery"`
	Itens []struct {
		SKU    string          `json:"sku"`
		Ref    string          `json:"reference_code"` // confirmar: o código do vendedor, como na lista de SKUs; ausente, vale o próprio sku
		Titulo string          `json:"title"`
		Qtd    int             `json:"quantity"`
		Preco  decimal.Decimal `json:"unit_price"`
	} `json:"items"`
}

// Status do pedido do Magalu -> texto neutro do mapa de status dos canais (confirmar a lista no portal).
var statusPedido = map[string]string{
	"new": "aguardando_pagamento", "pending": "aguardando_pagamento", "waiting_payment": "aguardando_pagamento",
	"approved": "pago", "paid": "pago", "processing": "pago", "invoiced": "pago",
	"ready_to_ship": "pronto_envio", "shipped": "enviado", "delivered": "entregue",
	"canceled": "cancelado", "cancelled": "cancelado", "returned": "devolucao",
}

func (p pedidoMagalu) paraNeutro() conector.PedidoCanal {
	st := strings.ToLower(strings.TrimSpace(p.Status))
	if v, ok := statusPedido[st]; ok {
		st = v
	}
	criado, _ := time.Parse(time.RFC3339, p.Criado)
	out := conector.PedidoCanal{ExtID: string(p.Codigo), ExtPackID: string(p.Pacote), ExtEnvioID: string(p.Entrega.ID), Status: st, CriadoEm: criado.UTC(),
		Total: p.Total, Comprador: strings.TrimSpace(p.Cliente.Nome), Frete: p.Frete, Comissao: p.Comissao, TarifaFixa: p.Tarifa, FreteVendedor: p.Entrega.CustoVendedor,
		MotivoCancel: strings.TrimSpace(p.Cancelamen)}
	if t, err := time.Parse(time.RFC3339, p.Pago); err == nil {
		out.PagoEm = t.UTC()
	}
	for _, i := range p.Itens {
		out.Itens = append(out.Itens, conector.ItemPedido{AnuncioExtID: strings.TrimSpace(i.SKU), SKU: cmp.Or(strings.TrimSpace(i.Ref), strings.TrimSpace(i.SKU)), Titulo: i.Titulo, Qtd: i.Qtd, Preco: i.Preco})
	}
	return out
}

// detalhes acrescenta o comprador e o endereço (só no ObterPedido).
func (p pedidoMagalu) detalhes(out conector.PedidoCanal) conector.PedidoCanal {
	doc := conector.DocumentoDoComprador(p.Cliente.Documento)
	cli := conector.CompradorCanal{Nome: strings.TrimSpace(p.Cliente.Nome), Documento: doc, Email: strings.TrimSpace(p.Cliente.Email), Telefone: strings.TrimSpace(p.Cliente.Telefone)}
	switch {
	case strings.EqualFold(p.Cliente.TipoDoc, "CNPJ") || len(doc) == 14:
		cli.Tipo = "PJ"
	case doc != "":
		cli.Tipo = "PF"
	}
	e := p.Entrega.Endereco
	cli.Endereco = conector.EnderecoCanal{CEP: br.Digits(e.CEP), Logradouro: strings.TrimSpace(e.Logradouro), Numero: strings.TrimSpace(e.Numero), Complemento: strings.TrimSpace(e.Complemento),
		Bairro: strings.TrimSpace(e.Bairro), Cidade: strings.TrimSpace(e.Cidade), UF: conector.UFDe("", e.UF)}
	out.Cliente, out.Detalhado = cli, true
	return out
}

// ListarPedidos devolve os pedidos alterados desde «desde» (mais antigos primeiro), 50 por página; o cursor é o deslocamento.
func (c *Conector) ListarPedidos(ctx context.Context, cr conector.Credencial, desde time.Time, cursor string) (conector.Pagina[conector.PedidoCanal], error) {
	offset := 0
	if cursor != "" {
		var err error
		if offset, err = strconv.Atoi(cursor); err != nil || offset < 0 {
			return conector.Pagina[conector.PedidoCanal]{}, &conector.ErrRegra{Codigo: "cursor", Msg: "Cursor de pedidos inválido."}
		}
	}
	q := url.Values{"sort": {"updated_at"}, "limit": {strconv.Itoa(porPaginaPedidos)}, "offset": {strconv.Itoa(offset)}}
	if !desde.IsZero() {
		q.Set("updated_from", desde.UTC().Format(time.RFC3339))
	}
	var busca struct {
		Itens []pedidoMagalu `json:"items"`
		Meta  struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	if err := c.get(ctx, cr, "/seller/v1/orders?"+q.Encode(), &busca); err != nil {
		return conector.Pagina[conector.PedidoCanal]{}, err
	}
	out := conector.Pagina[conector.PedidoCanal]{}
	for _, p := range busca.Itens {
		out.Itens = append(out.Itens, p.paraNeutro())
	}
	if prox := offset + len(busca.Itens); len(busca.Itens) > 0 && prox < busca.Meta.Total {
		out.Proximo = strconv.Itoa(prox)
	}
	return out, nil
}

func (c *Conector) pedidoBruto(ctx context.Context, cr conector.Credencial, id string) (pedidoMagalu, error) {
	var p pedidoMagalu
	if !conector.IDSeguro(id) {
		return p, &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "Pedido sem identificação no Magalu."}
	}
	err := c.get(ctx, cr, "/seller/v1/orders/"+url.PathEscape(id), &p)
	return p, err
}

// ObterPedido busca um pedido pelo código, com comprador e endereço de entrega.
func (c *Conector) ObterPedido(ctx context.Context, cr conector.Credencial, id string) (conector.PedidoCanal, error) {
	p, err := c.pedidoBruto(ctx, cr, id)
	if err != nil {
		return conector.PedidoCanal{}, err
	}
	return p.detalhes(p.paraNeutro()), nil
}

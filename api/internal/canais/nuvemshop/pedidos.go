package nuvemshop

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/br"
)

// layoutsData: a Nuvemshop manda «2013-01-03T09:11:51+0000» (sem os dois-pontos do fuso); aceita-se também RFC 3339.
var layoutsData = []string{"2006-01-02T15:04:05Z0700", time.RFC3339, "2006-01-02T15:04:05.000Z0700"}

func tempoNuvem(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, l := range layoutsData {
		if t, err := time.Parse(l, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// formatoData é o que a Nuvemshop aceita em updated_at_min.
func formatoData(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05-0700") }

type itemPedidoNuvem struct {
	ProdutoID  idFlex          `json:"product_id"`
	VariacaoID idFlex          `json:"variant_id"`
	Nome       string          `json:"name"`
	SKU        string          `json:"sku"`
	Qtd        int             `json:"quantity"`
	Preco      decimal.Decimal `json:"price"`
}

type pedidoNuvem struct {
	ID        idFlex            `json:"id"`
	Numero    idFlex            `json:"number"`
	Status    string            `json:"status"`
	Pagamento string            `json:"payment_status"`
	Envio     string            `json:"shipping_status"`
	Nome      string            `json:"contact_name"`
	Email     string            `json:"contact_email"`
	Telefone  string            `json:"contact_phone"`
	Documento string            `json:"contact_identification"`
	Subtotal  decimal.Decimal   `json:"subtotal"`
	Desconto  decimal.Decimal   `json:"discount"`
	Total     decimal.Decimal   `json:"total"`
	FreteCli  *decimal.Decimal  `json:"shipping_cost_customer"`
	Rastreio  string            `json:"shipping_tracking_number"`
	CriadoEm  string            `json:"created_at"`
	PagoEm    string            `json:"paid_at"`
	Cancel    string            `json:"cancel_reason"`
	Itens     []itemPedidoNuvem `json:"products"`
	Entrega   struct {
		Nome      string `json:"name"`
		Endereco  string `json:"address"`
		Numero    string `json:"number"`
		Andar     string `json:"floor"`
		Bairro    string `json:"locality"`
		Cidade    string `json:"city"`
		Estado    string `json:"province"`
		CodigoEst string `json:"province_code"`
		CEP       string `json:"zipcode"`
		Telefone  string `json:"phone"`
	} `json:"shipping_address"`
}

// statusNeutro combina os três estados da Nuvemshop no status neutro do mapa de status do service.
func statusNeutro(status, pagamento, envio string) string {
	status, pagamento, envio = strings.ToLower(strings.TrimSpace(status)), strings.ToLower(strings.TrimSpace(pagamento)), strings.ToLower(strings.TrimSpace(envio))
	switch {
	case status == "cancelled":
		return "cancelado"
	case pagamento == "abandoned":
		return "invalido"
	case pagamento == "voided":
		return "cancelado"
	case pagamento == "refunded" || pagamento == "partially_refunded":
		return "devolucao"
	case pagamento == "pending":
		return "aguardando_pagamento"
	case pagamento == "authorized":
		return "confirmado"
	case pagamento == "partially_paid":
		return "pago_parcial"
	case pagamento == "paid":
		switch envio {
		case "delivered":
			return "entregue"
		case "shipped", "fulfilled", "partially_fulfilled":
			return "enviado"
		case "packed", "partially_packed":
			return "pronto_envio"
		}
		return "pago"
	}
	return "aguardando_pagamento"
}

// MotivosCancel traduz cancel_reason da Nuvemshop.
var motivosCancel = map[string]string{"customer": "Cancelado pelo cliente", "fraud": "Suspeita de fraude", "inventory": "Falta de estoque", "other": "Outro motivo"}

func (p pedidoNuvem) paraNeutro(detalhado bool) conector.PedidoCanal {
	out := conector.PedidoCanal{ExtID: string(p.ID), ExtEnvioID: strings.TrimSpace(p.Rastreio), Status: statusNeutro(p.Status, p.Pagamento, p.Envio),
		CriadoEm: tempoNuvem(p.CriadoEm), PagoEm: tempoNuvem(p.PagoEm), Comprador: strings.TrimSpace(p.Nome), Detalhado: detalhado}
	if m, ok := motivosCancel[strings.ToLower(strings.TrimSpace(p.Cancel))]; ok {
		out.MotivoCancel = m
	}
	// O desconto do pedido (cupom, promoção) é rateado entre os itens: o total das mercadorias é o que o cliente pagou sem o frete.
	fator := decimal.NewFromInt(1)
	if p.Desconto.IsPositive() && p.Subtotal.IsPositive() {
		fator = decimal.Zero // desconto de 100% (ou maior): as mercadorias saem a zero, nunca com preço negativo
		if p.Desconto.LessThan(p.Subtotal) {
			fator = p.Subtotal.Sub(p.Desconto).Div(p.Subtotal)
		}
	}
	var soma decimal.Decimal
	for _, i := range p.Itens {
		preco := i.Preco.Mul(fator).Round(2)
		out.Itens = append(out.Itens, conector.ItemPedido{AnuncioExtID: string(i.ProdutoID), VariacaoExtID: string(i.VariacaoID), SKU: strings.TrimSpace(i.SKU), Titulo: i.Nome, Qtd: i.Qtd, Preco: preco})
		soma = soma.Add(preco.Mul(decimal.NewFromInt(int64(i.Qtd))))
	}
	out.Total = soma.Round(2)
	// Frete pago pelo comprador: o campo do pedido e, sem ele, o total menos as mercadorias com desconto (nunca negativo).
	switch {
	case p.FreteCli != nil:
		out.Frete = p.FreteCli.Round(2)
	case p.Total.GreaterThan(out.Total):
		out.Frete = p.Total.Sub(out.Total).Round(2)
	}
	if out.Frete.IsNegative() {
		out.Frete = decimal.Zero
	}
	if detalhado {
		e := p.Entrega
		nome := strings.TrimSpace(p.Nome)
		if nome == "" {
			nome = strings.TrimSpace(e.Nome)
		}
		tel := strings.TrimSpace(p.Telefone)
		if tel == "" {
			tel = strings.TrimSpace(e.Telefone)
		}
		out.Cliente = conector.CompradorCanal{Nome: nome, Documento: conector.DocumentoDoComprador(p.Documento), Email: strings.TrimSpace(p.Email), Telefone: tel,
			Endereco: conector.EnderecoCanal{CEP: br.Digits(e.CEP), Logradouro: strings.TrimSpace(e.Endereco), Numero: strings.TrimSpace(e.Numero), Complemento: strings.TrimSpace(e.Andar),
				Bairro: strings.TrimSpace(e.Bairro), Cidade: strings.TrimSpace(e.Cidade), UF: conector.UFDe(e.CodigoEst, e.Estado)}}
		switch len(out.Cliente.Documento) {
		case 11:
			out.Cliente.Tipo = "PF"
		case 14:
			out.Cliente.Tipo = "PJ"
		}
	}
	return out
}

// ListarPedidos devolve os pedidos da loja alterados desde «desde» (resumo, sem comprador). O cursor é o número da página.
func (c *Conector) ListarPedidos(ctx context.Context, cr conector.Credencial, desde time.Time, cursor string) (conector.Pagina[conector.PedidoCanal], error) {
	pag, err := conector.PaginaDoCursor(cursor)
	if err != nil {
		return conector.Pagina[conector.PedidoCanal]{}, err
	}
	if desde.IsZero() {
		desde = c.agora().AddDate(0, 0, -30)
	}
	q := url.Values{"page": {strconv.Itoa(pag)}, "per_page": {strconv.Itoa(porPagina)}, "status": {"any"}, "updated_at_min": {formatoData(desde)}}
	r, err := c.enviar(ctx, cr, http.MethodGet, caminhoPedidos, q, nil)
	if err != nil {
		return conector.Pagina[conector.PedidoCanal]{}, err
	}
	if r.status == http.StatusNotFound { // a Nuvemshop responde 404 quando o filtro não acha nenhum pedido
		return conector.Pagina[conector.PedidoCanal]{}, nil
	}
	if err := traduzir(r); err != nil {
		return conector.Pagina[conector.PedidoCanal]{}, err
	}
	var peds []pedidoNuvem
	if err := jsonLer(r.corpo, &peds); err != nil {
		return conector.Pagina[conector.PedidoCanal]{}, err
	}
	out := conector.Pagina[conector.PedidoCanal]{}
	for _, p := range peds {
		out.Itens = append(out.Itens, p.paraNeutro(false))
	}
	if temProxima(r.cab) && len(peds) > 0 {
		out.Proximo = strconv.Itoa(pag + 1)
	}
	return out, nil
}

// ObterPedido busca um pedido com o comprador, o documento e o endereço de entrega.
func (c *Conector) ObterPedido(ctx context.Context, cr conector.Credencial, id string) (conector.PedidoCanal, error) {
	id = strings.TrimSpace(id)
	if !conector.IDSeguro(id) {
		return conector.PedidoCanal{}, &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "Pedido sem identificação na Nuvemshop."}
	}
	var p pedidoNuvem
	if err := c.chamar(ctx, cr, http.MethodGet, caminhoPedidos+"/"+id, nil, nil, &p); err != nil {
		return conector.PedidoCanal{}, err
	}
	if p.ID == "" {
		return conector.PedidoCanal{}, &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "A Nuvemshop não encontrou o pedido."}
	}
	return p.paraNeutro(true), nil
}

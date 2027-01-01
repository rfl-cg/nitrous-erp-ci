package shopee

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

// APIs de pedido: https://open.shopee.com/documents/v2/v2.order.get_order_list?module=94&type=1 e
// https://open.shopee.com/documents/v2/v2.order.get_order_detail?module=94&type=1 (confirmar os campos no portal).
const (
	caminhoListaPedidos  = "/api/v2/order/get_order_list"
	caminhoDetalhePedido = "/api/v2/order/get_order_detail"

	camposDetalhe = "buyer_username,buyer_cpf_id,recipient_address,item_list,pay_time,total_amount,package_list,cancel_reason,invoice_data"
)

// statusPedido traduz o status da Shopee para o texto neutro do mapa de status do service (CV-05). Os que a Shopee tem e o Mercado
// Livre não (em_cancelamento, aguardando_nota) ficam só no mapa das contas dela.
var statusPedido = map[string]string{
	"UNPAID": "aguardando_pagamento", "PENDING": "aguardando_pagamento",
	"READY_TO_SHIP": "pago", "INVOICE_PENDING": "aguardando_nota", "PROCESSED": "pronto_envio",
	"SHIPPED": "enviado", "TO_CONFIRM_RECEIVE": "enviado", "COMPLETED": "entregue",
	"IN_CANCEL": "em_cancelamento", "CANCELLED": "cancelado",
	"TO_RETURN": "devolucao",
}

// StatusNeutro devolve o status neutro de um status da Shopee (os desconhecidos viram o texto em minúsculas).
func StatusNeutro(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if v, ok := statusPedido[s]; ok {
		return v
	}
	return strings.ToLower(s)
}

type itemPedidoShopee struct {
	ItemID   idFlex          `json:"item_id"`
	Nome     string          `json:"item_name"`
	SKU      string          `json:"item_sku"`
	ModelID  idFlex          `json:"model_id"`
	ModelSKU string          `json:"model_sku"`
	Qtd      int             `json:"model_quantity_purchased"`
	Original decimal.Decimal `json:"model_original_price"`
	Desconto decimal.Decimal `json:"model_discounted_price"`
}

type pedidoShopee struct {
	SN        string             `json:"order_sn"`
	Status    string             `json:"order_status"`
	Criado    int64              `json:"create_time"`
	Pago      int64              `json:"pay_time"`
	Total     decimal.Decimal    `json:"total_amount"`
	Comprador string             `json:"buyer_username"`
	CPF       string             `json:"buyer_cpf_id"`
	Cancel    string             `json:"cancel_reason"`
	Itens     []itemPedidoShopee `json:"item_list"`
	Destino   struct {
		Nome     string `json:"name"`
		Telefone string `json:"phone"`
		Distrito string `json:"district"`
		Cidade   string `json:"city"`
		Estado   string `json:"state"`
		CEP      string `json:"zipcode"`
		Completo string `json:"full_address"`
	} `json:"recipient_address"`
	Pacotes []struct {
		Numero idFlex `json:"package_number"`
	} `json:"package_list"`
}

func tempoUnix(n int64) time.Time {
	if n <= 0 {
		return time.Time{}
	}
	return time.Unix(n, 0).UTC()
}

func (p pedidoShopee) paraNeutro(detalhado bool) conector.PedidoCanal {
	out := conector.PedidoCanal{ExtID: p.SN, Status: StatusNeutro(p.Status), CriadoEm: tempoUnix(p.Criado), Comprador: strings.TrimSpace(p.Comprador),
		PagoEm: tempoUnix(p.Pago), MotivoCancel: strings.TrimSpace(p.Cancel), Detalhado: detalhado}
	if len(p.Pacotes) > 0 {
		out.ExtEnvioID = string(p.Pacotes[0].Numero)
	}
	var soma decimal.Decimal
	for _, i := range p.Itens {
		preco := i.Desconto
		if !preco.IsPositive() {
			preco = i.Original
		}
		sku := strings.TrimSpace(i.ModelSKU)
		if sku == "" {
			sku = strings.TrimSpace(i.SKU)
		}
		var variacao string
		if v := string(i.ModelID); v != "" && v != "0" {
			variacao = v
		}
		titulo := i.Nome
		out.Itens = append(out.Itens, conector.ItemPedido{AnuncioExtID: string(i.ItemID), VariacaoExtID: variacao, SKU: sku, Titulo: titulo, Qtd: i.Qtd, Preco: preco})
		soma = soma.Add(preco.Mul(decimal.NewFromInt(int64(i.Qtd))))
	}
	out.Total = soma.Round(2)
	// Frete que o comprador pagou: o total do pedido menos as mercadorias (o vale de desconto da Shopee só o reduz; nunca negativo).
	if p.Total.GreaterThan(soma) {
		out.Frete = p.Total.Sub(soma).Round(2)
	}
	if detalhado {
		out.Cliente = conector.CompradorCanal{Nome: strings.TrimSpace(p.Destino.Nome), Documento: br.Digits(p.CPF), Telefone: strings.TrimSpace(p.Destino.Telefone), Endereco: p.endereco()}
		switch len(out.Cliente.Documento) {
		case 11:
			out.Cliente.Tipo = "PF"
		case 14:
			out.Cliente.Tipo = "PJ"
		}
	}
	return out
}

// endereco quebra o endereço completo da Shopee Brasil («Rua X, 123, Complemento, Bairro, Cidade, UF, CEP»). A Shopee não separa rua e
// número num campo próprio (confirmar): o que não der para separar fica inteiro no logradouro, sem inventar número.
func (p pedidoShopee) endereco() conector.EnderecoCanal {
	d := p.Destino
	e := conector.EnderecoCanal{CEP: br.Digits(d.CEP), Bairro: strings.TrimSpace(d.Distrito), Cidade: strings.TrimSpace(d.Cidade), UF: strings.ToUpper(strings.TrimSpace(d.Estado))}
	partes := strings.Split(d.Completo, ",")
	for i := range partes {
		partes[i] = strings.TrimSpace(partes[i])
	}
	switch {
	case len(partes) >= 2 && br.SoDigitos(strings.ReplaceAll(partes[1], " ", "")) && len(partes[1]) <= 8:
		e.Logradouro, e.Numero = partes[0], partes[1]
		if len(partes) >= 3 && partes[2] != e.Bairro && partes[2] != e.Cidade && partes[2] != e.UF && br.Digits(partes[2]) != e.CEP {
			e.Complemento = partes[2]
		}
	case len(partes) >= 1 && partes[0] != "":
		e.Logradouro = partes[0]
	}
	return e
}

// detalhes lê os pedidos pelo get_order_detail (até 50 por chamada). Os que a Shopee não devolve não entram.
func (c *Conector) detalhes(ctx context.Context, cr conector.Credencial, sns []string) ([]pedidoShopee, error) {
	var out []pedidoShopee
	for ini := 0; ini < len(sns); ini += porPaginaPedidos {
		lote := sns[ini:min(ini+porPaginaPedidos, len(sns))]
		var resp struct {
			Pedidos []pedidoShopee `json:"order_list"`
		}
		q := url.Values{"order_sn_list": {strings.Join(lote, ",")}, "response_optional_fields": {camposDetalhe}}
		if err := c.chamar(ctx, cr, http.MethodGet, caminhoDetalhePedido, q, nil, &resp); err != nil {
			return nil, err
		}
		out = append(out, resp.Pedidos...)
	}
	return out, nil
}

// ListarPedidos devolve os pedidos da loja alterados desde «desde» (resumo, sem comprador). A Shopee só aceita janelas de 15 dias:
// o cursor é «<início da janela em segundos>|<cursor da Shopee>» e o conector avança de janela em janela até agora.
func (c *Conector) ListarPedidos(ctx context.Context, cr conector.Credencial, desde time.Time, cursor string) (conector.Pagina[conector.PedidoCanal], error) {
	agora := c.agora().UTC()
	ini := desde.UTC()
	if ini.IsZero() {
		ini = agora.AddDate(0, 0, -30)
	}
	interno := ""
	if cursor != "" {
		a, b, _ := strings.Cut(cursor, "|")
		n, err := strconv.ParseInt(a, 10, 64)
		if err != nil || n <= 0 {
			return conector.Pagina[conector.PedidoCanal]{}, &conector.ErrRegra{Codigo: "cursor", Msg: "Cursor de pedidos inválido."}
		}
		ini, interno = time.Unix(n, 0).UTC(), b
	}
	for ; !ini.After(agora); ini = ini.Add(janelaPedidos) {
		fim := ini.Add(janelaPedidos - time.Second)
		if fim.After(agora) {
			fim = agora
		}
		q := url.Values{"time_range_field": {"update_time"}, "time_from": {strconv.FormatInt(ini.Unix(), 10)}, "time_to": {strconv.FormatInt(fim.Unix(), 10)},
			"page_size": {strconv.Itoa(porPaginaPedidos)}}
		if interno != "" {
			q.Set("cursor", interno)
		}
		var lista struct {
			Pedidos []struct {
				SN string `json:"order_sn"`
			} `json:"order_list"`
			Mais bool   `json:"more"`
			Prox string `json:"next_cursor"`
		}
		if err := c.chamar(ctx, cr, http.MethodGet, caminhoListaPedidos, q, nil, &lista); err != nil {
			return conector.Pagina[conector.PedidoCanal]{}, err
		}
		proximo := ""
		switch {
		case lista.Mais && lista.Prox != "":
			proximo = strconv.FormatInt(ini.Unix(), 10) + "|" + lista.Prox
		case fim.Before(agora):
			proximo = strconv.FormatInt(ini.Add(janelaPedidos).Unix(), 10) + "|"
		}
		interno = ""
		if len(lista.Pedidos) == 0 {
			if proximo == "" {
				return conector.Pagina[conector.PedidoCanal]{}, nil
			}
			continue // janela vazia: segue para a próxima sem devolver página vazia no meio
		}
		sns := make([]string, 0, len(lista.Pedidos))
		for _, p := range lista.Pedidos {
			sns = append(sns, p.SN)
		}
		det, err := c.detalhes(ctx, cr, sns)
		if err != nil {
			return conector.Pagina[conector.PedidoCanal]{}, err
		}
		out := conector.Pagina[conector.PedidoCanal]{Proximo: proximo}
		for _, p := range det {
			out.Itens = append(out.Itens, p.paraNeutro(false))
		}
		return out, nil
	}
	return conector.Pagina[conector.PedidoCanal]{}, nil
}

// ObterPedido busca um pedido com o comprador e o endereço de entrega. O CPF só vem se a Shopee o liberar (campo buyer_cpf_id,
// confirmar); sem ele o importador usa o cliente «Consumidor final» e marca a pendência.
func (c *Conector) ObterPedido(ctx context.Context, cr conector.Credencial, id string) (conector.PedidoCanal, error) {
	id = strings.TrimSpace(id)
	if !conector.IDSeguro(id) {
		return conector.PedidoCanal{}, &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "Pedido sem identificação na Shopee."}
	}
	det, err := c.detalhes(ctx, cr, []string{id})
	if err != nil {
		return conector.PedidoCanal{}, err
	}
	if len(det) == 0 {
		return conector.PedidoCanal{}, &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "A Shopee não encontrou o pedido."}
	}
	return det[0].paraNeutro(true), nil
}

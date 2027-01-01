package shopify

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/br"
)

const camposResumo = `id name createdAt processedAt cancelledAt cancelReason displayFinancialStatus displayFulfillmentStatus
  totalDiscountsSet { shopMoney { amount } } totalShippingPriceSet { shopMoney { amount } } totalPriceSet { shopMoney { amount } }
  lineItems(first: 50) { nodes { title sku quantity originalUnitPriceSet { shopMoney { amount } } variant { id } product { id } } }
  fulfillments(first: 1) { trackingInfo(first: 1) { number } }`

// camposCompleto traz também o comprador: nome, e-mail, telefone e endereço dependem do acesso a dados protegidos do cliente.
const camposCompleto = camposResumo + `
  email phone customAttributes { key value }
  customer { displayName }
  shippingAddress { name address1 address2 city provinceCode zip phone }`

const consultaPedidos = `query Pedidos($n: Int!, $c: String, $q: String) {
  orders(first: $n, after: $c, query: $q, sortKey: UPDATED_AT) {
    pageInfo { hasNextPage endCursor }
    nodes { ` + camposResumo + ` }
  }
}`

const consultaPedido = `query Pedido($id: ID!) { order(id: $id) { ` + camposCompleto + ` } }`

type dinheiro struct {
	Loja struct {
		Valor decimal.Decimal `json:"amount"`
	} `json:"shopMoney"`
}

type itemPedidoShop struct {
	Titulo   string   `json:"title"`
	SKU      string   `json:"sku"`
	Qtd      int      `json:"quantity"`
	Original dinheiro `json:"originalUnitPriceSet"`
	Variacao *struct {
		ID string `json:"id"`
	} `json:"variant"`
	Produto *struct {
		ID string `json:"id"`
	} `json:"product"`
}

type pedidoShop struct {
	ID          string     `json:"id"`
	Nome        string     `json:"name"`
	CriadoEm    time.Time  `json:"createdAt"`
	ProcessEm   *time.Time `json:"processedAt"`
	CanceladoEm *time.Time `json:"cancelledAt"`
	Cancel      string     `json:"cancelReason"`
	Financeiro  string     `json:"displayFinancialStatus"`
	Envio       string     `json:"displayFulfillmentStatus"`
	Descontos   dinheiro   `json:"totalDiscountsSet"`
	Frete       dinheiro   `json:"totalShippingPriceSet"`
	Total       dinheiro   `json:"totalPriceSet"`
	Itens       struct {
		Nos []itemPedidoShop `json:"nodes"`
	} `json:"lineItems"`
	Fulfillments []struct {
		Info []struct {
			Numero string `json:"number"`
		} `json:"trackingInfo"`
	} `json:"fulfillments"`
	Email     string `json:"email"`
	Telefone  string `json:"phone"`
	Atributos []struct {
		Chave string `json:"key"`
		Valor string `json:"value"`
	} `json:"customAttributes"`
	Cliente *struct {
		Nome string `json:"displayName"`
	} `json:"customer"`
	Entrega *struct {
		Nome      string `json:"name"`
		Endereco1 string `json:"address1"`
		Endereco2 string `json:"address2"`
		Cidade    string `json:"city"`
		UF        string `json:"provinceCode"`
		CEP       string `json:"zip"`
		Telefone  string `json:"phone"`
	} `json:"shippingAddress"`
}

// statusNeutro combina os estados da Shopify no status neutro do mapa de status do service.
func statusNeutro(p pedidoShop) string {
	fin, envio := strings.ToUpper(strings.TrimSpace(p.Financeiro)), strings.ToUpper(strings.TrimSpace(p.Envio))
	switch {
	case p.CanceladoEm != nil:
		return "cancelado"
	case fin == "VOIDED":
		return "cancelado"
	case fin == "EXPIRED":
		return "invalido"
	case fin == "REFUNDED" || fin == "PARTIALLY_REFUNDED":
		return "devolucao"
	case fin == "PENDING":
		return "aguardando_pagamento"
	case fin == "AUTHORIZED":
		return "confirmado"
	case fin == "PARTIALLY_PAID":
		return "pago_parcial"
	case fin == "PAID":
		switch envio {
		case "FULFILLED", "PARTIALLY_FULFILLED": // envio parcial vale o mesmo da Nuvemshop (ROB-111); a Shopify não informa a entrega: não há «entregue»
			return "enviado"
		case "IN_PROGRESS", "PENDING_FULFILLMENT", "SCHEDULED":
			return "pronto_envio"
		}
		return "pago"
	}
	return "aguardando_pagamento"
}

// motivosCancel traduz cancelReason da Shopify.
var motivosCancel = map[string]string{"CUSTOMER": "Cancelado pelo cliente", "DECLINED": "Pagamento recusado", "FRAUD": "Suspeita de fraude", "INVENTORY": "Falta de estoque", "STAFF": "Erro da loja", "OTHER": "Outro motivo"}

var reNumero = regexp.MustCompile(`^(.*?)[,\s]+(\d+[A-Za-z]?)$`)

// separarNumero separa «Rua das Flores, 123» em rua e número (a Shopify tem só address1 e address2; no Brasil o número costuma ir junto).
func separarNumero(a1 string) (rua, numero string) {
	a1 = strings.TrimSpace(a1)
	if m := reNumero.FindStringSubmatch(a1); m != nil && strings.TrimSpace(m[1]) != "" {
		return strings.TrimSpace(m[1]), m[2]
	}
	return a1, "S/N"
}

// documentoDoPedido lê CPF ou CNPJ de um atributo do pedido (a Shopify não tem campo de documento; apps de checkout brasileiros o
// gravam em atributos como «cpf», «cnpj» ou «cpf_cnpj»). Sem atributo, fica vazio e o cadastro do cliente decide.
func (p pedidoShop) documento() string {
	for _, a := range p.Atributos {
		k := strings.ToLower(strings.NewReplacer("-", "_", " ", "_").Replace(strings.TrimSpace(a.Chave)))
		if k == "cpf" || k == "cnpj" || k == "cpf_cnpj" || k == "documento" || k == "cpf/cnpj" {
			d := conector.DocumentoDoComprador(a.Valor)
			if br.DigitosExatos(d, 11) || br.DigitosExatos(d, 14) || br.ValidCNPJ(d) {
				return d
			}
		}
	}
	return ""
}

func (p pedidoShop) paraNeutro(detalhado bool) conector.PedidoCanal {
	out := conector.PedidoCanal{ExtID: numeroDoID(p.ID), Status: statusNeutro(p), CriadoEm: p.CriadoEm.UTC(), Detalhado: detalhado}
	if m, ok := motivosCancel[strings.ToUpper(strings.TrimSpace(p.Cancel))]; ok {
		out.MotivoCancel = m
	}
	if out.Status != "aguardando_pagamento" && out.Status != "cancelado" && out.Status != "invalido" && p.ProcessEm != nil {
		out.PagoEm = p.ProcessEm.UTC()
	}
	for _, f := range p.Fulfillments {
		for _, i := range f.Info {
			if out.ExtEnvioID == "" {
				out.ExtEnvioID = strings.TrimSpace(i.Numero)
			}
		}
	}
	// O desconto do pedido (cupom, promoção) é rateado entre os itens: o total das mercadorias é o que o cliente pagou sem o frete.
	var bruto decimal.Decimal
	for _, i := range p.Itens.Nos {
		bruto = bruto.Add(i.Original.Loja.Valor.Mul(decimal.NewFromInt(int64(i.Qtd))))
	}
	fator := decimal.NewFromInt(1)
	if d := p.Descontos.Loja.Valor; d.IsPositive() && bruto.IsPositive() {
		fator = decimal.Zero // desconto de 100% (ou maior): as mercadorias saem a zero, nunca com preço negativo
		if d.LessThan(bruto) {
			fator = bruto.Sub(d).Div(bruto)
		}
	}
	var soma decimal.Decimal
	for _, i := range p.Itens.Nos {
		preco := i.Original.Loja.Valor.Mul(fator).Round(2)
		it := conector.ItemPedido{SKU: strings.TrimSpace(i.SKU), Titulo: i.Titulo, Qtd: i.Qtd, Preco: preco}
		if i.Produto != nil {
			it.AnuncioExtID = numeroDoID(i.Produto.ID)
		}
		if i.Variacao != nil {
			it.VariacaoExtID = numeroDoID(i.Variacao.ID)
		}
		out.Itens = append(out.Itens, it)
		soma = soma.Add(preco.Mul(decimal.NewFromInt(int64(i.Qtd))))
	}
	out.Total = soma.Round(2)
	out.Frete = decimal.Max(p.Frete.Loja.Valor.Round(2), decimal.Zero)
	if detalhado {
		nome := ""
		if p.Cliente != nil {
			nome = strings.TrimSpace(p.Cliente.Nome)
		}
		cli := conector.CompradorCanal{Nome: nome, Documento: p.documento(), Email: strings.TrimSpace(p.Email), Telefone: strings.TrimSpace(p.Telefone)}
		if e := p.Entrega; e != nil {
			if cli.Nome == "" {
				cli.Nome = strings.TrimSpace(e.Nome)
			}
			if cli.Telefone == "" {
				cli.Telefone = strings.TrimSpace(e.Telefone)
			}
			rua, num := separarNumero(e.Endereco1)
			cli.Endereco = conector.EnderecoCanal{CEP: br.Digits(e.CEP), Logradouro: rua, Numero: num, Complemento: strings.TrimSpace(e.Endereco2),
				Cidade: strings.TrimSpace(e.Cidade), UF: strings.ToUpper(strings.TrimSpace(strings.TrimPrefix(strings.ToUpper(e.UF), "BR-")))}
		}
		out.Comprador = cli.Nome
		switch len(cli.Documento) {
		case 11:
			cli.Tipo = "PF"
		case 14:
			cli.Tipo = "PJ"
		}
		out.Cliente = cli
	}
	return out
}

// ListarPedidos devolve os pedidos da loja alterados desde «desde» (resumo, sem comprador). O cursor é o endCursor da Shopify.
func (c *Conector) ListarPedidos(ctx context.Context, cr conector.Credencial, desde time.Time, cursor string) (conector.Pagina[conector.PedidoCanal], error) {
	if len(cursor) > 400 {
		return conector.Pagina[conector.PedidoCanal]{}, &conector.ErrRegra{Codigo: "cursor", Msg: "Cursor inválido."}
	}
	if desde.IsZero() {
		desde = c.agora().AddDate(0, 0, -30)
	}
	var cur any
	if cursor != "" {
		cur = cursor
	}
	var d struct {
		Pedidos struct {
			Pagina struct {
				Proxima bool   `json:"hasNextPage"`
				Cursor  string `json:"endCursor"`
			} `json:"pageInfo"`
			Nos []pedidoShop `json:"nodes"`
		} `json:"orders"`
	}
	vars := map[string]any{"n": 25, "c": cur, "q": "updated_at:>='" + desde.UTC().Format(time.RFC3339) + "'"}
	if err := c.graphql(ctx, cr, "Pedidos", consultaPedidos, vars, 400, &d); err != nil {
		return conector.Pagina[conector.PedidoCanal]{}, err
	}
	out := conector.Pagina[conector.PedidoCanal]{}
	for _, p := range d.Pedidos.Nos {
		out.Itens = append(out.Itens, p.paraNeutro(false))
	}
	if d.Pedidos.Pagina.Proxima && len(d.Pedidos.Nos) > 0 {
		out.Proximo = d.Pedidos.Pagina.Cursor
	}
	return out, nil
}

// ObterPedido busca um pedido com o comprador, o documento e o endereço de entrega.
func (c *Conector) ObterPedido(ctx context.Context, cr conector.Credencial, id string) (conector.PedidoCanal, error) {
	id = strings.TrimSpace(id)
	if !conector.IDSeguro(id) {
		return conector.PedidoCanal{}, &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "Pedido sem identificação na Shopify."}
	}
	var d struct {
		Pedido *pedidoShop `json:"order"`
	}
	if err := c.graphql(ctx, cr, "Pedido", consultaPedido, map[string]any{"id": globalID("Order", id)}, 60, &d); err != nil {
		return conector.PedidoCanal{}, err
	}
	if d.Pedido == nil {
		return conector.PedidoCanal{}, &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "A Shopify não encontrou o pedido."}
	}
	return d.Pedido.paraNeutro(true), nil
}

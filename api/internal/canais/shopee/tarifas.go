package shopee

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
)

// Detalhe de pagamento do pedido (tarifas e repasse, CV-11): https://open.shopee.com/documents/v2/v2.payment.get_escrow_detail?module=97&type=1
// (confirmar os campos no portal: o nome e o sinal de cada tarifa mudam entre regiões e versões).
const caminhoEscrow = "/api/v2/payment/get_escrow_detail"

type escrowShopee struct {
	Pedido string `json:"order_sn"`
	Renda  struct {
		Liquido      decimal.Decimal `json:"escrow_amount"`
		Comissao     decimal.Decimal `json:"commission_fee"`
		Servico      decimal.Decimal `json:"service_fee"`
		Transacao    decimal.Decimal `json:"seller_transaction_fee"`
		FreteReal    decimal.Decimal `json:"actual_shipping_fee"`
		DescFrete    decimal.Decimal `json:"shopee_shipping_rebate"`
		FretePago    decimal.Decimal `json:"buyer_paid_shipping_fee"`
		FreteReverso decimal.Decimal `json:"reverse_shipping_fee"`
	} `json:"order_income"`
	LiberadoEm int64 `json:"escrow_release_time"`
}

// ObterTarifas lê o detalhe de pagamento do pedido: comissão, taxas de serviço e de transação, o frete que o vendedor arca e o líquido a
// liberar. O pedido sem o detalhe (ainda não pago) volta com tudo zerado e Liberado falso.
func (c *Conector) ObterTarifas(ctx context.Context, cr conector.Credencial, pedidoExtID string) (conector.TarifasPedido, error) {
	pedidoExtID = strings.TrimSpace(pedidoExtID)
	if !conector.IDSeguro(pedidoExtID) {
		return conector.TarifasPedido{}, &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "Pedido sem identificação na Shopee."}
	}
	var e escrowShopee
	if err := c.chamar(ctx, cr, http.MethodGet, caminhoEscrow, url.Values{"order_sn": {pedidoExtID}}, nil, &e); err != nil {
		return conector.TarifasPedido{}, err
	}
	var out conector.TarifasPedido
	r := e.Renda
	out.Comissao = r.Comissao.Abs().Round(2)
	out.TarifaFixa = r.Servico.Abs().Add(r.Transacao.Abs()).Round(2)
	// O frete real menos o desconto da Shopee e o que o comprador pagou é o que sobra para o vendedor; o frete de devolução entra inteiro.
	if f := r.FreteReal.Abs().Sub(r.DescFrete.Abs()).Sub(r.FretePago.Abs()); f.IsPositive() {
		out.FreteVendedor = f
	}
	out.FreteVendedor = out.FreteVendedor.Add(r.FreteReverso.Abs()).Round(2)
	out.Liquido = r.Liquido.Round(2)
	if e.LiberadoEm > 0 {
		out.Liberado, out.LiberadoEm = true, time.Unix(e.LiberadoEm, 0).UTC()
	}
	return out, nil
}

var _ conector.ComTarifas = (*Conector)(nil)

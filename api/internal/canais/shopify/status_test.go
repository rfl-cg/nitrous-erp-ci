package shopify

import (
	"testing"
	"time"
)

// TEST-103: o statusNeutro da Shopify decide se o pedido vira cancelado, devolução, aguardando pagamento ou venda. Valores esperados
// derivados do significado de displayFinancialStatus e displayFulfillmentStatus da API GraphQL, não do código.
func TestStatusNeutroShopify(t *testing.T) {
	canc := time.Date(2026, 3, 4, 10, 0, 0, 0, time.UTC)
	casos := []struct {
		nome       string
		cancelado  *time.Time
		fin, envio string
		quer       string
	}{
		// precedência: cancelado_em preenchido vale sobre tudo
		{"cancelado sobre pago e enviado", &canc, "PAID", "FULFILLED", "cancelado"},
		{"cancelado sobre reembolsado", &canc, "REFUNDED", "", "cancelado"},
		{"cancelado sobre vazio", &canc, "", "", "cancelado"},

		{"anulado", nil, "VOIDED", "", "cancelado"},
		{"anulado vale sobre o envio", nil, "VOIDED", "FULFILLED", "cancelado"},
		{"expirado", nil, "EXPIRED", "", "invalido"},
		{"reembolsado", nil, "REFUNDED", "", "devolucao"},
		{"reembolsado em parte", nil, "PARTIALLY_REFUNDED", "", "devolucao"},
		{"devolução vale sobre o envio enviado", nil, "REFUNDED", "FULFILLED", "devolucao"},
		{"devolução em parte vale sobre o envio enviado", nil, "PARTIALLY_REFUNDED", "FULFILLED", "devolucao"},
		{"pendente", nil, "PENDING", "", "aguardando_pagamento"},
		{"pendente não vira enviado", nil, "PENDING", "FULFILLED", "aguardando_pagamento"},
		{"autorizado", nil, "AUTHORIZED", "", "confirmado"},
		{"pago em parte", nil, "PARTIALLY_PAID", "", "pago_parcial"},

		// pago: o envio decide o passo seguinte
		{"pago sem envio", nil, "PAID", "", "pago"},
		{"pago e não enviado", nil, "PAID", "UNFULFILLED", "pago"},
		{"pago e enviado", nil, "PAID", "FULFILLED", "enviado"},
		{"pago e em andamento", nil, "PAID", "IN_PROGRESS", "pronto_envio"},
		{"pago e aguardando separação", nil, "PAID", "PENDING_FULFILLMENT", "pronto_envio"},
		{"pago e agendado", nil, "PAID", "SCHEDULED", "pronto_envio"},
		{"pago e em espera", nil, "PAID", "ON_HOLD", "pago"},
		{"pago e devolvido ao estoque", nil, "PAID", "RESTOCKED", "pago"},
		{"pago e envio desconhecido", nil, "PAID", "NOVO_ESTADO", "pago"},

		// maiúsculas e espaços
		{"minúsculas", nil, "paid", "fulfilled", "enviado"},
		{"espaços nas pontas", nil, " Paid ", "\tIn_Progress ", "pronto_envio"},

		// vazio e desconhecido: nunca vira venda por engano
		{"tudo vazio", nil, "", "", "aguardando_pagamento"},
		{"financeiro desconhecido", nil, "NOVO_ESTADO", "FULFILLED", "aguardando_pagamento"},
		{"só espaços", nil, "  ", " ", "aguardando_pagamento"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			p := pedidoShop{CanceladoEm: c.cancelado, Financeiro: c.fin, Envio: c.envio}
			if got := statusNeutro(p); got != c.quer {
				t.Fatalf("statusNeutro(cancelado=%v, %q, %q) = %q, quero %q", c.cancelado != nil, c.fin, c.envio, got, c.quer)
			}
		})
	}
}

// ROB-111: o envio parcial vale o mesmo nos dois canais (a Nuvemshop trata partially_fulfilled como «enviado»; a tabela dela está em
// nuvemshop/status_test.go e segue igual). A Shopify continua sem «entregue»: a API de pedidos não informa a entrega, então DELIVERED
// segue «pago» até o canal informar.
func TestShopifyEnvioParcialIgualNuvemshop(t *testing.T) {
	casos := []struct{ envio, quer string }{
		{"PARTIALLY_FULFILLED", "enviado"},
		{" partially_fulfilled ", "enviado"},
		{"DELIVERED", "pago"},
	}
	for _, c := range casos {
		if got := statusNeutro(pedidoShop{Financeiro: "PAID", Envio: c.envio}); got != c.quer {
			t.Fatalf("PAID + %q = %q, quero %q", c.envio, got, c.quer)
		}
	}
	// o envio parcial só vale com o pagamento feito: pendente não vira enviado, devolução vale sobre o envio
	if got := statusNeutro(pedidoShop{Financeiro: "PENDING", Envio: "PARTIALLY_FULFILLED"}); got != "aguardando_pagamento" {
		t.Fatalf("PENDING + PARTIALLY_FULFILLED = %q", got)
	}
	if got := statusNeutro(pedidoShop{Financeiro: "REFUNDED", Envio: "PARTIALLY_FULFILLED"}); got != "devolucao" {
		t.Fatalf("REFUNDED + PARTIALLY_FULFILLED = %q", got)
	}
}

package nuvemshop

import "testing"

// TEST-103: o statusNeutro decide se o pedido do marketplace vira cancelado, devolução, aguardando pagamento ou venda. Os valores
// esperados vêm do significado de cada estado da Nuvemshop (status do pedido, status do pagamento, status do envio), não do código.
func TestStatusNeutroNuvemshop(t *testing.T) {
	casos := []struct {
		nome                     string
		status, pagamento, envio string
		quer                     string
	}{
		// precedência: pedido cancelado vale sobre qualquer pagamento ou envio
		{"cancelado sobre pago e entregue", "cancelled", "paid", "delivered", "cancelado"},
		{"cancelado sobre abandonado", "cancelled", "abandoned", "", "cancelado"},
		{"cancelado sobre devolução", "cancelled", "refunded", "", "cancelado"},
		{"cancelado com maiúsculas e espaços", "  CANCELLED ", "paid", "", "cancelado"},

		// pagamento sem envio
		{"pagamento abandonado", "open", "abandoned", "", "invalido"},
		{"pagamento anulado", "open", "voided", "", "cancelado"},
		{"reembolsado", "open", "refunded", "", "devolucao"},
		{"reembolsado em parte", "open", "partially_refunded", "", "devolucao"},
		{"devolução vale sobre o envio entregue", "closed", "refunded", "delivered", "devolucao"},
		{"devolução vale sobre o envio enviado", "closed", "partially_refunded", "shipped", "devolucao"},
		{"pendente", "open", "pending", "", "aguardando_pagamento"},
		{"pendente não vira enviado mesmo com envio", "open", "pending", "shipped", "aguardando_pagamento"},
		{"autorizado", "open", "authorized", "", "confirmado"},
		{"pago em parte", "open", "partially_paid", "", "pago_parcial"},
		{"pago sem envio", "open", "paid", "", "pago"},

		// pago: o envio decide o passo seguinte
		{"pago e entregue", "open", "paid", "delivered", "entregue"},
		{"pago e enviado", "open", "paid", "shipped", "enviado"},
		{"pago e despachado", "open", "paid", "fulfilled", "enviado"},
		{"pago e despachado em parte", "open", "paid", "partially_fulfilled", "enviado"},
		{"pago e embalado", "open", "paid", "packed", "pronto_envio"},
		{"pago e embalado em parte", "open", "paid", "partially_packed", "pronto_envio"},
		{"pago e não enviado", "open", "paid", "unpacked", "pago"},
		{"pago e envio desconhecido", "open", "paid", "algo_novo", "pago"},
		{"pedido arquivado e pago continua pago", "archived", "paid", "", "pago"},

		// maiúsculas e espaços
		{"pagamento em maiúsculas", "open", "PAID", "SHIPPED", "enviado"},
		{"espaços nas pontas", " open ", "  Paid ", " Delivered\t", "entregue"},

		// vazio e desconhecido: nunca vira venda por engano
		{"tudo vazio", "", "", "", "aguardando_pagamento"},
		{"pagamento desconhecido", "open", "novo_status_da_nuvemshop", "delivered", "aguardando_pagamento"},
		{"só espaços", "  ", "\t", " ", "aguardando_pagamento"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := statusNeutro(c.status, c.pagamento, c.envio); got != c.quer {
				t.Fatalf("statusNeutro(%q, %q, %q) = %q, quero %q", c.status, c.pagamento, c.envio, got, c.quer)
			}
		})
	}
}

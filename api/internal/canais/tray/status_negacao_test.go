package tray

import (
	"testing"
	"time"
)

// ROB-108 (corrige o defeito que o TEST-103 fixou: «Pagamento não aprovado», «Não confirmado» e «Não entregue» valiam o estado positivo): o nome do status da Tray vem do lojista e pode negar a palavra que o classifica. A palavra negada não conta: negar pagamento
// deixa o pedido aguardando pagamento (não lança estoque nem financeiro); negar entrega ou envio cai na data de pagamento.
func TestStatusNeutroTrayNegacao(t *testing.T) {
	pago := time.Date(2026, 5, 2, 14, 30, 0, 0, time.UTC)
	var semData time.Time
	casos := []struct {
		nome, status string
		pagoEm       time.Time
		quer         string
	}{
		// pagamento negado: nunca «pago», mesmo com data de pagamento
		{"pagamento não aprovado", "Pagamento não aprovado", semData, "aguardando_pagamento"},
		{"pagamento não aprovado com data", "Pagamento não aprovado", pago, "aguardando_pagamento"},
		{"não confirmado", "Não confirmado", semData, "aguardando_pagamento"},
		{"nao confirmado sem acento e em maiúsculas", "NAO CONFIRMADO", pago, "aguardando_pagamento"},
		{"não pago", "Não pago", pago, "aguardando_pagamento"},
		{"não foi aprovado", "Pagamento não foi aprovado", pago, "aguardando_pagamento"},
		{"ainda não confirmado", "Ainda não confirmado", pago, "aguardando_pagamento"},
		{"sem pagamento", "Sem pagamento", pago, "aguardando_pagamento"},
		{"pedido não está pago", "Pedido não está pago", pago, "aguardando_pagamento"},
		{"hífen", "Não-aprovado", pago, "aguardando_pagamento"},
		{"pronto para envio sem pagamento confirmado", "Pronto para envio, pagamento não aprovado", pago, "aguardando_pagamento"},
		{"a enviar não pago", "A ENVIAR - não pago", pago, "aguardando_pagamento"},
		{"pago mas não confirmado", "Pago, não confirmado", pago, "aguardando_pagamento"},

		// entrega e envio negados: não vira entregue nem enviado; vale a data de pagamento
		{"não entregue sem data", "Não entregue", semData, "aguardando_pagamento"},
		{"não entregue com data", "Não entregue", pago, "pago"},
		{"não enviado com data", "Não enviado", pago, "pago"},
		{"ainda não foi enviado", "Ainda não foi enviado", semData, "aguardando_pagamento"},
		{"não finalizado", "Não finalizado", pago, "pago"},

		// o que não é pagamento nem logística também não vira o estado positivo
		{"não cancelado", "Não cancelado", pago, "pago"},
		{"não recusado", "Não recusado", semData, "aguardando_pagamento"},

		// negação de outra palavra não muda o que o resto do nome diz
		{"enviado sem rastreio", "Enviado sem rastreio", pago, "enviado"},
		{"entregue sem assinatura", "Entregue sem assinatura", semData, "entregue"},
		{"cancelado e pagamento não aprovado", "Cancelado, pagamento não aprovado", semData, "cancelado"},
		{"recusado vale sobre pagamento negado", "Pagamento não aprovado - recusado", semData, "invalido"},
		{"a enviar sem nota", "A ENVIAR sem nota", pago, "pronto_envio"},
		{"aguardando pagamento não aprovado", "Aguardando, não aprovado", pago, "aguardando_pagamento"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := statusNeutro(c.status, c.pagoEm); got != c.quer {
				t.Fatalf("statusNeutro(%q, pago=%v) = %q, quero %q", c.status, !c.pagoEm.IsZero(), got, c.quer)
			}
		})
	}
}

package tray

import (
	"testing"
	"time"
)

// TEST-103: o statusNeutro da Tray lê o NOME do status (o lojista o configura) pelas palavras; sem palavra conhecida vale a data de
// pagamento. A data é fixa: o teste não depende do relógio.
func TestStatusNeutroTray(t *testing.T) {
	pago := time.Date(2026, 5, 2, 14, 30, 0, 0, time.UTC)
	var semData time.Time
	casos := []struct {
		nome, status string
		pagoEm       time.Time
		quer         string
	}{
		// cancelamento primeiro
		{"cancelado", "Cancelado", semData, "cancelado"},
		{"cancelado vale sobre a data de pagamento", "CANCELADO", pago, "cancelado"},
		{"devolução cancelada fica cancelada", "Devolução cancelada", semData, "cancelado"},

		// devolução
		{"devolvido", "Devolvido", semData, "devolucao"},
		{"estornado", "Estornado", pago, "devolucao"},
		{"reembolsado", "Reembolsado", semData, "devolucao"},
		{"chargeback", "Chargeback", semData, "devolucao"},

		// pagamento recusado
		{"recusado", "Pagamento recusado", semData, "invalido"},
		{"negado", "Negado", semData, "invalido"},
		{"expirado", "Expirado", semData, "invalido"},
		{"fraude", "Suspeita de fraude", semData, "invalido"},
		{"reprovado", "Reprovado", semData, "invalido"},

		// entrega e envio
		{"entregue", "Entregue", semData, "entregue"},
		{"finalizado", "FINALIZADO", pago, "entregue"},
		{"concluído com acento", "Concluído", semData, "entregue"},
		{"enviado", "Enviado", pago, "enviado"},
		{"em transporte", "Em transporte", semData, "enviado"},
		{"despachado", "Despachado", semData, "enviado"},
		{"postado", "Postado nos Correios", semData, "enviado"},
		{"a caminho", "A caminho", semData, "enviado"},
		{"entregue vale sobre enviado", "Enviado e entregue", semData, "entregue"},

		// pronto para envio
		{"a enviar em maiúsculas", "A ENVIAR", pago, "pronto_envio"},
		{"a enviar com espaços", "  a enviar  ", pago, "pronto_envio"},
		{"separando", "Separando pedido", pago, "pronto_envio"},
		{"pronto", "Pronto para retirada", pago, "pronto_envio"},
		{"preparando", "Preparando", pago, "pronto_envio"},
		{"embalado", "Embalado", pago, "pronto_envio"},
		{"aguardando envio vale sobre aguardando", "Aguardando envio", pago, "pronto_envio"},
		{"aguardando retirada", "Aguardando retirada", pago, "pronto_envio"},

		// aguardando pagamento
		{"aguardando pagamento", "Aguardando pagamento", semData, "aguardando_pagamento"},
		{"aguardando pagamento ignora a data", "Aguardando pagamento", pago, "aguardando_pagamento"},
		{"pendente", "Pendente", semData, "aguardando_pagamento"},
		{"aberto", "Pedido em aberto", semData, "aguardando_pagamento"},
		{"análise com acento", "Em análise", semData, "aguardando_pagamento"},
		{"não pago com acento", "Não pago", pago, "aguardando_pagamento"},

		// pago
		{"pago em parte", "Pago parcialmente", semData, "pago_parcial"},
		{"pago", "Pago", semData, "pago"},
		{"pagamento aprovado", "Pagamento aprovado", semData, "pago"},
		{"confirmado", "Confirmado", semData, "pago"},

		// sem palavra conhecida: vale a data de pagamento
		{"vazio sem data", "", semData, "aguardando_pagamento"},
		{"vazio com data", "", pago, "pago"},
		{"só espaços sem data", "   ", semData, "aguardando_pagamento"},
		{"desconhecido sem data", "Em montagem", semData, "aguardando_pagamento"},
		{"desconhecido com data", "Em montagem", pago, "pago"},
		{"pagamento sozinho sem data", "Pagamento", semData, "aguardando_pagamento"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := statusNeutro(c.status, c.pagoEm); got != c.quer {
				t.Fatalf("statusNeutro(%q, pago=%v) = %q, quero %q", c.status, !c.pagoEm.IsZero(), got, c.quer)
			}
		})
	}
}

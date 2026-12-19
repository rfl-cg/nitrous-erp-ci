package ml

import (
	"encoding/json"
	"testing"
	"time"
)

// ROB-111: o mapa statusPedido e o paraNeutro do pedido do Mercado Livre não tinham teste. Valores esperados do significado dos
// estados da API de pedidos do Mercado Livre, não do código.
func TestStatusPedidoML(t *testing.T) {
	casos := []struct{ nome, status, quer string }{
		{"pago", "paid", "pago"},
		{"confirmado", "confirmed", "confirmado"},
		{"pagamento exigido", "payment_required", "aguardando_pagamento"},
		{"pagamento em processo", "payment_in_process", "aguardando_pagamento"},
		{"pago em parte", "partially_paid", "pago_parcial"},
		{"cancelado", "cancelled", "cancelado"},
		{"inválido", "invalid", "invalido"},
		{"maiúsculas", "PAID", "pago"},
		{"espaços nas pontas", "  Cancelled\t", "cancelado"},
		{"desconhecido volta em minúsculas", " NOVO_Estado ", "novo_estado"},
		{"vazio", "", ""},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := (pedidoML{Status: c.status}).paraNeutro().Status; got != c.quer {
				t.Fatalf("status %q = %q, quero %q", c.status, got, c.quer)
			}
		})
	}
}

func TestPedidoMLPagamentoAprovado(t *testing.T) {
	var p pedidoML
	// um pagamento recusado não soma frete nem fixa a data; os aprovados somam o frete e valem a menor data de aprovação
	err := json.Unmarshal([]byte(`{"id":1,"status":"paid","payments":[
		{"id":10,"status":"approved","shipping_cost":"10.50","date_approved":"2026-03-05T12:00:00Z"},
		{"id":11,"status":"rejected","shipping_cost":"99","date_approved":"2026-03-01T12:00:00Z"},
		{"id":12,"status":"approved","shipping_cost":"4.50","date_approved":"2026-03-04T09:30:00Z"},
		{"id":13,"status":"","shipping_cost":"1","date_approved":"2026-03-06T00:00:00Z"}]}`), &p)
	if err != nil {
		t.Fatal(err)
	}
	out := p.paraNeutro()
	if got := out.Frete.String(); got != "16" {
		t.Fatalf("frete = %s, quero 16 (10,50 + 4,50 + 1; o recusado fica de fora)", got)
	}
	if quer := time.Date(2026, 3, 4, 9, 30, 0, 0, time.UTC); !out.PagoEm.Equal(quer) {
		t.Fatalf("PagoEm = %v, quero %v (a menor data de aprovação)", out.PagoEm, quer)
	}
	if len(out.PagamentoIDs) != 4 {
		t.Fatalf("PagamentoIDs = %v: todos os pagamentos entram, aprovados ou não", out.PagamentoIDs)
	}
	// sem pagamento aprovado, não há data de pagamento
	var sem pedidoML
	if err := json.Unmarshal([]byte(`{"id":2,"status":"payment_required","payments":[{"id":20,"status":"pending","date_approved":"2026-03-01T00:00:00Z"}]}`), &sem); err != nil {
		t.Fatal(err)
	}
	if o := sem.paraNeutro(); !o.PagoEm.IsZero() || !o.Frete.IsZero() {
		t.Fatalf("pagamento pendente: PagoEm=%v Frete=%s, quero zero", o.PagoEm, o.Frete)
	}
}

func TestEstadoAnuncioML(t *testing.T) {
	casos := []struct{ in, quer string }{
		{"active", "ativo"}, {"paused", "pausado"}, {"closed", "encerrado"}, {"under_review", "em_revisao"},
		{"inactive", "inativo"}, {"payment_required", "pagamento_pendente"}, {"not_yet_active", "inativo"},
		{"ACTIVE", "ativo"}, {"  Paused ", "pausado"},
		{" NOVO_Estado ", "novo_estado"}, {"", ""}, {"  ", ""},
	}
	for _, c := range casos {
		if got := estadoAnuncio(c.in); got != c.quer {
			t.Fatalf("estadoAnuncio(%q) = %q, quero %q", c.in, got, c.quer)
		}
	}
}

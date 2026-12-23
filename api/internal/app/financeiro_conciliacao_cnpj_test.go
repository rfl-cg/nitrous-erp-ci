package app_test

import "testing"

func TestConciliacaoCNPJAlfanumerico(t *testing.T) {
	for _, pago := range []bool{false, true} {
		t.Run(map[bool]string{false: "aberto", true: "baixado"}[pago], func(t *testing.T) {
			h := setup(t)
			c, _ := h.empresa("Conciliacao alfa")
			b := montarFin(t, c)
			r := c.do("POST", "/v1/clientes", clientePJ("12abc34501de35", "Cliente alfa"))
			expect(t, r, 201)
			pessoa := r.M()["id"].(string)
			r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"descricao": "Venda sem nome", "valor": "100,00", "vencimento": "2026-11-07", "pessoa_id": pessoa, "pago": pago, "data_pagamento": "2026-11-07"}))
			expect(t, r, 201)
			id := r.M()["id"].(string)
			r = c.enviarOFX("/v1/financeiro/extratos", b.conta, "alfa.ofx", sgmlOFX("00056789-0", lancOFX{"20261107", "100.00", "ALFA", "PIX 12.ABC.345/01DE-35"}))
			expect(t, r, 201)
			l := linhasDe(t, c, r.M()["extrato_id"].(string))["ALFA"]
			if l.Sugestao == nil || l.Sugestao.LancamentoID != id || l.Sugestao.Regra != "cpf_cnpj" || l.Sugestao.Pontos != 98 {
				t.Fatalf("CNPJ nao casou: %+v", l.Sugestao)
			}
		})
	}
}

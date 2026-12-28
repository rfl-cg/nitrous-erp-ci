package app_test

import (
	"context"
	"testing"
	"time"
)

// FIN-12: o vencimento da condição que cai em fim de semana ou feriado (manter, próximo dia útil, dia útil anterior).

func vencimentoSimulado(t *testing.T, c *client, cond, emissao string) (venc, movidoDe string) {
	t.Helper()
	r := c.do("POST", "/v1/financeiro/condicoes-pagamento/simulacao", map[string]any{"condicao_id": cond, "valor": "100.00", "emissao": emissao})
	expect(t, r, 200)
	var s struct {
		Parcelas []struct {
			Vencimento string  `json:"vencimento"`
			MovidoDe   *string `json:"movido_de"`
		} `json:"parcelas"`
	}
	r.JSON(&s)
	if len(s.Parcelas) != 1 {
		t.Fatalf("simulação: %s", r.Body)
	}
	if s.Parcelas[0].MovidoDe != nil {
		movidoDe = *s.Parcelas[0].MovidoDe
	}
	return s.Parcelas[0].Vencimento, movidoDe
}

func TestCondicoesAjusteVencimentoDiaUtil(t *testing.T) {
	h := setup(t)
	l := novoCenarioLojas(t, h, "Condicoes Dia Util")
	ctx := context.Background()
	// a loja A é da Bahia (2 de julho é feriado); a B não tem linha fiscal: só os feriados nacionais
	if _, err := h.db.Sys.Exec(ctx, `UPDATE fiscal_lojas SET uf = 'BA' WHERE loja_id = $1`, l.lojaA); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `DELETE FROM fiscal_lojas WHERE loja_id = $1`, l.lojaB); err != nil {
		t.Fatal(err)
	}

	// grava, lê e duplica carregando o ajuste; sem informar, fica «manter»
	manter := criarCond(t, l.admin, condBody("À vista manter", nil, pcEmissao(0, "100")))
	prox := criarCond(t, l.admin, condBody("À vista próximo útil", map[string]any{"ajuste_vencimento": "proximo_dia_util"}, pcEmissao(0, "100")))
	ant := criarCond(t, l.admin, condBody("À vista anterior útil", map[string]any{"ajuste_vencimento": "dia_util_anterior"}, pcEmissao(0, "100")))
	for id, esperado := range map[string]string{manter: "manter", prox: "proximo_dia_util", ant: "dia_util_anterior"} {
		r := l.admin.do("GET", "/v1/financeiro/condicoes-pagamento/"+id, nil)
		expect(t, r, 200)
		if got := r.M()["ajuste_vencimento"]; got != esperado {
			t.Fatalf("ajuste lido %v, esperado %s", got, esperado)
		}
	}
	r := l.admin.do("POST", "/v1/financeiro/condicoes-pagamento/"+prox+"/duplicar", nil)
	expect(t, r, 200)
	if r.M()["ajuste_vencimento"] != "proximo_dia_util" {
		t.Fatalf("a cópia perdeu o ajuste: %s", r.Body)
	}
	r = l.admin.do("PUT", "/v1/financeiro/condicoes-pagamento/"+manter, condBody("À vista manter", map[string]any{"ajuste_vencimento": "dia_util_anterior"}, pcEmissao(0, "100")))
	expect(t, r, 200)
	if r.M()["ajuste_vencimento"] != "dia_util_anterior" {
		t.Fatalf("edição não gravou o ajuste: %s", r.Body)
	}
	expect(t, l.admin.do("POST", "/v1/financeiro/condicoes-pagamento", condBody("Ajuste inválido", map[string]any{"ajuste_vencimento": "qualquer"}, pcEmissao(0, "100"))), 422)

	// a UF vem da loja (a simulação usa a loja ativa): 2/7/2026 é quinta; feriado na Bahia, dia útil nas demais
	if v, m := vencimentoSimulado(t, l.admin, prox, "2026-07-02"); v != "2026-07-03" || m != "2026-07-02" {
		t.Fatalf("loja da Bahia: vencimento %s, movido de %q", v, m)
	}
	if v, m := vencimentoSimulado(t, l.adminB, prox, "2026-07-02"); v != "2026-07-02" || m != "" {
		t.Fatalf("loja sem linha fiscal usa só os feriados nacionais: vencimento %s, movido de %q", v, m)
	}
	// sábado de prazo zero: o dia útil anterior ficaria antes da emissão, então vale o próximo
	if v, m := vencimentoSimulado(t, l.admin, ant, "2026-11-21"); v != "2026-11-23" || m != "2026-11-21" {
		t.Fatalf("anterior não antecede a emissão: %s, movido de %q", v, m)
	}

	// um chamador real: a conta a pagar parcelada pela condição já nasce com a data ajustada, e «manter» segue igual
	fin := montarFin(t, l.admin)
	pagar := func(cond string) string {
		body := fin.pagar(map[string]any{"competencia": "2026-07-02", "vencimento": "2026-07-02", "valor": "100,00", "parcelamento": map[string]any{"condicao_pagamento_id": cond}})
		expect(t, l.admin.do("POST", "/v1/financeiro/contas-a-pagar", body), 201)
		var d time.Time
		if err := h.db.Sys.QueryRow(ctx, `SELECT vencimento FROM lancamentos ORDER BY created_at DESC LIMIT 1`).Scan(&d); err != nil {
			t.Fatal(err)
		}
		return d.Format(time.DateOnly)
	}
	if v := pagar(prox); v != "2026-07-03" {
		t.Fatalf("conta a pagar pela condição (Bahia): vencimento %s", v)
	}
	semAjuste := criarCond(t, l.admin, condBody("À vista igual", nil, pcEmissao(0, "100")))
	if v := pagar(semAjuste); v != "2026-07-02" {
		t.Fatalf("«manter» mudou a data: %s", v)
	}
}

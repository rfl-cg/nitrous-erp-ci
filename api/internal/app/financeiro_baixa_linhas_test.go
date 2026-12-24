package app_test

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/google/uuid"
)

// YT-02 (antecipa a OE-29): tarifa, juros e desconto da baixa (e do lançamento avulso já pago) com conta do plano e centro próprios.
// Tudo em maio de 2020, para não depender do relógio.
func TestBaixaLinhasClassificadas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Baixa Linhas")
	b := montarFin(t, c)
	var combustivel string // 1.1.4, ligada a "Despesas operacionais"; a conta principal (1.1.1) fica em "Despesas administrativas"
	for _, p := range lista(t, c, "/v1/financeiro/plano-contas") {
		if p["codigo"] == "1.1.4" {
			combustivel = p["id"].(string)
		}
	}
	dre := func(extra string) map[string]any {
		t.Helper()
		r := c.do("GET", "/v1/financeiro/dre?de=2020-05&ate=2020-05"+extra, nil)
		expect(t, r, 200)
		return r.M()
	}
	novo := func(tipo, valor string) string {
		t.Helper()
		m := b.pagar(map[string]any{"competencia": "2020-05-02", "vencimento": "2020-05-20", "valor": valor})
		if tipo == "receber" {
			m = b.receber(map[string]any{"competencia": "2020-05-02", "vencimento": "2020-05-20", "valor": valor})
		}
		r := c.do("POST", "/v1/financeiro/contas-a-"+tipo, m)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	// o fluxo de caixa de junho abre com o saldo anterior: o efeito líquido das baixas de maio (o resto do fluxo é por vencimento)
	abertura := func() float64 {
		t.Helper()
		cart := c.do("GET", "/v1/financeiro/fluxo-de-caixa?de=2020-06-01&ate=2020-06-30", nil).M()["cartoes"].(map[string]any)
		v, _ := strconv.ParseFloat(cart["saldo_anterior"].(string), 64)
		return v
	}
	abertura0 := abertura()
	saldo0, _ := strconv.ParseFloat(contaSaldo(t, c, b.conta), 64)
	delta := func(quer string) {
		t.Helper()
		a, _ := strconv.ParseFloat(contaSaldo(t, c, b.conta), 64)
		if got := fmt.Sprintf("%.2f", a-saldo0); got != quer {
			t.Fatalf("o saldo da conta mexeu %s, esperava %s", got, quer)
		}
	}
	baixa := func(tipo, id string, corpo map[string]any) resp {
		t.Helper()
		return c.do("POST", "/v1/financeiro/contas-a-"+tipo+"/"+id+"/baixas", corpo)
	}

	// --- pagar 100 com tarifa 10 classificada: saem 110, a DRE separa as duas coisas ---
	p1 := novo("pagar", "100,00")
	r := baixa("pagar", p1, map[string]any{"data": "2020-05-10", "tarifa": "10,00", "tarifa_plano_conta_id": combustivel, "tarifa_centro_custo_id": b.centro})
	expect(t, r, 200)
	bx := r.M()["baixas"].([]any)[0].(map[string]any)
	if bx["efeito"] != "110.00" || bx["tarifa_plano_conta_id"] != combustivel || bx["tarifa_centro_custo_id"] != b.centro || bx["tarifa_plano_nome"] == "" {
		t.Fatalf("baixa: %v", bx)
	}
	delta("-110.00")
	d := dre("")
	confereLinha(t, d, "Despesas administrativas", 2, "-100.00")
	confereLinha(t, d, "Despesas operacionais", 2, "-10.00")
	confereLinha(t, d, "Taxas/tarifas bancárias", 2, "0.00") // a padrão não recebe o que foi classificado
	if d["resultado"] != "-110.00" {
		t.Fatalf("resultado %v", d["resultado"])
	}
	confereLinha(t, dre("&buscar_por=competencia"), "Despesas operacionais", 2, "-10.00")
	// o centro de custo da linha vale no filtro da DRE
	confereLinha(t, dre("&centro_custo_id="+b.centro), "Despesas operacionais", 2, "-10.00")
	confereLinha(t, dre("&centro_custo_id="+b.centro), "Despesas administrativas", 2, "0.00")
	// fluxo de caixa: o que saiu é o líquido
	if got := abertura() - abertura0; fmt.Sprintf("%.2f", got) != "-110.00" {
		t.Fatalf("fluxo de caixa: a abertura de junho mexeu %.2f, esperava -110,00", got)
	}

	// estorno: o saldo e a DRE voltam a zero
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+p1+"/cancelar-confirmacao", map[string]any{}), 200)
	delta("0.00")
	if d := dre(""); d["resultado"] != "0.00" {
		t.Fatalf("depois do estorno: %v", d["resultado"])
	}
	if got := abertura() - abertura0; fmt.Sprintf("%.2f", got) != "0.00" {
		t.Fatalf("fluxo de caixa depois do estorno: a abertura mexeu %.2f", got)
	}

	// --- sem classificar: tudo como sempre foi (categoria padrão) ---
	p2 := novo("pagar", "100,00")
	expect(t, baixa("pagar", p2, map[string]any{"data": "2020-05-11", "tarifa": "4,00", "juros": "3,00", "desconto": "2,00"}), 200)
	delta("-105.00") // 100 + 3 - 2 + 4
	d = dre("")
	confereLinha(t, d, "Taxas/tarifas bancárias", 2, "-4.00")
	confereLinha(t, d, "Juros/multas pagos", 2, "-3.00")
	confereLinha(t, d, "Descontos recebidos", 2, "2.00")

	// --- conta a receber: juros e multa, desconto e tarifa, cada um na sua conta ---
	r1 := novo("receber", "200,00")
	// juros recebidos são receita (conta de recebimento); desconto concedido e tarifa são despesa (contas de pagamento)
	expect(t, baixa("receber", r1, map[string]any{"data": "2020-05-12", "juros": "6,00", "multa": "4,00", "desconto": "20,00", "tarifa": "1,00",
		"juros_plano_conta_id": b.receita, "desconto_plano_conta_id": combustivel, "desconto_centro_custo_id": b.centro, "tarifa_plano_conta_id": b.despesa2}), 200)
	delta("84.00") // -105 + (200 + 6 + 4 - 20 - 1)
	d = dre("")
	confereLinha(t, d, "Receitas de vendas", 2, "210.00")    // 200 do título + 10 de juros e multa na conta escolhida
	confereLinha(t, d, "Despesas operacionais", 2, "-20.00") // o desconto concedido
	confereLinha(t, d, "Juros/multas recebidos", 2, "0.00")
	if d["resultado"] != "84.00" || d["fora_dre_total"] != "0.00" {
		t.Fatalf("o resultado tem de bater com o caixa: %v (fora %v)", d["resultado"], d["fora_dre_total"])
	}
	confereLinha(t, dre("&centro_custo_id="+b.centro), "Despesas operacionais", 2, "-20.00")
	if got := abertura() - abertura0; fmt.Sprintf("%.2f", got) != "84.00" {
		t.Fatalf("fluxo de caixa: a abertura de junho mexeu %.2f, esperava 84,00", got)
	}

	// --- validações ---
	p3 := novo("pagar", "50,00")
	for nome, corpo := range map[string]map[string]any{
		"plano sem valor na linha":               {"tarifa_plano_conta_id": combustivel},
		"centro sem plano":                       {"tarifa": "1,00", "tarifa_centro_custo_id": b.centro},
		"tarifa em conta de recebimento":         {"tarifa": "1,00", "tarifa_plano_conta_id": b.receita},
		"desconto a pagar em conta de pagamento": {"desconto": "1,00", "desconto_plano_conta_id": combustivel},
		"plano que não existe":                   {"tarifa": "1,00", "tarifa_plano_conta_id": uuid.NewString()},
		"centro que não existe":                  {"tarifa": "1,00", "tarifa_plano_conta_id": combustivel, "tarifa_centro_custo_id": uuid.NewString()},
	} {
		if r := baixa("pagar", p3, corpo); r.Status != 422 {
			t.Errorf("%s: esperava 422, veio %d: %s", nome, r.Status, r.Body)
		}
	}
	// ids de outra empresa (conta do plano e centro de custo) não valem
	c2, _ := h.empresa("Fin Baixa Linhas B")
	b2 := montarFin(t, c2)
	var combustivel2 string
	for _, p := range lista(t, c2, "/v1/financeiro/plano-contas") {
		if p["codigo"] == "1.1.4" {
			combustivel2 = p["id"].(string)
		}
	}
	if r := baixa("pagar", p3, map[string]any{"tarifa": "1,00", "tarifa_plano_conta_id": combustivel2}); r.Status != 422 {
		t.Errorf("plano de outra empresa: esperava 422, veio %d: %s", r.Status, r.Body)
	}
	if r := baixa("pagar", p3, map[string]any{"tarifa": "1,00", "tarifa_plano_conta_id": combustivel, "tarifa_centro_custo_id": b2.centro}); r.Status != 422 {
		t.Errorf("centro de outra empresa: esperava 422, veio %d: %s", r.Status, r.Body)
	}
	delta("84.00") // nada disso baixou

	// --- lançamento avulso já pago: pagar 100 com tarifa 10 sai 110 e a tarifa vai para a DRE ---
	avulso := b.pagar(map[string]any{"competencia": "2020-05-15", "vencimento": "2020-05-15", "valor": "100,00", "pago": true, "data_pagamento": "2020-05-15",
		"baixa": map[string]any{"tarifa": "10,00", "tarifa_plano_conta_id": combustivel}})
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", avulso)
	expect(t, r, 201)
	if r.M()["status"] != "confirmado" || r.M()["baixas"].([]any)[0].(map[string]any)["efeito"] != "110.00" {
		t.Fatalf("avulso pago: %v", r.M())
	}
	delta("-26.00") // 84 - 110
	confereLinha(t, dre(""), "Despesas operacionais", 2, "-30.00")
	// sem pago, as linhas do pagamento não fazem sentido
	avulso["pago"], avulso["data_pagamento"] = false, nil
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", avulso), 422)
	delta("-26.00")
}

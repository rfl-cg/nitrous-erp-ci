package app_test

import (
	"os"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// CON-01d: conciliação de cartões do PagSeguro (PagBank). O mesmo motor da Stone, da Cielo e da Rede (importação idempotente, casamento
// por valor e data, repasse × extrato, estorno), agora com o Extrato Eletrônico EDI (JSON da API) sintético do pacote
// adquirentes/pagseguro. Nada aqui chama o PagBank.

const (
	txVistaPS = "AA000000000000000000000000000001" // Visa à vista, 100,00 (PED-1001)
	txParcPS  = "AA000000000000000000000000000002" // Mastercard 3x de 100,00
	txDebPS   = "AA000000000000000000000000000003" // Visa débito, 50,00
	txUnicoPS = "AA000000000000000000000000000004" // Elo 3x de 50,00, recebimento único
	txAntPS   = "AA000000000000000000000000000005" // Elo à vista, 200,00, antecipada
)

func lerFixturePS(t *testing.T, nome string) []byte {
	t.Helper()
	b, err := os.ReadFile("../adquirentes/pagseguro/testdata/" + nome)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (e cartaoEnv) importarPS(t *testing.T, nome string) map[string]any {
	t.Helper()
	r := e.c.upload("/v1/financeiro/cartoes/adquirentes/pagseguro/arquivo", nome, lerFixturePS(t, nome))
	expect(t, r, 201)
	return r.M()
}

func contarPS(t *testing.T, e cartaoEnv, tabela string) int {
	t.Helper()
	q := `SELECT count(*) FROM ` + tabela + ` WHERE adquirente = 'pagseguro'`
	switch tabela {
	case "cartao_parcelas":
		q = `SELECT count(*) FROM cartao_parcelas p JOIN cartao_transacoes t ON t.id = p.transacao_id WHERE t.adquirente = 'pagseguro'`
	case "cartao_eventos":
		q = `SELECT count(*) FROM cartao_eventos p JOIN cartao_transacoes t ON t.id = p.transacao_id WHERE t.adquirente = 'pagseguro'`
	}
	return contar(t, e.h, q)
}

func (e cartaoEnv) repassesPS(t *testing.T) []map[string]any {
	t.Helper()
	r := e.c.do("GET", "/v1/financeiro/cartoes/repasses?adquirente=pagseguro", nil)
	expect(t, r, 200)
	var out []map[string]any
	for _, x := range r.M()["items"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

// Vendas (transacional), depois o pagamento (financeiro) e o cashout: a venda é completada, a parcela certa é paga e nada se repete.
func TestCartoesPagSeguroImportacaoIdempotente(t *testing.T) {
	e := montarCartoes(t, "Cartoes PS Importa")
	r := e.importarPS(t, "transacional.json")
	if r["adquirente"] != "pagseguro" || r["transacoes"] != 5.0 || r["novas"] != 5.0 || r["parcelas"] != 9.0 || r["repetido"] == true {
		t.Fatalf("transacional: %v", r)
	}
	if contarPS(t, e, "cartao_transacoes") != 5 || contarPS(t, e, "cartao_parcelas") != 9 || contarPS(t, e, "cartao_arquivos") != 1 {
		t.Fatal("contagem depois das vendas")
	}
	p := e.parcela(t, txVistaPS, 1)
	if p["situacao"] != "prevista" || p["bandeira"] != "Visa" || p["metodo"] != "credito" || p["autorizacao"] != "A10001" || p["ref_externa"] != "PED-1001" || p["valor_liquido"] != "97.50" {
		t.Fatalf("à vista prevista: %v", p)
	}
	if d := e.parcela(t, txDebPS, 1); d["metodo"] != "debito" || d["valor_liquido"] != "49.50" {
		t.Fatalf("débito: %v", d)
	}
	// o mesmo arquivo de novo: nada muda
	if r = e.importarPS(t, "transacional.json"); r["repetido"] != true || contarPS(t, e, "cartao_parcelas") != 9 {
		t.Fatalf("repetido: %v", r)
	}
	// o financeiro paga três parcelas (à vista, 1ª do parcelado e as 3 do recebimento único) e a Mastercard 2 e 3 seguem previstas
	r = e.importarPS(t, "financeiro.json")
	if r["novas"] != 0.0 || r["atualizadas"] != 3.0 || r["pagamentos"] != 0.0 {
		t.Fatalf("financeiro: %v", r)
	}
	for _, c := range []struct {
		nsu string
		n   int
	}{{txVistaPS, 1}, {txParcPS, 1}, {txUnicoPS, 1}, {txUnicoPS, 2}, {txUnicoPS, 3}} {
		if p := e.parcela(t, c.nsu, c.n); p["situacao"] != "paga" || p["pago_em"] != "2026-12-16" || p["pagamento_chave"] != "CO-20261216" {
			t.Fatalf("%s/%d paga: %v", c.nsu, c.n, p)
		}
	}
	if p := e.parcela(t, txParcPS, 2); p["situacao"] != "prevista" {
		t.Fatalf("2ª parcela segue prevista: %v", p)
	}
	// o cashout traz o depósito do dia, uma vez só
	r = e.importarPS(t, "cashouts.json")
	if r["pagamentos"] != 1.0 {
		t.Fatalf("cashout: %v", r)
	}
	e.importarPS(t, "financeiro.json")
	e.importarPS(t, "cashouts.json")
	if contarPS(t, e, "cartao_transacoes") != 5 || contarPS(t, e, "cartao_parcelas") != 9 || contarPS(t, e, "cartao_pagamentos") != 1 || contarPS(t, e, "cartao_arquivos") != 2+1 {
		t.Fatalf("repetir não pode duplicar: arquivos=%d", contarPS(t, e, "cartao_arquivos"))
	}
	// antecipação: o pagamento chega antes da data prevista, com a taxa da antecipação separada
	e.importarPS(t, "antecipacao.json")
	if p := e.parcela(t, txAntPS, 1); p["situacao"] != "paga" || p["antecipada"] != true || p["pago_em"] != "2026-11-17" || p["valor_liquido"] != "191.10" || p["taxa_antecipacao"] != "3.90" {
		t.Fatalf("antecipada: %v", p)
	}
	// os outros adquirentes não enxergam nada do PagSeguro
	for _, adq := range []string{"stone", "cielo", "rede"} {
		if n := len(e.parcelas(t, "adquirente="+adq)); n != 0 {
			t.Fatalf("%s enxerga %d parcela(s) do PagSeguro", adq, n)
		}
	}
	// arquivo que não é do PagBank: erro em português, nada gravado
	rb := e.c.upload("/v1/financeiro/cartoes/adquirentes/pagseguro/arquivo", "lixo.json", []byte(`{"Conciliation":{}}`))
	expect(t, rb, 422)
	if !strings.Contains(string(rb.Body), "Extrato Eletrônico EDI do PagBank") {
		t.Fatalf("mensagem: %s", rb.Body)
	}
}

// Casamento por valor e data com as contas a receber, e a linha sem par.
func TestCartoesPagSeguroCasamento(t *testing.T) {
	e := montarCartoes(t, "Cartoes PS Casa")
	lVista := e.conta(t, e.credito, "Venda PED-1001", "100,00", "2026-12-16")
	lParc1 := e.conta(t, e.credito, "Venda B 1/3", "100,00", "2026-12-16")
	lDeb := e.conta(t, e.debito, "Venda balcão", "50,00", "2026-11-17")
	cfg := e.c.do("PUT", "/v1/financeiro/cartoes/adquirentes/pagseguro/config", map[string]any{"tolerancia_dias": 3, "tolerancia_valor": "0,05"})
	expect(t, cfg, 200)
	r := e.importarPS(t, "transacional.json")
	if r["casadas_contas"] != 3.0 {
		t.Fatalf("casadas: %v", r)
	}
	ligada := func(nsu string, n int) (string, string) {
		p := e.parcela(t, nsu, n)
		id, _ := p["lancamento_id"].(string)
		cas, _ := p["casamento"].(string)
		return id, cas
	}
	if id, como := ligada(txVistaPS, 1); id != lVista || como != "autorizacao" {
		t.Fatalf("pelo código do pedido: %s %s", id, como)
	}
	if id, como := ligada(txParcPS, 1); id != lParc1 || como != "valor_data" {
		t.Fatalf("valor e data: %s %s", id, como)
	}
	if id, como := ligada(txDebPS, 1); id != lDeb || como != "valor_data" {
		t.Fatalf("débito: %s %s", id, como)
	}
	// linha sem par: as parcelas sem conta a receber ficam à vista, para ligar à mão
	sem := e.parcelas(t, "adquirente=pagseguro&conta=sem_conta&situacao=prevista&per_page=50")
	if len(sem) != 6 { // 2 do parcelado, 3 do recebimento único e a do Elo à vista
		t.Fatalf("sem conta: %d", len(sem))
	}
	if id, _ := ligada(txUnicoPS, 1); id != "" {
		t.Fatalf("sem conta a receber igual, a parcela fica solta: %s", id)
	}
}

// Repasse × extrato do banco: concilia o depósito do dia (cashout de 339,50), baixa as contas com a taxa e o estorno pela linha desfaz tudo.
func TestCartoesPagSeguroRepasseEEstorno(t *testing.T) {
	e := montarCartoes(t, "Cartoes PS Repasse")
	contas := map[string]string{}
	contas["PED-1001"] = e.conta(t, e.credito, "Venda PED-1001", "100,00", "2026-12-16")
	contas["B1"] = e.conta(t, e.credito, "Venda B 1/3", "100,00", "2026-12-16")
	for i, v := range []string{"2026-12-16", "2026-12-17", "2026-12-18"} {
		contas[[]string{"E1", "E2", "E3"}[i]] = e.conta(t, e.credito, "Venda Elo "+v, "50,00", v)
	}
	cfg := map[string]any{"conta_bancaria_id": e.b.conta, "plano_taxa_id": e.b.despesa, "codigo_afiliacao": "126984538", "tolerancia_dias": 3}
	if r := e.c.do("PUT", "/v1/financeiro/cartoes/adquirentes/pagseguro/config", cfg); r.Status != 200 {
		t.Fatalf("config: %d %s", r.Status, r.Body)
	}
	e.importarPS(t, "transacional.json")
	e.importarPS(t, "financeiro.json")
	e.importarPS(t, "cashouts.json")
	extrato, _ := importarOFX(t, e.c, e.b.conta, lancOFX{"20261216", "339.50", "PS1", "PAGBANK CREDITO"})
	rs := e.repassesPS(t)
	if len(rs) != 1 {
		t.Fatalf("repasses: %v", rs)
	}
	dia := rs[0]
	if dia["valor"] != "339.50" || dia["pronto"] != true || dia["parcelas"] != 5.0 || dia["taxa"] != "10.50" {
		t.Fatalf("repasse do dia: %v", dia)
	}
	antes, _ := decimal.NewFromString(contaSaldo(t, e.c, e.b.conta))
	expect(t, e.c.do("POST", "/v1/financeiro/cartoes/repasses/"+dia["id"].(string)+"/conciliar", map[string]any{}), 200)
	for nome, id := range contas {
		if l := e.c.do("GET", "/v1/financeiro/contas-a-receber/"+id, nil); l.M()["status"] != "confirmado" {
			t.Fatalf("conta %s quitada: %s", nome, l.Body)
		}
	}
	if depois, _ := decimal.NewFromString(contaSaldo(t, e.c, e.b.conta)); !depois.Sub(antes).Equal(decimal.RequireFromString("339.50")) {
		t.Fatalf("o líquido entra no banco: %s -> %s", antes, depois)
	}
	linha := textoSQL(t, e.h, `SELECT extrato_linha_id::text FROM cartao_pagamentos WHERE adquirente = 'pagseguro' AND extrato_linha_id IS NOT NULL`)
	expect(t, e.c.do("POST", "/v1/financeiro/extratos/"+extrato+"/linhas/"+linha+"/desfazer", nil), 200)
	if l := e.c.do("GET", "/v1/financeiro/contas-a-receber/"+contas["PED-1001"], nil); l.M()["status"] == "confirmado" {
		t.Fatalf("a baixa deveria ter sido estornada: %s", l.Body)
	}
	if depois, _ := decimal.NewFromString(contaSaldo(t, e.c, e.b.conta)); !depois.Equal(antes) {
		t.Fatalf("o saldo deveria voltar: %s", depois)
	}
	c := e.c.do("GET", "/v1/financeiro/cartoes/adquirentes/pagseguro/config", nil)
	expect(t, c, 200)
	if c.M()["codigo_afiliacao"] != "126984538" || c.M()["conectada"] != false || c.M()["rotulo_codigo"] != "número do estabelecimento (PagBank)" {
		t.Fatalf("config: %s", c.Body)
	}
	if r := e.c.do("POST", "/v1/financeiro/cartoes/adquirentes/pagseguro/sincronizar", map[string]any{}); r.Status != 409 {
		t.Fatalf("sincronizar sem API: %d %s", r.Status, r.Body)
	}
}

// Cancelamento, chargeback e a taxa do cancelamento entram uma vez só, ligados à venda pelo código da transação.
func TestCartoesPagSeguroCancelamentoEChargeback(t *testing.T) {
	e := montarCartoes(t, "Cartoes PS Ajustes")
	e.importarPS(t, "transacional.json")
	e.importarPS(t, "financeiro.json")
	r := e.importarPS(t, "ajustes.json")
	if r["transacoes"] != 3.0 || r["eventos"] != 4.0 {
		t.Fatalf("ajustes: %v", r)
	}
	e.importarPS(t, "ajustes.json")
	if contarPS(t, e, "cartao_eventos") != 4 || contarPS(t, e, "cartao_transacoes") != 5 {
		t.Fatal("reimportar os ajustes não pode duplicar")
	}
	if p := e.parcela(t, txDebPS, 1); p["venda_situacao"] != "cancelada" || p["situacao"] != "cancelada" {
		t.Fatalf("débito cancelado: %v", p)
	}
	if p := e.parcela(t, txParcPS, 2); p["venda_situacao"] != "cancelada_parcial" {
		t.Fatalf("cancelamento parcial: %v", p)
	}
	if p := e.parcela(t, txVistaPS, 1); p["situacao"] != "chargeback" || p["venda_situacao"] != "chargeback" {
		t.Fatalf("chargeback depois do pagamento: %v", p)
	}
}

// Isolamento: o que a empresa A importou do PagSeguro não aparece para a B (cartao_* já estão em TestCartoesIsolamentoEntreEmpresas).
func TestCartoesPagSeguroIsolamento(t *testing.T) {
	e := montarCartoes(t, "Cartoes PS Iso A")
	e.importarPS(t, "transacional.json")
	e.importarPS(t, "financeiro.json")
	e.importarPS(t, "cashouts.json")
	b, _ := e.h.empresa("Cartoes PS Iso B")
	if n := len(lista2(t, b, "/v1/financeiro/cartoes/parcelas?adquirente=pagseguro")); n != 0 {
		t.Fatalf("a B enxerga %d parcela(s) da A", n)
	}
	if n := len(lista2(t, b, "/v1/financeiro/cartoes/repasses?adquirente=pagseguro")); n != 0 {
		t.Fatalf("a B enxerga %d repasse(s) da A", n)
	}
	// o mesmo arquivo importado pela B é dado da B (o hash do arquivo vale por empresa)
	expect(t, b.upload("/v1/financeiro/cartoes/adquirentes/pagseguro/arquivo", "transacional.json", lerFixturePS(t, "transacional.json")), 201)
	if n := len(lista2(t, b, "/v1/financeiro/cartoes/parcelas?adquirente=pagseguro&per_page=200")); n != 9 {
		t.Fatalf("a B deveria ter as suas 9 parcelas: %d", n)
	}
}

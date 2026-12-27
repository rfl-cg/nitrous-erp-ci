package app_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// CON-01b: conciliação de cartões da Cielo. O mesmo motor da Stone (importação idempotente, casamento, repasse × extrato, estorno),
// agora com o Extrato Eletrônico da Cielo (versão 15) sintético do pacote adquirentes/cielo. Nada aqui chama a rede.

const (
	nsuVistaCielo = "2026111600000000000001" // Visa à vista, 100,00
	nsuParcCielo  = "2026111600000000000002" // Mastercard 3x de 100,00
	nsuDebCielo   = "2026111600000000000003" // Elo débito, 50,00
)

func lerFixtureCielo(t *testing.T, nome string) []byte {
	t.Helper()
	b, err := os.ReadFile("../adquirentes/cielo/testdata/" + nome)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (e cartaoEnv) importarCielo(t *testing.T, nome string) map[string]any {
	t.Helper()
	r := e.c.upload("/v1/financeiro/cartoes/adquirentes/cielo/arquivo", nome, lerFixtureCielo(t, nome))
	expect(t, r, 201)
	return r.M()
}

func (e cartaoEnv) configCielo(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	r := e.c.do("PUT", "/v1/financeiro/cartoes/adquirentes/cielo/config", body)
	expect(t, r, 200)
	return r.M()
}

func (e cartaoEnv) repassesCielo(t *testing.T) []map[string]any {
	t.Helper()
	r := e.c.do("GET", "/v1/financeiro/cartoes/repasses?adquirente=cielo", nil)
	expect(t, r, 200)
	var out []map[string]any
	for _, x := range r.M()["items"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

func contarCielo(t *testing.T, e cartaoEnv, tabela string) int {
	t.Helper()
	q := `SELECT count(*) FROM ` + tabela + ` WHERE adquirente = 'cielo'`
	switch tabela {
	case "cartao_parcelas":
		q = `SELECT count(*) FROM cartao_parcelas p JOIN cartao_transacoes t ON t.id = p.transacao_id WHERE t.adquirente = 'cielo'`
	case "cartao_eventos":
		q = `SELECT count(*) FROM cartao_eventos p JOIN cartao_transacoes t ON t.id = p.transacao_id WHERE t.adquirente = 'cielo'`
	}
	return contar(t, e.h, q)
}

// Importa a captura (03) e depois o pagamento (04): a venda é completada, o mesmo arquivo não entra de novo e a ordem não importa.
func TestCartoesCieloImportacaoIdempotente(t *testing.T) {
	e := montarCartoes(t, "Cartoes Cielo Importa")
	r := e.importarCielo(t, "captura-03.txt")
	if r["adquirente"] != "cielo" || r["transacoes"] != 3.0 || r["novas"] != 3.0 || r["parcelas"] != 5.0 || r["repetido"] == true {
		t.Fatalf("captura: %v", r)
	}
	if contarCielo(t, e, "cartao_transacoes") != 3 || contarCielo(t, e, "cartao_parcelas") != 5 || contarCielo(t, e, "cartao_arquivos") != 1 {
		t.Fatal("contagem depois da captura")
	}
	p := e.parcela(t, nsuVistaCielo, 1)
	if p["situacao"] != "prevista" || p["bandeira"] != "Visa" || p["metodo"] != "credito" || p["autorizacao"] != "A10001" || p["ref_externa"] != "PED-1001" {
		t.Fatalf("à vista prevista: %v", p)
	}
	if pc := e.parcela(t, nsuParcCielo, 2); pc["valor_liquido"] != "96.50" || pc["bandeira"] != "Mastercard" {
		t.Fatalf("parcela 2: %v", pc)
	}
	// o mesmo arquivo de novo: nada muda
	r = e.importarCielo(t, "captura-03.txt")
	if r["repetido"] != true || contarCielo(t, e, "cartao_parcelas") != 5 || contarCielo(t, e, "cartao_arquivos") != 1 {
		t.Fatalf("repetido: %v", r)
	}
	// o pagamento completa as parcelas (sem duplicar a venda) e o repasse aparece
	r = e.importarCielo(t, "liquidacao-04.txt")
	if r["novas"] != 0.0 || r["atualizadas"] != 3.0 || r["pagamentos"] != 3.0 {
		t.Fatalf("liquidação: %v", r)
	}
	if contarCielo(t, e, "cartao_transacoes") != 3 || contarCielo(t, e, "cartao_parcelas") != 5 || contarCielo(t, e, "cartao_pagamentos") != 3 {
		t.Fatal("contagem depois do pagamento")
	}
	if p := e.parcela(t, nsuVistaCielo, 1); p["situacao"] != "paga" || p["pago_em"] == "" || p["revisao"] != "" {
		t.Fatalf("à vista paga: %v", p)
	}
	if p := e.parcela(t, nsuParcCielo, 2); p["situacao"] != "prevista" {
		t.Fatalf("a 2ª parcela segue prevista: %v", p)
	}
	e.importarCielo(t, "liquidacao-04.txt")
	if contarCielo(t, e, "cartao_parcelas") != 5 || contarCielo(t, e, "cartao_pagamentos") != 3 {
		t.Fatal("repetir o pagamento não pode duplicar")
	}
	// a Stone não enxerga nada da Cielo (e a configuração é de cada uma)
	if n := len(e.parcelas(t, "adquirente=stone")); n != 0 {
		t.Fatalf("a Stone enxerga %d parcela(s) da Cielo", n)
	}
	// ordem trocada: pagamento primeiro e captura depois não desfaz o pagamento
	e2 := montarCartoes(t, "Cartoes Cielo Ordem")
	e2.importarCielo(t, "liquidacao-04.txt")
	e2.importarCielo(t, "captura-03.txt")
	if p := e2.parcela(t, nsuVistaCielo, 1); p["situacao"] != "paga" || p["revisao"] != "" {
		t.Fatalf("captura depois do pagamento não pode regredir: %v", p)
	}
	// arquivo que não é da Cielo: erro em português, nada gravado
	rb := e2.c.upload("/v1/financeiro/cartoes/adquirentes/cielo/arquivo", "lixo.xml", []byte("<Conciliation><Header/></Conciliation>"))
	expect(t, rb, 422)
	if !strings.Contains(string(rb.Body), "Extrato Eletrônico da Cielo") {
		t.Fatalf("mensagem: %s", rb.Body)
	}
}

// Antecipação e ajustes: a parcela antecipada guarda a taxa de antecipação; cancelamento e chargeback entram uma vez só.
func TestCartoesCieloAntecipacaoEAjustes(t *testing.T) {
	e := montarCartoes(t, "Cartoes Cielo Ajustes")
	e.importarCielo(t, "captura-03.txt")
	e.importarCielo(t, "liquidacao-04.txt")
	e.importarCielo(t, "antecipacao-04.txt")
	a := e.parcela(t, nsuParcCielo, 2)
	if a["situacao"] != "paga" || a["antecipada"] != true || a["taxa_antecipacao"] != "1.70" || a["taxa_mdr"] != "3.50" || a["valor_liquido"] != "94.80" {
		t.Fatalf("parcela antecipada: %v", a)
	}
	e.importarCielo(t, "ajustes-04.txt")
	ev := contarCielo(t, e, "cartao_eventos")
	if ev != 3 { // cancelamento, chargeback e reembolso
		t.Fatalf("eventos: %d", ev)
	}
	e.importarCielo(t, "ajustes-04.txt")
	if contarCielo(t, e, "cartao_eventos") != ev || contarCielo(t, e, "cartao_transacoes") != 3 {
		t.Fatal("reimportar os ajustes não pode duplicar")
	}
	if p := e.parcela(t, nsuDebCielo, 1); p["venda_situacao"] != "cancelada" {
		t.Fatalf("débito cancelado: %v", p)
	}
	if p := e.parcela(t, nsuVistaCielo, 1); p["situacao"] != "chargeback" || p["revisao"] != "Chargeback depois do pagamento" {
		t.Fatalf("chargeback em parcela paga: %v", p)
	}
}

// Repasse × extrato do banco: concilia, baixa as contas com a taxa, e o estorno pela linha do extrato desfaz a baixa.
func TestCartoesCieloRepasseEEstorno(t *testing.T) {
	e := montarCartoes(t, "Cartoes Cielo Repasse")
	lanc := e.conta(t, e.credito, "Venda PED-1001", "100,00", "2026-12-16")
	e.configCielo(t, map[string]any{"conta_bancaria_id": e.b.conta, "plano_taxa_id": e.b.despesa, "codigo_afiliacao": "1234567890"})
	e.importarCielo(t, "captura-03.txt")
	e.importarCielo(t, "liquidacao-04.txt")
	extrato, _ := importarOFX(t, e.c, e.b.conta, lancOFX{"20261216", "98.00", "CLO1", "CIELO LIQUIDACAO VISA"})
	var visa map[string]any
	for _, r := range e.repassesCielo(t) {
		if r["carteira"] == "Visa Crédito" {
			visa = r
		}
	}
	if visa == nil || visa["valor"] != "98.00" || visa["pronto"] != true || visa["parcelas"] != 1.0 || visa["taxa"] != "2.00" {
		t.Fatalf("repasse Visa: %v (todos: %v)", visa, e.repassesCielo(t))
	}
	id := visa["id"].(string)
	antes, _ := decimal.NewFromString(contaSaldo(t, e.c, e.b.conta))
	expect(t, e.c.do("POST", "/v1/financeiro/cartoes/repasses/"+id+"/conciliar", map[string]any{}), 200)
	var tar decimal.Decimal
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT tarifa FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NULL`, lanc).Scan(&tar); err != nil || tar.StringFixed(2) != "2.00" {
		t.Fatalf("baixa com a taxa da Cielo: %v %v", tar, err)
	}
	if l := e.c.do("GET", "/v1/financeiro/contas-a-receber/"+lanc, nil); l.M()["status"] != "confirmado" {
		t.Fatalf("conta quitada: %s", l.Body)
	}
	if depois, _ := decimal.NewFromString(contaSaldo(t, e.c, e.b.conta)); !depois.Sub(antes).Equal(decimal.RequireFromString("98.00")) {
		t.Fatalf("o líquido entra no banco: %s -> %s", antes, depois)
	}
	// estorno: desfazer a linha do extrato volta a baixa e o repasse
	linha := textoSQL(t, e.h, `SELECT extrato_linha_id::text FROM cartao_pagamentos WHERE adquirente = 'cielo' AND extrato_linha_id IS NOT NULL`)
	expect(t, e.c.do("POST", "/v1/financeiro/extratos/"+extrato+"/linhas/"+linha+"/desfazer", nil), 200)
	if l := e.c.do("GET", "/v1/financeiro/contas-a-receber/"+lanc, nil); l.M()["status"] == "confirmado" {
		t.Fatalf("a baixa deveria ter sido estornada: %s", l.Body)
	}
	if depois, _ := decimal.NewFromString(contaSaldo(t, e.c, e.b.conta)); !depois.Equal(antes) {
		t.Fatalf("o saldo deveria voltar: %s", depois)
	}
	// o código do EC vale para uma loja só e a mensagem usa o nome da Cielo
	cfg := e.c.do("GET", "/v1/financeiro/cartoes/adquirentes/cielo/config", nil)
	expect(t, cfg, 200)
	if cfg.M()["codigo_afiliacao"] != "1234567890" || cfg.M()["conectada"] != false {
		t.Fatalf("config: %s", cfg.Body)
	}
	// sem API: buscar não existe para a Cielo
	if r := e.c.do("POST", "/v1/financeiro/cartoes/adquirentes/cielo/sincronizar", map[string]any{}); r.Status != 409 {
		t.Fatalf("sincronizar sem API: %d %s", r.Status, r.Body)
	}
}

// Isolamento: o que a empresa A importou da Cielo não aparece para a B (as tabelas já estão em TestCartoesIsolamentoEntreEmpresas).
func TestCartoesCieloIsolamento(t *testing.T) {
	e := montarCartoes(t, "Cartoes Cielo Iso A")
	e.importarCielo(t, "captura-03.txt")
	e.importarCielo(t, "liquidacao-04.txt")
	b, _ := e.h.empresa("Cartoes Cielo Iso B")
	if n := len(lista2(t, b, "/v1/financeiro/cartoes/parcelas?adquirente=cielo")); n != 0 {
		t.Fatalf("a B enxerga %d parcela(s) da Cielo da A", n)
	}
	if n := len(lista2(t, b, "/v1/financeiro/cartoes/repasses?adquirente=cielo")); n != 0 {
		t.Fatalf("a B enxerga %d repasse(s) da Cielo da A", n)
	}
	// o mesmo extrato importado pela B vira dados da B: a venda é única por adquirente e chave, e a da A fica com a A
	rb := b.upload("/v1/financeiro/cartoes/adquirentes/cielo/arquivo", "captura-03.txt", lerFixtureCielo(t, "captura-03.txt"))
	expect(t, rb, 201)
}

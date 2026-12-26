package app_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// CON-01c: conciliação de cartões da Rede. O mesmo motor da Stone e da Cielo (importação idempotente, casamento, repasse × extrato,
// estorno), agora com o Extrato Eletrônico da Rede (EEVC, EEVD e EEFI) sintético do pacote adquirentes/rede. Nada aqui chama a rede.

const (
	nsuVistaRede = "123456-16112026-100001" // Visa à vista, 100,00
	nsuParcRede  = "123456-16112026-100002" // Mastercard 3x de 100,00
	nsuEc1Rede   = "123456-16112026-100003" // e-commerce Elo, 120,00
	nsuEc2Rede   = "123456-16112026-100004" // e-commerce Elo, 80,00
	nsuEcPRede   = "123456-16112026-100005" // e-commerce Visa 2x de 100,00 (antecipado)
	nsuDebRede   = "123456-16112026-200001" // Visa Electron débito, 50,00
)

func lerFixtureRede(t *testing.T, nome string) []byte {
	t.Helper()
	b, err := os.ReadFile("../adquirentes/rede/testdata/" + nome)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (e cartaoEnv) importarRede(t *testing.T, nome string) map[string]any {
	t.Helper()
	r := e.c.upload("/v1/financeiro/cartoes/adquirentes/rede/arquivo", nome, lerFixtureRede(t, nome))
	expect(t, r, 201)
	return r.M()
}

func contarRede(t *testing.T, e cartaoEnv, tabela string) int {
	t.Helper()
	q := `SELECT count(*) FROM ` + tabela + ` WHERE adquirente = 'rede'`
	switch tabela {
	case "cartao_parcelas":
		q = `SELECT count(*) FROM cartao_parcelas p JOIN cartao_transacoes t ON t.id = p.transacao_id WHERE t.adquirente = 'rede'`
	case "cartao_eventos":
		q = `SELECT count(*) FROM cartao_eventos p JOIN cartao_transacoes t ON t.id = p.transacao_id WHERE t.adquirente = 'rede'`
	}
	return contar(t, e.h, q)
}

func (e cartaoEnv) repassesRede(t *testing.T) []map[string]any {
	t.Helper()
	r := e.c.do("GET", "/v1/financeiro/cartoes/repasses?adquirente=rede", nil)
	expect(t, r, 200)
	var out []map[string]any
	for _, x := range r.M()["items"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

// Vendas (EEVC e EEVD) e depois o financeiro (EEFI): a venda é completada, o pagamento por resumo marca as parcelas certas e nada se repete.
func TestCartoesRedeImportacaoIdempotente(t *testing.T) {
	e := montarCartoes(t, "Cartoes Rede Importa")
	r := e.importarRede(t, "eevc-credito.txt")
	if r["adquirente"] != "rede" || r["transacoes"] != 5.0 || r["novas"] != 5.0 || r["parcelas"] != 8.0 || r["repetido"] == true {
		t.Fatalf("EEVC: %v", r)
	}
	r = e.importarRede(t, "eevd-debito.txt")
	if r["transacoes"] != 1.0 || r["novas"] != 1.0 {
		t.Fatalf("EEVD: %v", r)
	}
	if contarRede(t, e, "cartao_transacoes") != 6 || contarRede(t, e, "cartao_parcelas") != 9 || contarRede(t, e, "cartao_arquivos") != 2 {
		t.Fatal("contagem depois das vendas")
	}
	p := e.parcela(t, nsuVistaRede, 1)
	if p["situacao"] != "prevista" || p["bandeira"] != "Visa" || p["metodo"] != "credito" || p["autorizacao"] != "A10001" || p["ref_externa"] != "PED-1001" {
		t.Fatalf("à vista prevista: %v", p)
	}
	if d := e.parcela(t, nsuDebRede, 1); d["metodo"] != "debito" || d["valor_liquido"] != "49.50" || d["situacao"] != "prevista" {
		t.Fatalf("débito: %v", d)
	}
	if e1 := e.parcela(t, nsuEc1Rede, 1); e1["valor_liquido"] != "116.40" || e1["bandeira"] != "Elo" {
		t.Fatalf("e-commerce rateado: %v", e1)
	}
	// o mesmo arquivo de novo: nada muda
	if r = e.importarRede(t, "eevc-credito.txt"); r["repetido"] != true || contarRede(t, e, "cartao_parcelas") != 9 {
		t.Fatalf("repetido: %v", r)
	}
	// o EEFI paga por resumo: 3 parcelas do dia 16/12 e a antecipada; as demais seguem previstas
	r = e.importarRede(t, "eefi-creditos.txt")
	if r["novas"] != 0.0 || r["atualizadas"] != 5.0 || r["pagamentos"] != 2.0 {
		t.Fatalf("EEFI: %v", r)
	}
	if contarRede(t, e, "cartao_transacoes") != 6 || contarRede(t, e, "cartao_parcelas") != 9 || contarRede(t, e, "cartao_pagamentos") != 2 {
		t.Fatal("contagem depois do financeiro")
	}
	for _, nsu := range []string{nsuVistaRede, nsuEc1Rede, nsuEc2Rede} {
		if p := e.parcela(t, nsu, 1); p["situacao"] != "paga" || p["pago_em"] != "2026-12-16" || p["pagamento_chave"] == "" || p["antecipada"] == true {
			t.Fatalf("%s paga: %v", nsu, p)
		}
	}
	if p := e.parcela(t, nsuParcRede, 1); p["situacao"] != "paga" || p["pago_em"] != "2026-12-16" {
		t.Fatalf("1ª parcela do parcelado: %v", p)
	}
	if p := e.parcela(t, nsuParcRede, 2); p["situacao"] != "prevista" {
		t.Fatalf("a 2ª parcela segue prevista: %v", p)
	}
	if p := e.parcela(t, nsuEcPRede, 1); p["situacao"] != "paga" || p["antecipada"] != true || !strings.HasPrefix(p["pagamento_chave"].(string), "rav-") {
		t.Fatalf("parcela antecipada: %v", p)
	}
	if p := e.parcela(t, nsuEcPRede, 2); p["situacao"] != "prevista" {
		t.Fatalf("2ª parcela do antecipado: %v", p)
	}
	if p := e.parcela(t, nsuDebRede, 1); p["situacao"] != "prevista" {
		t.Fatalf("o débito não tem pagamento neste EEFI: %v", p)
	}
	e.importarRede(t, "eefi-creditos.txt")
	if contarRede(t, e, "cartao_parcelas") != 9 || contarRede(t, e, "cartao_pagamentos") != 2 || contarRede(t, e, "cartao_arquivos") != 3 {
		t.Fatal("repetir o financeiro não pode duplicar")
	}
	// a Stone e a Cielo não enxergam nada da Rede
	for _, adq := range []string{"stone", "cielo"} {
		if n := len(e.parcelas(t, "adquirente="+adq)); n != 0 {
			t.Fatalf("%s enxerga %d parcela(s) da Rede", adq, n)
		}
	}
	// arquivo que não é da Rede: erro em português, nada gravado
	rb := e.c.upload("/v1/financeiro/cartoes/adquirentes/rede/arquivo", "lixo.xml", []byte("<Conciliation><Header/></Conciliation>"))
	expect(t, rb, 422)
	if !strings.Contains(string(rb.Body), "Extrato Eletrônico da Rede") {
		t.Fatalf("mensagem: %s", rb.Body)
	}
	// versão que o Nitrous não lê: erro claro
	velho := strings.Replace(string(lerFixtureRede(t, "eevc-credito.txt")), "V2.01", "V3.02", 1)
	rv := e.c.upload("/v1/financeiro/cartoes/adquirentes/rede/arquivo", "novo.txt", []byte(velho))
	expect(t, rv, 422)
	if !strings.Contains(string(rv.Body), "versão V3.02") {
		t.Fatalf("mensagem da versão: %s", rv.Body)
	}
}

// Cancelamentos e chargeback (EEFI): entram uma vez só, ligados à venda pelo ponto de venda, data e NSU.
func TestCartoesRedeCancelamentoEChargeback(t *testing.T) {
	e := montarCartoes(t, "Cartoes Rede Ajustes")
	e.importarRede(t, "eevc-credito.txt")
	e.importarRede(t, "eevd-debito.txt")
	e.importarRede(t, "eefi-creditos.txt")
	r := e.importarRede(t, "eefi-ajustes.txt")
	if r["transacoes"] != 3.0 || r["eventos"] != 4.0 {
		t.Fatalf("ajustes: %v", r)
	}
	if contarRede(t, e, "cartao_eventos") != 4 || contarRede(t, e, "cartao_transacoes") != 6 {
		t.Fatal("contagem dos eventos")
	}
	e.importarRede(t, "eefi-ajustes.txt")
	if contarRede(t, e, "cartao_eventos") != 4 || contarRede(t, e, "cartao_transacoes") != 6 {
		t.Fatal("reimportar os ajustes não pode duplicar")
	}
	if p := e.parcela(t, nsuDebRede, 1); p["venda_situacao"] != "cancelada" || p["situacao"] != "cancelada" {
		t.Fatalf("débito cancelado: %v", p)
	}
	if p := e.parcela(t, nsuParcRede, 2); p["venda_situacao"] != "cancelada_parcial" {
		t.Fatalf("cancelamento parcial pelo Net: %v", p)
	}
	if p := e.parcela(t, nsuVistaRede, 1); p["situacao"] != "chargeback" || p["venda_situacao"] != "chargeback" {
		t.Fatalf("chargeback: %v", p)
	}
}

// Repasse × extrato do banco: concilia o depósito do dia (4 parcelas), baixa as contas com a taxa e o estorno pela linha desfaz tudo.
func TestCartoesRedeRepasseEEstorno(t *testing.T) {
	e := montarCartoes(t, "Cartoes Rede Repasse")
	contas := map[string]string{}
	for _, c := range [][2]string{{"PED-1001", "100,00"}, {"PED-1002", "100,00"}, {"LOJA-2003", "120,00"}, {"LOJA-2004", "80,00"}} {
		contas[c[0]] = e.conta(t, e.credito, "Venda "+c[0], c[1], "2026-12-16")
	}
	cfg := map[string]any{"conta_bancaria_id": e.b.conta, "plano_taxa_id": e.b.despesa, "codigo_afiliacao": "123456"}
	if r := e.c.do("PUT", "/v1/financeiro/cartoes/adquirentes/rede/config", cfg); r.Status != 200 {
		t.Fatalf("config: %d %s", r.Status, r.Body)
	}
	e.importarRede(t, "eevc-credito.txt")
	e.importarRede(t, "eefi-creditos.txt")
	extrato, _ := importarOFX(t, e.c, e.b.conta, lancOFX{"20261216", "388.50", "RED1", "REDE CREDITO"})
	var dia map[string]any
	rs := e.repassesRede(t)
	if len(rs) != 2 {
		t.Fatalf("repasses: %v", rs)
	}
	for _, r := range rs {
		switch r["valor"] {
		case "388.50":
			dia = r
		case "96.00": // antecipação: o depósito já vem com o custo da antecipação, não fecha com o líquido original e fica para conciliar à mão
			if r["pronto"] == true {
				t.Fatalf("o repasse antecipado não fecha com as parcelas: %v", r)
			}
		}
	}
	if dia == nil || dia["pronto"] != true || dia["parcelas"] != 4.0 || dia["taxa"] != "11.50" {
		t.Fatalf("repasse do dia: %v (todos: %v)", dia, rs)
	}
	antes, _ := decimal.NewFromString(contaSaldo(t, e.c, e.b.conta))
	expect(t, e.c.do("POST", "/v1/financeiro/cartoes/repasses/"+dia["id"].(string)+"/conciliar", map[string]any{}), 200)
	var tar decimal.Decimal
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(sum(tarifa), 0) FROM lancamento_baixas WHERE lancamento_id = $1::uuid AND estornada_em IS NULL`, contas["PED-1001"]).Scan(&tar); err != nil || tar.StringFixed(2) != "2.00" {
		t.Fatalf("baixa com a taxa da Rede: %v %v", tar, err)
	}
	for nome, id := range contas {
		if l := e.c.do("GET", "/v1/financeiro/contas-a-receber/"+id, nil); l.M()["status"] != "confirmado" {
			t.Fatalf("conta %s quitada: %s", nome, l.Body)
		}
	}
	if depois, _ := decimal.NewFromString(contaSaldo(t, e.c, e.b.conta)); !depois.Sub(antes).Equal(decimal.RequireFromString("388.50")) {
		t.Fatalf("o líquido entra no banco: %s -> %s", antes, depois)
	}
	linha := textoSQL(t, e.h, `SELECT extrato_linha_id::text FROM cartao_pagamentos WHERE adquirente = 'rede' AND extrato_linha_id IS NOT NULL`)
	expect(t, e.c.do("POST", "/v1/financeiro/extratos/"+extrato+"/linhas/"+linha+"/desfazer", nil), 200)
	if l := e.c.do("GET", "/v1/financeiro/contas-a-receber/"+contas["PED-1001"], nil); l.M()["status"] == "confirmado" {
		t.Fatalf("a baixa deveria ter sido estornada: %s", l.Body)
	}
	if depois, _ := decimal.NewFromString(contaSaldo(t, e.c, e.b.conta)); !depois.Equal(antes) {
		t.Fatalf("o saldo deveria voltar: %s", depois)
	}
	c := e.c.do("GET", "/v1/financeiro/cartoes/adquirentes/rede/config", nil)
	expect(t, c, 200)
	if c.M()["codigo_afiliacao"] != "123456" || c.M()["conectada"] != false || c.M()["rotulo_codigo"] != "número do estabelecimento (PV)" {
		t.Fatalf("config: %s", c.Body)
	}
	if r := e.c.do("POST", "/v1/financeiro/cartoes/adquirentes/rede/sincronizar", map[string]any{}); r.Status != 409 {
		t.Fatalf("sincronizar sem API: %d %s", r.Status, r.Body)
	}
}

// Isolamento: o que a empresa A importou da Rede não aparece para a B (cartao_transacoes e cartao_parcelas já estão em TestCartoesIsolamentoEntreEmpresas;
// a coluna grupo da migration 1010 é da mesma tabela e herda a política).
func TestCartoesRedeIsolamento(t *testing.T) {
	e := montarCartoes(t, "Cartoes Rede Iso A")
	e.importarRede(t, "eevc-credito.txt")
	e.importarRede(t, "eefi-creditos.txt")
	b, _ := e.h.empresa("Cartoes Rede Iso B")
	if n := len(lista2(t, b, "/v1/financeiro/cartoes/parcelas?adquirente=rede")); n != 0 {
		t.Fatalf("a B enxerga %d parcela(s) da Rede da A", n)
	}
	if n := len(lista2(t, b, "/v1/financeiro/cartoes/repasses?adquirente=rede")); n != 0 {
		t.Fatalf("a B enxerga %d repasse(s) da Rede da A", n)
	}
	// o mesmo resumo (RV) importado pela B é dado da B: a liquidação da A não paga as parcelas da B
	expect(t, b.upload("/v1/financeiro/cartoes/adquirentes/rede/arquivo", "eevc-credito.txt", lerFixtureRede(t, "eevc-credito.txt")), 201)
	itens := lista2(t, b, "/v1/financeiro/cartoes/parcelas?adquirente=rede&per_page=200")
	if len(itens) != 8 {
		t.Fatalf("a B deveria ter as suas 8 parcelas: %d", len(itens))
	}
	for _, x := range itens {
		if p := x.(map[string]any); p["situacao"] != "prevista" {
			t.Fatalf("a liquidação da A não pode pagar parcela da B: %v", p)
		}
	}
}

// O EEFI pode chegar antes das vendas: a liquidação fica guardada por RV e parcela e é aplicada quando a venda entra.
func TestCartoesRedeFinanceiroAntesDasVendas(t *testing.T) {
	e := montarCartoes(t, "Cartoes Rede Ordem")
	r := e.importarRede(t, "eefi-creditos.txt")
	if r["transacoes"] != 0.0 || r["pagamentos"] != 2.0 {
		t.Fatalf("EEFI primeiro: %v", r)
	}
	if contar(t, e.h, `SELECT count(*) FROM cartao_liquidacoes WHERE adquirente = 'rede'`) != 4 {
		t.Fatal("as 4 liquidações deveriam ficar guardadas")
	}
	e.importarRede(t, "eevc-credito.txt")
	for _, nsu := range []string{nsuVistaRede, nsuEc1Rede, nsuEc2Rede} {
		if p := e.parcela(t, nsu, 1); p["situacao"] != "paga" || p["pago_em"] != "2026-12-16" || p["pagamento_chave"] == "" {
			t.Fatalf("%s deveria nascer paga: %v", nsu, p)
		}
	}
	if p := e.parcela(t, nsuParcRede, 1); p["situacao"] != "paga" {
		t.Fatalf("1ª parcela do parcelado: %v", p)
	}
	if p := e.parcela(t, nsuParcRede, 2); p["situacao"] != "prevista" {
		t.Fatalf("2ª parcela segue prevista: %v", p)
	}
	if p := e.parcela(t, nsuEcPRede, 1); p["situacao"] != "paga" || p["antecipada"] != true {
		t.Fatalf("antecipada: %v", p)
	}
	e.importarRede(t, "eefi-creditos.txt")
	if contar(t, e.h, `SELECT count(*) FROM cartao_liquidacoes WHERE adquirente = 'rede'`) != 4 || contarRede(t, e, "cartao_pagamentos") != 2 {
		t.Fatal("repetir o EEFI não pode duplicar")
	}
}

// Troca, no registro 038 do chargeback (motivo 22), o NSU e o valor do débito (posições 222-233 e 32-46 do EEFI).
func ajustesComChargeback(t *testing.T, nsu, valorCentavos string) []byte {
	t.Helper()
	linhas := strings.Split(string(lerFixtureRede(t, "eefi-ajustes.txt")), "\n")
	for i, l := range linhas {
		if strings.HasPrefix(l, "038") && l[99:101] == "22" {
			l = l[:31] + fmt.Sprintf("%015s", valorCentavos) + l[46:221] + fmt.Sprintf("%012s", nsu) + l[233:]
			linhas[i] = l
			return []byte(strings.Join(linhas, "\n"))
		}
	}
	t.Fatal("sem o chargeback no arquivo")
	return nil
}

// Chargeback que cobre a venda inteira marca todas as parcelas (também numa venda parcelada); o parcial só muda a situação da venda.
func TestCartoesRedeChargebackTotalEParcial(t *testing.T) {
	e := montarCartoes(t, "Cartoes Rede Chargeback")
	e.importarRede(t, "eevc-credito.txt")
	e.importarRede(t, "eefi-creditos.txt")
	envia := func(nome string, b []byte) {
		expect(t, e.c.upload("/v1/financeiro/cartoes/adquirentes/rede/arquivo", nome, b), 201)
	}
	// parcial: 40,00 de uma venda de 100,00 (a 1ª parcela já está paga)
	envia("parcial.txt", ajustesComChargeback(t, "100001", "4000"))
	if p := e.parcela(t, nsuVistaRede, 1); p["situacao"] != "paga" || p["venda_situacao"] != "chargeback" || p["revisao"] != "" {
		t.Fatalf("chargeback parcial não pode marcar a parcela: %v", p)
	}
	// total numa venda parcelada em 3x de 300,00: as 3 parcelas (1 paga, 2 previstas) viram chargeback
	envia("total-parcelado.txt", ajustesComChargeback(t, "100002", "30000"))
	for n := 1; n <= 3; n++ {
		if p := e.parcela(t, nsuParcRede, n); p["situacao"] != "chargeback" {
			t.Fatalf("parcela %d do parcelado: %v", n, p)
		}
	}
	if p := e.parcela(t, nsuParcRede, 1); p["revisao"] != "Chargeback depois do pagamento" {
		t.Fatalf("a parcela já paga pede revisão: %v", p)
	}
}

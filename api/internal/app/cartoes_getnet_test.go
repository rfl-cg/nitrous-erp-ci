package app_test

import (
	"os"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// CON-01e: conciliação de cartões da Getnet. O mesmo motor da Stone, da Cielo e da Rede (importação idempotente, casamento, repasse ×
// extrato, estorno), com o Extrato Eletrônico V10 sintético do pacote adquirentes/getnet. Nada aqui chama a rede.

const (
	nsuVistaGetnet = "123456789-16112026-100001" // Visa à vista, 100,00 (taxa 2,00)
	nsuParcGetnet  = "123456789-16112026-100002" // Mastercard 3x de 100,00 (taxa 3,00 por parcela)
	nsuCancGetnet  = "123456789-16112026-100003" // Visa à vista, 120,00 (cancelada no extrato de ajustes)
	nsuDebGetnet   = "123456789-16112026-200001" // Visa Electron débito, 50,00
)

func lerFixtureGetnet(t *testing.T, nome string) []byte {
	t.Helper()
	b, err := os.ReadFile("../adquirentes/getnet/testdata/" + nome)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (e cartaoEnv) importarGetnet(t *testing.T, nome string) map[string]any {
	t.Helper()
	r := e.c.upload("/v1/financeiro/cartoes/adquirentes/getnet/arquivo", nome, lerFixtureGetnet(t, nome))
	expect(t, r, 201)
	return r.M()
}

func contarGetnet(t *testing.T, e cartaoEnv, tabela string) int {
	t.Helper()
	q := `SELECT count(*) FROM ` + tabela + ` WHERE adquirente = 'getnet'`
	switch tabela {
	case "cartao_parcelas":
		q = `SELECT count(*) FROM cartao_parcelas p JOIN cartao_transacoes t ON t.id = p.transacao_id WHERE t.adquirente = 'getnet'`
	case "cartao_eventos":
		q = `SELECT count(*) FROM cartao_eventos p JOIN cartao_transacoes t ON t.id = p.transacao_id WHERE t.adquirente = 'getnet'`
	}
	return contar(t, e.h, q)
}

func (e cartaoEnv) repassesGetnet(t *testing.T) []map[string]any {
	t.Helper()
	r := e.c.do("GET", "/v1/financeiro/cartoes/repasses?adquirente=getnet", nil)
	expect(t, r, 200)
	var out []map[string]any
	for _, x := range r.M()["items"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

// Vendas (PF) e depois o pagamento analítico (PG com os CVs): a parcela sai paga, nada se repete e as outras adquirentes não enxergam nada.
func TestCartoesGetnetImportacaoIdempotente(t *testing.T) {
	e := montarCartoes(t, "Cartoes Getnet Importa")
	r := e.importarGetnet(t, "extrato-vendas.txt")
	if r["adquirente"] != "getnet" || r["transacoes"] != 4.0 || r["novas"] != 4.0 || r["parcelas"] != 6.0 || r["repetido"] == true {
		t.Fatalf("vendas: %v", r)
	}
	if contarGetnet(t, e, "cartao_transacoes") != 4 || contarGetnet(t, e, "cartao_parcelas") != 6 {
		t.Fatal("contagem depois das vendas")
	}
	p := e.parcela(t, nsuVistaGetnet, 1)
	if p["situacao"] != "prevista" || p["bandeira"] != "Visa" || p["metodo"] != "credito" || p["autorizacao"] != "A10001" || p["ref_externa"] != "PED-1001" || p["valor_liquido"] != "98.00" {
		t.Fatalf("à vista prevista: %v", p)
	}
	if d := e.parcela(t, nsuDebGetnet, 1); d["metodo"] != "debito" || d["valor_liquido"] != "49.50" {
		t.Fatalf("débito: %v", d)
	}
	if r = e.importarGetnet(t, "extrato-vendas.txt"); r["repetido"] != true || contarGetnet(t, e, "cartao_parcelas") != 6 {
		t.Fatalf("repetido: %v", r)
	}
	r = e.importarGetnet(t, "extrato-pagamento-analitico.txt")
	if r["novas"] != 0.0 || r["atualizadas"] != 2.0 || r["pagamentos"] != 1.0 {
		t.Fatalf("pagamento: %v", r)
	}
	for _, nsu := range []string{nsuVistaGetnet, nsuParcGetnet} {
		if p := e.parcela(t, nsu, 1); p["situacao"] != "paga" || p["pago_em"] != "2026-12-16" || p["pagamento_chave"] == "" {
			t.Fatalf("%s paga: %v", nsu, p)
		}
	}
	if p := e.parcela(t, nsuParcGetnet, 2); p["situacao"] != "prevista" {
		t.Fatalf("a 2ª parcela segue prevista: %v", p)
	}
	e.importarGetnet(t, "extrato-pagamento-analitico.txt")
	if contarGetnet(t, e, "cartao_transacoes") != 4 || contarGetnet(t, e, "cartao_parcelas") != 6 || contarGetnet(t, e, "cartao_pagamentos") != 1 || contarGetnet(t, e, "cartao_arquivos") != 2 {
		t.Fatal("repetir o pagamento não pode duplicar")
	}
	for _, adq := range []string{"stone", "cielo", "rede"} {
		if n := len(e.parcelas(t, "adquirente="+adq)); n != 0 {
			t.Fatalf("%s enxerga %d parcela(s) da Getnet", adq, n)
		}
	}
	rb := e.c.upload("/v1/financeiro/cartoes/adquirentes/getnet/arquivo", "lixo.xml", []byte("<Conciliation><Header/></Conciliation>"))
	expect(t, rb, 422)
	if !strings.Contains(string(rb.Body), "Extrato Eletrônico da Getnet") {
		t.Fatalf("mensagem: %s", rb.Body)
	}
	velho := strings.Replace(string(lerFixtureGetnet(t, "extrato-vendas.txt")), "CEADM100", "CEADM080", 1)
	rv := e.c.upload("/v1/financeiro/cartoes/adquirentes/getnet/arquivo", "velho.txt", []byte(velho))
	expect(t, rv, 422)
	if !strings.Contains(string(rv.Body), "versão 080") {
		t.Fatalf("mensagem da versão: %s", rv.Body)
	}
}

// Arquivo consolidado (o pagamento não traz os CVs): a liquidação por RV e parcela paga as parcelas certas, a antecipada leva o custo da
// antecipação por rateio, e vale tanto com a venda antes quanto com o pagamento antes.
func TestCartoesGetnetConsolidadoEAntecipacao(t *testing.T) {
	for _, ordem := range []string{"venda-antes", "pagamento-antes"} {
		t.Run(ordem, func(t *testing.T) {
			e := montarCartoes(t, "Cartoes Getnet Cons "+ordem)
			if ordem == "venda-antes" {
				e.importarGetnet(t, "extrato-vendas.txt")
				r := e.importarGetnet(t, "extrato-consolidado.txt")
				if r["pagamentos"] != 2.0 || r["atualizadas"] != 2.0 {
					t.Fatalf("consolidado: %v", r)
				}
			} else {
				r := e.importarGetnet(t, "extrato-consolidado.txt")
				if r["pagamentos"] != 2.0 || r["transacoes"] != 0.0 {
					t.Fatalf("consolidado antes: %v", r)
				}
				e.importarGetnet(t, "extrato-vendas.txt")
			}
			for _, nsu := range []string{nsuVistaGetnet} {
				if p := e.parcela(t, nsu, 1); p["situacao"] != "paga" || p["pago_em"] != "2026-12-16" || p["antecipada"] == true {
					t.Fatalf("%s: %v", nsu, p)
				}
			}
			if p := e.parcela(t, nsuParcGetnet, 1); p["situacao"] != "paga" || p["pago_em"] != "2026-12-16" {
				t.Fatalf("parcela 1: %v", p)
			}
			a := e.parcela(t, nsuParcGetnet, 2)
			if a["situacao"] != "paga" || a["pago_em"] != "2026-12-17" || a["antecipada"] != true || a["original_em"] != "2027-01-15" || a["pagamento_chave"] != "ac-123456789-777" {
				t.Fatalf("parcela antecipada: %v", a)
			}
			if a["taxa_mdr"] != "3.00" || a["taxa_antecipacao"] != "1.20" || a["valor_liquido"] != "95.80" {
				t.Fatalf("custo da antecipação rateado: %v", a)
			}
			if p := e.parcela(t, nsuParcGetnet, 3); p["situacao"] != "prevista" || p["antecipada"] == true {
				t.Fatalf("parcela 3 segue prevista: %v", p)
			}
			e.importarGetnet(t, "extrato-consolidado.txt")
			if a2 := e.parcela(t, nsuParcGetnet, 2); a2["taxa_antecipacao"] != "1.20" || a2["valor_liquido"] != "95.80" {
				t.Fatalf("reimportar não pode cobrar o custo de novo: %v", a2)
			}
			if contarGetnet(t, e, "cartao_parcelas") != 6 || contarGetnet(t, e, "cartao_pagamentos") != 2 || contarGetnet(t, e, "cartao_liquidacoes") != 3 {
				t.Fatal("contagem depois do consolidado repetido")
			}
		})
	}
}

// Cancelamento e chargeback (tipo 3): entram uma vez só, ligados à venda pelo estabelecimento, data e NSU.
func TestCartoesGetnetCancelamentoEChargeback(t *testing.T) {
	e := montarCartoes(t, "Cartoes Getnet Ajustes")
	e.importarGetnet(t, "extrato-vendas.txt")
	r := e.importarGetnet(t, "extrato-ajustes.txt")
	if r["transacoes"] != 2.0 || r["eventos"] != 3.0 {
		t.Fatalf("ajustes: %v", r)
	}
	e.importarGetnet(t, "extrato-ajustes.txt")
	if contarGetnet(t, e, "cartao_eventos") != 3 || contarGetnet(t, e, "cartao_transacoes") != 4 {
		t.Fatal("reimportar os ajustes não pode duplicar")
	}
	if p := e.parcela(t, nsuCancGetnet, 1); p["venda_situacao"] != "cancelada" || p["situacao"] != "cancelada" {
		t.Fatalf("venda cancelada: %v", p)
	}
	if p := e.parcela(t, nsuDebGetnet, 1); p["venda_situacao"] != "chargeback" {
		t.Fatalf("chargeback: %v", p)
	}
}

// Repasse × extrato do banco: o depósito normal (duas parcelas) e o da antecipação (já com o custo) fecham com o líquido e baixam as contas
// com a taxa; uma linha do banco de outro valor segue sem par.
func TestCartoesGetnetRepasseEEstorno(t *testing.T) {
	e := montarCartoes(t, "Cartoes Getnet Repasse")
	contas := map[string]string{
		"PED-1001": e.conta(t, e.credito, "Venda PED-1001", "100,00", "2026-12-16"),
		"PARC-1":   e.conta(t, e.credito, "Venda parcelada 1/3", "100,00", "2026-12-16"),
		"PARC-2":   e.conta(t, e.credito, "Venda parcelada 2/3", "100,00", "2027-01-15"),
	}
	cfg := map[string]any{"conta_bancaria_id": e.b.conta, "plano_taxa_id": e.b.despesa, "codigo_afiliacao": "123456789"}
	if r := e.c.do("PUT", "/v1/financeiro/cartoes/adquirentes/getnet/config", cfg); r.Status != 200 {
		t.Fatalf("config: %d %s", r.Status, r.Body)
	}
	e.importarGetnet(t, "extrato-vendas.txt")
	e.importarGetnet(t, "extrato-consolidado.txt")
	extrato, _ := importarOFX(t, e.c, e.b.conta, lancOFX{"20261216", "195.00", "GN1", "GETNET CREDITO"}, lancOFX{"20261217", "95.80", "GN2", "GETNET ANTECIPACAO"}, lancOFX{"20261218", "11.11", "GN3", "OUTRO CREDITO"})
	rs := e.repassesGetnet(t)
	if len(rs) != 2 {
		t.Fatalf("repasses: %v", rs)
	}
	var dia, antec map[string]any
	for _, r := range rs {
		switch r["valor"] {
		case "195.00":
			dia = r
		case "95.80":
			antec = r
		}
	}
	if dia == nil || dia["pronto"] != true || dia["parcelas"] != 2.0 || dia["taxa"] != "5.00" {
		t.Fatalf("repasse do dia: %v (todos: %v)", dia, rs)
	}
	if antec == nil || antec["pronto"] != true || antec["parcelas"] != 1.0 || antec["taxa"] != "4.20" {
		t.Fatalf("repasse antecipado: %v (todos: %v)", antec, rs)
	}
	antes, _ := decimal.NewFromString(contaSaldo(t, e.c, e.b.conta))
	expect(t, e.c.do("POST", "/v1/financeiro/cartoes/repasses/"+dia["id"].(string)+"/conciliar", map[string]any{}), 200)
	expect(t, e.c.do("POST", "/v1/financeiro/cartoes/repasses/"+antec["id"].(string)+"/conciliar", map[string]any{}), 200)
	for nome, id := range contas {
		if l := e.c.do("GET", "/v1/financeiro/contas-a-receber/"+id, nil); l.M()["status"] != "confirmado" {
			t.Fatalf("conta %s quitada: %s", nome, l.Body)
		}
	}
	if depois, _ := decimal.NewFromString(contaSaldo(t, e.c, e.b.conta)); !depois.Sub(antes).Equal(decimal.RequireFromString("290.80")) {
		t.Fatalf("o líquido entra no banco: %s -> %s", antes, depois)
	}
	// a linha de 11,11 não casa com nenhum repasse: segue sem par
	if n := contar(t, e.h, `SELECT count(*) FROM extrato_linhas WHERE extrato_id = '`+extrato+`'::uuid AND descricao = 'OUTRO CREDITO' AND situacao = 'pendente'`); n != 1 {
		t.Fatalf("a linha sem par deveria seguir pendente: %d", n)
	}
	c := e.c.do("GET", "/v1/financeiro/cartoes/adquirentes/getnet/config", nil)
	expect(t, c, 200)
	if c.M()["codigo_afiliacao"] != "123456789" || c.M()["conectada"] != false || c.M()["rotulo_codigo"] != "código do estabelecimento" {
		t.Fatalf("config: %s", c.Body)
	}
	if r := e.c.do("POST", "/v1/financeiro/cartoes/adquirentes/getnet/sincronizar", map[string]any{}); r.Status != 409 {
		t.Fatalf("sincronizar sem API: %d %s", r.Status, r.Body)
	}
}

// Isolamento: o que a empresa A importou da Getnet não aparece para a B, e a liquidação da A (mesmo RV) não paga parcela da B
// (cartao_liquidacoes, com a coluna encargos da migration 1110, é da lista de TestIsolamento*).
func TestCartoesGetnetIsolamento(t *testing.T) {
	e := montarCartoes(t, "Cartoes Getnet Iso A")
	e.importarGetnet(t, "extrato-vendas.txt")
	e.importarGetnet(t, "extrato-consolidado.txt")
	b, _ := e.h.empresa("Cartoes Getnet Iso B")
	if n := len(lista2(t, b, "/v1/financeiro/cartoes/parcelas?adquirente=getnet")); n != 0 {
		t.Fatalf("a B enxerga %d parcela(s) da Getnet da A", n)
	}
	if n := len(lista2(t, b, "/v1/financeiro/cartoes/repasses?adquirente=getnet")); n != 0 {
		t.Fatalf("a B enxerga %d repasse(s) da Getnet da A", n)
	}
	expect(t, b.upload("/v1/financeiro/cartoes/adquirentes/getnet/arquivo", "extrato-vendas.txt", lerFixtureGetnet(t, "extrato-vendas.txt")), 201)
	itens := lista2(t, b, "/v1/financeiro/cartoes/parcelas?adquirente=getnet&per_page=200")
	if len(itens) != 6 {
		t.Fatalf("a B deveria ter as suas 6 parcelas: %d", len(itens))
	}
	for _, x := range itens {
		if p := x.(map[string]any); p["situacao"] != "prevista" {
			t.Fatalf("a liquidação da A não pode pagar parcela da B: %v", p)
		}
	}
}

// Um RV com vendas em arquivos diferentes: o custo da antecipação do resumo inteiro se reparte pelo bruto do resumo, e cada venda leva a sua
// fatia, qualquer que seja a ordem em que os arquivos chegam (2,00 e 1,00 de 3,00).
func TestCartoesGetnetAntecipacaoComRVDividido(t *testing.T) {
	ordens := map[string][]string{
		"venda-antecipacao-venda": {"extrato-rv-dividido-a.txt", "extrato-rv-dividido-ac.txt", "extrato-rv-dividido-b.txt"},
		"vendas-antecipacao":      {"extrato-rv-dividido-b.txt", "extrato-rv-dividido-a.txt", "extrato-rv-dividido-ac.txt"},
		"antecipacao-primeiro":    {"extrato-rv-dividido-ac.txt", "extrato-rv-dividido-a.txt", "extrato-rv-dividido-b.txt"},
	}
	for nome, arquivos := range ordens {
		t.Run(nome, func(t *testing.T) {
			e := montarCartoes(t, "Cartoes Getnet RV "+nome)
			for _, a := range arquivos {
				e.importarGetnet(t, a)
			}
			a, b := e.parcela(t, "123456789-16112026-300001", 2), e.parcela(t, "123456789-16112026-300002", 2)
			if a["situacao"] != "paga" || a["antecipada"] != true || a["taxa_mdr"] != "2.00" || a["taxa_antecipacao"] != "2.00" || a["valor_liquido"] != "96.00" {
				t.Fatalf("venda 300001: %v", a)
			}
			if b["situacao"] != "paga" || b["antecipada"] != true || b["taxa_mdr"] != "1.00" || b["taxa_antecipacao"] != "1.00" || b["valor_liquido"] != "48.00" {
				t.Fatalf("venda 300002: %v", b)
			}
			e.importarGetnet(t, arquivos[0])
			e.importarGetnet(t, arquivos[1])
			if a2 := e.parcela(t, "123456789-16112026-300001", 2); a2["taxa_antecipacao"] != "2.00" {
				t.Fatalf("reimportar não pode cobrar de novo: %v", a2)
			}
		})
	}
}

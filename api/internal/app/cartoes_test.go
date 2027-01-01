package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/adquirentes/stone"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/config"
)

// CON-01: conciliação de cartões (Stone). Arquivo de conciliação nos layouts oficiais, casamento com a conta a receber de cartão,
// taxa divergente, repasse × extrato do banco (linha, lote da OE-14 e desfazer), API pela Central e isolamento. A Stone é o falso do
// pacote stone (HTTP de verdade); nada aqui chama a rede.

const chaveStone = "chave-stone-teste-7788"

type cartaoEnv struct {
	c       *client
	h       *harness
	b       finBase
	falso   *stone.Falso
	credito string // forma de pagamento
	debito  string
	email   string
}

func lerFixtureStone(t *testing.T, nome string) []byte {
	t.Helper()
	b, err := os.ReadFile("../adquirentes/stone/testdata/" + nome)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func montarCartoes(t *testing.T, nome string) cartaoEnv {
	t.Helper()
	f := stone.NovoFalso(chaveStone)
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	h := setupCfg(t, func(c *config.Config) { c.StoneAPIURL = srv.URL })
	c, email := h.empresa(nome)
	e := cartaoEnv{c: c, h: h, b: montarFin(t, c), falso: f, email: email}
	for _, x := range lista(t, c, "/v1/financeiro/formas-pagamento") {
		switch x["tipo"] {
		case "cartao_credito":
			e.credito = x["id"].(string)
		case "cartao_debito":
			e.debito = x["id"].(string)
		}
	}
	if e.credito == "" || e.debito == "" {
		t.Fatal("faltam as formas de cartão padrão")
	}
	return e
}

func (e cartaoEnv) conta(t *testing.T, forma, desc, valor, venc string) string {
	t.Helper()
	return novoLanc(t, e.c, "receber", e.b.receber(map[string]any{"descricao": desc, "valor": valor, "vencimento": venc, "forma_pagamento_id": forma}))
}

func (e cartaoEnv) importar(t *testing.T, nome string, b []byte) map[string]any {
	t.Helper()
	r := e.c.upload("/v1/financeiro/cartoes/adquirentes/stone/arquivo", nome, b)
	expect(t, r, 201)
	return r.M()
}

func (e cartaoEnv) parcelas(t *testing.T, query string) []map[string]any {
	t.Helper()
	r := e.c.do("GET", "/v1/financeiro/cartoes/parcelas?"+query, nil)
	expect(t, r, 200)
	var out []map[string]any
	for _, x := range r.M()["items"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

func (e cartaoEnv) parcela(t *testing.T, nsu string, numero int) map[string]any {
	t.Helper()
	for _, p := range e.parcelas(t, "per_page=200") {
		if p["nsu"] == nsu && int(p["numero"].(float64)) == numero {
			return p
		}
	}
	t.Fatalf("parcela %s/%d não encontrada", nsu, numero)
	return nil
}

func (e cartaoEnv) config(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	r := e.c.do("PUT", "/v1/financeiro/cartoes/adquirentes/stone/config", body)
	expect(t, r, 200)
	return r.M()
}

func (e cartaoEnv) repasses(t *testing.T) []map[string]any {
	t.Helper()
	r := e.c.do("GET", "/v1/financeiro/cartoes/repasses", nil)
	expect(t, r, 200)
	var out []map[string]any
	for _, x := range r.M()["items"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

// Importação idempotente: o mesmo arquivo não entra duas vezes e a venda que aparece em arquivos de dias diferentes é completada.
func TestCartoesImportacaoIdempotente(t *testing.T) {
	e := montarCartoes(t, "Cartoes Importa")
	cap := lerFixtureStone(t, "captura.xml")
	liq := lerFixtureStone(t, "liquidacao.xml")

	r := e.importar(t, "stone-20261116.xml", cap)
	if r["transacoes"] != 4.0 || r["parcelas"] != 6.0 || r["novas"] != 4.0 || r["eventos"] != 2.0 || r["pagamentos"] != 0.0 || r["repetido"] != false {
		t.Fatalf("primeira importação: %v", r)
	}
	if contar(t, e.h, `SELECT count(*) FROM cartao_parcelas`) != 6 || contar(t, e.h, `SELECT count(*) FROM cartao_eventos`) != 2 {
		t.Fatal("contagem de parcelas e eventos")
	}
	// o mesmo arquivo de novo (e compactado, com outro nome): nada novo
	r = e.importar(t, "outro-nome.xml", cap)
	if r["repetido"] != true || r["novas"] != 0.0 || r["arquivo_id"] != nil {
		t.Fatalf("reimportação: %v", r)
	}
	if contar(t, e.h, `SELECT count(*) FROM cartao_transacoes`) != 4 || contar(t, e.h, `SELECT count(*) FROM cartao_arquivos`) != 1 {
		t.Fatal("a reimportação criou registros")
	}
	// os dados da venda
	p := e.parcela(t, "NSU-0001", 2)
	if p["bandeira"] != "Visa" || p["metodo"] != "credito" || p["autorizacao"] != "A1B2C3" || p["valor_bruto"] != "100.00" || p["valor_liquido"] != "96.75" || p["taxa_mdr"] != "3.25" ||
		p["taxa_pct"] != "3.25" || p["previsao"] != "2027-01-15" || p["situacao"] != "prevista" || p["ref_externa"] != "PED-1001" || p["num_parcelas"] != 3.0 {
		t.Fatalf("parcela 2 de NSU-0001: %v", p)
	}
	if p := e.parcela(t, "NSU-0004", 1); p["venda_situacao"] != "cancelada" || p["situacao"] != "cancelada" || p["bandeira"] != "Elo" {
		t.Fatalf("venda cancelada: %v", p)
	}
	if p := e.parcela(t, "NSU-0008", 1); p["venda_situacao"] != "chargeback" || p["situacao"] != "chargeback" {
		t.Fatalf("chargeback: %v", p)
	}
	// o arquivo do dia do pagamento completa as parcelas (data real, taxa única e antecipação) e traz o repasse
	r = e.importar(t, "stone-20261216.xml", liq)
	if r["novas"] != 0.0 || r["atualizadas"] != 2.0 || r["pagamentos"] != 1.0 {
		t.Fatalf("liquidação: %v", r)
	}
	p = e.parcela(t, "NSU-0001", 1)
	if p["situacao"] != "paga" || p["pago_em"] != "2026-12-16" || p["previsao"] != "2026-12-16" {
		t.Fatalf("parcela paga: %v", p)
	}
	q := e.parcela(t, "NSU-0002", 1)
	if q["antecipada"] != true || q["taxa_mdr"] != "2.75" || q["valor_liquido"] != "47.25" || q["taxa_pct"] != "" || q["pago_em"] != "2026-12-16" || q["bandeira"] != "Mastercard" {
		t.Fatalf("antecipada com taxa única: %v", q)
	}
	// o arquivo de captura de novo, depois da liquidação, não desfaz o pagamento (reenvio de arquivo antigo com outro conteúdo)
	velho := []byte(strings.Replace(string(cap), "<FileId>1</FileId>", "<FileId>9</FileId>", 1))
	r = e.importar(t, "reenviado.xml", velho)
	if r["novas"] != 0.0 || r["atualizadas"] != 0.0 {
		t.Fatalf("reenvio com outro hash: %v", r)
	}
	if p := e.parcela(t, "NSU-0001", 1); p["situacao"] != "paga" || p["valor_liquido"] != "96.75" {
		t.Fatalf("o reenvio desfez o pagamento: %v", p)
	}
	// arquivos inválidos
	for nome, b := range map[string]string{"texto": "não é xml", "outro": "<Outro/>", "vazio": ""} {
		if r := e.c.upload("/v1/financeiro/cartoes/adquirentes/stone/arquivo", nome+".xml", []byte(b)); r.Status != 422 && r.Status != 400 {
			t.Fatalf("%s: esperava erro, veio %d %s", nome, r.Status, r.Body)
		}
	}
	expect(t, e.c.upload("/v1/financeiro/cartoes/adquirentes/outra/arquivo", "x.xml", cap), 422)
}

// Casamento com a conta a receber: NSU escrito na conta, valor e data, tolerância e ambiguidade.
func TestCartoesCasamentoComContaAReceber(t *testing.T) {
	e := montarCartoes(t, "Cartoes Casa")
	// NSU na descrição (venda no débito); três parcelas do crédito só por valor e data; uma conta fora da tolerância
	lNSU := e.conta(t, e.debito, "Venda balcão NSU-0002", "50,00", "2026-11-30")
	l1 := e.conta(t, e.credito, "Venda 1001 1/3", "100,00", "2026-12-17") // 1 dia da previsão: dentro de 3
	l2 := e.conta(t, e.credito, "Venda 1001 2/3", "100,00", "2027-01-15")
	l3 := e.conta(t, e.credito, "Venda 1001 3/3", "100,05", "2027-02-20") // 6 dias: fora da tolerância
	e.config(t, map[string]any{"tolerancia_dias": 3, "tolerancia_valor": "0,05"})
	r := e.importar(t, "stone-20261116.xml", lerFixtureStone(t, "captura.xml"))
	if r["casadas_contas"] != 3.0 {
		t.Fatalf("casadas: %v", r)
	}
	ligada := func(nsu string, n int) (string, string) {
		p := e.parcela(t, nsu, n)
		id, _ := p["lancamento_id"].(string)
		cas, _ := p["casamento"].(string)
		return id, cas
	}
	if id, como := ligada("NSU-0002", 1); id != lNSU || como != "nsu" {
		t.Fatalf("NSU: %s %s", id, como)
	}
	if id, como := ligada("NSU-0001", 1); id != l1 || como != "valor_data" {
		t.Fatalf("valor e data: %s %s", id, como)
	}
	if id, _ := ligada("NSU-0001", 2); id != l2 {
		t.Fatalf("parcela 2: %s", id)
	}
	if id, _ := ligada("NSU-0001", 3); id != "" {
		t.Fatalf("a parcela 3 está fora da tolerância de data: %s", id)
	}
	// sem conta: aparece no filtro e os candidatos sugerem a conta mais próxima; vincular à mão
	sem := e.parcelas(t, "conta=sem_conta&situacao=prevista")
	if len(sem) != 1 || sem[0]["nsu"] != "NSU-0001" || sem[0]["numero"] != 3.0 {
		t.Fatalf("sem conta: %v", sem)
	}
	pid := sem[0]["id"].(string)
	cand := e.c.do("GET", "/v1/financeiro/cartoes/parcelas/"+pid+"/candidatos", nil)
	expect(t, cand, 200)
	var cs []map[string]any
	cand.JSON(&cs)
	if len(cs) == 0 || cs[0]["lancamento_id"] != l3 {
		t.Fatalf("candidatos: %s", cand.Body)
	}
	expect(t, e.c.do("POST", "/v1/financeiro/cartoes/parcelas/"+pid+"/vincular", map[string]any{"lancamento_id": l1}), 409) // já é de outra parcela
	v := e.c.do("POST", "/v1/financeiro/cartoes/parcelas/"+pid+"/vincular", map[string]any{"lancamento_id": l3})
	expect(t, v, 200)
	if v.M()["casamento"] != "manual" || v.M()["lancamento_id"] != l3 {
		t.Fatalf("vínculo manual: %s", v.Body)
	}
	d := e.c.do("POST", "/v1/financeiro/cartoes/parcelas/"+pid+"/desvincular", nil)
	expect(t, d, 200)
	if d.M()["lancamento_id"] != nil {
		t.Fatalf("desvincular: %s", d.Body)
	}
	// reprocessar com a conta já cadastrada não casa (fora da tolerância) e não quebra
	rp := e.c.do("POST", "/v1/financeiro/cartoes/adquirentes/stone/reprocessar", nil)
	expect(t, rp, 200)
	if rp.M()["casadas_contas"] != 0.0 {
		t.Fatalf("reprocessar: %s", rp.Body)
	}
	// ambiguidade: duas contas iguais para a mesma parcela, mesma data: não casa sozinho
	e2 := montarCartoes(t, "Cartoes Ambiguo")
	e2.conta(t, e2.credito, "Venda A", "100,00", "2026-12-16")
	e2.conta(t, e2.credito, "Venda B", "100,00", "2026-12-16")
	r = e2.importar(t, "stone-20261116.xml", lerFixtureStone(t, "captura.xml"))
	if r["casadas_contas"] != 0.0 {
		t.Fatalf("ambíguo não casa: %v", r)
	}
	// a conta casada só serve a uma parcela e a de outra empresa nunca aparece
	expect(t, e2.c.do("POST", "/v1/financeiro/cartoes/parcelas/"+pid+"/vincular", map[string]any{"lancamento_id": l3}), 404)
}

// Taxa esperada: a da forma de pagamento da conta casada ou a da configuração; antecipação com taxa única não é conferida.
func TestCartoesTaxaDivergente(t *testing.T) {
	e := montarCartoes(t, "Cartoes Taxa")
	e.conta(t, e.credito, "Venda 1001 1/3", "100,00", "2026-12-16")
	e.importar(t, "stone-20261116.xml", lerFixtureStone(t, "captura.xml"))
	e.importar(t, "stone-20261216.xml", lerFixtureStone(t, "liquidacao.xml"))
	// sem taxa esperada em lugar nenhum: nada a conferir
	if n := len(e.parcelas(t, "divergentes=true")); n != 0 {
		t.Fatalf("sem taxa esperada não há divergência: %d", n)
	}
	// a configuração vale para todas as parcelas já importadas
	cfg := e.config(t, map[string]any{"mdr_credito": "2,00", "mdr_debito": "1,50", "tolerancia_taxa": "0,10"})
	if cfg["mdr_credito"] != "2.00" || cfg["salva"] != true {
		t.Fatalf("config: %v", cfg)
	}
	div := e.parcelas(t, "divergentes=true&per_page=200")
	nsus := map[string]int{}
	for _, p := range div {
		nsus[p["nsu"].(string)]++
	}
	// crédito 3,25% (NSU-0001, 3 parcelas), 3,5% (NSU-0004 cancelada fica de fora) e 3,0% (NSU-0008 chargeback); o débito está em 1,5% e a antecipada não é conferida
	if nsus["NSU-0001"] != 3 || nsus["NSU-0008"] != 1 || nsus["NSU-0002"] != 0 || len(div) != 4 {
		t.Fatalf("divergentes: %v", nsus)
	}
	if p := e.parcela(t, "NSU-0001", 1); p["taxa_esperada_pct"] != "2.00" || p["taxa_pct"] != "3.25" || p["divergente"] != true {
		t.Fatalf("parcela divergente: %v", p)
	}
	if p := e.parcela(t, "NSU-0002", 1); p["divergente"] != false || p["taxa_pct"] != "" {
		t.Fatalf("a antecipada com taxa única não é conferida: %v", p)
	}
	// a taxa da forma de pagamento da conta casada tem prioridade sobre a da configuração
	r := e.c.do("PUT", "/v1/financeiro/formas-pagamento/"+e.credito, map[string]any{"nome": "Cartão de crédito", "tipo": "cartao_credito", "taxa_operadora": "3,25"})
	expect(t, r, 200)
	// o reprocessamento que muda a conferência é registrado; o repetido, que não muda nada, não (CON-70A)
	emp := e.h.tenantDe(t, "Cartoes Taxa")
	reprocessa := func(linhas int) {
		t.Helper()
		confereRegistros(t, e.h, e.c, emp, []registroOp{{"cartao_parcela", "reprocessadas", "POST", "/v1/financeiro/cartoes/adquirentes/stone/reprocessar", nil, linhas}})
	}
	reprocessa(1)
	reprocessa(0)
	if p := e.parcela(t, "NSU-0001", 1); p["divergente"] != false || p["taxa_esperada_pct"] != "3.25" {
		t.Fatalf("a forma da conta casada manda: %v", p)
	}
	if p := e.parcela(t, "NSU-0001", 2); p["divergente"] != true { // a parcela 2 não tem conta casada: vale a configuração
		t.Fatalf("sem conta casada vale a configuração: %v", p)
	}
	res := e.c.do("GET", "/v1/financeiro/cartoes/adquirentes/stone/resumo", nil)
	expect(t, res, 200)
	if res.M()["divergentes_qtd"] != 3.0 {
		t.Fatalf("resumo: %s", res.Body)
	}
	// tolerâncias e valores inválidos
	expect(t, e.c.do("PUT", "/v1/financeiro/cartoes/adquirentes/stone/config", map[string]any{"mdr_credito": "120"}), 422)
	expect(t, e.c.do("PUT", "/v1/financeiro/cartoes/adquirentes/stone/config", map[string]any{"tolerancia_valor": "99,00"}), 422)
	expect(t, e.c.do("PUT", "/v1/financeiro/cartoes/adquirentes/stone/config", map[string]any{"plano_taxa_id": e.b.receita}), 422) // plano de receita não serve para a taxa
	expect(t, e.c.do("PUT", "/v1/financeiro/cartoes/adquirentes/stone/config", map[string]any{"plano_taxa_id": uuid.NewString()}), 422)
}

type repasseEnv struct {
	cartaoEnv
	l1, l2  string // contas a receber
	extrato string
}

// montarRepasse deixa tudo pronto para conciliar: contas a receber casadas, arquivos importados, config e o extrato com o depósito.
func montarRepasse(t *testing.T, nome string) repasseEnv {
	t.Helper()
	e := montarCartoes(t, nome)
	r := repasseEnv{cartaoEnv: e}
	r.l1 = e.conta(t, e.credito, "Venda 1001 1/3", "100,00", "2026-12-16")
	r.l2 = e.conta(t, e.debito, "Venda balcão NSU-0002", "50,00", "2026-11-17")
	e.config(t, map[string]any{"conta_bancaria_id": e.b.conta, "plano_taxa_id": e.b.despesa})
	e.importar(t, "stone-20261116.xml", lerFixtureStone(t, "captura.xml"))
	e.importar(t, "stone-20261216.xml", lerFixtureStone(t, "liquidacao.xml"))
	r.extrato, _ = importarOFX(t, e.c, e.b.conta, lancOFX{"20261216", "144.00", "STN1", "CRED STONE REPASSE"}, lancOFX{"20261216", "-35.00", "TAR1", "TARIFA"})
	return r
}

// Repasse × extrato: conciliação pela linha, baixa com a taxa como despesa na conta do plano, desfazer e idempotência.
func TestCartoesRepasseConciliaComExtrato(t *testing.T) {
	e := montarRepasse(t, "Cartoes Repasse")
	rep := e.repasses(t)
	if len(rep) != 1 || rep[0]["valor"] != "144.00" || rep[0]["carteira"] != "Visa Crédito" || rep[0]["pronto"] != true || rep[0]["linhas_candidatas"] != 1.0 || rep[0]["parcelas"] != 2.0 || rep[0]["taxa"] != "6.00" {
		t.Fatalf("repasse pronto: %v", rep)
	}
	id := rep[0]["id"].(string)
	linhas := e.c.do("GET", "/v1/financeiro/cartoes/repasses/"+id+"/linhas", nil)
	expect(t, linhas, 200)
	var ls []map[string]any
	linhas.JSON(&ls)
	if len(ls) != 1 || ls[0]["valor"] != "144.00" {
		t.Fatalf("linhas candidatas: %s", linhas.Body)
	}
	saldoAntes := contaSaldo(t, e.c, e.b.conta)
	r := e.c.do("POST", "/v1/financeiro/cartoes/repasses/"+id+"/conciliar", map[string]any{"linha_id": ls[0]["linha_id"]})
	expect(t, r, 200)
	if r.M()["conciliado"] != true || r.M()["linha_id"] != ls[0]["linha_id"] {
		t.Fatalf("conciliado: %s", r.Body)
	}
	// as duas contas a receber foram baixadas pelo bruto, com a taxa como tarifa na conta do plano escolhida
	for lanc, tarifa := range map[string]string{e.l1: "3.25", e.l2: "2.75"} {
		var valor, tar decimal.Decimal
		var plano *uuid.UUID
		if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT valor, tarifa, tarifa_plano_id FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NULL`, lanc).Scan(&valor, &tar, &plano); err != nil {
			t.Fatal(err)
		}
		if tar.StringFixed(2) != tarifa || plano == nil || plano.String() != e.b.despesa {
			t.Fatalf("baixa de %s: valor %s tarifa %s plano %v", lanc, valor, tar, plano)
		}
		if l := e.c.do("GET", "/v1/financeiro/contas-a-receber/"+lanc, nil); l.M()["status"] != "confirmado" {
			t.Fatalf("a conta a receber deveria estar quitada: %s", l.Body)
		}
	}
	// o dinheiro que entra no banco é o líquido
	antes, _ := decimal.NewFromString(saldoAntes)
	depois, _ := decimal.NewFromString(contaSaldo(t, e.c, e.b.conta))
	if !depois.Sub(antes).Equal(decimal.RequireFromString("144.00")) {
		t.Fatalf("saldo: %s -> %s", antes, depois)
	}
	var sit, regra string
	var agrupada bool
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT situacao, regra, agrupada FROM extrato_linhas WHERE id = $1`, ls[0]["linha_id"]).Scan(&sit, &regra, &agrupada); err != nil || sit != "conciliada" || regra != "cartao" || !agrupada {
		t.Fatalf("linha: %s %s %v %v", sit, regra, agrupada, err)
	}
	if contar(t, e.h, `SELECT count(*) FROM extrato_linha_itens WHERE linha_id = $1`, uuid.MustParse(ls[0]["linha_id"].(string))) != 2 {
		t.Fatal("a linha deveria ter 2 itens")
	}
	// de novo: conflito, e a linha já resolvida não é oferecida
	expect(t, e.c.do("POST", "/v1/financeiro/cartoes/repasses/"+id+"/conciliar", map[string]any{"linha_id": ls[0]["linha_id"]}), 409)
	if p := e.parcela(t, "NSU-0001", 1); p["conciliada"] != true {
		t.Fatalf("parcela conciliada: %v", p)
	}
	// com a conta baixada pela conciliação não dá para trocar o vínculo
	pid := e.parcela(t, "NSU-0001", 1)["id"].(string)
	expect(t, e.c.do("POST", "/v1/financeiro/cartoes/parcelas/"+pid+"/desvincular", nil), 409)
	// desfazer a linha estorna as baixas e o repasse volta para a fila
	expect(t, e.c.do("POST", "/v1/financeiro/extratos/"+e.extrato+"/linhas/"+ls[0]["linha_id"].(string)+"/desfazer", nil), 200)
	if l := e.c.do("GET", "/v1/financeiro/contas-a-receber/"+e.l1, nil); l.M()["status"] == "confirmado" {
		t.Fatalf("a baixa deveria ter sido estornada: %s", l.Body)
	}
	if rep := e.repasses(t); rep[0]["conciliado"] != false || rep[0]["pronto"] != true {
		t.Fatalf("o repasse volta para a fila: %v", rep)
	}
	if p := e.parcela(t, "NSU-0001", 1); p["conciliada"] != false {
		t.Fatalf("a parcela volta a ficar sem baixa: %v", p)
	}
	if depois, _ := decimal.NewFromString(contaSaldo(t, e.c, e.b.conta)); !depois.Equal(antes) {
		t.Fatalf("o saldo deveria voltar: %s", depois)
	}
	// concilia de novo, agora sem escolher a linha (a única que casa)
	expect(t, e.c.do("POST", "/v1/financeiro/cartoes/repasses/"+id+"/conciliar", map[string]any{}), 200)
}

// O lote da conciliação (OE-14) já enxerga o repasse: a proposta vem como «cartao» e o lote concilia e desfaz.
func TestCartoesLoteDaConciliacao(t *testing.T) {
	e := montarRepasse(t, "Cartoes Lote")
	ls, pg := linhasLote(t, e.c, e.extrato)
	l := ls["STN1"]
	if l.Proposta == nil || l.Proposta.Origem != "cartao" || l.Proposta.Acao != "cartao" || l.Proposta.Pontos < 90 {
		t.Fatalf("proposta do repasse: %+v", l.Proposta)
	}
	if ls["TAR1"].Proposta != nil || pg.ComProposta != 1 {
		t.Fatalf("a tarifa de saída não casa com repasse: %+v / %d", ls["TAR1"].Proposta, pg.ComProposta)
	}
	// simulação não grava
	sim := loteDe(t, e.c.do("POST", "/v1/financeiro/extratos/"+e.extrato+"/lote", map[string]any{"limite": 90, "simular": true}), 200)
	if sim.Modo != "simulado" || sim.Conciliadas != 1 || contar(t, e.h, `SELECT count(*) FROM cartao_pagamentos WHERE extrato_linha_id IS NOT NULL`) != 0 {
		t.Fatalf("simulação: %+v", sim)
	}
	res := loteDe(t, e.c.do("POST", "/v1/financeiro/extratos/"+e.extrato+"/lote", map[string]any{"limite": 90}), 200)
	if res.Modo != "aplicado" || res.Conciliadas != 1 || res.Falhas != 0 || res.LoteID == nil || res.Itens[0].Acao != "cartao" || res.Itens[0].Origem != "cartao" {
		t.Fatalf("lote: %+v", res)
	}
	if contar(t, e.h, `SELECT count(*) FROM cartao_pagamentos WHERE extrato_linha_id IS NOT NULL`) != 1 {
		t.Fatal("o repasse deveria estar conciliado")
	}
	if p := e.parcela(t, "NSU-0002", 1); p["conciliada"] != true {
		t.Fatalf("parcela: %v", p)
	}
	// desfazer o lote devolve tudo
	d := loteDe(t, e.c.do("POST", "/v1/financeiro/extratos/"+e.extrato+"/lotes/"+*res.LoteID+"/desfazer", nil), 200)
	if d.Falhas != 0 {
		t.Fatalf("desfazer lote: %+v", d)
	}
	if contar(t, e.h, `SELECT count(*) FROM cartao_pagamentos WHERE extrato_linha_id IS NOT NULL`) != 0 || contar(t, e.h, `SELECT count(*) FROM cartao_parcelas WHERE baixa_id IS NOT NULL`) != 0 {
		t.Fatal("o desfazer do lote deveria soltar o repasse e as parcelas")
	}
	// uma regra salva do usuário continua valendo antes do repasse (OE-14): «STONE» vira lançamento criado
	novaRegra(t, e.c, map[string]any{"nome": "Stone qualquer", "acao": "criar", "texto": "STONE", "sentido": "entrada", "plano_conta_id": e.b.receita, "forma_pagamento_id": e.b.din})
	ls, _ = linhasLote(t, e.c, e.extrato)
	if p := ls["STN1"].Proposta; p == nil || p.Acao != "criar" {
		t.Fatalf("a regra salva vem antes do repasse: %+v", p)
	}
}

// Repasse em lote pela tela de cartões, e as recusas: parcela sem conta a receber, valor que não fecha, ajuste de chargeback.
func TestCartoesRepasseRecusas(t *testing.T) {
	e := montarCartoes(t, "Cartoes Recusa")
	e.config(t, map[string]any{"conta_bancaria_id": e.b.conta, "plano_taxa_id": e.b.despesa})
	e.conta(t, e.credito, "Venda 1001 1/3", "100,00", "2026-12-16") // a outra parcela (NSU-0002) fica sem conta
	e.importar(t, "stone-20261116.xml", lerFixtureStone(t, "captura.xml"))
	e.importar(t, "stone-20261216.xml", lerFixtureStone(t, "liquidacao.xml"))
	extrato, _ := importarOFX(t, e.c, e.b.conta, lancOFX{"20261216", "144.00", "STN1", "CRED STONE"})
	rep := e.repasses(t)[0]
	if rep["pronto"] != false || !strings.Contains(rep["bloqueio"].(string), "1 parcela deste repasse ainda não tem conta a receber") || !strings.Contains(rep["bloqueio"].(string), "NSU-0002") {
		t.Fatalf("bloqueio: %v", rep)
	}
	id := rep["id"].(string)
	r := e.c.do("POST", "/v1/financeiro/cartoes/repasses/"+id+"/conciliar", map[string]any{})
	expect(t, r, 409)
	if contar(t, e.h, `SELECT count(*) FROM lancamento_baixas`) != 0 {
		t.Fatal("recusa não pode deixar baixa pela metade")
	}
	// lote: pulado/falha com motivo, sem derrubar
	lote := e.c.do("POST", "/v1/financeiro/cartoes/adquirentes/stone/repasses/conciliar", nil)
	expect(t, lote, 200)
	if lote.M()["falhas"] != 1.0 || lote.M()["conciliados"] != 0.0 {
		t.Fatalf("lote de repasses: %s", lote.Body)
	}
	// vincula a parcela que faltava: agora fecha
	l2 := e.conta(t, e.debito, "Venda NSU-0002", "50,00", "2026-11-17")
	expect(t, e.c.do("POST", "/v1/financeiro/cartoes/adquirentes/stone/reprocessar", nil), 200)
	if e.parcela(t, "NSU-0002", 1)["lancamento_id"] != l2 {
		t.Fatal("deveria casar pela conta nova")
	}
	// conta com saldo diferente do bruto: recusa e explica
	expect(t, e.c.do("PUT", "/v1/financeiro/contas-a-receber/"+l2, e.b.receber(map[string]any{"descricao": "Venda NSU-0002", "valor": "55,00", "vencimento": "2026-11-17", "forma_pagamento_id": e.debito})), 200)
	r = e.c.do("POST", "/v1/financeiro/cartoes/repasses/"+id+"/conciliar", map[string]any{})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "saldo de R$ 55,00") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	expect(t, e.c.do("PUT", "/v1/financeiro/contas-a-receber/"+l2, e.b.receber(map[string]any{"descricao": "Venda NSU-0002", "valor": "50,00", "vencimento": "2026-11-17", "forma_pagamento_id": e.debito})), 200)
	// agora o lote da tela concilia, e dá para repetir sem efeito
	lote = e.c.do("POST", "/v1/financeiro/cartoes/adquirentes/stone/repasses/conciliar", nil)
	expect(t, lote, 200)
	if lote.M()["conciliados"] != 1.0 || lote.M()["falhas"] != 0.0 {
		t.Fatalf("lote: %s", lote.Body)
	}
	lote = e.c.do("POST", "/v1/financeiro/cartoes/adquirentes/stone/repasses/conciliar", nil)
	expect(t, lote, 200)
	if len(lote.M()["itens"].([]any)) != 0 {
		t.Fatalf("nada a conciliar de novo: %s", lote.Body)
	}
	_ = extrato
}

// Chargeback descontado no repasse: a conciliação não adivinha, pede para conciliar à mão.
func TestCartoesRepasseComChargebackDescontado(t *testing.T) {
	e := montarCartoes(t, "Cartoes Chargeback")
	e.config(t, map[string]any{"conta_bancaria_id": e.b.conta})
	e.conta(t, e.credito, "Venda 1001 1/3", "100,00", "2026-12-16")
	e.conta(t, e.debito, "Venda NSU-0002", "50,00", "2026-11-17")
	e.importar(t, "stone-20261116.xml", lerFixtureStone(t, "captura.xml"))
	// o chargeback do arquivo de captura é cobrado em 2026-12-02: o repasse desse dia vem líquido dele
	liq := strings.NewReplacer("20261216", "20261202").Replace(string(lerFixtureStone(t, "liquidacao.xml")))
	liq = strings.Replace(liq, "<TotalAmount>144.000000</TotalAmount>", "<TotalAmount>46.000000</TotalAmount>", 1) // 144 - 98
	e.importar(t, "stone-20261202.xml", []byte(liq))
	rep := e.repasses(t)[0]
	if rep["pronto"] != false || !strings.Contains(rep["bloqueio"].(string), "chargeback descontado (R$ 98,00)") {
		t.Fatalf("ajuste: %v", rep)
	}
}

// API pela Central: conectar com a chave, buscar os dias que faltam sem repetir, erros da Stone sem vazar a chave.
func TestCartoesSincronizaPelaAPI(t *testing.T) {
	e := montarCartoes(t, "Cartoes API")
	// sem conexão: pede para conectar
	expect(t, e.c.do("POST", "/v1/financeiro/cartoes/adquirentes/stone/sincronizar", map[string]any{}), 409)
	card := cartaoInteg(t, e.c, "stone")
	if card["estado"] != "disponivel" || card["conector_pronto"] != true {
		t.Fatalf("o cartão da Stone deveria estar disponível: %v", card)
	}
	campos := func(chave, codigo string) map[string]any {
		return map[string]any{"campos": map[string]string{"chave_api": chave, "codigo_afiliacao": codigo}}
	}
	ontem := relogioFixo(t)
	dia := func(n int) string { return ontem.AddDate(0, 0, -n).Format("20060102") }
	arq := func(d, nsu, valor string) []byte {
		return []byte(fmt.Sprintf(`<Conciliation><Header><GenerationDateTime>%[1]s050000</GenerationDateTime><StoneCode>185346049</StoneCode><LayoutVersion>2.5</LayoutVersion><ReferenceDate>%[1]s</ReferenceDate></Header>
<FinancialTransactions><Transaction><Events><Captures>1</Captures></Events><AcquirerTransactionKey>%[2]s</AcquirerTransactionKey><CaptureLocalDateTime>%[1]s100000</CaptureLocalDateTime><AccountType>1</AccountType><NumberOfInstallments>1</NumberOfInstallments><CapturedAmount>%[3]s</CapturedAmount><IssuerAuthorizationCode>X%[2]s</IssuerAuthorizationCode><BrandId>1</BrandId>
<Installments><Installment><InstallmentNumber>1</InstallmentNumber><GrossAmount>%[3]s</GrossAmount><NetAmount>9.850000</NetAmount><PrevisionPaymentDate>%[1]s</PrevisionPaymentDate><MdrAmount>0.150000</MdrAmount></Installment></Installments></Transaction></FinancialTransactions></Conciliation>`, d, nsu, valor))
	}
	e.falso.Arquivo("185346049", dia(1), arq(dia(1), "NSU100001", "10.000000"))
	e.falso.Arquivo("185346049", dia(2), arq(dia(2), "NSU100002", "10.000000"))
	e.falso.Arquivo("185346049", dia(3), arq(dia(3), "NSU100003", "10.000000"))
	// chave errada e StoneCode de outro CNPJ: recusados sem gravar nada e sem repetir a chave
	rr := e.c.do("POST", "/v1/integracoes/provedores/stone/conexoes", campos("chave-errada-0000", "185346049"))
	expect(t, rr, 422)
	if !strings.Contains(string(rr.Body), "não aceitou a chave") || strings.Contains(string(rr.Body), "chave-errada-0000") {
		t.Fatalf("mensagem: %s", rr.Body)
	}
	expect(t, e.c.do("POST", "/v1/integracoes/provedores/stone/conexoes", campos(chaveStone, "999999999")), 422)
	if contar(t, e.h, `SELECT count(*) FROM integracoes_conexoes`) != 0 {
		t.Fatal("chave recusada não grava conexão")
	}
	rc := e.c.do("POST", "/v1/integracoes/provedores/stone/conexoes", campos(chaveStone, "185346049"))
	expect(t, rc, 200)
	if rc.M()["apelido"] != "Stone 185346049" {
		t.Fatalf("conexão: %s", rc.Body)
	}
	// a chave está cifrada e não vaza
	var cif []byte
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT cifrado FROM integracoes_credenciais WHERE campo = 'chave_api'`).Scan(&cif); err != nil || strings.Contains(string(cif), chaveStone) {
		t.Fatalf("a chave deveria estar cifrada: %v", err)
	}
	// a loja só recebe o arquivo do seu próprio StoneCode: sem o código, ou com o de outra conexão, não busca nada (os pedidos de antes são
	// os da conferência da chave ao salvar a conexão)
	antes := len(e.falso.PedidosFeitos())
	expect(t, e.c.do("POST", "/v1/financeiro/cartoes/adquirentes/stone/sincronizar", map[string]any{}), 409)
	e.config(t, map[string]any{"codigo_afiliacao": "111222333"})
	if r := e.c.do("POST", "/v1/financeiro/cartoes/adquirentes/stone/sincronizar", map[string]any{}); r.Status != 409 || !strings.Contains(string(r.Body), "Nenhuma conexão") {
		t.Fatalf("StoneCode sem conexão: %d %s", r.Status, r.Body)
	}
	if n := len(e.falso.PedidosFeitos()) - antes; n != 0 {
		t.Fatalf("nada deveria ter sido pedido à Stone: %d", n)
	}
	expect(t, e.c.do("PUT", "/v1/financeiro/cartoes/adquirentes/stone/config", map[string]any{"codigo_afiliacao": "12ab"}), 422)
	if cfg := e.config(t, map[string]any{"codigo_afiliacao": "185346049"}); cfg["conectada"] != true || cfg["codigo_afiliacao"] != "185346049" {
		t.Fatalf("config com o código da conexão: %v", cfg)
	}
	// 1ª rodada: os 3 dias (dias=3)
	r := e.c.do("POST", "/v1/financeiro/cartoes/adquirentes/stone/sincronizar", map[string]any{"dias": 3})
	expect(t, r, 200)
	if r.M()["dias"] != 3.0 || r.M()["arquivos"] != 3.0 || r.M()["novas"] != 3.0 || r.M()["ate"] != ontem.AddDate(0, 0, -1).Format("2006-01-02") {
		t.Fatalf("sincronizar: %s", r.Body)
	}
	if strings.Contains(string(r.Body), chaveStone) {
		t.Fatal("a chave apareceu na resposta")
	}
	// 2ª rodada: em dia (ontem é o último dia possível)
	r = e.c.do("POST", "/v1/financeiro/cartoes/adquirentes/stone/sincronizar", map[string]any{"dias": 3})
	expect(t, r, 200)
	if r.M()["arquivos"] != 0.0 || !strings.Contains(r.M()["mensagem"].(string), "já foram importados") {
		t.Fatalf("já em dia: %s", r.Body)
	}
	pedidos := len(e.falso.PedidosFeitos())
	if contar(t, e.h, `SELECT count(*) FROM cartao_transacoes`) != 3 || contar(t, e.h, `SELECT count(*) FROM cartao_arquivos WHERE origem = 'api'`) != 3 {
		t.Fatal("deveria ter 3 vendas e 3 arquivos da API")
	}
	_ = pedidos
	// o que a rodada diária faz: com sync_ate em dia não pede nada
	if err := e.h.app.Financeiro.RodarCartoesEmpresa(authDe(t, e), "stone"); err != nil {
		t.Fatal(err)
	}
	if n := len(e.falso.PedidosFeitos()); n != pedidos {
		t.Fatalf("a rodada não deveria pedir nada em dia: %d -> %d", pedidos, n)
	}
	// a Stone fora do ar: erro claro, a conexão fica com erro e o que já entrou continua
	e.falso.Falha = 503
	e.h.db.Sys.Exec(context.Background(), `UPDATE cartao_config SET sync_ate = sync_ate - 2`)
	r = e.c.do("POST", "/v1/financeiro/cartoes/adquirentes/stone/sincronizar", map[string]any{})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "indisponível") {
		t.Fatalf("503: %s", r.Body)
	}
	e.falso.Falha = 0
	if contar(t, e.h, `SELECT count(*) FROM cartao_transacoes`) != 3 {
		t.Fatal("o erro não deveria mexer no que já entrou")
	}
	// 401: a conexão vai para erro com a mensagem; a chave nunca aparece na atividade
	e.falso.Chave = "outra-chave"
	r = e.c.do("POST", "/v1/financeiro/cartoes/adquirentes/stone/sincronizar", map[string]any{})
	expect(t, r, 409)
	if st := textoSQL(t, e.h, `SELECT estado FROM integracoes_conexoes`); st != "erro" {
		t.Fatalf("estado da conexão: %s", st)
	}
	for _, q := range []string{`SELECT coalesce(string_agg(resumo, ' '), '') FROM integracoes_eventos`, `SELECT coalesce(string_agg(dados::text, ' '), '') FROM audit_log`} {
		if strings.Contains(textoSQL(t, e.h, q), chaveStone) {
			t.Fatal("chave na atividade ou na auditoria")
		}
	}
}

func authDe(t *testing.T, e cartaoEnv) context.Context {
	t.Helper()
	tenant := tenantDe(t, e.h, e.email)
	return authctx.With(context.Background(), authctx.Principal{TenantID: tenant, Nome: "Stone (integração)", Tipo: "sistema", TodasLojas: true})
}

// Permissões: ver é financeiro.receber.ver; importar, configurar e conciliar pedem baixar + ver extrato.
func TestCartoesPermissoes(t *testing.T) {
	e := montarRepasse(t, "Cartoes Perm")
	ver, _ := usuarioNoGrupo(t, e.h, e.c, "So ver cartoes", []string{"financeiro.receber.ver"})
	expect(t, ver.do("GET", "/v1/financeiro/cartoes/parcelas", nil), 200)
	expect(t, ver.do("GET", "/v1/financeiro/cartoes/repasses", nil), 200)
	expect(t, ver.do("GET", "/v1/financeiro/cartoes/adquirentes/stone/resumo", nil), 200)
	expect(t, ver.do("GET", "/v1/financeiro/cartoes/adquirentes/stone/config", nil), 200)
	expect(t, ver.upload("/v1/financeiro/cartoes/adquirentes/stone/arquivo", "x.xml", lerFixtureStone(t, "captura.xml")), 403)
	expect(t, ver.do("PUT", "/v1/financeiro/cartoes/adquirentes/stone/config", map[string]any{"mdr_credito": "1"}), 403)
	expect(t, ver.do("POST", "/v1/financeiro/cartoes/adquirentes/stone/sincronizar", map[string]any{}), 403)
	expect(t, ver.do("POST", "/v1/financeiro/cartoes/adquirentes/stone/reprocessar", nil), 403)
	expect(t, ver.do("POST", "/v1/financeiro/cartoes/adquirentes/stone/repasses/conciliar", nil), 403)
	id := e.repasses(t)[0]["id"].(string)
	expect(t, ver.do("POST", "/v1/financeiro/cartoes/repasses/"+id+"/conciliar", map[string]any{}), 403)
	pid := e.parcela(t, "NSU-0001", 2)["id"].(string)
	expect(t, ver.do("POST", "/v1/financeiro/cartoes/parcelas/"+pid+"/vincular", map[string]any{"lancamento_id": e.l1}), 403)
	sem, _ := usuarioNoGrupo(t, e.h, e.c, "Sem nada cartoes", []string{"cadastros.clientes.ver"})
	expect(t, sem.do("GET", "/v1/financeiro/cartoes/parcelas", nil), 403)
	expect(t, sem.do("GET", "/v1/financeiro/cartoes/adquirentes/stone/resumo", nil), 403)
	// quem baixa e vê extrato faz tudo
	baixa, _ := usuarioNoGrupo(t, e.h, e.c, "Baixa cartoes", []string{"financeiro.receber.ver", "financeiro.baixar"})
	expect(t, baixa.do("POST", "/v1/financeiro/cartoes/adquirentes/stone/reprocessar", nil), 200)
	expect(t, baixa.do("POST", "/v1/financeiro/cartoes/repasses/"+id+"/conciliar", map[string]any{}), 200)
}

// Isolamento: tabelas, RLS, papel sys e a função das rotinas.
func TestCartoesIsolamentoEntreEmpresas(t *testing.T) {
	e := montarRepasse(t, "Cartoes Isolamento A")
	b, bEmail := e.h.empresa("Cartoes Isolamento B")
	if n := len(lista2(t, b, "/v1/financeiro/cartoes/parcelas")); n != 0 {
		t.Fatalf("a empresa B enxerga %d parcela(s) da A", n)
	}
	if n := len(lista2(t, b, "/v1/financeiro/cartoes/repasses")); n != 0 {
		t.Fatalf("a empresa B enxerga %d repasse(s) da A", n)
	}
	id := e.repasses(t)[0]["id"].(string)
	expect(t, b.do("POST", "/v1/financeiro/cartoes/repasses/"+id+"/conciliar", map[string]any{}), 404)
	expect(t, b.do("GET", "/v1/financeiro/cartoes/repasses/"+id+"/linhas", nil), 404)
	pid := e.parcela(t, "NSU-0001", 1)["id"].(string)
	expect(t, b.do("POST", "/v1/financeiro/cartoes/parcelas/"+pid+"/desvincular", nil), 404)
	expect(t, b.do("GET", "/v1/financeiro/cartoes/parcelas/"+pid+"/candidatos", nil), 404)
	if r := b.do("GET", "/v1/financeiro/cartoes/adquirentes/stone/resumo", nil); r.M()["a_receber_qtd"] != 0.0 {
		t.Fatalf("resumo da B: %s", r.Body)
	}
	tenantB := tenantDe(t, e.h, bEmail)
	for _, tabela := range []string{"cartao_config", "cartao_arquivos", "cartao_transacoes", "cartao_parcelas", "cartao_eventos", "cartao_pagamentos", "cartao_liquidacoes"} {
		txEmpresa(t, e.h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
			var outras, todas int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
				return err
			}
			if outras != 0 {
				t.Fatalf("a empresa B enxerga %d linha(s) de %s da A", outras, tabela)
			}
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&todas); err != nil {
				return err
			}
			return nil
		})
		// o papel das rotinas não lê as tabelas de cartão
		if err := e.h.api.Sys.QueryRow(context.Background(), `SELECT count(*) FROM `+tabela).Scan(new(int)); err == nil {
			t.Fatalf("o papel sys não pode ler %s", tabela)
		}
	}
	var n int
	if err := e.h.api.Sys.QueryRow(context.Background(), `SELECT count(*) FROM app_stone_empresas()`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("sem conexão da Stone a função não lista ninguém: %v %d", err, n)
	}
	if err := e.h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM app_stone_empresas()`).Scan(&n); err == nil {
		t.Fatal("o papel da aplicação não pode executar a função das rotinas")
	}
}

func lista2(t *testing.T, c *client, path string) []any {
	t.Helper()
	r := c.do("GET", path, nil)
	expect(t, r, 200)
	l, _ := r.M()["items"].([]any)
	return l
}

// MCP: as duas ferramentas de leitura, só leitura, mesmo service.
func TestCartoesMCPLeitura(t *testing.T) {
	e := montarRepasse(t, "Cartoes MCP")
	e.config(t, map[string]any{"mdr_credito": "2,00"})
	s := e.h.sessaoMCP(t, e.c)
	chamar := func(nome string, args map[string]any) map[string]any {
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %+v", nome, err, res)
		}
		b, _ := json.Marshal(res)
		var sc struct {
			StructuredContent map[string]any `json:"structuredContent"`
		}
		_ = json.Unmarshal(b, &sc)
		return sc.StructuredContent
	}
	rec := chamar("recebiveis_cartao", map[string]any{"adquirente": "stone", "per_page": 50})
	if rec["total"] != 6.0 {
		t.Fatalf("recebiveis_cartao: %v", rec)
	}
	itens := rec["items"].([]any)
	if it := itens[0].(map[string]any); it["nsu"] == nil || it["valor_bruto"] == nil || it["taxa_mdr"] == nil || it["valor_liquido"] == nil {
		t.Fatalf("campos: %v", it)
	}
	if sem := chamar("recebiveis_cartao", map[string]any{"conta": "sem_conta"}); sem["total"] != 4.0 { // 6 parcelas, 2 com conta
		t.Fatalf("sem conta: %v", sem["total"])
	}
	div := chamar("divergencias_taxa", map[string]any{})
	for _, x := range div["items"].([]any) {
		if x.(map[string]any)["divergente"] != true {
			t.Fatalf("divergencias_taxa só traz divergentes: %v", x)
		}
	}
	if div["total"].(float64) < 1 {
		t.Fatalf("divergencias_taxa: %v", div)
	}
	// o MCP não importa, não configura e não concilia
	for _, nome := range []string{"importar_arquivo_cartao", "conciliar_repasse_cartao", "configurar_cartoes"} {
		if res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: map[string]any{}}); err == nil && !res.IsError {
			t.Fatalf("%s não deveria existir", nome)
		}
	}
}

// MCP-35: as seis leituras novas devolvem o que o HTTP devolve (mesmo service), a chave sem financeiro.receber.ver é recusada e a
// chave de outra empresa não enxerga o repasse, o arquivo, a parcela nem a configuração.
func TestCartoesMCPLeituraConciliacao(t *testing.T) {
	e := montarRepasse(t, "Cartoes MCP Conciliacao A")
	e.conta(t, e.credito, "Venda MCP candidata", "100,00", "2026-12-16")
	rep := e.repasses(t)
	if len(rep) != 1 {
		t.Fatalf("repasses: %v", rep)
	}
	repasseID := rep[0]["id"].(string)
	semConta := e.parcelas(t, "conta=sem_conta")
	if len(semConta) == 0 {
		t.Fatal("faltam parcelas sem conta casada")
	}
	parcelaID := semConta[0]["id"].(string)

	chamar, normaliza := chamarMCP, normalizaJSON // helpers de mcp_leitura_dominios_test.go
	itens := func(v any) any { return itensMCP(t, v) }
	leitor := e.h.sessaoMCPNome(t, e.c, "Leitura conciliação", "mcp:read")

	casos := []struct {
		nome     string
		args     map[string]any
		path     string
		lista    bool // a saída MCP vem em {itens: [...]}
		naoVazio bool
	}{
		{"resumo_cartoes", map[string]any{"adquirente": "stone"}, "/v1/financeiro/cartoes/adquirentes/stone/resumo", false, true},
		{"config_cartao", map[string]any{"adquirente": "stone"}, "/v1/financeiro/cartoes/adquirentes/stone/config", false, true},
		{"listar_repasses_cartao", map[string]any{"adquirente": "stone", "pagina": 1}, "/v1/financeiro/cartoes/repasses?adquirente=stone&page=1", false, true},
		{"linhas_repasse_cartao", map[string]any{"id": repasseID}, "/v1/financeiro/cartoes/repasses/" + repasseID + "/linhas", true, true},
		{"listar_arquivos_cartao", map[string]any{"adquirente": "stone"}, "/v1/financeiro/cartoes/adquirentes/stone/arquivos", true, true},
		{"candidatos_conta_cartao", map[string]any{"parcela_id": parcelaID}, "/v1/financeiro/cartoes/parcelas/" + parcelaID + "/candidatos", true, false},
	}
	for _, c := range casos {
		got, err := chamar(leitor, c.nome, c.args)
		if err != nil {
			t.Fatalf("%s: %v", c.nome, err)
		}
		if c.lista {
			got = itens(got)
		}
		want := jsonHTTP(t, e.c, c.path)
		if !reflect.DeepEqual(normaliza(got), normaliza(want)) {
			t.Fatalf("%s difere do HTTP:\nmcp:  %v\nhttp: %v", c.nome, got, want)
		}
		if c.naoVazio {
			if l, ok := want.([]any); ok && len(l) == 0 {
				t.Fatalf("%s: o preparo devia render dados", c.nome)
			}
		}
	}
	// os dados do preparo aparecem de verdade (não é igualdade de listas vazias)
	if r, err := chamar(leitor, "listar_repasses_cartao", map[string]any{}); err != nil || len(r.(map[string]any)["items"].([]any)) != 1 {
		t.Fatalf("listar_repasses_cartao: %v %v", r, err)
	}
	if cfg, err := chamar(leitor, "config_cartao", map[string]any{"adquirente": "stone"}); err != nil || cfg.(map[string]any)["conta_bancaria_id"] != e.b.conta {
		t.Fatalf("config_cartao: %v %v", cfg, err)
	} else if b, _ := json.Marshal(cfg); strings.Contains(strings.ToLower(string(b)), "senha") || strings.Contains(string(b), chaveStone) {
		t.Fatalf("config_cartao não pode levar credencial: %s", b)
	}
	// id malformado: erro do MCP, sem chamar o service
	if _, err := chamar(leitor, "linhas_repasse_cartao", map[string]any{"id": "x"}); err == nil {
		t.Fatal("id inválido devia ser recusado")
	}

	// sem financeiro.receber.ver (escopo só de escrita não o inclui): o service recusa as seis
	escritor := e.h.sessaoMCPNome(t, e.c, "Só escrita", "mcp:write")
	for _, c := range casos {
		if got, err := chamar(escritor, c.nome, c.args); err == nil {
			t.Fatalf("%s sem financeiro.receber.ver devia ser recusada, veio %v", c.nome, got)
		} else if !strings.Contains(err.Error(), "permissão") {
			t.Fatalf("%s: esperava erro de permissão, veio %q", c.nome, err)
		}
	}

	// isolamento: a chave mcp:read de outra empresa não enxerga nada da A
	b, _ := e.h.empresa("Cartoes MCP Conciliacao B")
	outra := e.h.sessaoMCPNome(t, b, "Leitura B", "mcp:read")
	if r, err := chamar(outra, "listar_repasses_cartao", map[string]any{}); err != nil || len(r.(map[string]any)["items"].([]any)) != 0 {
		t.Fatalf("a empresa B enxerga repasse da A: %v %v", r, err)
	}
	if r, err := chamar(outra, "listar_arquivos_cartao", map[string]any{"adquirente": "stone"}); err != nil || len(itens(r).([]any)) != 0 {
		t.Fatalf("a empresa B enxerga arquivo da A: %v %v", r, err)
	}
	if r, err := chamar(outra, "resumo_cartoes", map[string]any{"adquirente": "stone"}); err != nil || r.(map[string]any)["a_receber_qtd"] != 0.0 {
		t.Fatalf("resumo da B: %v %v", r, err)
	}
	if r, err := chamar(outra, "config_cartao", map[string]any{"adquirente": "stone"}); err != nil || r.(map[string]any)["salva"] != false || r.(map[string]any)["conta_bancaria_id"] != nil {
		t.Fatalf("a empresa B enxerga a configuração da A: %v %v", r, err)
	}
	if _, err := chamar(outra, "linhas_repasse_cartao", map[string]any{"id": repasseID}); err == nil {
		t.Fatal("a empresa B leu as linhas do repasse da A")
	}
	if _, err := chamar(outra, "candidatos_conta_cartao", map[string]any{"parcela_id": parcelaID}); err == nil {
		t.Fatal("a empresa B leu os candidatos da parcela da A")
	}
}

// Baixa dada pela conciliação de cartões não se estorna por fora; a diferença absorvida na taxa tem teto; mudança depois do pagamento é sinalizada.
func TestCartoesRevisaoEstornoETeto(t *testing.T) {
	e := montarRepasse(t, "Cartoes Revisao")
	// teto: contas com saldo 0,05 acima do bruto cada (soma 0,10 > tolerância de 0,05): não concilia sozinho
	repasse := e.repasses(t)[0]["id"].(string)
	expect(t, e.c.do("PUT", "/v1/financeiro/contas-a-receber/"+e.l1, e.b.receber(map[string]any{"descricao": "Venda 1001 1/3", "valor": "100,05", "vencimento": "2026-12-16", "forma_pagamento_id": e.credito})), 200)
	expect(t, e.c.do("PUT", "/v1/financeiro/contas-a-receber/"+e.l2, e.b.receber(map[string]any{"descricao": "Venda balcão NSU-0002", "valor": "50,05", "vencimento": "2026-11-17", "forma_pagamento_id": e.debito})), 200)
	r := e.c.do("POST", "/v1/financeiro/cartoes/repasses/"+repasse+"/conciliar", map[string]any{})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "acima da tolerância") || contar(t, e.h, `SELECT count(*) FROM lancamento_baixas`) != 0 {
		t.Fatalf("teto da diferença: %s", r.Body)
	}
	expect(t, e.c.do("PUT", "/v1/financeiro/contas-a-receber/"+e.l1, e.b.receber(map[string]any{"descricao": "Venda 1001 1/3", "valor": "100,00", "vencimento": "2026-12-16", "forma_pagamento_id": e.credito})), 200)
	expect(t, e.c.do("PUT", "/v1/financeiro/contas-a-receber/"+e.l2, e.b.receber(map[string]any{"descricao": "Venda balcão NSU-0002", "valor": "50,00", "vencimento": "2026-11-17", "forma_pagamento_id": e.debito})), 200)
	expect(t, e.c.do("POST", "/v1/financeiro/cartoes/repasses/"+repasse+"/conciliar", map[string]any{}), 200)
	// estorno por fora é recusado e nada muda; pelo extrato funciona
	est := e.c.do("POST", "/v1/financeiro/contas-a-receber/"+e.l1+"/cancelar-confirmacao", map[string]any{})
	expect(t, est, 409)
	if !strings.Contains(string(est.Body), "conciliação de cartões") || contar(t, e.h, `SELECT count(*) FROM cartao_pagamentos WHERE extrato_linha_id IS NOT NULL`) != 1 {
		t.Fatalf("estorno por fora: %s", est.Body)
	}
	// mudança depois do pagamento: o líquido da parcela paga muda no arquivo seguinte -> fica marcada para rever
	if p := e.parcela(t, "NSU-0001", 1); p["revisao"] != "" {
		t.Fatalf("sem mudança não há revisão: %v", p)
	}
	mudou := strings.Replace(string(lerFixtureStone(t, "liquidacao.xml")), "<NetAmount>96.750000</NetAmount>", "<NetAmount>95.000000</NetAmount>", 1)
	mudou = strings.Replace(mudou, "<FileId>2</FileId>", "<FileId>3</FileId>", 1)
	e.importar(t, "reemitido.xml", []byte(mudou))
	p := e.parcela(t, "NSU-0001", 1)
	if !strings.Contains(p["revisao"].(string), "alterados após o pagamento") {
		t.Fatalf("a mudança deveria ser sinalizada: %v", p)
	}
	rv := e.c.do("GET", "/v1/financeiro/cartoes/parcelas?revisar=true", nil)
	expect(t, rv, 200)
	if rv.M()["total"] != 1.0 {
		t.Fatalf("filtro revisar: %s", rv.Body)
	}
	if r := e.c.do("GET", "/v1/financeiro/cartoes/adquirentes/stone/resumo", nil); r.M()["revisar_qtd"] != 1.0 {
		t.Fatalf("resumo: %s", r.Body)
	}
	// chargeback numa parcela paga também marca
	cb := `<Conciliation><Header><ReferenceDate>20261220</ReferenceDate></Header><FinancialTransactions><Transaction><Events><Chargebacks>1</Chargebacks></Events><AcquirerTransactionKey>NSU-0002</AcquirerTransactionKey><Chargebacks><Chargeback><Cycle>1</Cycle><InstallmentNumber>1</InstallmentNumber><Amount>50.000000</Amount><Date>20261220</Date><ChargeDate>20261230</ChargeDate><ReasonCode>4837</ReasonCode></Chargeback></Chargebacks></Transaction></FinancialTransactions></Conciliation>`
	e.importar(t, "chargeback.xml", []byte(cb))
	if q := e.parcela(t, "NSU-0002", 1); q["situacao"] != "chargeback" || q["revisao"] != "Chargeback após o pagamento" {
		t.Fatalf("chargeback em parcela paga: %v", q)
	}
	// marcar como revisada limpa o aviso
	rr := e.c.do("POST", "/v1/financeiro/cartoes/parcelas/"+p["id"].(string)+"/revisada", nil)
	expect(t, rr, 200)
	if rr.M()["revisao"] != "" {
		t.Fatalf("revisada: %s", rr.Body)
	}
	// desfazer pela linha do extrato funciona (e não é bloqueado pelo estorno)
	linha := textoSQL(t, e.h, `SELECT extrato_linha_id::text FROM cartao_pagamentos`)
	expect(t, e.c.do("POST", "/v1/financeiro/extratos/"+e.extrato+"/linhas/"+linha+"/desfazer", nil), 200)
}

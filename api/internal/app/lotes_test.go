package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/br"
)

// OE-26: lote e validade. O produto que controla lote guarda o saldo por lote e por loja; a saída sai pelo que vence primeiro (FEFO),
// lote vencido não é vendido quando o produto bloqueia, o saldo de um lote nunca fica negativo e o estorno e a devolução voltam ao lote.

// diaEm devolve a data (AAAA-MM-DD) daqui a n dias; negativo é no passado.
func diaEm(n int) string {
	hoje := br.HojeData()
	return hoje.AddDate(0, 0, n).Format("2006-01-02")
}

func controleLote(extra map[string]any) map[string]any {
	c := map[string]any{"ativo": true, "alerta_dias": 30, "saida": "fefo", "vencido": "bloquear", "validade_obrigatoria": true}
	for k, v := range extra {
		c[k] = v
	}
	return c
}

// produtoLote cria um produto que controla lote, com saldo inicial dado (0 = sem lote inicial).
func produtoLote(t *testing.T, c *client, b base, nome, saldoInicial string, cfg map[string]any) string {
	t.Helper()
	r := c.do("POST", "/v1/produtos", map[string]any{"nome": nome, "unidade_id": b.un, "custo": "10,00", "controle_lote": controleLote(cfg),
		"lojas": []map[string]any{{"loja_id": b.loja, "atual": saldoInicial}}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

// lotesDe lista os lotes com saldo do produto, por código.
func lotesDe(t *testing.T, c *client, loja, item string) map[string]map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/lotes-estoque?loja_id="+loja+"&item_id="+item+"&per_page=100", nil)
	expect(t, r, 200)
	var l struct {
		Items []map[string]any `json:"items"`
	}
	r.JSON(&l)
	out := map[string]map[string]any{}
	for _, x := range l.Items {
		out[x["codigo"].(string)] = x
	}
	return out
}

// saldosLote resume os lotes como "COD=saldo" em ordem alfabética, para comparar de uma vez.
func saldosLote(t *testing.T, c *client, loja, item string) string {
	t.Helper()
	m := lotesDe(t, c, loja, item)
	cods := []string{}
	for k := range m {
		cods = append(cods, k)
	}
	for i := range cods {
		for j := i + 1; j < len(cods); j++ {
			if cods[j] < cods[i] {
				cods[i], cods[j] = cods[j], cods[i]
			}
		}
	}
	partes := []string{}
	for _, k := range cods {
		partes = append(partes, fmt.Sprintf("%s=%s", k, m[k]["saldo"]))
	}
	return strings.Join(partes, " ")
}

func entradaLote(c *client, item, qtd, lote, validade string) resp {
	return c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": item, "quantidade": qtd, "lote": lote, "validade": validade}}})
}

func vendaLote(c *client, x cenarioVenda, item, qtd string, lotes []map[string]any) resp {
	linha := map[string]any{"item_id": item, "quantidade": qtd}
	if lotes != nil {
		linha["lotes"] = lotes
	}
	return c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": br.Hoje(), "itens": []map[string]any{linha}})
}

// O saldo de antes do controle vira o lote INICIAL (sem validade): o estoque do produto não muda, o lote só o detalha. Quem não
// controla lote não percebe nada.
func TestLotesControleEEntrada(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Lotes Entrada")
	x := montarVendas(t, c)
	b := x.b

	// produto que já existia (saldo 8) passa a controlar lote: o saldo vai para o lote INICIAL, sem validade
	var p map[string]any
	c.do("GET", "/v1/produtos/"+x.arroz, nil).JSON(&p)
	if p["controle_lote"].(map[string]any)["ativo"] != false {
		t.Fatalf("o produto não controla lote por padrão: %v", p["controle_lote"])
	}
	expect(t, c.do("PUT", "/v1/produtos/"+x.arroz, produto(b, "Arroz 5 kg", map[string]any{"controle_lote": controleLote(nil)})), 200)
	if saldo(t, c, b.loja, x.arroz) != "8" || saldosLote(t, c, b.loja, x.arroz) != "INICIAL=8" {
		t.Fatalf("o saldo de hoje vira o lote INICIAL: %s / %s", saldo(t, c, b.loja, x.arroz), saldosLote(t, c, b.loja, x.arroz))
	}
	ini := lotesDe(t, c, b.loja, x.arroz)["INICIAL"]
	if ini["validade"] != "" || ini["situacao"] != "sem_validade" {
		t.Fatalf("o lote INICIAL não tem validade: %v", ini)
	}

	// a entrada pede lote e validade; os erros vão no campo da linha
	r := c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "5"}}})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "itens.0.lote") {
		t.Fatalf("faltou o erro do lote: %s", r.Body)
	}
	r = c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "5", "lote": "L1"}}})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "itens.0.validade") {
		t.Fatalf("faltou o erro da validade: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "5", "lote": "L1", "validade": diaEm(10), "fabricacao": diaEm(20)}}}), 422) // validade antes da fabricação
	if saldo(t, c, b.loja, x.arroz) != "8" {
		t.Fatal("a entrada recusada não mexe no estoque")
	}

	expect(t, entradaLote(c, x.arroz, "5", "l1", diaEm(12)), 201) // o código é guardado em maiúsculas
	expect(t, entradaLote(c, x.arroz, "7", "L1", diaEm(12)), 201) // o mesmo lote soma
	expect(t, entradaLote(c, x.arroz, "20", "L2", diaEm(34)), 201)
	if saldo(t, c, b.loja, x.arroz) != "40" || saldosLote(t, c, b.loja, x.arroz) != "INICIAL=8 L1=12 L2=20" {
		t.Fatalf("lotes depois das entradas: %s / %s", saldo(t, c, b.loja, x.arroz), saldosLote(t, c, b.loja, x.arroz))
	}
	if sit := lotesDe(t, c, b.loja, x.arroz)["L1"]["situacao"]; sit != "vence_logo" {
		t.Fatalf("vence em 12 dias, aviso de 30: %v", sit)
	}
	if sit := lotesDe(t, c, b.loja, x.arroz)["L2"]["situacao"]; sit != "ok" {
		t.Fatalf("vence em 34 dias: %v", sit)
	}

	// quem não controla lote segue como sempre: o lote digitado é ignorado, nada é exigido
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": x.copo, "quantidade": "5"}}}), 201)
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": x.copo, "quantidade": "1", "lote": "XX"}}}), 201)
	if saldo(t, c, b.loja, x.copo) != "14" || len(lotesDe(t, c, b.loja, x.copo)) != 0 {
		t.Fatal("o produto sem controle não tem lotes")
	}

	// corrigir a validade de um lote
	id := lotesDe(t, c, b.loja, x.arroz)["L2"]["id"].(string)
	expect(t, c.do("PUT", "/v1/lotes-estoque/"+id, map[string]any{"validade": diaEm(5), "fabricacao": diaEm(-40)}), 200)
	if lotesDe(t, c, b.loja, x.arroz)["L2"]["validade"] != diaEm(5) {
		t.Fatal("a validade corrigida")
	}
	expect(t, c.do("PUT", "/v1/lotes-estoque/"+id, map[string]any{"fabricacao": diaEm(-40)}), 422) // o produto exige validade
	expect(t, c.do("PUT", "/v1/lotes-estoque/"+id, map[string]any{"validade": diaEm(50), "fabricacao": diaEm(-60)}), 200)

	// produto com variações ainda não controla lote
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Sabonete em barra", map[string]any{"possui_variacoes": true, "controle_lote": controleLote(nil),
		"variacoes": []map[string]any{{"variacao": "Coco"}, {"variacao": "Limão"}}})), 422)
}

// A venda sai pelo lote que vence primeiro; sem o suficiente no primeiro, divide entre lotes. Cancelar a venda devolve aos mesmos lotes.
func TestLotesFEFONaVendaEEstorno(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Lotes FEFO")
	x := montarVendas(t, c)
	b := x.b
	iog := produtoLote(t, c, b, "Iogurte Natural 170 g", "0", nil)
	expect(t, entradaLote(c, iog, "120", "L250311", diaEm(34)), 201)
	expect(t, entradaLote(c, iog, "48", "L250128", diaEm(12)), 201) // entrou depois, mas vence antes
	expect(t, entradaLote(c, iog, "9", "SEMDATA", ""), 422)         // sem validade a entrada não é salva

	// a sugestão diz de que lotes sai
	r := c.do("GET", "/v1/lotes-estoque/sugestao?item_id="+iog+"&loja_id="+b.loja+"&quantidade=60", nil)
	expect(t, r, 200)
	sug := r.M()
	lotes := sug["lotes"].([]any)
	if sug["controla"] != true || sug["saida"] != "fefo" || sug["sugerido"] != "60" || sug["falta"] != "0" || len(lotes) != 2 ||
		lotes[0].(map[string]any)["codigo"] != "L250128" || lotes[0].(map[string]any)["sugerido"] != "48" || lotes[1].(map[string]any)["sugerido"] != "12" {
		t.Fatalf("sugestão FEFO: %s", r.Body)
	}
	r = c.do("GET", "/v1/lotes-estoque/sugestao?item_id="+iog+"&quantidade=500", nil)
	if r.M()["falta"] != "332" || r.M()["aviso"] == "" {
		t.Fatalf("sugestão acima do saldo: %s", r.Body)
	}

	// a venda de 60 divide a saída em 2 lotes
	r = vendaLote(c, x, iog, "60", nil)
	expect(t, r, 201)
	venda := r.M()["id"].(string)
	if saldo(t, c, b.loja, iog) != "108" || saldosLote(t, c, b.loja, iog) != "L250311=108" {
		t.Fatalf("FEFO: %s / %s", saldo(t, c, b.loja, iog), saldosLote(t, c, b.loja, iog))
	}
	var v map[string]any
	c.do("GET", "/v1/vendas/"+venda, nil).JSON(&v)
	ls := v["itens"].([]any)[0].(map[string]any)["lotes"].([]any)
	if len(ls) != 2 || ls[0].(map[string]any)["codigo"] != "L250128" || ls[0].(map[string]any)["quantidade"] != "48" || ls[1].(map[string]any)["codigo"] != "L250311" || ls[1].(map[string]any)["quantidade"] != "12" {
		t.Fatalf("lotes que a baixa usou: %v", ls)
	}

	// cancelar a venda devolve aos mesmos lotes
	expect(t, c.do("PUT", "/v1/vendas/"+venda+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 200)
	if saldosLote(t, c, b.loja, iog) != "L250128=48 L250311=120" || saldo(t, c, b.loja, iog) != "168" {
		t.Fatalf("estorno: %s / %s", saldo(t, c, b.loja, iog), saldosLote(t, c, b.loja, iog))
	}
	// e voltar a concretizar baixa de novo pelo FEFO
	expect(t, c.do("PUT", "/v1/vendas/"+venda+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
	if saldosLote(t, c, b.loja, iog) != "L250311=108" {
		t.Fatalf("baixa refeita: %s", saldosLote(t, c, b.loja, iog))
	}

	// escolher o lote à mão: tira do escolhido, não do FEFO
	r = vendaLote(c, x, iog, "10", []map[string]any{{"lote_id": lotesDe(t, c, b.loja, iog)["L250311"]["id"], "quantidade": "10"}})
	expect(t, r, 201)
	if saldosLote(t, c, b.loja, iog) != "L250311=98" {
		t.Fatalf("lote escolhido: %s", saldosLote(t, c, b.loja, iog))
	}
	// a soma dos lotes precisa bater com a quantidade
	r = vendaLote(c, x, iog, "10", []map[string]any{{"lote_id": lotesDe(t, c, b.loja, iog)["L250311"]["id"], "quantidade": "4"}})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "soma dos lotes") {
		t.Fatalf("mensagem: %s", r.Body)
	}
}

// FIFO: sai primeiro o que chegou primeiro, mesmo vencendo depois.
func TestLotesFIFO(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Lotes FIFO")
	x := montarVendas(t, c)
	b := x.b
	p := produtoLote(t, c, b, "Sabão em barra", "0", map[string]any{"saida": "fifo"})
	expect(t, entradaLote(c, p, "10", "A1", diaEm(90)), 201)
	time.Sleep(20 * time.Millisecond)
	expect(t, entradaLote(c, p, "10", "A2", diaEm(30)), 201)
	expect(t, vendaLote(c, x, p, "4", nil), 201)
	if saldosLote(t, c, b.loja, p) != "A1=6 A2=10" {
		t.Fatalf("FIFO: %s", saldosLote(t, c, b.loja, p))
	}
}

// Lote vencido: o produto bloqueia a venda (ou só avisa); a baixa como perda e o ajuste de saída ainda tiram dele.
func TestLoteVencidoBloqueiaVenda(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Lotes Vencido")
	x := montarVendas(t, c)
	b := x.b
	det := produtoLote(t, c, b, "Detergente Neutro 500 ml", "0", nil)
	expect(t, entradaLote(c, det, "6", "L240912", diaEm(-67)), 201) // entrada de lote vencido é permitida (é o que a nota trouxe)
	if sit := lotesDe(t, c, b.loja, det)["L240912"]["situacao"]; sit != "vencido" {
		t.Fatalf("situação: %v", sit)
	}

	// a venda é bloqueada, escolhendo o lote ou não, e nada muda
	r := vendaLote(c, x, det, "2", nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "lote L240912 vencido") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	id := lotesDe(t, c, b.loja, det)["L240912"]["id"]
	expect(t, vendaLote(c, x, det, "2", []map[string]any{{"lote_id": id, "quantidade": "2"}}), 409)
	if saldo(t, c, b.loja, det) != "6" {
		t.Fatalf("a venda bloqueada não mexe no estoque: %s", saldo(t, c, b.loja, det))
	}
	// a sugestão avisa e marca o lote como bloqueado
	r = c.do("GET", "/v1/lotes-estoque/sugestao?item_id="+det+"&quantidade=2", nil)
	if r.M()["lotes"].([]any)[0].(map[string]any)["bloqueado"] != true || r.M()["falta"] != "2" || r.M()["aviso"] == "" {
		t.Fatalf("sugestão com lote vencido: %s", r.Body)
	}

	// "Dar baixa" como perda tira do lote vencido (motivo Vencimento)
	var motivos []map[string]any
	c.do("GET", "/v1/motivos-perda-estoque", nil).JSON(&motivos)
	var venc string
	for _, m := range motivos {
		if m["nome"] == "Vencimento" {
			venc = m["id"].(string)
		}
	}
	r = c.do("POST", "/v1/ajustes-estoque/perdas", map[string]any{"motivo_id": venc, "itens": []map[string]any{{"item_id": det, "quantidade": "6", "lote_id": id}}})
	expect(t, r, 201)
	if saldo(t, c, b.loja, det) != "0" || saldosLote(t, c, b.loja, det) != "" {
		t.Fatalf("depois da perda: %s / %s", saldo(t, c, b.loja, det), saldosLote(t, c, b.loja, det))
	}

	// o produto que só avisa vende o lote vencido
	av := produtoLote(t, c, b, "Hidratante", "0", map[string]any{"vencido": "avisar"})
	expect(t, entradaLote(c, av, "5", "OLD", diaEm(-3)), 201)
	expect(t, vendaLote(c, x, av, "2", nil), 201)
	if saldosLote(t, c, b.loja, av) != "OLD=3" {
		t.Fatalf("avisar vende: %s", saldosLote(t, c, b.loja, av))
	}
}

// O saldo de um lote nunca fica negativo, mesmo com o estoque negativo liberado na empresa.
func TestLoteNuncaNegativo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Lotes Negativo")
	x := montarVendas(t, c)
	b := x.b
	p := produtoLote(t, c, b, "Suco de uva", "0", nil)
	expect(t, entradaLote(c, p, "6", "U1", diaEm(60)), 201)
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	if cfg["estoque_negativo"] != true {
		t.Fatalf("a empresa permite estoque negativo por padrão: %v", cfg["estoque_negativo"])
	}
	id := lotesDe(t, c, b.loja, p)["U1"]["id"]

	// saída de ajuste acima do lote, escolhido ou não
	r := c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": p, "quantidade": "10", "lote_id": id}}})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "tem apenas 6") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": p, "quantidade": "10"}}}), 409)
	expect(t, vendaLote(c, x, p, "10", nil), 409)
	if saldo(t, c, b.loja, p) != "6" || saldosLote(t, c, b.loja, p) != "U1=6" {
		t.Fatalf("nada mudou: %s / %s", saldo(t, c, b.loja, p), saldosLote(t, c, b.loja, p))
	}
	// lote de outro produto não vale
	outro := produtoLote(t, c, b, "Suco de laranja", "0", nil)
	expect(t, entradaLote(c, outro, "9", "O1", diaEm(60)), 201)
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": p, "quantidade": "1", "lote_id": lotesDe(t, c, b.loja, outro)["O1"]["id"]}}}), 422)
	// zerar o estoque da loja tira os lotes junto
	expect(t, c.do("POST", "/v1/ajustes-estoque/zerar", map[string]any{}), 201)
	if saldosLote(t, c, b.loja, p) != "" || saldosLote(t, c, b.loja, outro) != "" {
		t.Fatalf("zerar: %s / %s", saldosLote(t, c, b.loja, p), saldosLote(t, c, b.loja, outro))
	}
}

// A devolução da venda volta ao lote de onde a mercadoria saiu.
func TestLoteDevolucaoVoltaAoLote(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Lotes Devolucao")
	x := montarVendas(t, c)
	b := x.b
	p := produtoLote(t, c, b, "Leite integral", "0", nil)
	expect(t, entradaLote(c, p, "48", "A", diaEm(12)), 201)
	expect(t, entradaLote(c, p, "120", "B", diaEm(34)), 201)

	r := vendaLote(c, x, p, "60", nil) // 48 de A + 12 de B
	expect(t, r, 201)
	venda := r.M()["id"].(string)
	for _, conta := range contasDaOrigem(t, c, "receber", "venda", venda) {
		expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+conta["id"].(string)+"/baixas", map[string]any{}), 200)
	}
	if saldosLote(t, c, b.loja, p) != "B=108" {
		t.Fatalf("depois da venda: %s", saldosLote(t, c, b.loja, p))
	}
	devolver := func(qtd string) resp {
		return c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": venda, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": qtd}}})
	}
	// voltam primeiro ao lote que venceria por último (o que saiu por último); depois ao outro, sem passar do que saiu de cada um
	expect(t, devolver("5"), 201)
	if saldosLote(t, c, b.loja, p) != "B=113" {
		t.Fatalf("devolução de 5: %s", saldosLote(t, c, b.loja, p))
	}
	expect(t, devolver("10"), 201) // 7 completam o B (12 saíram) e 3 vão ao A
	if saldosLote(t, c, b.loja, p) != "A=3 B=120" {
		t.Fatalf("devolução de 10: %s", saldosLote(t, c, b.loja, p))
	}
	if saldo(t, c, b.loja, p) != "123" {
		t.Fatalf("estoque total: %s", saldo(t, c, b.loja, p))
	}
}

const nfeLoteTeste = `<?xml version="1.0" encoding="UTF-8"?>
<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe Id="NFe29261104221987000125550010000211021000211021" versao="4.00">
<ide><nNF>21102</nNF><dhEmi>2026-11-05T10:00:00-03:00</dhEmi></ide>
<emit><CNPJ>04221987000125</CNPJ><xNome>ATACADO BRASIL ALIMENTOS</xNome><xFant>ATACADO</xFant><IE>203887769</IE></emit>
<det nItem="1"><prod><cProd>IOG</cProd><cEAN>SEM GTIN</cEAN><xProd>IOGURTE NATURAL 170 G</xProd><NCM>04031000</NCM><uCom>UN</uCom><qCom>120.0000</qCom><vUnCom>2.0000</vUnCom><vProd>240.00</vProd>
<rastro><nLote>l250311</nLote><qLote>100.000</qLote><dFab>2026-10-20</dFab><dVal>2026-12-22</dVal></rastro><rastro><nLote>L250400</nLote><qLote>20.000</qLote><dVal>2027-01-10</dVal></rastro></prod><imposto></imposto></det>
<det nItem="2"><prod><cProd>COLA</cProd><cEAN>SEM GTIN</cEAN><xProd>REFRIGERANTE COLA 2 L</xProd><NCM>22021000</NCM><uCom>UN</uCom><qCom>10</qCom><vUnCom>5.00</vUnCom><vProd>50.00</vProd></prod><imposto></imposto></det>
<det nItem="3"><prod><cProd>CRM</cProd><cEAN>SEM GTIN</cEAN><xProd>CREME HIDRATANTE 200 ML</xProd><NCM>33049990</NCM><uCom>UN</uCom><qCom>36</qCom><vUnCom>9.00</vUnCom><vProd>324.00</vProd>
<rastro><nLote>X1</nLote><qLote>30.000</qLote><dVal>2027-06-10</dVal></rastro></prod><imposto></imposto></det>
<total><ICMSTot><vFrete>0.00</vFrete><vDesc>0.00</vDesc><vNF>614.00</vNF></ICMSTot></total>
<cobr><dup><nDup>001</nDup><dVenc>2026-12-05</dVenc><vDup>614.00</vDup></dup></cobr>
</infNFe></NFe></nfeProc>`

// A NF-e de compra traz o rastro (lote, quantidade, fabricação e validade): uma linha por lote, quando a soma bate com a quantidade.
func TestLoteXMLRastro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Lotes XML")
	b := carregarBase(t, c)
	fornecedor(t, c, "04221987000125", "Atacado")
	iog := produtoLote(t, c, b, "Iogurte Natural 170 g", "0", nil)

	r := c.upload("/v1/compras/xml", "nota.xml", []byte(nfeLoteTeste))
	expect(t, r, 200)
	itens := r.M()["itens"].([]any)
	if len(itens) != 4 {
		t.Fatalf("duas linhas do iogurte (um lote cada), a cola e o creme (rastro não bate com a quantidade): %s", r.Body)
	}
	i0, i1, i2, i3 := itens[0].(map[string]any), itens[1].(map[string]any), itens[2].(map[string]any), itens[3].(map[string]any)
	if i0["lote"] != "L250311" || i0["quantidade"] != "100" || i0["validade"] != "2026-12-22" || i0["fabricacao"] != "2026-10-20" || i0["item_id"] != iog || i0["controla_lote"] != true ||
		i1["lote"] != "L250400" || i1["quantidade"] != "20" || i1["validade"] != "2027-01-10" || i1["fabricacao"] != "" ||
		i2["lote"] != "" || i2["quantidade"] != "10" || i3["lote"] != "" || i3["quantidade"] != "36" {
		t.Fatalf("rastro lido: %s", r.Body)
	}
	if i0["custo_unit"] != "2" || i1["custo_unit"] != "2" {
		t.Fatalf("o custo unitário vale para cada lote: %s", r.Body)
	}

	// as linhas viram a compra; o lote entra no estoque
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	forn := r.M()["fornecedor"].(map[string]any)["id"]
	r = c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": br.Hoje(), "situacao_id": sits[2]["id"],
		"itens": []map[string]any{
			{"item_id": iog, "quantidade": "100", "custo_unit": "2", "lote": i0["lote"], "validade": i0["validade"], "fabricacao": i0["fabricacao"]},
			{"item_id": iog, "quantidade": "20", "custo_unit": "2", "lote": i1["lote"], "validade": i1["validade"]}}})
	expect(t, r, 201)
	if saldosLote(t, c, b.loja, iog) != "L250311=100 L250400=20" || saldo(t, c, b.loja, iog) != "120" {
		t.Fatalf("lotes da compra: %s", saldosLote(t, c, b.loja, iog))
	}
}

// Compra: o lote é obrigatório quando a situação dá entrada no estoque; estornar a compra tira dos mesmos lotes e não deixa lote negativo.
func TestLoteCompraEEstorno(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Mercado Lotes Compra")
	c, b := x.c, x.b
	p := produtoLote(t, c, b, "Refrigerante Cola 2 L", "0", nil)
	compra := func(situacao string, linha map[string]any) resp {
		linha["item_id"], linha["quantidade"], linha["custo_unit"] = p, "10", "5,00"
		return c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": x.forn, "data_emissao": br.Hoje(), "situacao_id": situacao,
			"itens": []map[string]any{linha}, "forma_pagamento": "avista"})
	}
	// situação que dá entrada: o lote é obrigatório, com o erro na linha
	r := compra(x.confirm, map[string]any{})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "itens.0.lote") {
		t.Fatalf("faltou o lote: %s", r.Body)
	}
	expect(t, compra(x.confirm, map[string]any{"lote": "C1"}), 422) // falta a validade
	// em aberto (não lança estoque): vale sem lote
	r = compra(x.emAberto, map[string]any{})
	expect(t, r, 201)
	aberta := r.M()["id"].(string)
	if saldo(t, c, b.loja, p) != "0" {
		t.Fatal("em aberto não dá entrada")
	}
	// passar para a situação que lança, sem o lote, é recusado e diz o que falta
	r = c.do("PUT", "/v1/compras-produtos/"+aberta+"/situacao", map[string]any{"situacao_id": x.confirm})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Informe o lote") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	if saldo(t, c, b.loja, p) != "0" {
		t.Fatal("a recusa não deixa efeito")
	}

	r = compra(x.confirm, map[string]any{"lote": "c1", "validade": diaEm(60), "fabricacao": diaEm(-10)})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	var cp map[string]any
	c.do("GET", "/v1/compras-produtos/"+id, nil).JSON(&cp)
	li := cp["itens"].([]any)[0].(map[string]any)
	if li["lote"] != "C1" || li["lote_validade"] != diaEm(60) || li["controla_lote"] != true {
		t.Fatalf("a linha guarda o lote: %v", li)
	}
	if saldosLote(t, c, b.loja, p) != "C1=10" {
		t.Fatalf("lote da compra: %s", saldosLote(t, c, b.loja, p))
	}

	// vendeu 4 do lote: estornar a compra (voltar para a situação em aberto) deixaria o lote negativo e é recusado
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": p, "quantidade": "4"}}}), 201)
	r = c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": x.emAberto})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "saldo negativo") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	if saldo(t, c, b.loja, p) != "6" || saldosLote(t, c, b.loja, p) != "C1=6" {
		t.Fatalf("a recusa desfaz tudo: %s / %s", saldo(t, c, b.loja, p), saldosLote(t, c, b.loja, p))
	}
	// devolver o que sobrou e corrigir a quantidade antes de vender: devolve ao fornecedor pelo lote da compra
	expect(t, x.devolver(id, "6"), 201)
	if saldo(t, c, b.loja, p) != "0" || saldosLote(t, c, b.loja, p) != "" {
		t.Fatalf("devolução ao fornecedor sai do lote da compra: %s / %s", saldo(t, c, b.loja, p), saldosLote(t, c, b.loja, p))
	}
}

// Compra sem nada vendido: o estorno tira do lote e a edição que muda o lote o troca.
func TestLoteCompraEdicaoTrocaOLote(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Mercado Lotes Edicao")
	c, b := x.c, x.b
	p := produtoLote(t, c, b, "Água sem gás", "0", nil)
	linha := func(lote string) map[string]any {
		return map[string]any{"fornecedor_id": x.forn, "data_emissao": br.Hoje(), "situacao_id": x.confirm, "forma_pagamento": "avista",
			"itens": []map[string]any{{"item_id": p, "quantidade": "10", "custo_unit": "1,00", "lote": lote, "validade": diaEm(100)}}}
	}
	r := c.do("POST", "/v1/compras-produtos", linha("W1"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id, linha("W2")), 200) // o lote digitado errado é corrigido: estorna o W1 e entra o W2
	if saldosLote(t, c, b.loja, p) != "W2=10" || saldo(t, c, b.loja, p) != "10" {
		t.Fatalf("troca de lote: %s", saldosLote(t, c, b.loja, p))
	}
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": x.emAberto}), 200)
	if saldo(t, c, b.loja, p) != "0" || saldosLote(t, c, b.loja, p) != "" {
		t.Fatalf("estorno da compra: %s", saldosLote(t, c, b.loja, p))
	}
}

// Recebimento parcial: cada chegada informa o lote; o estorno tira do lote daquela chegada.
func TestLoteRecebimentoParcial(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Mercado Lotes Recebimento")
	c, b := x.c, x.b
	p := produtoLote(t, c, b, "Macarrão", "0", nil)
	r := c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": x.forn, "data_emissao": br.Hoje(), "situacao_id": x.emAberto, "forma_pagamento": "avista",
		"itens": []map[string]any{{"item_id": p, "quantidade": "10", "custo_unit": "3,00"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	receber := func(corpo map[string]any) resp {
		return c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"itens": []map[string]any{corpo}})
	}
	r = receber(map[string]any{"ordem": 1, "quantidade": "4"})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "itens.0.lote") {
		t.Fatalf("o recebimento pede o lote: %s", r.Body)
	}
	r = receber(map[string]any{"ordem": 1, "quantidade": "4", "lote": "M1", "validade": diaEm(200)})
	expect(t, r, 201)
	rec1 := r.M()["id"].(string)
	expect(t, receber(map[string]any{"ordem": 1, "quantidade": "6", "lote": "M2", "validade": diaEm(300)}), 201)
	if saldosLote(t, c, b.loja, p) != "M1=4 M2=6" {
		t.Fatalf("lotes dos recebimentos: %s", saldosLote(t, c, b.loja, p))
	}
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos/"+rec1+"/estornar", nil), 200)
	if saldosLote(t, c, b.loja, p) != "M2=6" || saldo(t, c, b.loja, p) != "6" {
		t.Fatalf("estorno do recebimento: %s", saldosLote(t, c, b.loja, p))
	}
}

// A transferência chega à outra loja nos mesmos lotes, com as mesmas validades.
func TestLoteTransferencia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Lotes Transferencia")
	x := montarVendas(t, c)
	b := x.b
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Loja Shopping"})
	expect(t, r, 201)
	shopping := r.M()["id"].(string)
	p := produtoLote(t, c, b, "Biscoito", "0", nil)
	expect(t, entradaLote(c, p, "10", "B1", diaEm(20)), 201)
	expect(t, entradaLote(c, p, "10", "B2", diaEm(40)), 201)
	expect(t, c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": b.loja, "loja_destino_id": shopping, "itens": []map[string]any{{"item_id": p, "quantidade": "14"}}}), 201)
	if saldosLote(t, c, b.loja, p) != "B2=6" || saldosLote(t, c, shopping, p) != "B1=10 B2=4" {
		t.Fatalf("lotes depois da transferência: %s | %s", saldosLote(t, c, b.loja, p), saldosLote(t, c, shopping, p))
	}
	if lotesDe(t, c, shopping, p)["B1"]["validade"] != diaEm(20) {
		t.Fatal("a validade acompanha o lote")
	}
}

// «A vencer»: a lista, os cartões e o que o custo mostra.
func TestLotesAVencer(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Lotes AVencer")
	x := montarVendas(t, c)
	b := x.b
	r := c.do("GET", "/v1/lotes-estoque?prazo_dias=60", nil)
	expect(t, r, 200)
	if r.M()["resumo"].(map[string]any)["controlam_lote"].(float64) != 0 || r.M()["total"].(float64) != 0 {
		t.Fatalf("sem produto com lote: %s", r.Body)
	}
	p := produtoLote(t, c, b, "Iogurte", "0", nil)
	q := produtoLote(t, c, b, "Detergente", "0", nil)
	expect(t, entradaLote(c, p, "48", "L1", diaEm(12)), 201) // 12 × 10,00 = 480 (custo do cadastro: 10 + 0)
	expect(t, entradaLote(c, p, "120", "L2", diaEm(34)), 201)
	expect(t, entradaLote(c, p, "36", "L3", diaEm(204)), 201)
	expect(t, entradaLote(c, q, "6", "V1", diaEm(-67)), 201)

	r = c.do("GET", "/v1/lotes-estoque?prazo_dias=60", nil)
	expect(t, r, 200)
	var l struct {
		Total  int
		Items  []map[string]any
		Resumo map[string]any
	}
	r.JSON(&l)
	if l.Total != 3 || l.Items[0]["codigo"] != "V1" || l.Items[0]["situacao"] != "vencido" || l.Items[0]["dias_para_vencer"].(float64) != -67 ||
		l.Items[1]["codigo"] != "L1" || l.Items[2]["codigo"] != "L2" {
		t.Fatalf("a lista do prazo de 60 dias, do que vence primeiro: %s", r.Body)
	}
	rs := l.Resumo
	if rs["vencidos"].(float64) != 1 || rs["vencem_30"].(float64) != 1 || rs["vencem_60"].(float64) != 2 || rs["vencem_30_qtd"] != "48" || rs["vencidos_qtd"] != "6" ||
		rs["controlam_lote"].(float64) != 2 || rs["vencidos_valor"] != "60.00" || rs["valor_em_risco"] != "1740.00" {
		t.Fatalf("cartões: %s", r.Body)
	}
	if n := c.do("GET", "/v1/lotes-estoque?situacao=vence_logo", nil).M()["total"].(float64); n != 1 {
		t.Fatalf("só os que vencem logo: %v", n)
	}
	if n := c.do("GET", "/v1/lotes-estoque?q=detergente", nil).M()["total"].(float64); n != 1 {
		t.Fatalf("busca pelo produto: %v", n)
	}
	if n := c.do("GET", "/v1/lotes-estoque?q=l2", nil).M()["total"].(float64); n != 1 {
		t.Fatalf("busca pelo lote: %v", n)
	}

	// S-08: quem não vê custos não vê valores
	s := h.sessaoMCP(t, c)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_lotes", Arguments: map[string]any{"prazo_dias": 60}})
	if err != nil || res.IsError {
		t.Fatalf("listar_lotes: %v %v", err, res)
	}
	txt := textoMCP(res)
	if !strings.Contains(txt, `"codigo":"V1"`) || !strings.Contains(txt, `"vencidos":1`) || strings.Contains(txt, `"valor":"`+"60.00") {
		t.Fatalf("listar_lotes: %s", txt)
	}
	res, _ = s.CallTool(context.Background(), &mcp.CallToolParams{Name: "sugerir_lotes", Arguments: map[string]any{"item_id": p, "quantidade": "60"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"sugerido":"60"`) {
		t.Fatalf("sugerir_lotes: %v", res)
	}
}

// Tabelas novas: uma empresa não vê, nem mexe, nos lotes da outra.
func TestIsolamentoLotes(t *testing.T) {
	h := setup(t)
	ca, _ := h.empresa("Mercado Lotes A")
	xa := montarVendas(t, ca)
	cb, _ := h.empresa("Mercado Lotes B")
	xb := montarVendas(t, cb)
	pa := produtoLote(t, ca, xa.b, "Iogurte A", "0", nil)
	pb := produtoLote(t, cb, xb.b, "Iogurte B", "0", nil)
	expect(t, entradaLote(ca, pa, "10", "A1", diaEm(10)), 201)
	expect(t, entradaLote(cb, pb, "7", "B1", diaEm(10)), 201)

	// a lista só tem os da empresa; filtrar pelo produto da outra devolve nada
	if n := cb.do("GET", "/v1/lotes-estoque", nil).M()["total"].(float64); n != 1 {
		t.Fatalf("B vê só o seu: %v", n)
	}
	if n := cb.do("GET", "/v1/lotes-estoque?item_id="+pa+"&loja_id="+xb.b.loja, nil).M()["total"].(float64); n != 0 {
		t.Fatalf("B não vê lote de A: %v", n)
	}
	idA := lotesDe(t, ca, xa.b.loja, pa)["A1"]["id"].(string)
	expect(t, cb.do("PUT", "/v1/lotes-estoque/"+idA, map[string]any{"validade": diaEm(99)}), 404)
	expect(t, cb.do("GET", "/v1/lotes-estoque/sugestao?item_id="+pa+"&quantidade=1", nil), 404)
	// usar o lote de A numa saída de B é recusado
	expect(t, cb.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": pb, "quantidade": "1", "lote_id": idA}}}), 422)
	expect(t, vendaLote(cb, xb, pb, "1", []map[string]any{{"lote_id": idA, "quantidade": "1"}}), 422)
	// no banco, o papel da aplicação sem empresa não enxerga nenhuma linha das tabelas novas
	var n int
	for _, tab := range []string{"item_lotes", "item_lote_lojas", "estoque_movimento_lotes"} {
		if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM `+tab).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s sem empresa: %d %v", tab, n, err)
		}
	}
}

package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"
)

// REC-02: tolerância de recebimento. A empresa aceita receber até N % a mais do que o pedido; zero (padrão) é o comportamento de sempre.

func definirTolerancia(t *testing.T, c *client, pct string) resp {
	t.Helper()
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	if pct == "" {
		delete(cfg, "tolerancia_recebimento_pct")
	} else {
		cfg["tolerancia_recebimento_pct"] = pct
	}
	return c.do("PUT", "/v1/estoque/configuracoes", cfg)
}

// compraDe compra qtd esponjas a 5,00 em «Em aberto» (não lança estoque nem financeiro).
func compraDe(t *testing.T, x cenarioDevCompra, qtd string) string {
	t.Helper()
	r := x.c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": x.forn, "data_emissao": "2026-11-05", "situacao_id": x.emAberto,
		"itens": []map[string]any{{"item_id": x.esponja, "quantidade": qtd, "custo_unit": "5,00"}}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func TestToleranciaRecebimentoZeroMantemOComportamentoDeSempre(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Tol Zero")
	id := compraDe(t, x, "100")
	m := x.c.do("GET", "/v1/compras-produtos/"+id+"/recebimento", nil).M()
	if l := linhaCompra(m, 0); m["tolerancia_pct"] != "0" || l["maximo"] != "100" || l["recebido_a_mais"] != "0" {
		t.Fatalf("sem tolerância o máximo é o pedido: %v", m)
	}
	r := receber(x, id, qtdRec(1, "101"))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "é possível receber no máximo 100 (pedido 100, já recebido 0).") {
		t.Fatalf("mensagem de sempre: %s", r.Body)
	}
	expect(t, receber(x, id, qtdRec(1, "100")), 201)
}

func TestToleranciaRecebimentoAceitaDentroERecusaAcima(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Tol Dois")
	c := x.c
	expect(t, definirTolerancia(t, c, "2"), 200)
	id := compraDe(t, x, "100")
	m := c.do("GET", "/v1/compras-produtos/"+id+"/recebimento", nil).M()
	if l := linhaCompra(m, 0); m["tolerancia_pct"] != "2" || l["maximo"] != "102" || l["pendente"] != "100" {
		t.Fatalf("a tela mostra o máximo permitido: %v", m)
	}
	r := receber(x, id, qtdRec(1, "103"))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "é possível receber no máximo 102") || !strings.Contains(string(r.Body), "tolerância de 2%") || saldo(t, c, x.b.loja, x.esponja) != "8" {
		t.Fatalf("acima da tolerância: %s", r.Body)
	}
	r = receber(x, id, qtdRec(1, "102"))
	expect(t, r, 201)
	recId := r.M()["id"].(string)
	if saldo(t, c, x.b.loja, x.esponja) != "110" {
		t.Fatalf("a sobra entra no estoque: %s", saldo(t, c, x.b.loja, x.esponja))
	}
	// custo unitário da compra também na sobra (movimento único de 102 a 5,00)
	if ms := movsCompra(t, h, id); len(ms) != 1 || ms[0] != [3]string{"entrada", "102.000", "5.0000"} {
		t.Fatalf("movimento: %v", ms)
	}
	compra := verCompra(t, c, id)
	if compra["recebimento"] != "recebida" || linhaCompra(compra, 0)["recebida"] != "102" {
		t.Fatalf("compra recebida por inteiro: %v", compra)
	}
	m = c.do("GET", "/v1/compras-produtos/"+id+"/recebimento", nil).M()
	if l := linhaCompra(m, 0); l["recebido_a_mais"] != "2" || l["recebivel"] != false || m["pode_receber"] != false {
		t.Fatalf("depois da sobra: %v", m)
	}
	// o estorno desfaz a sobra e a linha volta a pendente
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos/"+recId+"/estornar", nil), 200)
	if saldo(t, c, x.b.loja, x.esponja) != "8" {
		t.Fatalf("estorno desfaz a sobra: %s", saldo(t, c, x.b.loja, x.esponja))
	}
	if compra := verCompra(t, c, id); compra["recebimento"] != "pendente" || linhaCompra(compra, 0)["recebida"] != "0" {
		t.Fatalf("depois do estorno: %v", compra)
	}
}

func TestToleranciaRecebimentoVaiAteOTotalEmVariosRecebimentos(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Tol Parcial")
	expect(t, definirTolerancia(t, x.c, "5"), 200)
	id := compraDe(t, x, "10") // limite 10,5
	expect(t, receber(x, id, qtdRec(1, "6")), 201)
	r := receber(x, id, qtdRec(1, "4,6")) // 10,6 > 10,5
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "é possível receber no máximo 4.5") {
		t.Fatalf("o limite desconta o já recebido: %s", r.Body)
	}
	expect(t, receber(x, id, qtdRec(1, "4,5")), 201)
	if compra := verCompra(t, x.c, id); compra["recebimento"] != "recebida" || linhaCompra(compra, 0)["recebida"] != "10.5" {
		t.Fatalf("compra: %v", compra)
	}
	// «restante» recebe só o que falta do pedido (a sobra é sempre explícita)
	id2 := compraDe(t, x, "10")
	r = x.c.do("POST", "/v1/compras-produtos/"+id2+"/recebimentos", map[string]any{"restante": true})
	expect(t, r, 201)
	if r.M()["itens"].([]any)[0].(map[string]any)["quantidade"] != "10" {
		t.Fatalf("restante: %s", r.Body)
	}
}

func TestToleranciaRecebimentoArredondaPorLinha(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Tol Arred")
	expect(t, definirTolerancia(t, x.c, "2"), 200)
	id := compraDe(t, x, "33") // 33 * 1,02 = 33,66
	expect(t, receber(x, id, qtdRec(1, "33,67")), 422)
	expect(t, receber(x, id, qtdRec(1, "33,66")), 201)
	id = compraDe(t, x, "0,333") // 0,33966 cortado em 0,339
	expect(t, receber(x, id, qtdRec(1, "0,340")), 422)
	expect(t, receber(x, id, qtdRec(1, "0,339")), 201)
}

func TestToleranciaRecebimentoConfiguracaoValida(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Tol Config")
	for _, ruim := range []string{"101", "-1", "abc"} {
		r := definirTolerancia(t, x.c, ruim)
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "tolerancia_recebimento_pct") {
			t.Fatalf("erro por campo para %q: %s", ruim, r.Body)
		}
	}
	r := definirTolerancia(t, x.c, "2,5")
	expect(t, r, 200)
	if r.M()["tolerancia_recebimento_pct"] != "2.5" {
		t.Fatalf("normaliza: %s", r.Body)
	}
	r = definirTolerancia(t, x.c, "0")
	expect(t, r, 200)
	if _, tem := r.M()["tolerancia_recebimento_pct"]; tem {
		t.Fatalf("zero some: %s", r.Body)
	}
}

func TestToleranciaRecebimentoConferenciaCegaEMCP(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Tol Cega")
	c := x.c
	expect(t, definirTolerancia(t, c, "10"), 200)
	id := x.comprar(t, x.emAberto) // 10 esponjas: limite 11
	expect(t, ligarConferenciaCega(t, c, x.b.loja), 200)
	m := c.do("GET", "/v1/compras-produtos/"+id+"/recebimento", nil).M()
	if l := linhaCompra(m, 0); l["maximo"] != "" || l["recebido_a_mais"] != "" || l["pedido"] != "" {
		t.Fatalf("a conferência cega não revela o máximo: %v", m)
	}
	r := conferir(x, id, contado(1, "11", ""))
	expect(t, r, 200)
	if r.M()["linhas"].([]any)[0].(map[string]any)["situacao"] != "sobra" || r.M()["pode_lancar"] != true || r.M()["tem_divergencia"] != true {
		t.Fatalf("a sobra dentro da tolerância ainda lança: %s", r.Body)
	}
	r = conferir(x, id, contado(1, "12", ""))
	expect(t, r, 200)
	if r.M()["pode_lancar"] != false {
		t.Fatalf("acima da tolerância: %s", r.Body)
	}
	expect(t, receber(x, id, contado(1, "12", "")), 422)

	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "registrar_recebimento_compra", Arguments: map[string]any{"compra_id": id, "itens": []map[string]any{contado(1, "12", "")}}})
	if !res.IsError {
		t.Fatalf("MCP acima da tolerância: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "registrar_recebimento_compra", Arguments: map[string]any{"compra_id": id, "itens": []map[string]any{contado(1, "11", "")}}})
	if res.IsError || !strings.Contains(textoMCP(res), `"qtd_esperada":"10"`) || saldo(t, c, x.b.loja, x.esponja) != "19" {
		t.Fatalf("MCP dentro da tolerância: %s", textoMCP(res))
	}
}

// Sobra recebida e tolerância reduzida depois: nada fica negativo (máximo, falta e pendente da compra em zero).
func TestToleranciaRecebimentoReduzidaDepoisDaSobraNaoDeixaNegativo(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Tol Reduz")
	expect(t, definirTolerancia(t, x.c, "5"), 200)
	id := compraDe(t, x, "40")
	expect(t, receber(x, id, qtdRec(1, "42")), 201)
	expect(t, definirTolerancia(t, x.c, "0"), 200)
	m := x.c.do("GET", "/v1/compras-produtos/"+id+"/recebimento", nil).M()
	l := linhaCompra(m, 0)
	if l["maximo"] != "0" || l["pendente"] != "0" || l["pendente_estoque"] != "0" || l["recebido_a_mais"] != "2" {
		t.Fatalf("nada negativo depois de reduzir a tolerância: %v", l)
	}
	compra := verCompra(t, x.c, id)
	if linhaCompra(compra, 0)["pendente"] != "0" || linhaCompra(compra, 0)["recebida"] != "42" || compra["recebimento"] != "recebida" {
		t.Fatalf("pendente da compra: %v", compra)
	}
	expect(t, receber(x, id, qtdRec(1, "1")), 409) // compra já recebida por inteiro
}

// REC-03: a sobra recebida antes (REC-02) não some quando a situação passa a lançar o estoque de uma vez: a leitura mostra o que
// chegou de verdade, o estoque não dobra e a devolução ao fornecedor tem como teto o que entrou.
func TestSobraRecebidaSobreviveAoLancamentoDeTudoDeUmaVez(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Rec Sobra Lanca")
	c := x.c
	expect(t, definirTolerancia(t, c, "20"), 200)
	id := compraDe(t, x, "10")
	expect(t, receber(x, id, qtdRec(1, "12")), 201) // sobra de 2
	if saldo(t, c, x.b.loja, x.esponja) != "20" {
		t.Fatalf("a sobra entra no estoque: %s", saldo(t, c, x.b.loja, x.esponja))
	}
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": x.confirm}), 200)
	if s := saldo(t, c, x.b.loja, x.esponja); s != "20" {
		t.Fatalf("a entrada não pode dobrar: %s", s)
	}
	compra := verCompra(t, c, id)
	if l := linhaCompra(compra, 0); l["recebida"] != "12" || l["pendente"] != "0" {
		t.Fatalf("a sobra não pode sumir da leitura: %v", l)
	}
	r := c.do("GET", "/v1/compras-produtos/"+id+"/devolucao", nil)
	expect(t, r, 200)
	if l := r.M()["itens"].([]any)[0].(map[string]any); l["disponivel"] != "12" {
		t.Fatalf("teto da devolução: %s", r.Body)
	}
	expect(t, x.devolver(id, "13"), 422)
	expect(t, x.devolver(id, "12"), 201)
	if s := saldo(t, c, x.b.loja, x.esponja); s != "8" {
		t.Fatalf("devolveu o que entrou: %s", s)
	}
}

// REC-03: a compra lançada de uma vez depois de uma sobra recebida volta a uma situação que não lança: o estorno tira tudo o que
// entrou (pedido + sobra), e não só o pedido, e a compra volta a não ter nada recebido.
func TestSobraRecebidaEstornadaAoVoltarDaSituacaoQueLanca(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Rec Sobra Volta")
	c := x.c
	expect(t, definirTolerancia(t, c, "20"), 200)
	antes := custoMedioDe(t, h, x.esponja)
	id := compraDe(t, x, "10")
	expect(t, receber(x, id, qtdRec(1, "12")), 201)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": x.confirm}), 200)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": x.emAberto}), 200)
	if s := saldo(t, c, x.b.loja, x.esponja); s != "8" {
		t.Fatalf("o estorno tem de levar a sobra junto: %s", s)
	}
	if l := linhaCompra(verCompra(t, c, id), 0); l["recebida"] != "0" || l["pendente"] != "10" {
		t.Fatalf("a compra volta a esperar tudo: %v", l)
	}
	if depois := custoMedioDe(t, h, x.esponja); !depois.Equal(antes) {
		t.Fatalf("o custo médio tem de voltar ao de antes das entradas (%s): %s", antes, depois)
	}
}

// custoMedioDe lê o custo médio do item (ou o custo de cadastro, quando a loja ainda não tem média).
func custoMedioDe(t *testing.T, h *harness, item string) decimal.Decimal {
	t.Helper()
	var v decimal.Decimal
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(custo_medio, custo + despesas_acessorias + outras_despesas) FROM itens WHERE id = $1`, item).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

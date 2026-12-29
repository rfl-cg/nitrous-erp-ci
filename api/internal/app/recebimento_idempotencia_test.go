package app_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CEL-11: a resposta do recebimento pode se perder na rede do depósito. Mesma chave e mesmo conteúdo devolvem o recebimento já
// gravado (estoque, lote, quantidade recebida e custo médio aplicados uma vez); chave nova é outra entrega; a chave de uma
// empresa não alcança outra.

type cenarioIdemReceb struct {
	x             cenarioDevCompra
	leite, compra string
	caminho       string
}

// montarIdemReceb lança a compra «Em aberto» de 10 esponjas e 10 unidades de um produto com lote, com custo médio ligado.
func montarIdemReceb(t *testing.T, h *harness, nome string) cenarioIdemReceb {
	t.Helper()
	x := montarDevCompra(t, h, nome)
	var cfg map[string]any
	x.c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	cfg["custo_compra"] = "medio"
	expect(t, x.c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	leite := produtoLote(t, x.c, x.b, "Leite", "0", nil)
	r := x.c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": x.forn, "data_emissao": "2026-11-05", "situacao_id": x.emAberto,
		"itens": []map[string]any{{"item_id": x.esponja, "quantidade": "10", "custo_unit": "5,00"}, {"item_id": leite, "quantidade": "10", "custo_unit": "4,00"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	return cenarioIdemReceb{x: x, leite: leite, compra: id, caminho: "/v1/compras-produtos/" + id + "/recebimentos"}
}

func corpoIdemReceb(esponjas string) map[string]any {
	return map[string]any{"itens": []map[string]any{qtdRec(1, esponjas), {"ordem": 2, "quantidade": "3", "lote": "R1", "validade": "2030-01-31"}}}
}

// retrato resume tudo o que um recebimento altera, para provar que a repetição não altera nada.
func (s cenarioIdemReceb) retrato(t *testing.T, h *harness) string {
	t.Helper()
	compra := verCompra(t, s.x.c, s.compra)
	var movimentos int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM estoque_movimentos WHERE origem = 'compra' AND origem_id = $1`, s.compra).Scan(&movimentos); err != nil {
		t.Fatal(err)
	}
	var lista []map[string]any
	s.x.c.do("GET", s.caminho, nil).JSON(&lista)
	return strings.Join([]string{
		"esponja=" + saldo(t, s.x.c, s.x.b.loja, s.x.esponja),
		"leite=" + saldo(t, s.x.c, s.x.b.loja, s.leite),
		"lotes=" + saldosLote(t, s.x.c, s.x.b.loja, s.leite),
		"recebida=" + linhaCompra(compra, 0)["recebida"].(string) + "/" + linhaCompra(compra, 1)["recebida"].(string),
		"custo=" + custoItem(t, h, s.x.esponja).StringFixed(4) + "/" + custoItem(t, h, s.leite).StringFixed(4),
		"movimentos=" + strconv.Itoa(movimentos),
		"recebimentos=" + strconv.Itoa(len(lista)),
	}, " ")
}

func TestRecebimentoIdempotencia(t *testing.T) {
	h := setup(t)
	s := montarIdemReceb(t, h, "Receb Idem A")
	c := s.x.c
	inicial := s.retrato(t, h)

	r1 := c.doChave("POST", s.caminho, "rec-0001", corpoIdemReceb("4"))
	expect(t, r1, 201)
	apos := s.retrato(t, h)
	if apos == inicial || !strings.Contains(apos, "esponja=12 ") || !strings.Contains(apos, "lotes=R1=3 ") || !strings.Contains(apos, "recebida=4/3 ") || !strings.Contains(apos, "recebimentos=1") {
		t.Fatalf("primeiro recebimento: %s", apos)
	}
	// a repetição de um recebimento parcial, que o teto do pedido aceitaria, devolve o mesmo e não grava nada
	r2 := c.doChave("POST", s.caminho, "rec-0001", corpoIdemReceb("4"))
	expect(t, r2, 201)
	if r2.Header.Get("Idempotent-Replayed") != "true" || r2.M()["id"] != r1.M()["id"] || s.retrato(t, h) != apos {
		t.Fatalf("repetição gravou de novo: %s | %s != %s", r2.Body, s.retrato(t, h), apos)
	}
	expect(t, c.doChave("POST", s.caminho, "rec-0001", corpoIdemReceb("2")), 422) // mesma chave, outro conteúdo
	if s.retrato(t, h) != apos {
		t.Fatalf("a recusa mexeu: %s", s.retrato(t, h))
	}

	// chave nova: é a segunda entrega
	r3 := c.doChave("POST", s.caminho, "rec-0002", corpoIdemReceb("4"))
	expect(t, r3, 201)
	depois := s.retrato(t, h)
	if r3.M()["id"] == r1.M()["id"] || !strings.Contains(depois, "esponja=16 ") || !strings.Contains(depois, "lotes=R1=6 ") || !strings.Contains(depois, "recebida=8/6 ") || !strings.Contains(depois, "recebimentos=2") {
		t.Fatalf("segunda entrega: %s", depois)
	}

	// outra empresa com a mesma chave: independente
	o := montarIdemReceb(t, h, "Receb Idem B")
	rb := o.x.c.doChave("POST", o.caminho, "rec-0001", corpoIdemReceb("4"))
	expect(t, rb, 201)
	if rb.Header.Get("Idempotent-Replayed") != "" || rb.M()["id"] == r1.M()["id"] || !strings.Contains(o.retrato(t, h), "recebimentos=1") || s.retrato(t, h) != depois {
		t.Fatalf("a chave de uma empresa alcançou a outra: %s | %s", rb.Body, o.retrato(t, h))
	}

	// «Receber o restante» repetido: a resposta original, e não «nada pendente». A linha com lote não traz o lote na compra:
	// ela é completada antes, informando o lote, e o restante fica só com a esponja.
	expect(t, c.doChave("POST", s.caminho, "rec-0003", map[string]any{"itens": []map[string]any{{"ordem": 2, "quantidade": "4", "lote": "R1", "validade": "2030-01-31"}}}), 201)
	resto := map[string]any{"restante": true}
	s1 := c.doChave("POST", s.caminho, "rec-0004", resto)
	expect(t, s1, 201)
	fim := s.retrato(t, h)
	s2 := c.doChave("POST", s.caminho, "rec-0004", resto)
	expect(t, s2, 201)
	if s2.Header.Get("Idempotent-Replayed") != "true" || s2.M()["id"] != s1.M()["id"] || s.retrato(t, h) != fim {
		t.Fatalf("restante repetido: %s | %s != %s", s2.Body, s.retrato(t, h), fim)
	}
}

func TestRecebimentoIdempotenciaMCP(t *testing.T) {
	h := setup(t)
	s := montarIdemReceb(t, h, "Receb Idem MCP")
	sess := h.sessaoMCP(t, s.x.c, "mcp:read", "mcp:write")
	chamar := func(qtd string) *mcp.CallToolResult {
		t.Helper()
		args := corpoIdemReceb(qtd)
		args["compra_id"], args["idempotency_key"] = s.compra, "mcp-rec-1"
		res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "registrar_recebimento_compra", Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	a := chamar("4")
	if a.IsError {
		t.Fatalf("registrar_recebimento_compra: %s", textoMCP(a))
	}
	apos := s.retrato(t, h)
	b := chamar("4")
	if b.IsError || textoMCP(b) != textoMCP(a) || s.retrato(t, h) != apos || !strings.Contains(apos, "recebimentos=1") {
		t.Fatalf("repetição pelo agente: %s | %s", textoMCP(b), s.retrato(t, h))
	}
	if d := chamar("2"); !d.IsError || s.retrato(t, h) != apos {
		t.Fatalf("mesma chave com outro conteúdo: %s", textoMCP(d))
	}
}

// As avarias de itens não recebidos vão na observação: o limite comporta várias, e passar dele é erro de campo claro.
func TestRecebimentoObservacaoLonga(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Receb Obs Longa")
	id := x.comprar(t, x.emAberto)
	caminho := "/v1/compras-produtos/" + id + "/recebimentos"
	receberCom := func(obs string) resp {
		return x.c.do("POST", caminho, map[string]any{"itens": []map[string]any{qtdRec(1, "1")}, "observacao": obs})
	}
	longa := strings.Repeat("ã", 4000) // caracteres, não bytes
	r := receberCom(longa)
	expect(t, r, 201)
	if r.M()["observacao"] != longa {
		t.Fatalf("observação gravada: %d caracteres", len([]rune(r.M()["observacao"].(string))))
	}
	r = receberCom(longa + "a")
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "body.observacao") {
		t.Fatalf("erro do campo: %s", r.Body)
	}
	sess := h.sessaoMCP(t, x.c, "mcp:read", "mcp:write")
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "registrar_recebimento_compra",
		Arguments: map[string]any{"compra_id": id, "observacao": longa + "a", "itens": []map[string]any{qtdRec(1, "1")}}})
	if err != nil || !res.IsError || !strings.Contains(textoMCP(res), "passa de 4.000 caracteres") {
		t.Fatalf("o mesmo limite pelo agente: %v %v", err, res)
	}
	var lista []map[string]any
	x.c.do("GET", caminho, nil).JSON(&lista)
	if len(lista) != 1 {
		t.Fatalf("as recusas não gravam: %d recebimentos", len(lista))
	}
}

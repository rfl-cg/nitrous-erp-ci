package app_test

import (
	"context"
	"strings"
	"testing"
)

// COM-02: fornecedor em espera avisa (grava depois de confirmar), bloqueado recusa nas portas de compra (manual, cotação,
// XML, mudança de situação), data de liberação vencida volta a «liberado» na leitura, e o cliente não é afetado.

func situarFornecedor(t *testing.T, c *client, id string, extra map[string]any) resp {
	t.Helper()
	body := clientePJ("04221987000125", "Espumil")
	for k, v := range extra {
		body[k] = v
	}
	return c.do("PUT", "/v1/fornecedores/"+id, body)
}

func compraManual(x cenarioDevCompra, situacao string, extra map[string]any) resp {
	body := map[string]any{"fornecedor_id": x.forn, "data_emissao": "2026-11-05", "situacao_id": situacao,
		"itens": []map[string]any{{"item_id": x.esponja, "quantidade": "10", "custo_unit": "5,00"}}}
	for k, v := range extra {
		body[k] = v
	}
	return x.c.do("POST", "/v1/compras-produtos", body)
}

func campoErro(r resp, campo string) string {
	var p struct {
		Fields map[string]string `json:"fields"`
		Errors []struct {
			Location string `json:"location"`
			Message  string `json:"message"`
		} `json:"errors"`
	}
	r.JSON(&p)
	if v, ok := p.Fields[campo]; ok {
		return v
	}
	for _, e := range p.Errors {
		if strings.Contains(e.Location, campo) {
			return e.Message
		}
	}
	return string(r.Body)
}

func TestFornecedorBloqueadoERecusado(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Forn Bloqueio")
	c := x.c

	// motivo é obrigatório; data de liberação tem de ser futura
	expect(t, situarFornecedor(t, c, x.forn, map[string]any{"compra_situacao": "bloqueado"}), 422)
	expect(t, situarFornecedor(t, c, x.forn, map[string]any{"compra_situacao": "bloqueado", "compra_motivo": "x", "compra_libera_em": "2020-01-01"}), 422)
	expect(t, situarFornecedor(t, c, x.forn, map[string]any{"compra_situacao": "quebrado", "compra_motivo": "x"}), 422)

	// liberado (padrão): compra normal
	expect(t, compraManual(x, x.emAberto, nil), 201)

	// em espera: recusa com aviso até confirmar
	expect(t, situarFornecedor(t, c, x.forn, map[string]any{"compra_situacao": "em_espera", "compra_motivo": "Atraso na entrega"}), 200)
	r := compraManual(x, x.emAberto, nil)
	expect(t, r, 422)
	if m := campoErro(r, "fornecedor_id"); !strings.Contains(m, "em espera") || !strings.Contains(m, "Atraso na entrega") {
		t.Fatalf("aviso: %s", m)
	}
	expect(t, compraManual(x, x.emAberto, map[string]any{"confirmar_fornecedor_em_espera": true}), 201)

	// a cotação mostra a situação do fornecedor e a geração de compra pede a confirmação
	r = c.do("POST", "/v1/cotacoes", map[string]any{"data": "2026-11-05", "fornecedores": []map[string]any{{"fornecedor_id": x.forn, "email": "v@espumil.test"}},
		"itens": []map[string]any{{"item_id": x.esponja, "quantidade": "5"}}})
	expect(t, r, 201)
	cot := r.M()["id"].(string)
	var comp struct {
		Fornecedores []struct {
			CompraSituacao struct{ Situacao string } `json:"compra_situacao"`
			Link           string
		}
		Itens []struct{ ID string }
	}
	c.do("GET", "/v1/cotacoes/"+cot, nil).JSON(&comp)
	if comp.Fornecedores[0].CompraSituacao.Situacao != "em_espera" {
		t.Fatalf("situação na cotação: %+v", comp)
	}
	tok := comp.Fornecedores[0].Link[strings.LastIndex(comp.Fornecedores[0].Link, "/")+1:]
	expect(t, h.anon().do("PUT", "/v1/publico/cotacoes/"+tok, map[string]any{"frete": "0", "itens": []map[string]any{{"id": comp.Itens[0].ID, "valor_unit": "4"}}}), 200)
	expect(t, c.do("POST", "/v1/cotacoes/"+cot+"/gerar-compras", map[string]any{"modo": "fornecedor", "fornecedor_id": x.forn}), 422)

	// bloqueado: recusa até com a confirmação, nas três portas
	expect(t, situarFornecedor(t, c, x.forn, map[string]any{"compra_situacao": "bloqueado", "compra_motivo": "Calote"}), 200)
	r = compraManual(x, x.emAberto, map[string]any{"confirmar_fornecedor_em_espera": true})
	expect(t, r, 422)
	if m := campoErro(r, "fornecedor_id"); !strings.Contains(m, "bloqueado") || !strings.Contains(m, "Calote") {
		t.Fatalf("recusa: %s", m)
	}
	expect(t, c.do("POST", "/v1/cotacoes/"+cot+"/gerar-compras", map[string]any{"modo": "fornecedor", "fornecedor_id": x.forn, "confirmar_fornecedor_em_espera": true}), 422)
	r = c.upload("/v1/compras/xml", "nota.xml", []byte(nfeTeste))
	expect(t, r, 200)
	xml := r.M()["fornecedor"].(map[string]any)
	if cs, _ := xml["compra"].(map[string]any); cs == nil || cs["situacao"] != "bloqueado" {
		t.Fatalf("XML não avisa do bloqueio: %v", xml)
	}

	// compra já gravada não muda: a leitura segue igual, mas lançar o estoque dela é recusado
	r = c.do("GET", "/v1/compras-produtos?per_page=1", nil)
	expect(t, r, 200)
	id := r.M()["items"].([]any)[0].(map[string]any)["id"].(string)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": x.confirm}), 422)
	expect(t, c.do("GET", "/v1/compras-produtos/"+id, nil), 200)

	// a lista de fornecedores traz a etiqueta
	var fl struct {
		Itens []struct {
			ID             string `json:"id"`
			CompraSituacao string `json:"compra_situacao"`
		} `json:"items"`
	}
	c.do("GET", "/v1/fornecedores", nil).JSON(&fl)
	if len(fl.Itens) != 1 || fl.Itens[0].CompraSituacao != "bloqueado" {
		t.Fatalf("lista: %+v", fl)
	}

	// libera à mão
	expect(t, situarFornecedor(t, c, x.forn, map[string]any{"compra_situacao": "liberado"}), 200)
	expect(t, compraManual(x, x.emAberto, nil), 201)
	var f map[string]any
	c.do("GET", "/v1/fornecedores/"+x.forn, nil).JSON(&f)
	if f["compra_situacao"] != "liberado" {
		t.Fatalf("liberado: %v", f["compra_situacao"])
	}
}

func TestFornecedorLiberaPorData(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Forn Libera Data")
	c := x.c
	expect(t, situarFornecedor(t, c, x.forn, map[string]any{"compra_situacao": "bloqueado", "compra_motivo": "Revisão", "compra_libera_em": "2099-01-01"}), 200)
	expect(t, compraManual(x, x.emAberto, nil), 422)
	// a data vence (ajuste direto no banco, como se o tempo tivesse passado): volta a liberado sem job
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET compra_libera_em = current_date - 1 WHERE id = $1`, x.forn); err != nil {
		t.Fatal(err)
	}
	var f map[string]any
	c.do("GET", "/v1/fornecedores/"+x.forn, nil).JSON(&f)
	if f["compra_situacao"] != "liberado" || f["compra_motivo"] != "" {
		t.Fatalf("data vencida: %v / %v", f["compra_situacao"], f["compra_motivo"])
	}
	expect(t, compraManual(x, x.emAberto, nil), 201)
}

func TestClienteNaoTemSituacaoDeCompra(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Cliente Sem Bloqueio")
	r := c.do("POST", "/v1/clientes", clientePJ("04221987000125", "Cliente Igual"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	body := clientePJ("04221987000125", "Cliente Igual")
	body["compra_situacao"], body["compra_motivo"] = "bloqueado", "ignorado"
	expect(t, c.do("PUT", "/v1/clientes/"+id, body), 200)
	var cli map[string]any
	c.do("GET", "/v1/clientes/"+id, nil).JSON(&cli)
	if _, tem := cli["compra_situacao"]; tem {
		t.Fatalf("cliente não tem situação de compra: %v", cli["compra_situacao"])
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM pessoas WHERE id = $1 AND compra_situacao <> 'liberado'`, id).Scan(&n); err != nil || n != 0 {
		t.Fatalf("cliente ficou com situação de compra: %d %v", n, err)
	}
}

// Editar compra já gravada sem trocar o fornecedor: em espera não pede nova confirmação; bloqueado segue recusando.
func TestEdicaoDeCompraComFornecedorEmEsperaOuBloqueado(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Forn Edicao")
	c := x.c
	r := compraManual(x, x.emAberto, nil)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	corpo := map[string]any{"fornecedor_id": x.forn, "data_emissao": "2026-11-05", "situacao_id": x.emAberto, "observacoes": "editada",
		"itens": []map[string]any{{"item_id": x.esponja, "quantidade": "10", "custo_unit": "5,00"}}}

	expect(t, situarFornecedor(t, c, x.forn, map[string]any{"compra_situacao": "em_espera", "compra_motivo": "Atraso"}), 200)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id, corpo), 200)

	expect(t, situarFornecedor(t, c, x.forn, map[string]any{"compra_situacao": "bloqueado", "compra_motivo": "Calote"}), 200)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id, corpo), 422)
}

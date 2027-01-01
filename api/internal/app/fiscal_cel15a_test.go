package app_test

import "testing"

// CEL-15A: a lista diz o ambiente de cada nota (um lote pode misturar Produção e Homologação) e a nota rejeitada diz o campo a corrigir.
func TestListaDeNotasInformaAmbiente(t *testing.T) {
	_, c, cfg := prepararHomologacao(t, "Ambiente na lista", 1)
	var naturezas struct{ Items []map[string]any }
	c.do("GET", "/v1/fiscal/naturezas?per_page=100", nil).JSON(&naturezas)
	var natureza string
	for _, n := range naturezas.Items {
		if n["nome"] == "Venda balcão" {
			natureza = n["id"].(string)
		}
	}
	entrada := map[string]any{"natureza_id": natureza, "itens": []map[string]any{{"descricao": "Produto avulso de teste", "ncm": "61091000", "unidade": "UN", "quantidade": "1", "valor_unit": "1.00"}}, "pagamentos": []map[string]any{{"meio": "01", "valor": "1.00"}}}
	homologacao := c.do("POST", "/v1/fiscal/nfce", entrada)
	expect(t, homologacao, 201)
	cfg["nfce"].(map[string]any)["ambiente"] = 1
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	producao := c.do("POST", "/v1/fiscal/nfce", entrada)
	expect(t, producao, 201)
	var lista struct{ Items []map[string]any }
	c.do("GET", "/v1/fiscal/nfce?per_page=100", nil).JSON(&lista)
	ambientes := map[any]any{}
	for _, n := range lista.Items {
		ambientes[n["id"]] = n["ambiente"]
	}
	if ambientes[homologacao.M()["id"]] != float64(2) || ambientes[producao.M()["id"]] != float64(1) {
		t.Fatalf("ambientes na lista: %v", ambientes)
	}
}

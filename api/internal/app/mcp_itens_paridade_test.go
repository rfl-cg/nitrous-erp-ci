package app_test

import (
	"strings"
	"testing"
)

// MCP-56: as ferramentas novas de Itens chamam o mesmo service das rotas HTTP. Leituras e escritas pequenas seguem a classe (liberada); excluir um produto,
// desfazer um reajuste e ajustar preços em massa esperam uma pessoa aprovar (mesmo com a classe liberada) e nada muda até lá.
func TestItensMCPParidadePorOperacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Itens MCP paridade")
	b := carregarBase(t, c)
	regrasMCP(t, c, true, map[string]string{"cadastros": "liberar", "sistema": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente paridade itens")
	a := criarProdutoReaj(t, c, b, "Alfa Paridade", "8,00", "10,00")

	// Leituras: o mesmo service da tela, para produto e serviço pelo campo tipo.
	for _, caso := range []struct {
		nome string
		args map[string]any
		quer string
	}{
		{"eventos_item", map[string]any{"tipo": "produto", "id": a}, "itens"},
		{"resumo_itens", map[string]any{"tipo": "produto"}, "total"},
		{"resumo_itens", map[string]any{"tipo": "servico"}, "total"},
		{"sugerir_itens", map[string]any{"busca": "Alfa"}, "Alfa Paridade"},
		{"obter_item_para_operacao_estoque", map[string]any{"tipo": "produto", "id": a, "operacao": "compra"}, "Alfa Paridade"},
		{"listar_produtos_para_compra", map[string]any{"busca": "Alfa"}, "Alfa Paridade"},
		{"listar_itens_para_etiqueta", map[string]any{"busca": "Alfa"}, "Alfa Paridade"},
	} {
		if res := ag.chama(caso.nome, caso.args); res.IsError || !strings.Contains(textoMCP(res), caso.quer) {
			t.Errorf("%s deve devolver %q: %s", caso.nome, caso.quer, textoMCP(res))
		}
	}
	// estoque-54: os filtros das listas chegam às três buscas; nenhuma os ignora calada.
	for _, nome := range []string{"buscar_produtos", "listar_produtos_para_compra", "listar_itens_para_etiqueta"} {
		args := map[string]any{"busca": "Alfa", "campos_extras": map[string]any{"0199aaaa-0000-7000-8000-000000000001": "nada disso"}}
		if res := ag.chama(nome, args); res.IsError || strings.Contains(textoMCP(res), "Alfa Paridade") {
			t.Errorf("%s ignorou o filtro de campo extra: %s", nome, textoMCP(res))
		}
		if res := ag.chama(nome, map[string]any{"busca": "Alfa", "valor_de": "abc"}); !res.IsError {
			t.Errorf("%s deve recusar o valor inválido: %s", nome, textoMCP(res))
		}
		// as listas de produtos não filtram pelo valor de venda: recusam, em vez de devolver tudo
		for _, chave := range []string{"valor_de", "valor_ate"} {
			if res := ag.chama(nome, map[string]any{"busca": "Alfa", chave: "10,00"}); !res.IsError || !strings.Contains(textoMCP(res), "só existe nos serviços") {
				t.Errorf("%s deve recusar %s: %s", nome, chave, textoMCP(res))
			}
		}
	}
	if res := ag.chama("buscar_servicos", map[string]any{"valor_de": "10,00"}); res.IsError {
		t.Errorf("buscar_servicos segue filtrando pelo valor: %s", textoMCP(res))
	}
	for _, ruim := range []struct {
		nome string
		args map[string]any
	}{
		{"eventos_item", map[string]any{"tipo": "outro", "id": a}},
		{"eventos_item", map[string]any{"tipo": "produto", "id": "nao-e-uuid"}},
		{"resumo_itens", map[string]any{"tipo": "produto", "loja_id": "nao-e-uuid"}},
		{"gerar_codigo_item", map[string]any{"tipo": "outro"}},
	} {
		if res := ag.chama(ruim.nome, ruim.args); !res.IsError {
			t.Errorf("%s deve recusar a entrada malformada %v: %s", ruim.nome, ruim.args, textoMCP(res))
		}
	}

	// Código novo, fotos e tags em massa (risco baixo, classe liberada).
	if res := ag.chama("gerar_codigo_item", map[string]any{"tipo": "barras"}); res.IsError || !strings.Contains(textoMCP(res), `"codigo":"21`) {
		t.Fatalf("gerar_codigo_item barras deve devolver um EAN com prefixo 21: %s", textoMCP(res))
	}
	if res := ag.chama("ordenar_fotos_item", map[string]any{"tipo": "produto", "id": a, "ids": []string{}}); res.IsError {
		t.Fatalf("ordenar_fotos_item sem fotos: %s", textoMCP(res))
	}
	res := ag.chama("salvar_tag_item", map[string]any{"nome": "Paridade"})
	if res.IsError {
		t.Fatalf("salvar_tag_item: %s", textoMCP(res))
	}
	tag := res.StructuredContent.(map[string]any)["id"].(string)
	if res := ag.chama("marcar_tags_em_massa_produtos", map[string]any{"ids": []string{a}, "adicionar": []string{tag}}); res.IsError || !strings.Contains(textoMCP(res), `"afetados":1`) {
		t.Fatalf("marcar_tags_em_massa_produtos deve afetar 1 produto: %s", textoMCP(res))
	}
	if res := ag.chama("listar_tags_item", map[string]any{"produto_id": a}); res.IsError || !strings.Contains(textoMCP(res), "Paridade") {
		t.Fatalf("o produto deve ter a tag: %s", textoMCP(res))
	}
	if res := ag.chama("excluir_tag_item", map[string]any{"id": tag}); res.IsError {
		t.Fatalf("excluir_tag_item: %s", textoMCP(res))
	}
	if res := ag.chama("listar_tags_item", map[string]any{"produto_id": a}); res.IsError || strings.Contains(textoMCP(res), "Paridade") {
		t.Fatalf("a tag excluída não pode mais estar no produto: %s", textoMCP(res))
	}

	// Ajustar preços em massa: mesmo com a classe liberada fica pendente; rejeitar não muda o preço.
	ajuste := map[string]any{"tabela_id": b.tabela, "base": "valor_atual", "percentual": "10", "ids": []string{a}}
	pedido := pendenteDe(t, ag.chama("ajustar_precos_em_massa", ajuste))
	if precoDoProduto(t, c, a) != "10.00" {
		t.Fatal("o ajuste não pode mudar o preço antes da aprovação")
	}
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/rejeitar", map[string]any{"motivo": "Teste sem ajustar"}), 200)
	if precoDoProduto(t, c, a) != "10.00" {
		t.Fatal("o pedido rejeitado não pode mudar o preço")
	}

	// Reajuste aplicado pela tela: o agente lê o histórico e só pede para desfazer; a pessoa aprova e o preço volta.
	r := c.do("POST", "/v1/reajustes-preco", map[string]any{"filtro": map[string]any{"ids": []string{a}}, "regra": regraReaj("percentual", "10", []string{"preco"}, "nenhum")})
	expect(t, r, 201)
	reajuste := r.M()["id"].(string)
	if precoDoProduto(t, c, a) != "11.00" {
		t.Fatal("o reajuste não aplicou")
	}
	if res := ag.chama("listar_reajustes_preco", map[string]any{}); res.IsError || !strings.Contains(textoMCP(res), reajuste) {
		t.Fatalf("listar_reajustes_preco deve trazer o reajuste: %s", textoMCP(res))
	}
	if res := ag.chama("ver_reajuste_preco", map[string]any{"id": reajuste}); res.IsError || !strings.Contains(textoMCP(res), "Alfa Paridade") {
		t.Fatalf("ver_reajuste_preco deve trazer os produtos: %s", textoMCP(res))
	}
	pedido = pendenteDe(t, ag.chama("desfazer_reajuste_preco", map[string]any{"id": reajuste}))
	if precoDoProduto(t, c, a) != "11.00" {
		t.Fatal("desfazer não pode mudar o preço antes da aprovação")
	}
	aprovarPedidoMCP(t, c, pedido)
	if precoDoProduto(t, c, a) != "10.00" {
		t.Fatal("o desfazer aprovado devolve o preço de antes")
	}

	// Excluir o produto: pendente (classe liberada), o produto continua até a aprovação e some depois dela.
	pedido = pendenteDe(t, ag.chama("excluir_produto", map[string]any{"id": a}))
	expect(t, c.do("GET", "/v1/produtos/"+a, nil), 200)
	aprovarPedidoMCP(t, c, pedido)
	expect(t, c.do("GET", "/v1/produtos/"+a, nil), 404)
}

package app_test

import (
	"strings"
	"testing"
)

// MCP-02: opções auxiliares de Cadastros e de Itens pelo MCP, no mesmo service das rotas HTTP.

func itensDaLista(t *testing.T, ag *agenteMCP, ferramenta string, args map[string]any) []map[string]any {
	t.Helper()
	m := mapaMCP(t, ag, ferramenta, args)
	if _, tem := m["itens"]; !tem {
		t.Fatalf("%s: resposta sem «itens»: %v", ferramenta, m)
	}
	return mapasDe(m, "itens")
}

// mapasDe devolve a lista que a ferramenta devolveu em m[chave] (lista vazia pode vir como null).
func mapasDe(m map[string]any, chave string) []map[string]any {
	var out []map[string]any
	lista, _ := m[chave].([]any)
	for _, x := range lista {
		out = append(out, x.(map[string]any))
	}
	return out
}

func listaTemID(l []map[string]any, id string) bool {
	for _, x := range l {
		if x["id"] == id {
			return true
		}
	}
	return false
}

func configEtiquetaTeste() map[string]any {
	return map[string]any{
		"padrao": "personalizado", "altura_mm": 25, "largura_mm": 63.5, "pagina": "a4",
		"colunas": 3, "linhas": 11, "margem_superior_mm": 13, "margem_lateral_mm": 7,
		"passo_vertical_mm": 25.4, "passo_horizontal_mm": 66, "fonte": "helvetica", "fonte_pt": 8,
		"campos": []map[string]any{{"campo": "nome", "x": 2, "y": 2, "largura": 59, "altura": 6}},
	}
}

// argsExcluir: excluir_grades recebe uma lista de ids; as demais, um id.
func argsExcluir(ferramenta, id string) map[string]any {
	if ferramenta == "excluir_grades" {
		return map[string]any{"ids": []string{id}}
	}
	return map[string]any{"id": id}
}

func TestMCPOpcoesAuxiliaresCadastrosEItens(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Aux A")
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	loja := lojas[0]["id"].(string)
	regrasMCP(t, c, true, map[string]string{"cadastros": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente aux")

	casos := []struct {
		nome                    string
		listar, salvar, excluir string
		criar, editar           map[string]any
		campoEditado            string
	}{
		{"tipo de contato", "listar_tipos_contato", "salvar_tipo_contato", "excluir_tipo_contato",
			map[string]any{"nome": "Compras MCP"}, map[string]any{"nome": "Compras MCP 2"}, "Compras MCP 2"},
		{"tipo de endereço", "listar_tipos_endereco", "salvar_tipo_endereco", "excluir_tipo_endereco",
			map[string]any{"nome": "Doca MCP"}, map[string]any{"nome": "Doca MCP 2"}, "Doca MCP 2"},
		{"campo extra", "listar_campos_extras", "salvar_campo_extra", "excluir_campo_extra",
			map[string]any{"entidade": "cliente", "nome": "Origem MCP", "tipo": "texto"}, map[string]any{"entidade": "cliente", "nome": "Origem MCP 2", "tipo": "texto"}, "Origem MCP 2"},
		{"unidade", "listar_unidades", "salvar_unidade", "excluir_unidade",
			map[string]any{"nome": "Palete MCP", "sigla": "PLT"}, map[string]any{"nome": "Palete MCP 2", "sigla": "PLT"}, "Palete MCP 2"},
		{"grupo", "listar_grupos_produtos", "salvar_grupo_produtos", "excluir_grupo_produtos",
			map[string]any{"nome": "Grupo MCP"}, map[string]any{"nome": "Grupo MCP 2"}, "Grupo MCP 2"},
		{"tabela de preço", "listar_tabelas_preco", "salvar_tabela_preco", "excluir_tabela_preco",
			// o agente não vê custo: a tabela nasce do preço de venda atual (a base padrão, custo, exige relatorios.custos.ver)
			map[string]any{"nome": "Tabela MCP", "lojas": []string{loja}, "base": "valor_atual"}, map[string]any{"nome": "Tabela MCP 2", "lojas": []string{loja}}, "Tabela MCP 2"},
		{"grade", "listar_grades", "salvar_grade", "excluir_grades",
			map[string]any{"nome": "Grade MCP", "valores": []string{"P", "M"}}, map[string]any{"nome": "Grade MCP 2", "valores": []string{"P", "M", "G"}}, "Grade MCP 2"},
		{"modelo de etiqueta", "listar_modelos_etiqueta", "salvar_modelo_etiqueta", "excluir_modelo_etiqueta",
			map[string]any{"nome": "Etiqueta MCP", "config": configEtiquetaTeste()}, map[string]any{"nome": "Etiqueta MCP 2", "config": configEtiquetaTeste()}, "Etiqueta MCP 2"},
	}
	ids := map[string]string{}
	for _, k := range casos {
		res := ag.chama(k.salvar, k.criar)
		m, ok := res.StructuredContent.(map[string]any)
		if res.IsError || !ok || m["id"] == nil {
			t.Fatalf("%s: criar: %s", k.nome, textoMCP(res))
		}
		id := m["id"].(string)
		ids[k.nome] = id
		if !listaTemID(itensDaLista(t, ag, k.listar, map[string]any{}), id) {
			t.Fatalf("%s: o criado deveria aparecer na lista", k.nome)
		}
		// edita; com a versão velha recusa, com a atual aceita
		antiga := m["atualizado_em"]
		k.editar["id"] = id
		k.editar["versao"] = antiga
		res = ag.chama(k.salvar, k.editar)
		if res.IsError {
			t.Fatalf("%s: editar: %s", k.nome, textoMCP(res))
		}
		if !strings.Contains(textoMCP(res), k.campoEditado) {
			t.Fatalf("%s: edição não gravou: %s", k.nome, textoMCP(res))
		}
		res = ag.chama(k.salvar, k.editar)
		if !res.IsError || !strings.Contains(textoMCP(res), "mudou") {
			t.Fatalf("%s: a versão velha deveria ser recusada: %s", k.nome, textoMCP(res))
		}
	}
	// tabelas: a rota HTTP enxerga o que o agente criou (mesmo service)
	var tabs []map[string]any
	c.do("GET", "/v1/tabelas-preco", nil).JSON(&tabs)
	if !listaTemID(tabs, ids["tabela de preço"]) {
		t.Fatal("a tabela criada pelo MCP deveria aparecer na rota HTTP")
	}

	// outra empresa não enxerga nem mexe no que é da A
	b, _ := h.empresa("MCP Aux B")
	regrasMCP(t, b, true, map[string]string{"cadastros": "liberar"})
	agB, _ := novoAgente(t, h, b, "Agente aux B")
	for _, k := range casos {
		id := ids[k.nome]
		if listaTemID(itensDaLista(t, agB, k.listar, map[string]any{}), id) {
			t.Fatalf("%s: B viu a opção da A", k.nome)
		}
		agB.chama(k.excluir, argsExcluir(k.excluir, id)) // erro ou zero afetados: o que importa é a opção da A continuar lá (conferido abaixo)
		k.editar["id"] = id
		delete(k.editar, "versao")
		if r := agB.chama(k.salvar, k.editar); !r.IsError {
			t.Fatalf("%s: B não pode editar a opção da A", k.nome)
		}
	}
	// o que a A tem continua lá
	for _, k := range casos {
		if !listaTemID(itensDaLista(t, ag, k.listar, map[string]any{}), ids[k.nome]) {
			t.Fatalf("%s: a opção da A sumiu depois das tentativas da B", k.nome)
		}
	}

	// aprovação humana: com a classe em «pedir», a escrita espera e só grava depois
	regrasMCP(t, c, true, map[string]string{"cadastros": "pedir"})
	pid := pendenteDe(t, ag.chama("salvar_unidade", map[string]any{"nome": "Aprovada MCP", "sigla": "APR"}))
	var uns []map[string]any
	c.do("GET", "/v1/unidades", nil).JSON(&uns)
	for _, u := range uns {
		if u["sigla"] == "APR" {
			t.Fatal("o pedido não pode gravar antes da aprovação")
		}
	}
	pendenteDe(t, ag.chama("excluir_grades", argsExcluir("excluir_grades", ids["grade"])))
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}), 200)
	uns = nil
	c.do("GET", "/v1/unidades", nil).JSON(&uns)
	achou := false
	for _, u := range uns {
		achou = achou || u["sigla"] == "APR"
	}
	if !achou {
		t.Fatal("depois de aprovar a unidade deveria existir")
	}
	// exclusões (liberadas) por ferramenta
	regrasMCP(t, c, true, map[string]string{"cadastros": "liberar"})
	for _, k := range casos {
		res := ag.chama(k.excluir, argsExcluir(k.excluir, ids[k.nome]))
		if res.IsError {
			t.Fatalf("%s: excluir: %s", k.nome, textoMCP(res))
		}
		if listaTemID(itensDaLista(t, ag, k.listar, map[string]any{}), ids[k.nome]) {
			t.Fatalf("%s: o excluído ainda aparece", k.nome)
		}
	}
}

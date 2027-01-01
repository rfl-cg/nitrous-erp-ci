package app_test

import (
	"strings"
	"testing"
)

// MCP-03: opções auxiliares de Estoque e compras (de produtos e de serviços) pelo MCP, no mesmo service das rotas HTTP.

func mapaMCP(t *testing.T, ag *agenteMCP, ferramenta string, args map[string]any) map[string]any {
	t.Helper()
	res := ag.chama(ferramenta, args)
	m, ok := res.StructuredContent.(map[string]any)
	if res.IsError || !ok {
		t.Fatalf("%s: %s", ferramenta, textoMCP(res))
	}
	return m
}

func contasAPagarDoFornecedor(t *testing.T, c *client, forn string) []map[string]any {
	t.Helper()
	var p struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/financeiro/contas-a-pagar?per_page=100", nil).JSON(&p)
	var out []map[string]any
	for _, x := range p.Items {
		if x["entidade_id"] == forn {
			out = append(out, x)
		}
	}
	return out
}

func TestMCPOpcoesAuxiliaresEstoque(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Estoque A")
	regrasMCP(t, c, true, map[string]string{"estoque": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente estoque")

	// situação de compra: cria, edita (versão), a velha é recusada, aparece na rota HTTP, ordena, exclui
	sit := mapaMCP(t, ag, "salvar_situacao_compra", map[string]any{"nome": "Conferida MCP", "cor": "azul", "lancamento": "nao"})
	sid := sit["id"].(string)
	m := mapaMCP(t, ag, "salvar_situacao_compra", map[string]any{"id": sid, "nome": "Conferida MCP 2", "cor": "verde", "lancamento": "estoque", "versao": sit["atualizado_em"]})
	if m["nome"] != "Conferida MCP 2" {
		t.Fatalf("edição não gravou: %v", m)
	}
	if r := ag.chama("salvar_situacao_compra", map[string]any{"id": sid, "nome": "Velha", "cor": "azul", "lancamento": "nao", "versao": sit["atualizado_em"]}); !r.IsError || !strings.Contains(textoMCP(r), "mudou") {
		t.Fatalf("a versão velha deveria ser recusada: %s", textoMCP(r))
	}
	var http []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&http)
	if !listaTemID(http, sid) {
		t.Fatal("a situação criada pelo MCP deveria aparecer na rota HTTP")
	}
	lista := itensDaLista(t, ag, "listar_situacoes_compra", map[string]any{})
	var ids []string
	for i := len(lista) - 1; i >= 0; i-- {
		ids = append(ids, lista[i]["id"].(string))
	}
	if r := ag.chama("ordenar_situacoes_compra", map[string]any{"ids": ids}); r.IsError {
		t.Fatalf("ordenar: %s", textoMCP(r))
	}

	// centro de custo
	cc := mapaMCP(t, ag, "salvar_centro_custo", map[string]any{"nome": "Obra MCP"})
	ccID := cc["id"].(string)
	cc2 := mapaMCP(t, ag, "salvar_centro_custo", map[string]any{"id": ccID, "nome": "Obra MCP 2", "ativo": true, "versao": cc["atualizado_em"]})
	if cc2["nome"] != "Obra MCP 2" {
		t.Fatalf("edição não gravou: %v", cc2)
	}
	if r := ag.chama("salvar_centro_custo", map[string]any{"id": ccID, "nome": "Velho", "versao": cc["atualizado_em"]}); !r.IsError {
		t.Fatal("a versão velha deveria ser recusada")
	}

	// modelo de e-mail
	modelos := itensDaLista(t, ag, "listar_modelos_email_compra", map[string]any{})
	if len(modelos) != 2 {
		t.Fatalf("modelos: %v", modelos)
	}
	me := mapaMCP(t, ag, "salvar_modelo_email_compra", map[string]any{"modelo": "compra", "assunto": "Pedido [codigo]", "corpo": "Olá, [fornecedor]. Segue o pedido.", "versao": modeloDe(modelos, "compra")["atualizado_em"]})
	if me["assunto"] != "Pedido [codigo]" {
		t.Fatalf("modelo: %v", me)
	}

	// configurações: lê, altera um campo, grava; a rota HTTP vê
	cfg := mapaMCP(t, ag, "obter_config_estoque", map[string]any{})
	versao := cfg["atualizado_em"]
	delete(cfg, "atualizado_em")
	cfg["estoque_negativo"] = true
	args := map[string]any{"config": cfg}
	if versao != nil {
		args["versao"] = versao
	}
	if r := ag.chama("salvar_config_estoque", args); r.IsError {
		t.Fatalf("salvar config: %s", textoMCP(r))
	}
	var cfgHTTP map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfgHTTP)
	if cfgHTTP["estoque_negativo"] != true {
		t.Fatalf("a configuração do MCP deveria valer na rota HTTP: %v", cfgHTTP["estoque_negativo"])
	}

	// numeração
	num := mapaMCP(t, ag, "obter_numeracao_estoque", map[string]any{})
	num2 := mapaMCP(t, ag, "salvar_numeracao_estoque", map[string]any{"cotacoes": num["cotacoes"], "compras": 700, "ajustes": num["ajustes"], "transferencias": num["transferencias"], "versao": num["atualizado_em"]})
	if num2["compras"].(float64) != 700 {
		t.Fatalf("numeração: %v", num2)
	}

	// exclusões
	for ferr, id := range map[string]string{"excluir_situacao_compra": sid, "excluir_centro_custo": ccID} {
		if r := ag.chama(ferr, map[string]any{"id": id}); r.IsError {
			t.Fatalf("%s: %s", ferr, textoMCP(r))
		}
	}
	if listaTemID(itensDaLista(t, ag, "listar_situacoes_compra", map[string]any{}), sid) || listaTemID(itensDaLista(t, ag, "listar_centros_custo", map[string]any{}), ccID) {
		t.Fatal("os excluídos ainda aparecem")
	}
}

func modeloDe(l []map[string]any, nome string) map[string]any {
	for _, x := range l {
		if x["modelo"] == nome {
			return x
		}
	}
	return nil
}

func TestMCPComprasDeServicoComoATela(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Compras A")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Espumil")
	r := c.do("POST", "/v1/servicos", map[string]any{"nome": "Frete MCP", "valor_venda": "50", "lojas": []map[string]any{{"loja_id": b.loja}}})
	expect(t, r, 201)
	servico := r.M()["id"].(string)
	regrasMCP(t, c, true, map[string]string{"estoque": "liberar", "vendas_compras": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente compras")

	compra := func() map[string]any {
		return map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-06",
			"itens": []map[string]any{{"item_id": servico, "quantidade": "2", "custo_unit": "150"}}}
	}
	// pela tela e pelo MCP, a mesma compra de serviço
	tela := c.do("POST", "/v1/compras-servicos", compra())
	expect(t, tela, 201)
	viaMCP := mapaMCP(t, ag, "lancar_compra", map[string]any{"tipo": "servico", "compra": compra()})
	contas := contasAPagarDoFornecedor(t, c, forn)
	if len(contas) != 2 {
		t.Fatalf("duas compras confirmadas deveriam gerar duas contas a pagar, vieram %d", len(contas))
	}
	for _, k := range []string{"valor", "vencimento", "forma_nome", "parcelas", "parcela", "entidade_nome"} {
		if contas[0][k] != contas[1][k] {
			t.Fatalf("a conta a pagar da compra pelo MCP difere da da tela em %s: %v x %v", k, contas[0][k], contas[1][k])
		}
	}
	id := viaMCP["id"].(string)
	// a rota HTTP vê a compra do MCP, só na lista de serviços
	expect(t, c.do("GET", "/v1/compras-servicos/"+id, nil), 200)
	expect(t, c.do("GET", "/v1/compras-produtos/"+id, nil), 404)

	// atualizar (substitui) com versão; a velha é recusada
	nova := compra()
	nova["itens"] = []map[string]any{{"item_id": servico, "quantidade": "3", "custo_unit": "150"}}
	nova["versao"] = viaMCP["atualizado_em"]
	atual := mapaMCP(t, ag, "atualizar_compra", map[string]any{"tipo": "servico", "id": id, "compra": nova})
	if atual["atualizado_em"] == viaMCP["atualizado_em"] {
		t.Fatal("a edição deveria avançar a versão")
	}
	if r := ag.chama("atualizar_compra", map[string]any{"tipo": "servico", "id": id, "compra": nova}); !r.IsError || !strings.Contains(textoMCP(r), "mudou") {
		t.Fatalf("a versão velha deveria ser recusada: %s", textoMCP(r))
	}

	// trocar a situação para a que não lança (estorna o financeiro), como na tela
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	var aberta string
	for _, s := range sits {
		if s["lancamento"] == "nao" {
			aberta = s["id"].(string)
			break
		}
	}
	if aberta == "" {
		t.Fatal("falta uma situação que não lança")
	}
	trocada := mapaMCP(t, ag, "trocar_situacao_compra", map[string]any{"id": id, "situacao_id": aberta})
	if trocada["situacao"].(map[string]any)["id"] != aberta {
		t.Fatalf("situação não trocou: %v", trocada["situacao"])
	}
	if n := len(contasAPagarDoFornecedor(t, c, forn)); n != 1 {
		t.Fatalf("voltar a «não lança» deveria estornar a conta a pagar: %d contas", n)
	}
	if ev := itensDaLista(t, ag, "eventos_compra", map[string]any{"id": id}); len(ev) < 3 {
		t.Fatalf("histórico: %d eventos", len(ev))
	}

	// outra empresa não vê nem mexe
	b2, _ := h.empresa("MCP Compras B")
	regrasMCP(t, b2, true, map[string]string{"estoque": "liberar", "vendas_compras": "liberar"})
	agB, _ := novoAgente(t, h, b2, "Agente compras B")
	if r := agB.chama("trocar_situacao_compra", map[string]any{"id": id, "situacao_id": aberta}); !r.IsError {
		t.Fatal("B não pode trocar a situação da compra da A")
	}
	if r := agB.chama("eventos_compra", map[string]any{"id": id}); r.IsError {
		// erro ou lista vazia; o que importa é não vazar eventos
	} else if len(itensDaLista(t, agB, "eventos_compra", map[string]any{"id": id})) != 0 {
		t.Fatal("B viu os eventos da compra da A")
	}
	if r := agB.chama("excluir_compras", map[string]any{"ids": []string{id}}); !r.IsError {
		t.Fatalf("B não pode excluir a compra da A: %s", textoMCP(r))
	}
	expect(t, c.do("GET", "/v1/compras-servicos/"+id, nil), 200)

	// aprovação humana: com a classe em «pedir», excluir espera e só grava depois
	regrasMCP(t, c, true, map[string]string{"estoque": "liberar", "vendas_compras": "pedir"})
	pid := pendenteDe(t, ag.chama("excluir_compras", map[string]any{"ids": []string{id}}))
	expect(t, c.do("GET", "/v1/compras-servicos/"+id, nil), 200)
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}), 200)
	expect(t, c.do("GET", "/v1/compras-servicos/"+id, nil), 404)
}

func TestMCPEstoqueAuxIsolamento(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("MCP Estoque Iso A")
	b, _ := h.empresa("MCP Estoque Iso B")
	for _, c := range []*client{a, b} {
		regrasMCP(t, c, true, map[string]string{"estoque": "liberar"})
	}
	agA, _ := novoAgente(t, h, a, "Agente iso A")
	agB, _ := novoAgente(t, h, b, "Agente iso B")
	cc := mapaMCP(t, agA, "salvar_centro_custo", map[string]any{"nome": "Só da A"})
	sit := mapaMCP(t, agA, "salvar_situacao_compra", map[string]any{"nome": "Só da A", "cor": "roxo", "lancamento": "nao"})
	if listaTemID(itensDaLista(t, agB, "listar_centros_custo", map[string]any{}), cc["id"].(string)) ||
		listaTemID(itensDaLista(t, agB, "listar_situacoes_compra", map[string]any{}), sit["id"].(string)) {
		t.Fatal("B viu opção da A")
	}
	for ferr, id := range map[string]string{"excluir_centro_custo": cc["id"].(string), "excluir_situacao_compra": sit["id"].(string)} {
		if r := agB.chama(ferr, map[string]any{"id": id}); !r.IsError {
			t.Fatalf("%s: B não pode excluir a opção da A", ferr)
		}
	}
	if r := agB.chama("salvar_centro_custo", map[string]any{"id": cc["id"], "nome": "Roubado"}); !r.IsError {
		t.Fatal("B não pode editar o centro de custo da A")
	}
	if !listaTemID(itensDaLista(t, agA, "listar_centros_custo", map[string]any{}), cc["id"].(string)) {
		t.Fatal("o centro da A sumiu")
	}
}

package app_test

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/mail"
)

// MCP-57: as ferramentas novas de Vendas e orçamentos chamam o mesmo service das rotas HTTP. Leituras e as escritas pequenas (copiar, anotar, motivo de perda,
// restaurar revisão) seguem a classe (liberada); mandar mensagem ao cliente, excluir e agrupar documento, vale-compra, metas e desfazer o fechamento de comissões
// esperam uma pessoa aprovar (mesmo com a classe liberada) e nada muda até lá. O custo continua escondido de quem não vê custos.
func TestVendasMCPParidadePorOperacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Vendas MCP paridade")
	x := montarVendas(t, c)
	regrasMCP(t, c, true, map[string]string{"vendas_compras": "liberar", "cadastros": "liberar", "sistema": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente paridade vendas")

	novoOrc := func(item, qtd string) string {
		t.Helper()
		r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": item, "quantidade": qtd}}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	o1, o2 := novoOrc(x.arroz, "2"), novoOrc(x.coco, "1")

	// Leituras: o mesmo service da tela, pelo campo etapa; o custo fica escondido de quem não vê custos.
	for _, caso := range []struct {
		nome string
		args map[string]any
		quer string
	}{
		{"eventos_pedido", map[string]any{"etapa": "orcamento", "id": o1}, "itens"},
		{"listar_anotacoes_pedido", map[string]any{"etapa": "orcamento", "id": o1}, "itens"},
		{"listar_envios_pedido", map[string]any{"etapa": "orcamento", "id": o1}, "itens"},
		{"item_para_venda", map[string]any{"id": x.arroz}, "Arroz 5 kg"},
		{"listar_devolucoes", map[string]any{}, "items"},
		{"listar_vales_compra", map[string]any{}, "saldo_total"},
		{"listar_metas_venda", map[string]any{"mes": "2026-12"}, "itens"},
		{"listar_fechamentos_comissoes", map[string]any{}, "itens"},
	} {
		if res := ag.chama(caso.nome, caso.args); res.IsError || !strings.Contains(textoMCP(res), caso.quer) {
			t.Errorf("%s deve devolver %q: %s", caso.nome, caso.quer, textoMCP(res))
		}
	}
	if res := ag.chama("item_para_venda", map[string]any{"id": x.arroz}); strings.Contains(textoMCP(res), `"custo":"12`) {
		t.Errorf("item_para_venda não pode mostrar o custo à chave sem relatorios.custos.ver: %s", textoMCP(res))
	}
	if r := c.do("GET", "/v1/vendas/item/"+x.arroz, nil); r.M()["custo"] == "" {
		t.Fatalf("a pessoa que vê custos vê o custo na rota HTTP: %s", r.Body)
	}
	for _, ruim := range []struct {
		nome string
		args map[string]any
	}{
		{"eventos_pedido", map[string]any{"etapa": "compra", "id": o1}},
		{"eventos_pedido", map[string]any{"etapa": "orcamento", "id": "nao-e-uuid"}},
		{"listar_vales_compra", map[string]any{"situacao": "perdido"}},
		{"listar_fechamentos_comissoes", map[string]any{"situacao": "talvez"}},
		{"copiar_pedido", map[string]any{"etapa": "outra", "id": o1}},
	} {
		if res := ag.chama(ruim.nome, ruim.args); !res.IsError {
			t.Errorf("%s deve recusar a entrada malformada %v: %s", ruim.nome, ruim.args, textoMCP(res))
		}
	}

	// Anotar, copiar, motivo de perda e revisões: risco baixo ou médio, classe liberada, executam na hora.
	if res := ag.chama("anotar_pedido", map[string]any{"etapa": "orcamento", "id": o1, "texto": "Cliente pediu retorno na sexta"}); res.IsError {
		t.Fatalf("anotar_pedido: %s", textoMCP(res))
	}
	if res := ag.chama("listar_anotacoes_pedido", map[string]any{"etapa": "orcamento", "id": o1}); res.IsError || !strings.Contains(textoMCP(res), "retorno na sexta") {
		t.Fatalf("a anotação deve aparecer: %s", textoMCP(res))
	}
	res := ag.chama("copiar_pedido", map[string]any{"etapa": "orcamento", "id": o1})
	if res.IsError || res.StructuredContent.(map[string]any)["id"] == o1 {
		t.Fatalf("copiar_pedido deve gerar um documento novo: %s", textoMCP(res))
	}
	motivo := c.do("POST", "/v1/motivos-perda", map[string]any{"nome": "Preço alto"})
	expect(t, motivo, 201)
	if res := ag.chama("registrar_motivo_perda_orcamento", map[string]any{"id": o2, "motivo_id": motivo.M()["id"].(string)}); res.IsError || !strings.Contains(textoMCP(res), "Preço alto") {
		t.Fatalf("registrar_motivo_perda_orcamento: %s", textoMCP(res))
	}
	if res := ag.chama("criar_revisao_orcamento", map[string]any{"orcamento_id": o1, "motivo": "antes de mexer"}); res.IsError {
		t.Fatalf("criar_revisao_orcamento: %s", textoMCP(res))
	}
	if res := ag.chama("ver_revisao_orcamento", map[string]any{"orcamento_id": o1, "numero": 1}); res.IsError || !strings.Contains(textoMCP(res), "retrato") {
		t.Fatalf("ver_revisao_orcamento: %s", textoMCP(res))
	}
	if res := ag.chama("restaurar_revisao_orcamento", map[string]any{"orcamento_id": o1, "numero": 1}); res.IsError {
		t.Fatalf("restaurar_revisao_orcamento: %s", textoMCP(res))
	}
	rm := c.do("POST", "/v1/modelos-pedido", map[string]any{"etapa": "orcamento", "nome": "Kit MCP", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}})
	expect(t, rm, 201)
	if res := ag.chama("ver_modelo_pedido", map[string]any{"modelo_id": rm.M()["id"].(string)}); res.IsError || !strings.Contains(textoMCP(res), "Kit MCP") {
		t.Fatalf("ver_modelo_pedido: %s", textoMCP(res))
	}

	// Enviar ao cliente: sempre pendente (a mensagem só sai depois da aprovação); rejeitar não manda nada.
	antes := len(h.app.Mail.(*mail.Memoria).Todas())
	pedido := pendenteDe(t, ag.chama("enviar_pedidos", map[string]any{"etapa": "orcamento", "ids": []string{o1}}))
	if len(h.app.Mail.(*mail.Memoria).Todas()) != antes {
		t.Fatal("o e-mail não pode sair antes da aprovação")
	}
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/rejeitar", map[string]any{"motivo": "Teste sem enviar"}), 200)
	if len(h.app.Mail.(*mail.Memoria).Todas()) != antes {
		t.Fatal("o pedido rejeitado não pode mandar e-mail")
	}
	pedido = pendenteDe(t, ag.chama("enviar_pedidos", map[string]any{"etapa": "orcamento", "ids": []string{o1}, "canal": "whatsapp"}))
	aprovarPedidoMCP(t, c, pedido)
	if res := ag.chama("listar_envios_pedido", map[string]any{"etapa": "orcamento", "id": o1}); res.IsError || !strings.Contains(textoMCP(res), "whatsapp") {
		t.Fatalf("o envio aprovado deve entrar no histórico: %s", textoMCP(res))
	}
	if res := ag.chama("enviar_pedidos", map[string]any{"etapa": "orcamento", "ids": []string{o1}, "canal": "sms"}); !res.IsError {
		t.Fatalf("canal inválido deve ser recusado sem abrir pedido: %s", textoMCP(res))
	}

	// Agrupar (apaga os originais): pendente mesmo com a classe liberada; rejeitar mantém os dois.
	pedido = pendenteDe(t, ag.chama("agrupar_orcamentos", map[string]any{"ids": []string{o1, o2}}))
	expect(t, c.do("GET", "/v1/orcamentos/"+o1, nil), 200)
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/rejeitar", map[string]any{"motivo": "Teste sem agrupar"}), 200)
	expect(t, c.do("GET", "/v1/orcamentos/"+o2, nil), 200)
	// MCP-71: o agrupamento de vendas só confere vendas, e o motivo sai na hora (os ids eram de orçamentos e o pedido abria assim mesmo).
	if res := ag.chama("agrupar_vendas", map[string]any{"ids": []string{o1, o2}}); !res.IsError || !strings.Contains(textoMCP(res), "não é venda") {
		t.Fatalf("agrupar_vendas com orçamentos deve recusar na hora, dizendo o motivo: %s", textoMCP(res))
	}
	// só se agrupa venda em situação que permite edição («Concretizada», a padrão, trava)
	novaVenda := func(item string) string {
		t.Helper()
		r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": x.sitVen["Em aberto"],
			"itens":    []map[string]any{{"item_id": item, "quantidade": "1", "valor_unit": "10"}},
			"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "10", "forma_id": x.formaDinheiro}}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	v1, v2 := novaVenda(x.arroz), novaVenda(x.coco)
	pedido = pendenteDe(t, ag.chama("agrupar_vendas", map[string]any{"ids": []string{v1, v2}}))
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/rejeitar", map[string]any{"motivo": "Teste sem agrupar vendas"}), 200)
	expect(t, c.do("GET", "/v1/vendas/"+v2, nil), 200)

	// Excluir: pendente (classe liberada), o orçamento continua até a aprovação e some depois dela.
	pedido = pendenteDe(t, ag.chama("excluir_pedidos", map[string]any{"etapa": "orcamento", "ids": []string{o2}}))
	expect(t, c.do("GET", "/v1/orcamentos/"+o2, nil), 200)
	aprovarPedidoMCP(t, c, pedido)
	expect(t, c.do("GET", "/v1/orcamentos/"+o2, nil), 404)
	if res := ag.chama("excluir_pedidos", map[string]any{"etapa": "compra", "ids": []string{o1}}); !res.IsError {
		t.Fatalf("etapa inválida deve ser recusada sem abrir pedido: %s", textoMCP(res))
	}

	// Vale-compra: emitir e cancelar só pela aprovação.
	pedido = pendenteDe(t, ag.chama("criar_vale_compra", map[string]any{"cliente_id": x.cliente, "valor": "30,00", "observacao": "Cortesia MCP"}))
	if r := c.do("GET", "/v1/vales-compra", nil); strings.Contains(string(r.Body), "Cortesia MCP") {
		t.Fatal("o vale não pode nascer antes da aprovação")
	}
	aprovarPedidoMCP(t, c, pedido)
	res = ag.chama("listar_vales_compra", map[string]any{"busca": ""})
	if res.IsError || !strings.Contains(textoMCP(res), "Cortesia MCP") {
		t.Fatalf("o vale aprovado deve aparecer: %s", textoMCP(res))
	}
	var vale string
	var lv struct{ Items []map[string]any }
	c.do("GET", "/v1/vales-compra", nil).JSON(&lv)
	for _, v := range lv.Items {
		if v["observacao"] == "Cortesia MCP" {
			vale = v["id"].(string)
		}
	}
	if vale == "" {
		t.Fatalf("vale não achado: %v", lv.Items)
	}
	if res := ag.chama("ver_vale_compra", map[string]any{"id": vale}); res.IsError || !strings.Contains(textoMCP(res), "30.00") {
		t.Fatalf("ver_vale_compra: %s", textoMCP(res))
	}
	pedido = pendenteDe(t, ag.chama("cancelar_vale_compra", map[string]any{"id": vale}))
	aprovarPedidoMCP(t, c, pedido)
	if r := c.do("GET", "/v1/vales-compra/"+vale, nil); r.M()["situacao"] != "cancelado" {
		t.Fatalf("o vale cancelado não pode continuar ativo: %s", r.Body)
	}

	// Metas: criar, copiar e excluir só pela aprovação; listar traz o id para alterar.
	pedido = pendenteDe(t, ag.chama("criar_meta_venda", map[string]any{"mes": "2026-12", "loja_id": x.b.loja, "valor": "7000,00"}))
	if res := ag.chama("listar_metas_venda", map[string]any{"mes": "2026-12"}); strings.Contains(textoMCP(res), "7000") {
		t.Fatal("a meta não pode nascer antes da aprovação")
	}
	aprovarPedidoMCP(t, c, pedido)
	res = ag.chama("listar_metas_venda", map[string]any{"mes": "2026-12"})
	if res.IsError || !strings.Contains(textoMCP(res), "7000.00") {
		t.Fatalf("a meta aprovada deve aparecer: %s", textoMCP(res))
	}
	meta := res.StructuredContent.(map[string]any)["itens"].([]any)[0].(map[string]any)["id"].(string)
	aprovarPedidoMCP(t, c, pendenteDe(t, ag.chama("atualizar_meta_venda", map[string]any{"id": meta, "mes": "2026-12", "loja_id": x.b.loja, "valor": "8000,00"})))
	aprovarPedidoMCP(t, c, pendenteDe(t, ag.chama("copiar_metas_venda", map[string]any{"de": "2026-12", "para": "2027-01"})))
	if res := ag.chama("listar_metas_venda", map[string]any{"mes": "2027-01"}); res.IsError || !strings.Contains(textoMCP(res), "8000.00") {
		t.Fatalf("a meta copiada deve aparecer no mês de destino: %s", textoMCP(res))
	}
	aprovarPedidoMCP(t, c, pendenteDe(t, ag.chama("excluir_meta_venda", map[string]any{"id": meta})))
	if res := ag.chama("listar_metas_venda", map[string]any{"mes": "2026-12"}); strings.Contains(textoMCP(res), "8000") {
		t.Fatalf("a meta excluída não pode aparecer: %s", textoMCP(res))
	}

	// Desfazer o fechamento de comissões: só pela fila (aqui rejeitado: o id nem precisa existir para o pedido abrir).
	pedido = pendenteDe(t, ag.chama("desfazer_fechamento_comissoes", map[string]any{"id": "00000000-0000-7000-8000-000000000001"}))
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/rejeitar", map[string]any{"motivo": "Teste sem desfazer"}), 200)

	// Chave só de leitura: não abre pedido nenhum (a ferramenta recusa por falta de mcp:write).
	leitor, _ := novoAgente(t, h, c, "Leitor vendas", "mcp:read")
	for nome, args := range map[string]map[string]any{
		"excluir_pedidos":                {"etapa": "orcamento", "ids": []string{o1}},
		"enviar_pedidos":                 {"etapa": "orcamento", "ids": []string{o1}},
		"enviar_pedidos_para_assinatura": {"etapa": "orcamento", "ids": []string{o1}},
		"criar_vale_compra":              {"valor": "10,00"},
		"copiar_pedido":                  {"etapa": "orcamento", "id": o1},
		"criar_meta_venda":               {"mes": "2026-12", "loja_id": x.b.loja, "valor": "100,00"},
		"anotar_pedido":                  {"etapa": "orcamento", "id": o1, "texto": "x"},
		"cancelar_vale_compra":           {"id": vale},
	} {
		if res := leitor.chama(nome, args); !res.IsError || strings.Contains(textoMCP(res), "pedido_id") {
			t.Errorf("%s com a chave só de leitura deve recusar sem abrir pedido: %s", nome, textoMCP(res))
		}
	}
}

// Documento de outra empresa não aparece nem é afetado: as leituras dão 404 como as rotas, e o pedido de exclusão aprovado não apaga nada dela.
func TestVendasMCPOutraEmpresa(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Vendas MCP dona")
	outra, _ := h.empresa("Vendas MCP outra")
	xo := montarVendas(t, outra)
	r := outra.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": xo.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": xo.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	alheio := r.M()["id"].(string)
	regrasMCP(t, c, true, map[string]string{"vendas_compras": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente vendas tenant")

	for _, nome := range []string{"eventos_pedido", "listar_anotacoes_pedido", "listar_envios_pedido"} {
		if res := ag.chama(nome, map[string]any{"etapa": "orcamento", "id": alheio}); !res.IsError {
			t.Errorf("%s não pode ler o documento de outra empresa: %s", nome, textoMCP(res))
		}
	}
	if res := ag.chama("copiar_pedido", map[string]any{"etapa": "orcamento", "id": alheio}); !res.IsError {
		t.Errorf("copiar_pedido não pode copiar o documento de outra empresa: %s", textoMCP(res))
	}
	pedido := pendenteDe(t, ag.chama("excluir_pedidos", map[string]any{"etapa": "orcamento", "ids": []string{alheio}}))
	c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{}) // quem aprova executa na empresa dele: o documento alheio não existe lá, o pedido falha
	expect(t, outra.do("GET", "/v1/orcamentos/"+alheio, nil), 200)
}

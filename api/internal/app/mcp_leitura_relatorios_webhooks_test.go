package app_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/relatorios"
)

// MCP-37: as leituras novas de Webhooks e de Relatórios. Cada uma devolve o que o HTTP devolve (é o mesmo service), a chave sem a
// permissão é recusada e uma empresa não vê a outra. Usa os ajudantes de mcp_leitura_dominios_test.go (chamarMCP, jsonHTTP etc.).

func TestWebhookMCPLeitura(t *testing.T) {
	h := setup(t)
	x := novoCenarioWH(t, h, "Webhook MCP Leitura A", 3)
	rec := novoReceptor(t)
	// o caminho e a consulta do receptor levam um «token»: quem lê só com config.webhooks.ver (mcp:read) vê apenas o esquema e o servidor
	const rastro = "token-do-receptor-mcp-37"
	enderecoCheio := rec.URL + "/hook/" + rastro + "?k=" + rastro
	mascarado := rede.MascararURL(enderecoCheio)
	w := x.criar(t, enderecoCheio, "venda.*")
	expect(t, x.c.do("POST", "/v1/webhooks/"+w.ID+"/teste", nil), 200) // uma entrega no histórico
	entrega := x.entregas(t, w.ID, "")[0]["id"].(string)

	leitor := h.sessaoMCPNome(t, x.c, "Leitura webhooks", "mcp:read")

	obtido, err := chamarMCP(leitor, "obter_webhook", map[string]any{"webhook_id": w.ID})
	if err != nil {
		t.Fatal(err)
	}
	// quem tem config.webhooks (a administração, pelo HTTP) vê o endereço inteiro; o MCP é igual ao HTTP em tudo o mais
	want := jsonHTTP(t, x.c, "/v1/webhooks/"+w.ID).(map[string]any)
	if want["url"] != enderecoCheio {
		t.Fatalf("quem tem config.webhooks devia ver o endereço inteiro: %v", want["url"])
	}
	want["url"] = mascarado
	if !reflect.DeepEqual(normalizaJSON(obtido), normalizaJSON(want)) || obtido.(map[string]any)["url"] != mascarado {
		t.Fatalf("obter_webhook difere do HTTP (com o endereço mascarado):\nmcp:  %v\nhttp: %v", obtido, want)
	}
	if b, _ := json.Marshal(obtido); strings.Contains(string(b), rastro) {
		t.Fatalf("o endereço do receptor não pode voltar inteiro pelo MCP: %s", b)
	}
	lista, err := chamarMCP(leitor, "listar_webhooks", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(lista); strings.Contains(string(b), rastro) || !strings.Contains(string(b), mascarado) {
		t.Fatalf("listar_webhooks devia trazer só o esquema e o servidor: %s", b)
	}
	if b, _ := json.Marshal(obtido); strings.Contains(string(b), w.Segredo) || strings.Contains(string(b), "segredo_cifrado") {
		t.Fatalf("o segredo do webhook não pode voltar pelo MCP: %s", b)
	}
	if m := obtido.(map[string]any); m["segredo_dica"] != w.Segredo[len(w.Segredo)-4:] {
		t.Fatalf("só os 4 últimos caracteres do segredo podem sair: %v", m["segredo_dica"])
	}

	tipos, err := chamarMCP(leitor, "tipos_evento_webhook", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if want := jsonHTTP(t, x.c, "/v1/webhooks/eventos"); !reflect.DeepEqual(normalizaJSON(tipos.(map[string]any)["items"]), normalizaJSON(want)) || len(want.([]any)) == 0 {
		t.Fatalf("tipos_evento_webhook difere do HTTP:\nmcp:  %v\nhttp: %v", tipos, want)
	}

	det, err := chamarMCP(leitor, "obter_entrega_webhook", map[string]any{"webhook_id": w.ID, "entrega_id": entrega})
	if err != nil {
		t.Fatal(err)
	}
	wantEntrega := jsonHTTP(t, x.c, "/v1/webhooks/"+w.ID+"/entregas/"+entrega).(map[string]any)
	if wantEntrega["destino"] != enderecoCheio {
		t.Fatalf("quem tem config.webhooks devia ver o destino inteiro: %v", wantEntrega["destino"])
	}
	wantEntrega["destino"] = mascarado
	if !reflect.DeepEqual(normalizaJSON(det), normalizaJSON(wantEntrega)) {
		t.Fatalf("obter_entrega_webhook difere do HTTP (com o destino mascarado):\nmcp:  %v\nhttp: %v", det, wantEntrega)
	}
	if m := det.(map[string]any); m["corpo"] == "" || m["destino"] != mascarado {
		t.Fatalf("a entrega devia trazer o destino mascarado e o corpo enviado: %v", m)
	}
	if b, _ := json.Marshal(det); strings.Contains(string(b), w.Segredo) {
		t.Fatalf("o segredo não pode voltar na entrega: %s", b)
	}
	if _, err := chamarMCP(leitor, "obter_entrega_webhook", map[string]any{"webhook_id": w.ID, "entrega_id": "nao-e-uuid"}); err == nil {
		t.Fatal("entrega_id inválido devia ser recusado")
	}

	// só com config.webhooks.ver (no mcp:read); o escopo de escrita não a leva
	escritor := h.sessaoMCPNome(t, x.c, "Só escrita webhooks", "mcp:write")
	exigeErroDePermissao(t, escritor, "obter_webhook", map[string]any{"webhook_id": w.ID})
	exigeErroDePermissao(t, escritor, "tipos_evento_webhook", map[string]any{})
	exigeErroDePermissao(t, escritor, "obter_entrega_webhook", map[string]any{"webhook_id": w.ID, "entrega_id": entrega})

	// isolamento: a empresa B não enxerga o webhook nem a entrega da A
	y := novoCenarioWH(t, h, "Webhook MCP Leitura B", 3)
	outra := h.sessaoMCPNome(t, y.c, "Leitura webhooks B", "mcp:read")
	if r, err := chamarMCP(outra, "obter_webhook", map[string]any{"webhook_id": w.ID}); err == nil {
		t.Fatalf("a empresa B enxerga o webhook da A: %v", r)
	}
	if r, err := chamarMCP(outra, "obter_entrega_webhook", map[string]any{"webhook_id": w.ID, "entrega_id": entrega}); err == nil {
		t.Fatalf("a empresa B enxerga a entrega da A: %v", r)
	}
}

func TestRelatorioMCPLeitura(t *testing.T) {
	h := setup(t)
	novoAppResumo(t, h, nil) // liga os agendamentos de relatório no MCP
	c := montarPers(t, h, "Relatorio MCP Leitura A")
	admin := c.x.admin
	leitor := h.sessaoMCPNome(t, admin, "Leitura relatórios", "mcp:read")
	igual := func(ferramenta string, args map[string]any, want any, tira func(any) any) {
		t.Helper()
		got, err := chamarMCP(leitor, ferramenta, args)
		if err != nil {
			t.Fatalf("%s: %v", ferramenta, err)
		}
		if tira != nil {
			got = tira(got)
		}
		if !reflect.DeepEqual(normalizaJSON(got), normalizaJSON(want)) {
			t.Fatalf("%s difere do HTTP:\nmcp:  %v\nhttp: %v", ferramenta, got, want)
		}
	}

	// relatório personalizado: ver a receita, os grupos para compartilhar e a prévia de uma receita ainda não salva
	def := defVendas(map[string]any{"colunas": []string{"cliente", "data", "valor"}})
	r := admin.do("POST", "/v1/relatorios-personalizados", entradaPers("Vendas MCP", "eu", def))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	igual("obter_relatorio_personalizado", map[string]any{"id": id}, jsonHTTP(t, admin, "/v1/relatorios-personalizados/"+id), nil)
	igual("grupos_compartilhar_relatorio", map[string]any{}, jsonHTTP(t, admin, "/v1/relatorios-personalizados/grupos"), func(v any) any { return v.(map[string]any)["grupos"] })
	prev := admin.do("POST", "/v1/relatorios-personalizados/gerar?page=1&per_page=100", entradaPers("Prévia MCP", "eu", def))
	expect(t, prev, 200)
	var previa map[string]any
	prev.JSON(&previa)
	delete(previa, "$schema")
	igual("previa_relatorio_personalizado", map[string]any{"nome": "Prévia MCP", "definicao": def}, previa, nil)
	if _, err := chamarMCP(leitor, "obter_relatorio_personalizado", map[string]any{"id": "nao-e-uuid"}); err == nil {
		t.Fatal("id inválido devia ser recusado")
	}

	// carteira do cliente: a mesma conta do selo «em risco» da ficha. Um cliente novo com 4 compras (ciclo de 40 dias, a última há 80)
	// cai no nível «risco»; o MCP e o HTTP devem trazer o mesmo item, com dias, ciclo e valor em risco.
	rc := admin.do("POST", "/v1/clientes", map[string]any{"nome": "Cliente em risco MCP", "tipo_pessoa": "PF"})
	expect(t, rc, 201)
	emRisco := rc.M()["id"].(string)
	for i, dias := range []int{200, 160, 120, 80} {
		_, err := h.db.Sys.Exec(context.Background(), `
			INSERT INTO pedidos(id,tenant_id,loja_id,cliente_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,token)
			SELECT gen_random_uuid(),tenant_id,id,$2,'venda',$3,(SELECT situacao_venda_id FROM pedidos WHERE loja_id=$1 AND situacao_venda_id IS NOT NULL LIMIT 1),
			       $4::date-$5::int,100,100,gen_random_uuid()::text
			FROM lojas WHERE id=$1`, c.x.lojaA, emRisco, 900+i, br.Hoje(), dias)
		if err != nil {
			t.Fatal(err)
		}
	}
	pelaFicha := jsonHTTP(t, admin, "/v1/clientes/"+emRisco+"/carteira-risco")
	if m := pelaFicha.(map[string]any); m["nivel"] != relatorios.NivelRisco || m["dias"].(float64) != 80 || m["valor_em_risco"] == "" || m["valor_em_risco"] == "0.00" {
		t.Fatalf("o preparo devia deixar o cliente no nível risco, a 80 dias: %v", m)
	}
	igual("carteira_do_cliente", map[string]any{"cliente_id": emRisco}, pelaFicha, nil)
	igual("carteira_do_cliente", map[string]any{"cliente_id": c.cliA}, jsonHTTP(t, admin, "/v1/clientes/"+c.cliA+"/carteira-risco"), nil)

	// alíquotas da loja: exige config.lojas (escopo mcp:write) ou ver custos, então o mcp:read sozinho é recusado
	expect(t, admin.do("PUT", "/v1/lojas/"+c.x.lojaA+"/aliquotas", map[string]any{"itens": []map[string]any{{"nome": "ICMS", "percentual": "10"}}}), 200)
	exigeErroDePermissao(t, leitor, "aliquotas_loja", map[string]any{"loja_id": c.x.lojaA})
	completo := h.sessaoMCPNome(t, admin, "Leitura e escrita relatórios", "mcp:read", "mcp:write")
	aliq, err := chamarMCP(completo, "aliquotas_loja", map[string]any{"loja_id": c.x.lojaA})
	if err != nil {
		t.Fatal(err)
	}
	if want := jsonHTTP(t, admin, "/v1/lojas/"+c.x.lojaA+"/aliquotas"); !reflect.DeepEqual(normalizaJSON(aliq), normalizaJSON(want)) || aliq.(map[string]any)["total"] == "" {
		t.Fatalf("aliquotas_loja difere do HTTP:\nmcp:  %v\nhttp: %v", aliq, want)
	}

	// envios agendados: ver um, o histórico e as opções de destinatário
	destino := pessoaAgend(t, admin, emailDe(t, h, c.dono))
	ag := admin.do("POST", "/v1/relatorios-agendados", entradaAgend("Agendado MCP", map[string]any{"destinatarios": []string{destino}}))
	expect(t, ag, 201)
	agID := ag.M()["id"].(string)
	igual("obter_agendamento_relatorio", map[string]any{"id": agID}, jsonHTTP(t, admin, "/v1/relatorios-agendados/"+agID), nil)
	igual("historico_agendamento_relatorio", map[string]any{"id": agID}, jsonHTTP(t, admin, "/v1/relatorios-agendados/"+agID+"/execucoes"), nil)
	igual("opcoes_agendamento_relatorio", map[string]any{}, jsonHTTP(t, admin, "/v1/relatorios-agendados/opcoes"), nil)

	// isolamento: a empresa B não enxerga nada da A
	b, _ := h.empresa("Relatorio MCP Leitura B")
	outra := h.sessaoMCPNome(t, b, "Leitura relatórios B", "mcp:read", "mcp:write")
	for _, tc := range []struct {
		ferramenta string
		args       map[string]any
	}{
		{"obter_relatorio_personalizado", map[string]any{"id": id}},
		{"obter_agendamento_relatorio", map[string]any{"id": agID}},
		{"historico_agendamento_relatorio", map[string]any{"id": agID}},
		{"aliquotas_loja", map[string]any{"loja_id": c.x.lojaA}},
	} {
		if got, err := chamarMCP(outra, tc.ferramenta, tc.args); err == nil {
			t.Fatalf("%s: a empresa B enxerga dado da A: %v", tc.ferramenta, got)
		}
	}
	// o cliente em risco da A não aparece para a B: erro, ou um item zerado (sem nível, dias, ciclo nem valor)
	if got, err := chamarMCP(outra, "carteira_do_cliente", map[string]any{"cliente_id": emRisco}); err == nil {
		m := got.(map[string]any)
		if m["nivel"] != "" || m["dias"].(float64) != 0 || m["ciclo_dias"] != "" || (m["valor_em_risco"] != "" && m["valor_em_risco"] != "0.00") {
			t.Fatalf("carteira_do_cliente: a empresa B enxerga o cliente da A: %v", got)
		}
	}
}

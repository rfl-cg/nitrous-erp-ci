package app_test

import (
	"reflect"
	"strings"
	"testing"
)

// MCP-38: as ferramentas novas de Aprovações, Cobrança e Condições de pagamento. As leituras devolvem o que o HTTP devolve (é o
// mesmo service), as escritas passam pela fila de aprovação do MCP e cada empresa só vê as suas coisas. Usa os ajudantes de
// alcada_test.go, cobranca_test.go, condicoes_test.go e mcp_aux_financeiro_test.go.

func TestAprovacaoMCPLeitura(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Aprovacao MCP Leitura A")
	x := montarAlcada(t, c)
	definirAlcada(t, c, "compra", "100,00", true, nil)
	r := c.do("POST", "/v1/compras-produtos", x.compra(x.emAberto, "12"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	solicitar(t, c, "compra", id) // a situação traz a última aprovação pedida

	leitor := h.sessaoMCPNome(t, c, "Leitura alçada", "mcp:read")

	got, err := chamarMCP(leitor, "situacao_aprovacao", map[string]any{"tipo": "compra", "alvo_id": id})
	if err != nil {
		t.Fatal(err)
	}
	want := jsonHTTP(t, c, "/v1/aprovacoes/situacao?tipo=compra&alvo_id="+id)
	if !reflect.DeepEqual(normalizaJSON(got), normalizaJSON(want)) {
		t.Fatalf("situacao_aprovacao difere do HTTP:\nmcp:  %v\nhttp: %v", got, want)
	}
	if m := got.(map[string]any); m["exigida"] != true || m["limite"] != "100.00" || m["valor"] != "120.00" || m["aprovacao"] == nil {
		t.Fatalf("situação da compra acima da alçada: %v", m)
	}

	regras, err := chamarMCP(leitor, "obter_alcada", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	wantRegras := jsonHTTP(t, c, "/v1/config/alcada")
	if !reflect.DeepEqual(normalizaJSON(regras.(map[string]any)["regras"]), normalizaJSON(wantRegras)) || len(wantRegras.([]any)) != 1 {
		t.Fatalf("obter_alcada difere do HTTP:\nmcp:  %v\nhttp: %v", regras, wantRegras)
	}

	// id e tipo inválidos são recusados antes de chegar ao banco
	if _, err := chamarMCP(leitor, "situacao_aprovacao", map[string]any{"tipo": "compra", "alvo_id": "nao-e-uuid"}); err == nil {
		t.Fatal("alvo_id inválido devia ser recusado")
	}
	if _, err := chamarMCP(leitor, "situacao_aprovacao", map[string]any{"tipo": "outro", "alvo_id": id}); err == nil {
		t.Fatal("tipo inválido devia ser recusado")
	}

	// a chave só de escrita (alcada.solicitar) não lê a regra: obter_alcada pede config.alcada, alcada.aprovar ou alcada.ver
	escritor := h.sessaoMCPNome(t, c, "Só escrita alçada", "mcp:write")
	exigeErroDePermissao(t, escritor, "obter_alcada", map[string]any{})

	// o agente não decide nem muda a alçada: nenhuma dessas ferramentas existe
	for _, proibida := range []string{"aprovar_aprovacao", "rejeitar_aprovacao", "definir_alcada", "remover_alcada"} {
		if _, err := chamarMCP(leitor, proibida, map[string]any{}); err == nil {
			t.Fatalf("%s não pode existir no MCP (decisão humana, P-01b)", proibida)
		}
	}

	// isolamento: a empresa B não vê a regra nem o documento da A
	b, _ := h.empresa("Aprovacao MCP Leitura B")
	outra := h.sessaoMCPNome(t, b, "Leitura alçada B", "mcp:read")
	if r, err := chamarMCP(outra, "situacao_aprovacao", map[string]any{"tipo": "compra", "alvo_id": id}); err == nil {
		t.Fatalf("a empresa B enxerga a situação da compra da A: %v", r)
	}
	if r, err := chamarMCP(outra, "obter_alcada", map[string]any{}); err != nil || len(r.(map[string]any)["regras"].([]any)) != 0 {
		t.Fatalf("a empresa B viu a alçada da A: %v %v", r, err)
	}
}

func TestCobrancaMCPContato(t *testing.T) {
	h := setup(t)
	x := novaCobranca(t, h, "Cobranca MCP Contato A")
	x.politica(t, "2", "1", 0, true, false, "")
	id := x.receberVencida(t, h, x.cliente, "300,00", -3)
	regrasMCP(t, x.c, true, map[string]string{"financeiro": "pedir"})
	ag, _ := novoAgente(t, h, x.c, "Agente cobrança")

	// a escrita não grava antes de uma pessoa aprovar, e depois cria a linha do histórico como o HTTP cria
	args := map[string]any{"lancamento_id": id, "canal": "manual", "observacao": "Ligou e o cliente paga sexta"}
	pid := pendenteDe(t, ag.chama("registrar_contato_cobranca", args))
	if hi := historico(t, x, id); len(hi) != 0 {
		t.Fatalf("o contato não pode existir antes da aprovação: %v", hi)
	}
	expect(t, x.c.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}), 200)
	hi := historico(t, x, id)
	if len(hi) != 1 || hi[0]["canal"] != "manual" || hi[0]["motivo"] != "Ligou e o cliente paga sexta" || hi[0]["status"] != "enviado" {
		t.Fatalf("contato registrado pelo agente: %v", hi)
	}
	// só anota: nenhum e-mail de cobrança saiu
	if n := len(emailsDoCliente(h, x.email)); n != 0 {
		t.Fatalf("registrar_contato_cobranca não envia mensagem, mas saíram %d e-mail(s)", n)
	}
	// canal inválido é recusado (a mesma validação do HTTP), e id malformado também
	if m, e := aprovada(t, x.c, ag, "registrar_contato_cobranca", map[string]any{"lancamento_id": id, "canal": "telegrama"}); e == "" {
		t.Fatalf("canal desconhecido devia ser recusado: %v", m)
	}
	if r := ag.chama("registrar_contato_cobranca", map[string]any{"lancamento_id": "nao-e-uuid", "canal": "manual"}); !r.IsError {
		t.Fatal("lancamento_id inválido devia ser recusado")
	}

	// a chave só de leitura não grava
	leitor, _ := novoAgente(t, h, x.c, "Cobrança só leitura", "mcp:read")
	if r := leitor.chama("registrar_contato_cobranca", args); !r.IsError {
		t.Fatal("a chave mcp:read não pode registrar contato")
	}

	// isolamento: a empresa B não anota contato numa conta da A
	b := novaCobranca(t, h, "Cobranca MCP Contato B")
	regrasMCP(t, b.c, true, map[string]string{"financeiro": "liberar"})
	agB, _ := novoAgente(t, h, b.c, "Agente cobrança B")
	if r := agB.chama("registrar_contato_cobranca", args); !r.IsError {
		t.Fatalf("a empresa B registrou contato numa conta da A: %s", textoMCP(r))
	}
	if hi := historico(t, x, id); len(hi) != 1 {
		t.Fatalf("o histórico da A mudou: %v", hi)
	}
}

func TestCondicaoMCPLeituraEEscrita(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Condicao MCP A")
	cond := criarCond(t, c, cond30_60_90("30/60/90 MCP", map[string]any{"desconto_pct": "5"}))
	regrasMCP(t, c, true, map[string]string{"financeiro": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente condições")

	// ver_condicao_pagamento = GET /financeiro/condicoes-pagamento/{id}
	got := mapaMCP(t, ag, "ver_condicao_pagamento", map[string]any{"condicao_id": cond})
	want := jsonHTTP(t, c, "/v1/financeiro/condicoes-pagamento/"+cond)
	if !reflect.DeepEqual(normalizaJSON(got), normalizaJSON(want)) || len(got["parcelas"].([]any)) != 3 {
		t.Fatalf("ver_condicao_pagamento difere do HTTP:\nmcp:  %v\nhttp: %v", got, want)
	}
	if r := ag.chama("ver_condicao_pagamento", map[string]any{"condicao_id": "nao-e-uuid"}); !r.IsError {
		t.Fatal("condicao_id inválido devia ser recusado")
	}

	// criar: passa pela fila e só depois aparece na lista do HTTP
	nova := map[string]any{"nome": "Entrada + 2x MCP", "parcelas": []map[string]any{pcEmissao(0, "40"), pcEmissao(30, "30"), pcEmissao(60, "30")}}
	pid := pendenteDe(t, ag.chama("salvar_condicao_pagamento", map[string]any{"condicao": nova}))
	if n := len(lista(t, c, "/v1/financeiro/condicoes-pagamento")); n != 1 {
		t.Fatalf("a condição não pode existir antes da aprovação: %d", n)
	}
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}), 200)
	var criada map[string]any
	for _, x := range lista(t, c, "/v1/financeiro/condicoes-pagamento") {
		if x["nome"] == "Entrada + 2x MCP" {
			criada = x
		}
	}
	if criada == nil {
		t.Fatal("a condição aprovada devia existir")
	}
	id := criada["id"].(string)

	// editar com a versão lida: grava; com a versão velha: recusa (a mesma conferência do HTTP)
	velha := criada["atualizado_em"]
	edit := map[string]any{"nome": "Entrada + 2x MCP editada", "versao": velha, "parcelas": []map[string]any{pcEmissao(0, "50"), pcEmissao(30, "50")}}
	m := aprovadaOK(t, c, ag, "salvar_condicao_pagamento", map[string]any{"id": id, "condicao": edit})
	if m["nome"] != "Entrada + 2x MCP editada" || len(m["parcelas"].([]any)) != 2 {
		t.Fatalf("edição pelo MCP: %v", m)
	}
	if _, e := aprovada(t, c, ag, "salvar_condicao_pagamento", map[string]any{"id": id, "condicao": edit}); e == "" {
		t.Fatal("a versão velha devia ser recusada")
	}
	// percentuais que não fecham 100 e nome repetido têm a mesma validação do HTTP
	if _, e := aprovada(t, c, ag, "salvar_condicao_pagamento", map[string]any{"condicao": map[string]any{"nome": "Soma errada", "parcelas": []map[string]any{pcEmissao(30, "40")}}}); e == "" {
		t.Fatal("percentuais que não somam 100 deviam ser recusados")
	}
	if _, e := aprovada(t, c, ag, "salvar_condicao_pagamento", map[string]any{"condicao": cond30_60_90("30/60/90 MCP", nil)}); e == "" || !strings.Contains(strings.ToLower(e), "nome") {
		t.Fatalf("nome repetido devia ser recusado: %q", e)
	}

	// a chave só de leitura lê, mas não grava
	leitor, _ := novoAgente(t, h, c, "Condições só leitura", "mcp:read")
	mapaMCP(t, leitor, "ver_condicao_pagamento", map[string]any{"condicao_id": cond})
	if r := leitor.chama("salvar_condicao_pagamento", map[string]any{"condicao": nova}); !r.IsError {
		t.Fatal("a chave mcp:read não pode salvar condição")
	}

	// isolamento: B não lê nem edita a condição da A
	b, _ := h.empresa("Condicao MCP B")
	regrasMCP(t, b, true, map[string]string{"financeiro": "pedir"})
	agB, _ := novoAgente(t, h, b, "Agente condições B")
	if r := agB.chama("ver_condicao_pagamento", map[string]any{"condicao_id": cond}); !r.IsError {
		t.Fatalf("a empresa B enxerga a condição da A: %s", textoMCP(r))
	}
	if _, e := aprovada(t, b, agB, "salvar_condicao_pagamento", map[string]any{"id": id, "condicao": edit}); e == "" {
		t.Fatal("a empresa B editou a condição da A")
	}
}

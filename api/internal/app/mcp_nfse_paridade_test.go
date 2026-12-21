package app_test

import (
	"strings"
	"testing"
)

// MCP-62: as ferramentas novas de NFS-e e atividades de serviço chamam o mesmo service das rotas HTTP. Leituras saem na hora; criar uma atividade, gerar o rascunho de uma venda e
// alterar um rascunho entram na fila de aprovação (classe fiscal em «pedir») e nada muda antes; a chave só de leitura lê, mas não grava nem abre pedido.
func TestNFSeMCPParidadePorOperacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("NFSe MCP paridade")
	x := montarVendas(t, c)
	fb := montarFin(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(nil)), 200)
	regrasMCP(t, c, true, map[string]string{"fiscal": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente NFS-e")
	leitor, _ := novoAgente(t, h, c, "Leitor NFS-e", "mcp:read")

	r := c.do("POST", "/v1/fiscal/nfse/atividades", map[string]any{"nome": "Instalação de redes", "codigo_tributacao": "010101", "aliquota_iss": "3.50"})
	expect(t, r, 201)
	ativ := r.M()["id"].(string)

	r = c.do("POST", "/v1/servicos", map[string]any{"nome": "Manutenção mensal", "custo": "50", "valor_venda": "300,00", "lojas": []map[string]any{{"loja_id": x.b.loja}},
		"fiscal_servico": map[string]any{"codigo_tributacao": "010101", "iss": "5", "cnae": "6209100"}})
	expect(t, r, 201)
	servico := r.M()["id"].(string)
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": servico, "quantidade": "2"}}})
	expect(t, r, 201)
	venda := r.M()["id"].(string)

	r = c.do("POST", "/v1/fiscal/nfse", map[string]any{"descricao": "Instalação", "codigo_tributacao": "010101", "valor_servicos": "1000.00", "aliquota_iss": "5.00",
		"tomador": map[string]any{"pessoa_id": x.cliente}})
	expect(t, r, 201)
	emitida := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+emitida+"/emitir", nil), 200)

	r = c.do("POST", "/v1/financeiro/contas-a-receber", fb.receber(map[string]any{"descricao": "Serviço avulso", "pessoa_id": x.cliente}))
	expect(t, r, 201)
	conta := r.M()["id"].(string)

	// Leituras: a chave só de leitura também as usa, e calcular não grava.
	for _, caso := range []struct {
		nome string
		args map[string]any
		quer string
	}{
		{"calcular_nota_servico", map[string]any{"descricao": "Só conta", "codigo_tributacao": "010101", "valor_servicos": "200.00", "aliquota_iss": "5.00"}, `"iss":"10.00"`},
		{"ver_nfse_do_recebimento", map[string]any{"id": conta}, "avulso"},
		{"listar_envios_nota_servico", map[string]any{"id": emitida}, "itens"},
		{"listar_eventos_nota_servico", map[string]any{"id": emitida}, "criada"},
		{"baixar_danfse_pdf", map[string]any{"id": emitida}, "pdf_base64"},
		{"listar_atividades_servico", map[string]any{"busca": "redes"}, "Instalação de redes"},
		{"ver_atividade_servico", map[string]any{"id": ativ}, "010101"},
	} {
		for quem, a := range map[string]*agenteMCP{"leitura e escrita": ag, "só leitura": leitor} {
			if res := a.chama(caso.nome, caso.args); res.IsError || !strings.Contains(textoMCP(res), caso.quer) {
				t.Errorf("%s (%s) deve devolver %q: %.400s", caso.nome, quem, caso.quer, textoMCP(res))
			}
		}
	}

	rascunhos := func() int {
		var l struct{ Total int }
		c.do("GET", "/v1/fiscal/nfse?situacao=aberta", nil).JSON(&l)
		return l.Total
	}
	if n := rascunhos(); n != 0 {
		t.Fatalf("calcular não pode gravar: %d rascunhos", n)
	}

	// Chave só de leitura: não grava nem abre pedido.
	novaAtividade := map[string]any{"nome": "Suporte remoto", "codigo_tributacao": "010101", "aliquota_iss": "2.00"}
	edicao := map[string]any{"descricao": "Alterada pelo agente", "codigo_tributacao": "010101", "valor_servicos": "150.00", "aliquota_iss": "5.00", "tomador": map[string]any{"pessoa_id": x.cliente}}
	r = c.do("POST", "/v1/fiscal/nfse", map[string]any{"descricao": "Original", "codigo_tributacao": "010101", "valor_servicos": "100.00", "aliquota_iss": "5.00",
		"tomador": map[string]any{"pessoa_id": x.cliente}})
	expect(t, r, 201)
	rascunho := r.M()["id"].(string)
	for nome, args := range map[string]map[string]any{
		"criar_atividade_servico": novaAtividade,
		"gerar_nfse_de_venda":     {"pedido_id": venda},
		"atualizar_nota_servico":  {"id": rascunho, "nota": edicao},
	} {
		if res := leitor.chama(nome, args); !res.IsError || !strings.Contains(textoMCP(res), "mcp:write") {
			t.Errorf("%s com chave só de leitura deve ser recusada: %s", nome, textoMCP(res))
		}
	}

	// Escritas: entram na fila e só valem depois de aprovadas.
	pedido := pendenteDe(t, ag.chama("atualizar_nota_servico", map[string]any{"id": rascunho, "nota": edicao}))
	if r := c.do("GET", "/v1/fiscal/nfse/"+rascunho, nil); r.M()["descricao"] != "Original" {
		t.Fatalf("a nota não pode mudar antes da aprovação: %s", r.Body)
	}
	aprovarPedidoMCP(t, c, pedido)
	if r := c.do("GET", "/v1/fiscal/nfse/"+rascunho, nil); r.M()["descricao"] != "Alterada pelo agente" {
		t.Fatalf("a alteração aprovada deve valer: %s", r.Body)
	}

	atividades := func() int {
		var l struct{ Total int }
		c.do("GET", "/v1/fiscal/nfse/atividades", nil).JSON(&l)
		return l.Total
	}
	antes := atividades()
	pedido = pendenteDe(t, ag.chama("criar_atividade_servico", novaAtividade))
	if n := atividades(); n != antes {
		t.Fatalf("a atividade não pode nascer antes da aprovação: %d", n)
	}
	aprovarPedidoMCP(t, c, pedido)
	if n := atividades(); n != antes+1 {
		t.Fatalf("o pedido aprovado deve criar a atividade: %d", n)
	}

	pedido = pendenteDe(t, ag.chama("gerar_nfse_de_venda", map[string]any{"pedido_id": venda}))
	if n := rascunhos(); n != 1 {
		t.Fatalf("a venda não pode gerar rascunho antes da aprovação: %d rascunhos", n)
	}
	aprovarPedidoMCP(t, c, pedido)
	if n := rascunhos(); n != 2 {
		t.Fatalf("o pedido aprovado deve criar o rascunho da venda: %d rascunhos", n)
	}
}

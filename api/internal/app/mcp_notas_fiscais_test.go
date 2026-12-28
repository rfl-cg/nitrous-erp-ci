package app_test

import (
	"strings"
	"testing"
)

// MCP-64: as ferramentas novas de NF-e e NFC-e chamam o mesmo service das rotas HTTP. Leituras saem na hora; rascunho e as
// mudanças em intermediador e transação entram na fila de aprovação e nada muda antes; a chave só de leitura lê, mas não grava nem abre pedido.
func TestNotasFiscaisMCPParidadePorOperacao(t *testing.T) {
	s := novoCenarioLote(t, "Notas MCP paridade")
	h, c, x := s.h, s.c, s.x
	outra, _ := h.empresa("Notas MCP paridade B")
	venda := s.venda(t, nil)
	nova := notaBody(x, "Venda de mercadoria", map[string]any{"pessoa_id": x.cliente}, "1", "20")
	r := c.do("POST", "/v1/fiscal/nfe", nova)
	expect(t, r, 201)
	nota := r.M()["id"].(string)
	inter := novoIntermediador(t, c, "Mercado Livre", cnpjIntermediador, "VEND-64")["id"].(string)
	transacao := novaTransacaoPagamento(t, c, nil)["id"].(string)

	regrasMCP(t, c, true, map[string]string{"fiscal": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente notas")
	leitor, _ := novoAgente(t, h, c, "Leitor notas", "mcp:read")

	// Leituras: saem na hora, inclusive para a chave só de leitura.
	for _, caso := range []struct {
		nome string
		args map[string]any
		quer string
	}{
		{"listar_cartas_correcao_nfe", map[string]any{}, "itens"},
		{"listar_cartas_correcao_nfe", map[string]any{"id": nota}, "itens"},
		{"listar_inutilizacoes_nota_fiscal", map[string]any{"modelo": 65}, "itens"},
		{"listar_numeros_pulados_nota_fiscal", map[string]any{}, "{"},
		{"listar_envios_nota_fiscal", map[string]any{"id": nota}, "itens"},
		{"listar_eventos_nota_fiscal", map[string]any{"id": nota}, "criada"},
	} {
		for quem, a := range map[string]*agenteMCP{"leitura e escrita": ag, "só leitura": leitor} {
			if res := a.chama(caso.nome, caso.args); res.IsError || !strings.Contains(textoMCP(res), caso.quer) {
				t.Errorf("%s (%s) deve devolver %q: %.400s", caso.nome, quem, caso.quer, textoMCP(res))
			}
		}
	}

	// Chave só de leitura: não grava nem abre pedido.
	alterado := map[string]any{"id": inter, "nome": "Mercado Livre novo", "cnpj": cnpjIntermediador, "id_cad_int_tran": "VEND-64"}
	for nome, args := range map[string]map[string]any{
		"criar_nota_fiscal":           {"nota": nova},
		"gerar_nota_fiscal_de_venda":  {"pedido_id": venda, "modelo": 65},
		"gerar_nfe_de_transferencia":  {"transferencia_id": nota},
		"enviar_nota_fiscal_email":    {"id": nota, "para": "cliente@nitrous.test"},
		"atualizar_intermediador":     alterado,
		"excluir_intermediador":       {"id": inter},
		"excluir_transacao_pagamento": {"id": transacao},
	} {
		if res := leitor.chama(nome, args); !res.IsError || !strings.Contains(textoMCP(res), "mcp:write") {
			t.Errorf("%s com chave só de leitura deve ser recusada: %s", nome, textoMCP(res))
		}
	}

	total := func(caminho string) int {
		t.Helper()
		var l struct{ Total int }
		r := c.do("GET", caminho, nil)
		expect(t, r, 200)
		r.JSON(&l)
		return l.Total
	}
	aprovarDepois := func(nome string, args map[string]any, conta func() int, antes, depois int) {
		t.Helper()
		pedido := pendenteDe(t, ag.chama(nome, args))
		if n := conta(); n != antes {
			t.Fatalf("%s não pode gravar antes da aprovação: %d, esperava %d", nome, n, antes)
		}
		aprovarPedidoMCP(t, c, pedido)
		if n := conta(); n != depois {
			t.Fatalf("%s aprovada: %d, esperava %d", nome, n, depois)
		}
	}
	notasNFe := func() int { return total("/v1/fiscal/nfe") }
	notasNFCe := func() int { return total("/v1/fiscal/nfce") }
	aprovarDepois("criar_nota_fiscal", map[string]any{"nota": nova}, notasNFe, 1, 2)
	aprovarDepois("gerar_nota_fiscal_de_venda", map[string]any{"pedido_id": venda, "modelo": 65}, notasNFCe, 0, 1)

	nomeInter := func() string {
		r := c.do("GET", "/v1/fiscal/intermediadores/"+inter, nil)
		expect(t, r, 200)
		return r.M()["nome"].(string)
	}
	pedido := pendenteDe(t, ag.chama("atualizar_intermediador", alterado))
	if nomeInter() != "Mercado Livre" {
		t.Fatal("o intermediador não pode mudar antes da aprovação")
	}
	aprovarPedidoMCP(t, c, pedido)
	if nomeInter() != "Mercado Livre novo" {
		t.Fatalf("a alteração aprovada deve valer: %s", nomeInter())
	}
	aprovarDepois("excluir_intermediador", map[string]any{"id": inter}, func() int { return total("/v1/fiscal/intermediadores") }, 1, 0)
	aprovarDepois("excluir_transacao_pagamento", map[string]any{"id": transacao}, func() int { return total("/v1/fiscal/transacoes-pagamento") }, 1, 0)

	// E-mail e transferência: o pedido nasce pendente e nada sai nem é gravado sem uma pessoa.
	pendenteDe(t, ag.chama("enviar_nota_fiscal_email", map[string]any{"id": nota, "para": "cliente@nitrous.test"}))
	pendenteDe(t, ag.chama("gerar_nfe_de_transferencia", map[string]any{"transferencia_id": nota}))
	if n := notasNFe(); n != 2 {
		t.Fatalf("o pedido da transferência não pode criar nota: %d", n)
	}
	if r := c.do("GET", "/v1/fiscal/nfe/"+nota+"/envios", nil); strings.Contains(string(r.Body), "cliente@nitrous.test") {
		t.Fatalf("nada pode ser enviado antes da aprovação: %s", r.Body)
	}

	// Outra empresa não lê os documentos da primeira.
	deB := h.sessaoMCPNome(t, outra, "Leitura B", "mcp:read")
	for _, ferramenta := range []string{"listar_envios_nota_fiscal", "listar_eventos_nota_fiscal", "listar_cartas_correcao_nfe"} {
		if got, err := chamarMCP(deB, ferramenta, map[string]any{"id": nota}); err == nil {
			t.Errorf("%s de outra empresa devia falhar, veio %v", ferramenta, got)
		}
	}
}

package app_test

import (
	"strings"
	"testing"
)

// MCP-66: alterar e excluir atividade de serviço chamam o mesmo service das rotas HTTP, só pela fila de aprovação (mesmo com a classe
// fiscal em «liberar»). Nada muda antes; a chave sem fiscal.auxiliares.editar não abre pedido; outra empresa não alcança o registro.
func TestMCPAtividadeServicoAlterarEExcluir(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Atividade MCP")
	outra, _ := h.empresa("Atividade MCP B")
	x := montarVendas(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(nil)), 200)

	criar := func(nome string) string {
		t.Helper()
		r := c.do("POST", "/v1/fiscal/nfse/atividades", map[string]any{"nome": nome, "codigo_tributacao": "010101", "aliquota_iss": "3.50"})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	livre, emUso := criar("Instalação de redes"), criar("Suporte em nota")
	expect(t, c.do("POST", "/v1/fiscal/nfse", map[string]any{"descricao": "Suporte", "atividade_id": emUso, "valor_servicos": "100.00",
		"tomador": map[string]any{"pessoa_id": x.cliente}}), 201)

	ver := func(id string) map[string]any {
		t.Helper()
		r := c.do("GET", "/v1/fiscal/nfse/atividades/"+id, nil)
		expect(t, r, 200)
		return r.M()
	}
	total := func() int {
		t.Helper()
		var l struct{ Total int }
		c.do("GET", "/v1/fiscal/nfse/atividades", nil).JSON(&l)
		return l.Total
	}
	antes := total()
	versao := ver(livre)["atualizado_em"]
	alterada := map[string]any{"id": livre, "nome": "Instalação alterada", "codigo_tributacao": "010101", "aliquota_iss": "2.00", "versao": versao}

	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente atividades")

	// Chave só de leitura e chave sem a permissão de editar: recusadas, sem pedido.
	leitor, _ := novoAgente(t, h, c, "Leitor atividades", "mcp:read")
	restrito, _ := usuarioNoGrupo(t, h, c, "Sem editar atividade", []string{"config.chaves_api", "fiscal.auxiliares.ver", "cadastros.clientes.criar"})
	semPerm, _ := novoAgente(t, h, restrito, "Agente sem editar")
	for quem, a := range map[string]*agenteMCP{"só leitura": leitor, "sem fiscal.auxiliares.editar": semPerm} {
		for nome, args := range map[string]map[string]any{"atualizar_atividade_servico": alterada, "excluir_atividade_servico": {"id": livre}} {
			if res := a.chama(nome, args); !res.IsError {
				t.Errorf("%s (%s) deve ser recusada: %s", nome, quem, textoMCP(res))
			}
		}
	}
	if ver(livre)["nome"] != "Instalação de redes" || total() != antes {
		t.Fatal("chave recusada não pode mudar nada")
	}

	// Alterar: fica pendente mesmo em «liberar» e só vale depois de aprovada.
	pedido := pendenteDe(t, ag.chama("atualizar_atividade_servico", alterada))
	if ver(livre)["nome"] != "Instalação de redes" {
		t.Fatal("a atividade não pode mudar antes da aprovação")
	}
	aprovarPedidoMCP(t, c, pedido)
	if a := ver(livre); a["nome"] != "Instalação alterada" || a["aliquota_iss"] != "2.00" {
		t.Fatalf("a alteração aprovada deve valer: %v", a)
	}
	velha := situacaoAprovada(t, c, ag, "atualizar_atividade_servico", map[string]any{"id": livre, "nome": "Versão velha", "codigo_tributacao": "010101", "versao": versao})
	if velha["estado"] != "falhou" || !strings.Contains(velha["erro_execucao"].(string), "mudou") {
		t.Fatalf("a versão velha deveria ser recusada: %v", velha)
	}
	// O id zerado não vira cadastro novo: é recusado na hora, sem nascer pedido de aprovação (ROB-144).
	zerado := ag.chama("atualizar_atividade_servico", map[string]any{"id": "00000000-0000-0000-0000-000000000000", "nome": "Fantasma", "codigo_tributacao": "010101"})
	if !zerado.IsError || !strings.Contains(textoMCP(zerado), "id inválido") || total() != antes {
		t.Fatalf("id zerado não pode cadastrar nem virar pedido: %s", textoMCP(zerado))
	}

	// Excluir: a usada em nota é recusada; a livre some só depois de aprovada.
	usada := situacaoAprovada(t, c, ag, "excluir_atividade_servico", map[string]any{"id": emUso})
	if usada["estado"] != "falhou" || !strings.Contains(usada["erro_execucao"].(string), "está em notas de serviço") || total() != antes {
		t.Fatalf("atividade em nota não pode ser excluída: %v", usada)
	}

	// Outra empresa: o pedido dela falha e o registro da primeira fica intacto.
	regrasMCP(t, outra, true, map[string]string{"fiscal": "liberar"})
	agB, _ := novoAgente(t, h, outra, "Agente B")
	for nome, args := range map[string]map[string]any{
		"atualizar_atividade_servico": {"id": livre, "nome": "Roubada", "codigo_tributacao": "010101"},
		"excluir_atividade_servico":   {"id": livre},
	} {
		if p := situacaoAprovada(t, outra, agB, nome, args); p["estado"] != "falhou" {
			t.Errorf("%s de outra empresa devia falhar: %v", nome, p)
		}
	}
	if ver(livre)["nome"] != "Instalação alterada" || total() != antes {
		t.Fatal("outra empresa não pode mudar a atividade")
	}

	pedido = pendenteDe(t, ag.chama("excluir_atividade_servico", map[string]any{"id": livre}))
	if total() != antes {
		t.Fatal("a atividade não pode sumir antes da aprovação")
	}
	aprovarPedidoMCP(t, c, pedido)
	if total() != antes-1 {
		t.Fatalf("o pedido aprovado deve excluir: %d", total())
	}
}

// MCP-65: criar atividade de serviço aceita «criar» ou «editar» dos auxiliares fiscais; alterar e excluir, só «editar»; sem nenhuma das duas, 403.
func TestAtividadeServicoCriarAceitaCriarOuEditar(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Atividade Criar")
	body := func(nome string) map[string]any {
		return map[string]any{"nome": nome, "codigo_tributacao": "010101", "aliquota_iss": "3.50"}
	}
	somenteCriar, _ := usuarioNoGrupo(t, h, c, "So criar atividade", []string{"fiscal.auxiliares.ver", "fiscal.auxiliares.criar"})
	somenteEditar, _ := usuarioNoGrupo(t, h, c, "So editar atividade", []string{"fiscal.auxiliares.ver", "fiscal.auxiliares.editar"})
	somenteVer, _ := usuarioNoGrupo(t, h, c, "So ver atividade", []string{"fiscal.auxiliares.ver"})

	expect(t, somenteVer.do("POST", "/v1/fiscal/nfse/atividades", body("Sem permissão")), 403)
	r := somenteCriar.do("POST", "/v1/fiscal/nfse/atividades", body("Criada por quem só cria"))
	expect(t, r, 201)
	expect(t, somenteEditar.do("POST", "/v1/fiscal/nfse/atividades", body("Criada por quem só edita")), 201)

	// quem só cria não altera nem exclui
	id := r.M()["id"].(string)
	alterar := body("Alterada")
	alterar["versao"] = r.M()["atualizado_em"]
	expect(t, somenteCriar.do("PUT", "/v1/fiscal/nfse/atividades/"+id, alterar), 403)
	expect(t, somenteCriar.do("DELETE", "/v1/fiscal/nfse/atividades/"+id, nil), 403)
	expect(t, somenteEditar.do("PUT", "/v1/fiscal/nfse/atividades/"+id, alterar), 200)
}

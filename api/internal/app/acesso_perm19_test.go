package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
)

// PERM-19 (docs/modulos/permissoes-v2.md §14): ações perigosas e confirmação reforçada. A empresa liga a confirmação de uma ação (senha,
// código, aplicativo ou segunda pessoa); ela só vale com o módulo em «ativo». Em compat (todas as empresas hoje) e em sombra nada muda para
// ninguém, nas duas portas (HTTP e MCP). Ativa, a ação pede um desafio, a prova vale uma vez, para aquela pessoa, sessão, ação, alvo e argumentos;
// o agente (chave de API, OAuth) não confirma: no MCP a chamada vira pedido de aprovação humana e no HTTP é recusada.

const senhaAdminPERM19 = "senha-forte-123"

// pedidoComProva faz a requisição com o cabeçalho X-Prova-Acesso (os mesmos bytes de corpo a cada chamada: o hash dos argumentos depende deles).
func pedidoComProva(c *client, metodo, caminho string, corpo any, prova string) resp {
	c.h.t.Helper()
	var rd io.Reader
	if corpo != nil {
		b, _ := json.Marshal(corpo)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(metodo, c.h.srv.URL+caminho, rd)
	if corpo != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if prova != "" {
		req.Header.Set("X-Prova-Acesso", prova)
	}
	return c.send(req)
}

func modosPERM19(t *testing.T, h *harness, tenant uuid.UUID, modos string) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE acesso_config SET modo = $2::jsonb WHERE tenant_id = $1`, tenant, modos); err != nil {
		t.Fatal(err)
	}
}

// ligarAcaoPERM19 configura a confirmação de uma ação pela API (a mesma da tela da empresa).
func ligarAcaoPERM19(t *testing.T, adm *client, acao, metodo string, janela int) {
	t.Helper()
	expect(t, adm.do("PUT", "/v1/configuracoes/acoes-perigosas", map[string]any{"acoes": []map[string]any{{"acao": acao, "ligada": true, "metodo": metodo, "janela_min": janela}}}), 200)
}

func desligarAcaoPERM19(t *testing.T, adm *client, acao string) {
	t.Helper()
	expect(t, adm.do("PUT", "/v1/configuracoes/acoes-perigosas", map[string]any{"acoes": []map[string]any{{"acao": acao, "ligada": false}}}), 200)
}

// exigeConfirmacao confere o 403 «confirmacao-necessaria» do §14.2 e devolve o id do desafio e os métodos.
func exigeConfirmacao(t *testing.T, r resp) (desafio string, metodos []string) {
	t.Helper()
	expect(t, r, 403)
	m := r.M()
	if m["type"] != "/problemas/confirmacao-necessaria" {
		t.Fatalf("esperava confirmacao-necessaria: %s", r.Body)
	}
	if v, _ := m["validade_s"].(float64); v != 300 {
		t.Fatalf("validade_s: %v", m["validade_s"])
	}
	for _, x := range m["metodos"].([]any) {
		metodos = append(metodos, x.(string))
	}
	return m["desafio_id"].(string), metodos
}

// provar resolve o desafio com a senha e devolve a prova.
func provarComSenha(t *testing.T, c *client, desafio, senha string) string {
	t.Helper()
	r := c.do("POST", "/v1/auth/confirmar", map[string]any{"desafio_id": desafio, "metodo": "senha", "senha": senha})
	expect(t, r, 200)
	p, _ := r.M()["prova"].(string)
	if !strings.HasPrefix(p, "nsp_") {
		t.Fatalf("prova: %s", r.Body)
	}
	return p
}

// semConfirmacao confere que a requisição chegou ao service (a nota não existe, então a resposta é a de sempre) sem pedir prova nem recusar o agente.
func semConfirmacao(t *testing.T, r resp) {
	t.Helper()
	tipo, _ := r.M()["type"].(string)
	if strings.Contains(tipo, "confirmacao") {
		t.Fatalf("a ação não deveria pedir confirmação nem recusar: %d %s", r.Status, r.Body)
	}
	if r.Status >= 500 {
		t.Fatalf("erro do servidor: %d %s", r.Status, r.Body)
	}
}

func ehPendentePERM19(res *mcp.CallToolResult) bool {
	m, ok := res.StructuredContent.(map[string]any)
	return ok && m["aguardando_aprovacao"] == true
}

func TestAcessoPERM19(t *testing.T) {
	h := setup(t)
	adm, email := h.empresa("PERM19 Acesso")
	tenant := tenantDe(t, h, email)
	outro, _ := usuarioNoGrupo(t, h, adm, "Outro PERM19", []string{"config.chaves_api", "fiscal.notas.cancelar", "fiscal.notas.ver"})
	semPerm, _ := usuarioNoGrupo(t, h, adm, "Sem config PERM19", []string{"vendas.vendas.ver"})
	agente, pedidos := agentesDeGrupo(t, h, adm)
	cancela := agente("Cancela PERM19", "fiscal.notas.ver", "fiscal.notas.cancelar")
	emite := agente("Emite PERM19", "fiscal.notas.ver", "fiscal.notas.emitir")
	regrasMCP(t, adm, true, map[string]string{"fiscal": "liberar"})

	novaChave := func(nome string) map[string]any { return map[string]any{"nome": nome, "escopos": []string{"mcp:read"}} }
	cancelarNFe := map[string]any{"id": uuid.NewString(), "justificativa": "Cancelamento de teste do PERM-19"}
	idNota := uuid.NewString()
	rotaCancelar := "/v1/fiscal/nfe/" + idNota + "/cancelar"
	corpoCancelar := map[string]any{"justificativa": "Cancelamento de teste do PERM-19"}

	t.Run("catálogo e configuração da empresa", func(t *testing.T) {
		for _, a := range acesso.AcoesPerigosas() {
			if _, ok := acesso.Info(a.Acao); !ok {
				t.Errorf("%s não está no catálogo de permissões", a.Acao)
			}
		}
		var lista struct {
			Acoes []struct {
				Acao   string
				Ligada bool
				Metodo string
			}
		}
		r := adm.do("GET", "/v1/configuracoes/acoes-perigosas", nil)
		expect(t, r, 200)
		r.JSON(&lista)
		if len(lista.Acoes) != len(acesso.AcoesPerigosas()) {
			t.Fatalf("o catálogo inteiro vem na lista: %d", len(lista.Acoes))
		}
		for _, a := range lista.Acoes {
			if a.Ligada {
				t.Errorf("nada vem ligado por padrão: %s", a.Acao)
			}
		}
		// só quem administra os grupos vê e muda; ação fora do catálogo e método inválido são recusados
		expect(t, semPerm.do("GET", "/v1/configuracoes/acoes-perigosas", nil), 403)
		expect(t, semPerm.do("PUT", "/v1/configuracoes/acoes-perigosas", map[string]any{"acoes": []map[string]any{}}), 403)
		expect(t, adm.do("PUT", "/v1/configuracoes/acoes-perigosas", map[string]any{"acoes": []map[string]any{{"acao": "vendas.vendas.ver", "ligada": true, "metodo": "senha"}}}), 422)
		expect(t, adm.do("PUT", "/v1/configuracoes/acoes-perigosas", map[string]any{"acoes": []map[string]any{{"acao": "config.chaves_api", "ligada": true}}}), 422)
		ligarAcaoPERM19(t, adm, "config.chaves_api", "senha", 0)
		ligarAcaoPERM19(t, adm, "fiscal.notas.cancelar", "senha", 0)
		r = adm.do("GET", "/v1/configuracoes/acoes-perigosas", nil)
		r.JSON(&lista)
		ligadas := 0
		for _, a := range lista.Acoes {
			if a.Ligada {
				ligadas++
				if a.Metodo != "senha" {
					t.Errorf("%s: método %q", a.Acao, a.Metodo)
				}
			}
		}
		if ligadas != 2 {
			t.Fatalf("esperava 2 ações ligadas: %d", ligadas)
		}
	})

	// A confirmação está LIGADA nas duas ações; com o módulo em compat nada muda para ninguém (regra 11), nas duas portas.
	t.Run("compat: nada muda, HTTP e MCP", func(t *testing.T) {
		modosPERM19(t, h, tenant, `{}`)
		r := adm.do("POST", "/v1/chaves-api", novaChave("Compat 1"))
		expect(t, r, 201)
		semConfirmacao(t, adm.do("POST", rotaCancelar, corpoCancelar)) // a nota não existe: chega ao service, sem pedir prova
		res := cancela.chama("cancelar_nfe", cancelarNFe)
		if ehPendentePERM19(res) {
			t.Fatalf("compat: a classe liberada executa direto, sem pedido: %s", textoMCP(res))
		}
		// «compat» explícito num módulo vence o coringa «*» ativo
		modosPERM19(t, h, tenant, `{"*":"ativo","config":"compat","fiscal":"compat"}`)
		expect(t, adm.do("POST", "/v1/chaves-api", novaChave("Compat 2")), 201)
		if ehPendentePERM19(cancela.chama("cancelar_nfe", cancelarNFe)) {
			t.Fatal("módulo em compat explícito não converte em aprovação")
		}
		if n := pedidos(); n != 0 {
			t.Fatalf("nenhum pedido de aprovação em compat: %d", n)
		}
	})

	t.Run("sombra: só registra a diferença, HTTP e MCP", func(t *testing.T) {
		modosPERM19(t, h, tenant, `{"config":"sombra","fiscal":"sombra"}`)
		antes := acesso.DivergenciasSombraTotal()
		expect(t, adm.do("POST", "/v1/chaves-api", novaChave("Sombra 1")), 201)
		if ehPendentePERM19(cancela.chama("cancelar_nfe", cancelarNFe)) {
			t.Fatal("sombra aplica a compat: o agente não vira pedido")
		}
		depois := acesso.DivergenciasSombraTotal()
		for _, modulo := range []string{"config", "fiscal"} {
			k := [2]string{modulo, acesso.MotivoSombraConfirmacao}
			if depois[k] <= antes[k] {
				t.Errorf("sombra deveria contar a confirmação que passaria a ser exigida em %s: %d → %d", modulo, antes[k], depois[k])
			}
		}
		if n := pedidos(); n != 0 {
			t.Fatalf("sombra não abre pedido: %d", n)
		}
	})

	t.Run("ativo: sem prova pede, com prova executa uma única vez", func(t *testing.T) {
		modosPERM19(t, h, tenant, `{"config":"ativo","fiscal":"ativo"}`)
		corpo := novaChave("Ativo 1")
		desafio, metodos := exigeConfirmacao(t, adm.do("POST", "/v1/chaves-api", corpo))
		if len(metodos) != 1 || metodos[0] != "senha" {
			t.Fatalf("sem segundo fator só há a senha: %v", metodos)
		}
		// a mesma requisição repetida reaproveita o desafio (nada de encher a tabela)
		if d2, _ := exigeConfirmacao(t, adm.do("POST", "/v1/chaves-api", corpo)); d2 != desafio {
			t.Fatalf("o desafio ainda aberto é reaproveitado: %s != %s", d2, desafio)
		}
		// senha errada não dá prova; o desafio segue vivo
		r := adm.do("POST", "/v1/auth/confirmar", map[string]any{"desafio_id": desafio, "metodo": "senha", "senha": "senha-errada-999"})
		if r.Status != 422 {
			t.Fatalf("senha errada: %d %s", r.Status, r.Body)
		}
		// o método não disponível é recusado
		expect(t, adm.do("POST", "/v1/auth/confirmar", map[string]any{"desafio_id": desafio, "metodo": "app", "codigo": "123456"}), 422)
		prova := provarComSenha(t, adm, desafio, senhaAdminPERM19)
		// continua sem prova: continua pedindo; com a prova: executa
		exigeConfirmacao(t, adm.do("POST", "/v1/chaves-api", corpo))
		expect(t, pedidoComProva(adm, "POST", "/v1/chaves-api", corpo, prova), 201)
		// a prova não se reaproveita
		r = pedidoComProva(adm, "POST", "/v1/chaves-api", corpo, prova)
		d3, _ := exigeConfirmacao(t, r)
		if d3 == desafio || !strings.Contains(r.M()["detail"].(string), "já foi usada") {
			t.Fatalf("reuso: %s", r.Body)
		}
		var n int
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM api_keys WHERE tenant_id = $1 AND nome = 'Ativo 1'`, tenant).Scan(&n); err != nil || n != 1 {
			t.Fatalf("a chave foi criada uma única vez: %d %v", n, err)
		}
		// o que a empresa não protege segue sem pedir nada
		expect(t, adm.do("GET", "/v1/chaves-api", nil), 200)
	})

	t.Run("a prova só vale para o que foi confirmado", func(t *testing.T) {
		corpo := novaChave("Vinculo 1")
		d, _ := exigeConfirmacao(t, adm.do("POST", "/v1/chaves-api", corpo))
		prova := provarComSenha(t, adm, d, senhaAdminPERM19)
		// outros argumentos: recusa, e a prova é queimada (nem o pedido original vale mais)
		r := pedidoComProva(adm, "POST", "/v1/chaves-api", novaChave("Vinculo 2"), prova)
		exigeConfirmacao(t, r)
		if !strings.Contains(r.M()["detail"].(string), "não é válida para esta ação") {
			t.Fatalf("argumentos trocados: %s", r.Body)
		}
		exigeConfirmacao(t, pedidoComProva(adm, "POST", "/v1/chaves-api", corpo, prova))

		// outra ação: a prova da chave de API não vale para cancelar nota
		d, _ = exigeConfirmacao(t, adm.do("POST", "/v1/chaves-api", corpo))
		prova = provarComSenha(t, adm, d, senhaAdminPERM19)
		exigeConfirmacao(t, pedidoComProva(adm, "POST", rotaCancelar, corpoCancelar, prova))

		// outro alvo: a prova do cancelamento da nota A não vale para a nota B
		dA, _ := exigeConfirmacao(t, adm.do("POST", rotaCancelar, corpoCancelar))
		prova = provarComSenha(t, adm, dA, senhaAdminPERM19)
		exigeConfirmacao(t, pedidoComProva(adm, "POST", "/v1/fiscal/nfe/"+uuid.NewString()+"/cancelar", corpoCancelar, prova))

		// outra pessoa: a prova do administrador não vale para o outro usuário (mesmos alvo e argumentos)
		dA, _ = exigeConfirmacao(t, adm.do("POST", rotaCancelar, corpoCancelar))
		prova = provarComSenha(t, adm, dA, senhaAdminPERM19)
		exigeConfirmacao(t, pedidoComProva(outro, "POST", rotaCancelar, corpoCancelar, prova))
		// e o desafio de um não é resolvido por outro
		dA, _ = exigeConfirmacao(t, adm.do("POST", rotaCancelar, corpoCancelar))
		expect(t, outro.do("POST", "/v1/auth/confirmar", map[string]any{"desafio_id": dA, "metodo": "senha", "senha": "senha-do-grupo-123"}), 409)

		// outra sessão da mesma pessoa: a prova está presa à sessão em que foi dada
		dA, _ = exigeConfirmacao(t, adm.do("POST", rotaCancelar, corpoCancelar))
		prova = provarComSenha(t, adm, dA, senhaAdminPERM19)
		outraSessao := login(t, h, email, senhaAdminPERM19)
		exigeConfirmacao(t, pedidoComProva(outraSessao, "POST", rotaCancelar, corpoCancelar, prova))

		// vencida: com o prazo passado a prova não vale, e o pedido volta a pedir
		dA, _ = exigeConfirmacao(t, adm.do("POST", rotaCancelar, corpoCancelar))
		prova = provarComSenha(t, adm, dA, senhaAdminPERM19)
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE stepup_desafios SET expira_em = now() - interval '1 second' WHERE tenant_id = $1 AND usado_em IS NULL AND provado_em IS NOT NULL`, tenant); err != nil {
			t.Fatal(err)
		}
		r = pedidoComProva(adm, "POST", rotaCancelar, corpoCancelar, prova)
		exigeConfirmacao(t, r)
		if !strings.Contains(r.M()["detail"].(string), "expirou") {
			t.Fatalf("prova vencida: %s", r.Body)
		}

		// retoma uma única vez depois do código válido: prova → 404 do service (a nota não existe), repetir a prova → pede de novo
		dA, _ = exigeConfirmacao(t, adm.do("POST", rotaCancelar, corpoCancelar))
		prova = provarComSenha(t, adm, dA, senhaAdminPERM19)
		semConfirmacao(t, pedidoComProva(adm, "POST", rotaCancelar, corpoCancelar, prova))
		exigeConfirmacao(t, pedidoComProva(adm, "POST", rotaCancelar, corpoCancelar, prova))
		// um valor qualquer no cabeçalho não vale nada
		exigeConfirmacao(t, pedidoComProva(adm, "POST", rotaCancelar, corpoCancelar, "nsp_inventada"))
	})

	t.Run("desafio morre depois das tentativas e do prazo", func(t *testing.T) {
		d, _ := exigeConfirmacao(t, adm.do("POST", "/v1/chaves-api", novaChave("Tentativas")))
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE stepup_desafios SET tentativas = 5 WHERE id = $1`, d); err != nil {
			t.Fatal(err)
		}
		r := adm.do("POST", "/v1/auth/confirmar", map[string]any{"desafio_id": d, "metodo": "senha", "senha": senhaAdminPERM19})
		expect(t, r, 409)
		if r.M()["type"] != "/problemas/desafio-expirado" {
			t.Fatalf("tipo: %s", r.Body)
		}
		// a requisição seguinte abre um desafio novo (o antigo não é reaproveitado)
		if d2, _ := exigeConfirmacao(t, adm.do("POST", "/v1/chaves-api", novaChave("Tentativas"))); d2 == d {
			t.Fatal("desafio esgotado não volta")
		}
		d, _ = exigeConfirmacao(t, adm.do("POST", "/v1/chaves-api", novaChave("Prazo")))
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE stepup_desafios SET expira_em = now() - interval '1 second' WHERE id = $1`, d); err != nil {
			t.Fatal(err)
		}
		expect(t, adm.do("POST", "/v1/auth/confirmar", map[string]any{"desafio_id": d, "metodo": "senha", "senha": senhaAdminPERM19}), 409)
		expect(t, adm.do("POST", "/v1/auth/confirmar", map[string]any{"desafio_id": uuid.NewString(), "metodo": "senha", "senha": senhaAdminPERM19}), 409)
	})

	t.Run("agente: o HTTP recusa e o MCP vira aprovação humana", func(t *testing.T) {
		// HTTP: a chave de API só entra pelo MCP (o verificador de /v1 não a aceita); a recusa «confirmacao-humana» de chave e OAuth
		// que cheguem ao motor está em TestAcessoPERM19Unidade.
		// MCP: a classe «fiscal» está em «liberar», mas a ação é perigosa: vira pedido que espera uma pessoa
		res := cancela.chama("cancelar_nfe", cancelarNFe)
		pedido := pendenteDe(t, res)
		if !strings.Contains(textoMCP(res), "ação perigosa") {
			t.Fatalf("a mensagem explica que é uma ação perigosa: %s", textoMCP(res))
		}
		if n := pedidos(); n != 1 {
			t.Fatalf("um pedido: %d", n)
		}
		// o mesmo pedido repetido devolve o que já existe
		if pendenteDe(t, cancela.chama("cancelar_nfe", cancelarNFe)) != pedido {
			t.Fatal("o pedido repetido é o mesmo")
		}
		// o que a empresa não protege continua como a regra da classe manda (liberar = executa direto)
		if ehPendentePERM19(emite.chama("emitir_nfe", map[string]any{"id": uuid.NewString()})) {
			t.Fatal("emitir não é perigoso nesta empresa: a classe liberada executa direto")
		}
		// «bloquear» segue bloqueando
		regrasMCP(t, adm, true, map[string]string{"fiscal": "bloquear"})
		res = cancela.chama("cancelar_nfe", map[string]any{"id": uuid.NewString(), "justificativa": "Outro cancelamento de teste do PERM-19"})
		if !res.IsError || !strings.Contains(textoMCP(res), "bloqueada") {
			t.Fatalf("bloquear segue valendo: %s", textoMCP(res))
		}
		regrasMCP(t, adm, true, map[string]string{"fiscal": "liberar"})
		// o pedido aparece na caixa de quem aprova, com o motivo
		var det map[string]any
		g := adm.do("GET", "/v1/aprovacoes-mcp/"+pedido, nil)
		expect(t, g, 200)
		g.JSON(&det)
		if det["estado"] != "pendente" {
			t.Fatalf("o pedido espera uma pessoa: %v", det["estado"])
		}
	})

	t.Run("janela: a prova vale para a mesma ação por alguns minutos", func(t *testing.T) {
		// as provas dos testes de antes não contam: a janela olha o uso mais recente da mesma ação
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE stepup_desafios SET usado_em = now() - interval '1 hour' WHERE tenant_id = $1 AND usado_em IS NOT NULL`, tenant); err != nil {
			t.Fatal(err)
		}
		ligarAcaoPERM19(t, adm, "config.chaves_api", "senha", 5)
		d, _ := exigeConfirmacao(t, adm.do("POST", "/v1/chaves-api", novaChave("Janela 1")))
		prova := provarComSenha(t, adm, d, senhaAdminPERM19)
		expect(t, pedidoComProva(adm, "POST", "/v1/chaves-api", novaChave("Janela 1"), prova), 201)
		// dentro da janela, sem prova (cancelamentos em série); outra ação continua pedindo
		expect(t, adm.do("POST", "/v1/chaves-api", novaChave("Janela 2")), 201)
		exigeConfirmacao(t, adm.do("POST", rotaCancelar, corpoCancelar))
		// a janela é da pessoa e da sessão
		exigeConfirmacao(t, outro.do("POST", "/v1/chaves-api", novaChave("Janela 3")))
		// passada a janela, pede de novo
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE stepup_desafios SET usado_em = now() - interval '10 minutes' WHERE tenant_id = $1 AND acao = 'config.chaves_api'`, tenant); err != nil {
			t.Fatal(err)
		}
		exigeConfirmacao(t, adm.do("POST", "/v1/chaves-api", novaChave("Janela 4")))
		ligarAcaoPERM19(t, adm, "config.chaves_api", "senha", 0)
	})

	t.Run("método aplicativo exige 2FA ligado e confere o código do aplicativo", func(t *testing.T) {
		ligarAcaoPERM19(t, adm, "config.chaves_api", "app", 0)
		// sem a verificação em duas etapas não há como provar: nada de rebaixar para a senha
		d, metodos := exigeConfirmacao(t, adm.do("POST", "/v1/chaves-api", novaChave("App 1")))
		if len(metodos) != 0 {
			t.Fatalf("sem 2FA não há método: %v", metodos)
		}
		expect(t, adm.do("POST", "/v1/auth/confirmar", map[string]any{"desafio_id": d, "metodo": "senha", "senha": senhaAdminPERM19}), 422)
		avancar := relogioDe(h)
		seg, _ := ligarDuasEtapas(t, h, adm)
		avancar(1)
		d, metodos = exigeConfirmacao(t, adm.do("POST", "/v1/chaves-api", novaChave("App 1")))
		if len(metodos) != 1 || metodos[0] != "app" {
			t.Fatalf("com 2FA o método é o aplicativo: %v", metodos)
		}
		if r := adm.do("POST", "/v1/auth/confirmar", map[string]any{"desafio_id": d, "metodo": "app", "codigo": "000000"}); r.Status < 400 || r.Status >= 500 {
			t.Fatalf("código errado: %d %s", r.Status, r.Body)
		}
		r := adm.do("POST", "/v1/auth/confirmar", map[string]any{"desafio_id": d, "metodo": "app", "codigo": codigoAgora(t, h, seg)})
		expect(t, r, 200)
		expect(t, pedidoComProva(adm, "POST", "/v1/chaves-api", novaChave("App 1"), r.M()["prova"].(string)), 201)
		// a ação que pede só a senha aceita também o aplicativo (um método mais forte vale pelo mais fraco)
		ligarAcaoPERM19(t, adm, "config.chaves_api", "senha", 0)
		_, metodos = exigeConfirmacao(t, adm.do("POST", "/v1/chaves-api", novaChave("App 2")))
		if len(metodos) != 2 || metodos[0] != "senha" || metodos[1] != "app" {
			t.Fatalf("senha e aplicativo: %v", metodos)
		}
	})

	t.Run("desligar volta ao que era", func(t *testing.T) {
		desligarAcaoPERM19(t, adm, "config.chaves_api")
		desligarAcaoPERM19(t, adm, "fiscal.notas.cancelar")
		expect(t, adm.do("POST", "/v1/chaves-api", novaChave("Desligada")), 201)
		if ehPendentePERM19(cancela.chama("cancelar_nfe", map[string]any{"id": uuid.NewString(), "justificativa": "Cancelamento sem confirmação do PERM-19"})) {
			t.Fatal("sem configuração o agente executa direto")
		}
	})
}

// Isolamento entre empresas das tabelas do PERM-19 (acoes_confirmacao e stepup_desafios): ninguém lê, altera nem grava a linha da outra, e a
// chave estrangeira composta recusa apontar para a pessoa de outra empresa.
func TestIsolamentoAcessoPERM19(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	_, emailA := h.empresa("PERM19 Iso A")
	_, emailB := h.empresa("PERM19 Iso B")
	tenantA, tenantB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	var userA, userB uuid.UUID
	for _, x := range []struct {
		email string
		id    *uuid.UUID
	}{{emailA, &userA}, {emailB, &userB}} {
		if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM users WHERE email = $1`, x.email).Scan(x.id); err != nil {
			t.Fatal(err)
		}
	}
	desafioA := uuid.New()
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO acoes_confirmacao (tenant_id, acao, metodo) VALUES ($1, 'config.grupos', 'app')`, tenantA); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO stepup_desafios (id, tenant_id, usuario_id, familia_sessao, acao, metodo, expira_em)
		VALUES ($1, $2, $3, gen_random_uuid(), 'config.grupos', 'app', now() + interval '5 minutes')`, desafioA, tenantA, userA); err != nil {
		t.Fatal(err)
	}

	txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		for _, tabela := range []string{"acoes_confirmacao", "stepup_desafios"} {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("a empresa B enxerga %d linha(s) de %s da A", n, tabela)
			}
		}
		if tag, err := tx.Exec(ctx, `UPDATE acoes_confirmacao SET metodo = 'senha' WHERE tenant_id = $1`, tenantA); err != nil || tag.RowsAffected() != 0 {
			t.Errorf("B alterou a configuração da A: %v %v", tag, err)
		}
		if tag, err := tx.Exec(ctx, `UPDATE stepup_desafios SET usado_em = now() WHERE id = $1`, desafioA); err != nil || tag.RowsAffected() != 0 {
			t.Errorf("B usou o desafio da A: %v %v", tag, err)
		}
		if tag, err := tx.Exec(ctx, `DELETE FROM stepup_desafios WHERE id = $1`, desafioA); err != nil || tag.RowsAffected() != 0 {
			t.Errorf("B apagou o desafio da A: %v %v", tag, err)
		}
		return nil
	})
	// gravar com o tenant da A estando na B: a policy recusa
	txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO acoes_confirmacao (tenant_id, acao, metodo) VALUES ($1, 'config.mcp', 'app')`, tenantA); err == nil {
			t.Error("B gravou configuração na empresa A")
		}
		return nil
	})
	txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO stepup_desafios (id, tenant_id, usuario_id, familia_sessao, acao, metodo, expira_em)
			VALUES (gen_random_uuid(), $1, $2, gen_random_uuid(), 'config.grupos', 'app', now() + interval '5 minutes')`, tenantA, userA); err == nil {
			t.Error("B gravou desafio na empresa A")
		}
		return nil
	})
	// a FK composta (tenant_id, usuario_id): a B não cria desafio apontando para a pessoa da A
	txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO stepup_desafios (id, tenant_id, usuario_id, familia_sessao, acao, metodo, expira_em)
			VALUES (gen_random_uuid(), $1, $2, gen_random_uuid(), 'config.grupos', 'app', now() + interval '5 minutes')`, tenantB, userA); err == nil {
			t.Error("a FK composta deveria recusar o desafio da B apontando para a pessoa da A")
		}
		return nil
	})
	// a linha da B é dela e a da A segue intacta
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO stepup_desafios (id, tenant_id, usuario_id, familia_sessao, acao, metodo, expira_em)
		VALUES (gen_random_uuid(), $1, $2, gen_random_uuid(), 'config.grupos', 'app', now() + interval '5 minutes')`, tenantB, userB); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM stepup_desafios WHERE id = $1 AND usado_em IS NULL`, desafioA).Scan(&n); err != nil || n != 1 {
		t.Fatalf("o desafio da A deveria estar intacto: %d %v", n, err)
	}
}

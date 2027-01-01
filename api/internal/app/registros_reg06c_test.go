package app_test

import (
	"context"
	"strings"
	"testing"

	"nitrous/api/internal/platform/mail/mailtest"
)

// REG-06C: gravações de integrações, mensagens, marketing, canais e importação que não deixavam linha no audit_log.

// registros06c devolve quantas linhas (entidade, ação) a empresa tem com autor, canal e código da operação, e os dados delas.
func registros06c(t *testing.T, h *harness, empresa, entidade, acao, canal string) (n int, dados string) {
	t.Helper()
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*), coalesce(string_agg(dados::text, ' '), '') FROM audit_log
		WHERE tenant_id = $1 AND entidade = $2 AND acao = $3 AND canal = $4 AND ator_id IS NOT NULL AND coalesce(ator_nome,'') <> '' AND operacao_id IS NOT NULL`,
		empresa, entidade, acao, canal).Scan(&n, &dados); err != nil {
		t.Fatal(err)
	}
	return n, dados
}

// pede06c faz a chamada e exige exatamente uma linha nova do par (entidade, ação), sem os trechos proibidos nos dados.
func pede06c(t *testing.T, h *harness, c *client, empresa, entidade, acao, metodo, rota string, corpo any, proibidos ...string) resp {
	t.Helper()
	antes, _ := registros06c(t, h, empresa, entidade, acao, "api")
	r := c.do(metodo, rota, corpo)
	if r.Status >= 300 {
		t.Fatalf("%s %s: %d %s", metodo, rota, r.Status, r.Body)
	}
	n, dados := registros06c(t, h, empresa, entidade, acao, "api")
	if n != antes+1 {
		t.Fatalf("%s %s: esperava 1 registro novo %s/%s, veio %d", metodo, rota, entidade, acao, n-antes)
	}
	for _, p := range proibidos {
		if strings.Contains(dados, p) {
			t.Fatalf("%s/%s guardou %q: %s", entidade, acao, p, dados)
		}
	}
	return r
}

// recusa06c exige que o pedido recusado não deixe linha.
func recusa06c(t *testing.T, h *harness, c *client, empresa, entidade, acao, metodo, rota string, corpo any, status int) {
	t.Helper()
	antes, _ := registros06c(t, h, empresa, entidade, acao, "api")
	expect(t, c.do(metodo, rota, corpo), status)
	if n, _ := registros06c(t, h, empresa, entidade, acao, "api"); n != antes {
		t.Fatalf("pedido recusado deixou registro %s/%s", entidade, acao)
	}
}

func TestRegistroDoMarketing(t *testing.T) {
	smtp := servidorFalso(t, mailtest.Opcoes{})
	h := setupCfg(t, configJornadas(smtp))
	c, _ := h.empresa("Registro Marketing")
	emp := h.tenantDe(t, "Registro Marketing")
	const email = "registro-mk@nitrous.test"

	cliente := clienteMarketing(t, c, email)
	ficha := "/v1/clientes/" + cliente + "/consentimento-email"
	pede06c(t, h, c, emp, "consentimento_email", "concedido", "PUT", ficha, map[string]any{"ativo": true, "origem": "balcao"}, email)
	pede06c(t, h, c, emp, "consentimento_email", "revogado", "PUT", ficha, map[string]any{"ativo": false, "origem": "balcao"}, email)

	pede06c(t, h, c, emp, "mk_bloqueio", "adicionados", "POST", "/v1/marketing/bloqueios", map[string]any{"emails": []string{"outro-mk@nitrous.test"}}, "outro-mk")
	bloqueio := textoSQL(t, h, `SELECT id::text FROM mk_bloqueios WHERE tenant_id = $1 AND email_normalizado = 'outro-mk@nitrous.test'`, emp)
	pede06c(t, h, c, emp, "mk_bloqueio", "liberado", "DELETE", "/v1/marketing/bloqueios/"+bloqueio, nil)

	pede06c(t, h, c, emp, "mk_publico", "criado", "POST", "/v1/marketing/publicos", map[string]any{"nome": "Todos", "combinar": "e", "condicoes": []any{}})

	corpo := map[string]any{"nome": "Oferta", "assunto": "Ofertas", "combinar": "e", "condicoes": []any{}, "blocos": []any{map[string]any{"tipo": "texto", "texto": "Olá"}}}
	camp := pede06c(t, h, c, emp, "mk_campanha", "criada", "POST", "/v1/marketing/campanhas", corpo, "Ofertas").M()
	rota := "/v1/marketing/campanhas/" + camp["id"].(string)
	corpo["versao"] = camp["versao"]
	pede06c(t, h, c, emp, "mk_campanha", "alterada", "PUT", rota, corpo, "Ofertas")
	recusa06c(t, h, c, emp, "mk_campanha", "alterada", "PUT", rota, corpo, 409) // versão antiga
	copia := pede06c(t, h, c, emp, "mk_campanha", "duplicada", "POST", rota+"/duplicar", map[string]any{"so_quem_nao_abriu": false}).M()["id"].(string)
	pede06c(t, h, c, emp, "mk_campanha", "excluida", "DELETE", "/v1/marketing/campanhas/"+copia, nil)

	modelo := modeloJornada(t, c, "Modelo")
	jornada := pede06c(t, h, c, emp, "mk_jornada", "criada", "POST", "/v1/marketing/jornadas",
		map[string]any{"nome": "Aniversário", "gatilho": "aniversario", "dias": 0, "campanha_modelo_id": modelo, "silencio_dias": 0}).M()["id"].(string)
	pede06c(t, h, c, emp, "mk_jornada", "ativada", "POST", "/v1/marketing/jornadas/"+jornada+"/ativar", nil)
	recusa06c(t, h, c, emp, "mk_jornada", "ativada", "POST", "/v1/marketing/jornadas/"+jornada+"/ativar", nil, 200) // já ativa: nada muda
	pede06c(t, h, c, emp, "mk_jornada", "desativada", "POST", "/v1/marketing/jornadas/"+jornada+"/desativar", nil)
}

func TestRegistroDePreferenciasIntegracoesEImportacao(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Registro Preferencias")
	emp := h.tenantDe(t, "Registro Preferencias")

	pede06c(t, h, c, emp, "agenda_preferencias", "alteradas", "PUT", "/v1/agenda/preferencias", prefsAgenda(nil))
	pede06c(t, h, c, emp, "notificacao_preferencias", "alteradas", "PUT", "/v1/notificacoes/preferencias",
		map[string]any{"avisos": []map[string]any{{"aviso": "aprovacao_pedida", "sino": true}}})
	pede06c(t, h, c, emp, "notificacao_preferencias", "restauradas", "DELETE", "/v1/notificacoes/preferencias", nil)
	pede06c(t, h, c, emp, "integracao_sugestao", "enviada", "POST", "/v1/integracoes/sugestoes",
		map[string]any{"nome": "Serviço Exemplo", "para_que": "Pedidos do balcão", "email_retorno": email}, "Serviço Exemplo", "balcão", email)

	csv := []byte("Nome;E-mail\nPessoa Importada;importada-reg@nitrous.test\n")
	antes, _ := registros06c(t, h, emp, "migracao_planilha", "arquivo_enviado", "api")
	lote := lancaMigracao(t, c, "tipo=pessoas&papel=cliente", "clientes.csv", csv)["id"].(string)
	if n, d := registros06c(t, h, emp, "migracao_planilha", "arquivo_enviado", "api"); n != antes+1 || strings.Contains(d, "clientes.csv") || strings.Contains(d, "Importada") {
		t.Fatalf("envio da planilha: %d linhas, %s", n-antes, d)
	}
	antes, _ = registros06c(t, h, emp, "migracao_planilha", "mapeamento_salvo", "api")
	previaMigracao(t, c, lote, nil)
	if n, _ := registros06c(t, h, emp, "migracao_planilha", "mapeamento_salvo", "api"); n != antes+1 {
		t.Fatalf("prévia: %d linhas novas", n-antes)
	}
	pede06c(t, h, c, emp, "migracao_planilha", "importada", "POST", "/v1/migracao-gestaoclick/lotes/"+lote+"/confirmar", nil, "Importada", "importada-reg")
	recusa06c(t, h, c, emp, "migracao_planilha", "importada", "POST", "/v1/migracao-gestaoclick/lotes/"+lote+"/confirmar", nil, 409)
}

func TestRegistroDosCanaisDeVenda(t *testing.T) {
	h := setup(t)
	x := novoCenarioML(t, h, "Registro Canais")
	emp := h.tenantDe(t, "Registro Canais")
	const texto = "Temos pronta entrega."

	id := pede06c(t, h, x.c, emp, "canal_resposta_rapida", "criada", "POST", "/v1/canais/respostas-rapidas",
		map[string]any{"titulo": "Entrega", "texto": texto}, texto).M()["id"].(string)
	rota := "/v1/canais/respostas-rapidas/" + id
	pede06c(t, h, x.c, emp, "canal_resposta_rapida", "alterada", "PUT", rota, map[string]any{"titulo": "Entrega", "texto": "Sim, temos."}, "temos")
	pede06c(t, h, x.c, emp, "canal_resposta_rapida", "excluida", "DELETE", rota, nil)
	recusa06c(t, h, x.c, emp, "canal_resposta_rapida", "excluida", "DELETE", rota, nil, 404)
}

// O mesmo service pelo MCP: o registro sai com o canal do agente.
func TestRegistroDoMarketingPeloMCP(t *testing.T) {
	h := setup(t)
	dono, _ := h.empresa("Registro Marketing Agente")
	emp := h.tenantDe(t, "Registro Marketing Agente")
	regrasMCP(t, dono, true, map[string]string{"sistema": "liberar"})
	ag := h.sessaoMCP(t, dono, "mcp:read", "mcp:write")
	if _, err := chamarMCP(ag, "bloquear_emails_promocoes", map[string]any{"emails": []string{"agente-mk@nitrous.test"}}); err != nil {
		t.Fatal(err)
	}
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade = 'mk_bloqueio' AND acao = 'adicionados' AND canal = 'mcp' AND operacao_id IS NOT NULL`, emp); n != 1 {
		t.Fatalf("bloqueio pelo MCP: esperava 1 registro no canal mcp, veio %d", n)
	}
}

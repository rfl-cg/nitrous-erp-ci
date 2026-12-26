package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP-07b: Integrações, Preços dos concorrentes e Migração do GestãoClick pelo MCP, no mesmo service das rotas HTTP.

// semSegredo reprova se a resposta (estruturada ou em texto) tiver um valor secreto ou uma chave com nome de segredo.
func semSegredo(t *testing.T, onde string, valores []string, v any, texto string) {
	t.Helper()
	b, _ := json.Marshal(v)
	todo := string(b) + texto
	for _, s := range valores {
		if strings.Contains(todo, s) {
			t.Fatalf("%s vazou o segredo %q: %.300s", onde, s, todo)
		}
	}
	var varre func(x any)
	varre = func(x any) {
		switch m := x.(type) {
		case map[string]any:
			for k, f := range m {
				kl := strings.ToLower(k)
				for _, p := range []string{"senha", "password", "secret", "token", "credencial", "cifrado", "api_key"} {
					// um booleano só marca o campo (ex.: «secreto»: o campo da credencial é sigiloso) e não carrega valor algum
					if _, marca := f.(bool); strings.Contains(kl, p) && kl != "final_access" && !marca {
						t.Fatalf("%s tem o campo %q, com nome de segredo", onde, k)
					}
				}
				varre(f)
			}
		case []any:
			for _, f := range m {
				varre(f)
			}
		}
	}
	var gen any
	_ = json.Unmarshal(b, &gen)
	varre(gen)
}

func TestMCPIntegracoesAtividadeSugestaoSemSegredos(t *testing.T) {
	h := setup(t)
	h.app.Integracoes.Registrar(&serasaFalso{})
	c, _ := h.empresa("MCP Integracoes A")
	segredo := "chave-secreta-mcp07b-9981"
	expect(t, c.do("POST", "/v1/integracoes/provedores/serasa/conexoes", map[string]any{"campos": map[string]string{"usuario": "agente", "chave": segredo}}), 200)
	regrasMCP(t, c, true, map[string]string{"sistema": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente integrações")

	// a atividade da conexão (o teste na hora de conectar) aparece, sem segredo
	at := mapaMCP(t, ag, "atividade_integracao", map[string]any{"provedor": "serasa"})
	if at["total"].(float64) < 1 || len(at["items"].([]any)) == 0 {
		t.Fatalf("atividade: %v", at)
	}
	if r := ag.chama("atividade_integracao", map[string]any{"provedor": "nao-existe"}); !r.IsError {
		t.Fatal("provedor desconhecido deveria ser recusado")
	}

	// sugestão: grava (a rota HTTP e o MCP usam o mesmo service) e valida o nome
	// a classe «sistema» está em «liberar» e a sugestão não exige aprovação: o servidor executa na hora
	s := mapaMCP(t, ag, "registrar_sugestao_integracao", map[string]any{"nome": "Bling", "para_que": "Importar pedidos", "importancia": "alta"})
	if s["id"] == nil || s["id"] == "" {
		t.Fatalf("sugestão: %v", s)
	}
	if r := ag.chama("registrar_sugestao_integracao", map[string]any{"nome": "x"}); !r.IsError {
		t.Fatal("nome curto deveria ser recusado")
	}

	// vazamento: nenhuma resposta, nem a lista de ferramentas e a fila de aprovações, leva a chave
	vistos := []string{segredo}
	for _, ferr := range []struct {
		nome string
		args map[string]any
	}{
		{"listar_integracoes", map[string]any{}}, {"status_integracao", map[string]any{"provedor": "serasa"}}, {"atividade_integracao", map[string]any{"provedor": "serasa"}},
	} {
		res := ag.chama(ferr.nome, ferr.args)
		semSegredo(t, ferr.nome, vistos, res.StructuredContent, textoMCP(res))
	}
	semSegredo(t, "registrar_sugestao_integracao", vistos, s, "")
	semSegredo(t, "fila de aprovações", vistos, nil, string(c.do("GET", "/v1/aprovacoes-mcp", nil).Body))

	// credenciais e desconexão não existem como ferramenta
	tools, err := ag.s.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools.Tools {
		switch tl.Name {
		case "conectar_integracao", "desconectar_integracao", "trocar_credenciais_integracao", "testar_conexao_integracao":
			t.Fatalf("%s não pode ser ferramenta MCP", tl.Name)
		}
		if strings.Contains(tl.Name, "integracao") {
			raw, _ := json.Marshal(tl.InputSchema)
			for _, p := range []string{`"chave"`, `"senha"`, `"campos"`, `"credenciais"`, `"token"`} {
				if strings.Contains(string(raw), p) {
					t.Fatalf("%s aceita o campo %s", tl.Name, p)
				}
			}
		}
	}
	// a chave com permissão só de leitura não grava sugestão
	leitura, _ := novoAgente(t, h, c, "Leitura integrações", "mcp:read")
	if r := leitura.chama("registrar_sugestao_integracao", map[string]any{"nome": "Outra"}); !r.IsError {
		t.Fatal("chave só de leitura não grava")
	}
	// isolamento: a atividade de B não traz a conexão de A
	b, _ := h.empresa("MCP Integracoes B")
	agB, _ := novoAgente(t, h, b, "Agente B")
	atB := mapaMCP(t, agB, "atividade_integracao", map[string]any{"provedor": "serasa"})
	if atB["total"].(float64) != 0 {
		t.Fatalf("B viu a atividade da A: %v", atB)
	}
}

func TestMCPConcorrentesEnviosLigacaoEIsolamento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Concorrentes A")
	b := carregarBase(t, c)
	item := itemConc(t, c, b, "Sabão em pó MCP", "9,90")
	regrasMCP(t, c, true, map[string]string{"cadastros": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente preços")

	// concorrente: cria, o nome repetido é recusado, desliga e religa (a rota HTTP vê o mesmo)
	emp := mapaMCP(t, ag, "criar_concorrente", map[string]any{"nome": "Atacado MCP"})
	empID := emp["id"].(string)
	if r := ag.chama("criar_concorrente", map[string]any{"nome": "atacado mcp"}); !r.IsError {
		t.Fatal("nome repetido deveria ser recusado")
	}
	mapaMCP(t, ag, "atualizar_concorrente", map[string]any{"id": empID, "nome": "Atacado MCP", "ativo": false})
	var lista []map[string]any
	c.do("GET", "/v1/precos-concorrentes/empresas", nil).JSON(&lista)
	if len(lista) != 1 || lista[0]["ativo"] != false {
		t.Fatalf("a rota HTTP deveria ver o concorrente desligado: %v", lista)
	}
	// religa: «ativo» vazio mantém como está (concorrente desligado some do «sem ligação»)
	mapaMCP(t, ag, "atualizar_concorrente", map[string]any{"id": empID, "nome": "Atacado MCP 2", "ativo": true})
	if r := ag.chama("atualizar_concorrente", map[string]any{"id": "x", "nome": "A"}); !r.IsError {
		t.Fatal("id inválido deveria ser recusado")
	}

	// envio sem ligação a item: aparece em «sem ligação», o MCP liga ao item e ele entra no ranking
	reg := mapaMCP(t, ag, "registrar_precos_concorrente", map[string]any{"empresa_id": empID, "valido_de": "2026-11-28",
		"linhas": []any{map[string]any{"nome": "Sabão pó 1kg", "preco_centavos": 899}}})
	envioID := reg["id"].(string)
	sl := itensPagina(t, ag, "listar_produtos_sem_ligacao_concorrentes", map[string]any{})
	if len(sl) != 1 {
		t.Fatalf("sem ligação: %v", sl)
	}
	prod := sl[0]["id"].(string)
	mapaMCP(t, ag, "ligar_produto_concorrente", map[string]any{"produto_id": prod, "item_id": item})
	var rk struct{ Top3 []map[string]any }
	c.do("GET", "/v1/precos-concorrentes/itens/"+item, nil).JSON(&rk)
	if len(rk.Top3) != 1 || rk.Top3[0]["preco_centavos"].(float64) != 899 {
		t.Fatalf("o item deveria ter o preço ligado pelo MCP: %v", rk.Top3)
	}
	if r := ag.chama("ligar_produto_concorrente", map[string]any{"produto_id": prod, "item_id": "00000000-0000-0000-0000-000000000001"}); !r.IsError {
		t.Fatal("item de outra empresa (ou inexistente) deveria ser recusado")
	}

	// leitura dos envios e do gasto
	if v := mapaMCP(t, ag, "ver_envio_concorrente", map[string]any{"id": envioID}); v["status"] != "gravado" {
		t.Fatalf("ver_envio_concorrente: %v", v)
	}
	if !listaTemID(itensPagina(t, ag, "listar_envios_concorrentes", map[string]any{"empresa_id": empID}), envioID) {
		t.Fatal("o envio não apareceu na lista")
	}
	if g := mapaMCP(t, ag, "gasto_ia_concorrentes", map[string]any{}); g["teto_diario_microusd"] == nil {
		t.Fatalf("gasto: %v", g)
	}

	// descartar: um envio aberto sai; o já gravado é recusado
	r := c.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": empID, "tipo": "texto", "texto": "x"})
	expect(t, r, 201)
	aberto := r.M()["id"].(string)
	if d := mapaMCP(t, ag, "descartar_envio_concorrente", map[string]any{"id": aberto}); d["status"] != "descartado" {
		t.Fatalf("descartar: %v", d)
	}
	if r := ag.chama("descartar_envio_concorrente", map[string]any{"id": envioID}); !r.IsError {
		t.Fatal("envio gravado não se descarta")
	}

	// isolamento: o agente de B não vê, não liga, não descarta nem exclui nada da A
	cb, _ := h.empresa("MCP Concorrentes B")
	regrasMCP(t, cb, true, map[string]string{"cadastros": "liberar"})
	agB, _ := novoAgente(t, h, cb, "Agente B")
	if n := len(itensPagina(t, agB, "listar_envios_concorrentes", map[string]any{})); n != 0 {
		t.Fatalf("B viu %d envios da A", n)
	}
	if n := len(itensPagina(t, agB, "listar_produtos_sem_ligacao_concorrentes", map[string]any{})); n != 0 {
		t.Fatalf("B viu produtos da A")
	}
	for _, f := range []struct {
		nome string
		args map[string]any
	}{
		{"ver_envio_concorrente", map[string]any{"id": envioID}},
		{"descartar_envio_concorrente", map[string]any{"id": aberto}},
		{"atualizar_concorrente", map[string]any{"id": empID, "nome": "Invadido"}},
		{"ligar_produto_concorrente", map[string]any{"produto_id": prod}},
	} {
		if res := agB.chama(f.nome, f.args); !res.IsError {
			t.Fatalf("%s: B não pode mexer no que é da A", f.nome)
		}
	}
	// ferramenta que não existe: o SDK recusa a chamada antes de chegar ao servidor (erro de protocolo, não IsError)
	if res, err := agB.s.CallTool(context.Background(), &mcp.CallToolParams{Name: "excluir_envio_concorrente", Arguments: map[string]any{"id": envioID}}); err == nil && !res.IsError {
		t.Fatal("excluir envio não é ferramenta MCP (exceção aceita)")
	}
	c.do("GET", "/v1/precos-concorrentes/itens/"+item, nil).JSON(&rk)
	if len(rk.Top3) != 1 {
		t.Fatalf("o preço da A não pode ter sido mexido por B: %v", rk.Top3)
	}

	// a chave de leitura não escreve
	leitura, _ := novoAgente(t, h, c, "Leitura", "mcp:read")
	if r := leitura.chama("criar_concorrente", map[string]any{"nome": "Não"}); !r.IsError {
		t.Fatal("chave só de leitura não grava")
	}
}

func TestMCPMigracaoGestaoClickRestoDaApi(t *testing.T) {
	k := novoCenarioGC(t, "MCP Migracao A")
	regrasMCP(t, k.c, true, map[string]string{"sistema": "liberar"})
	ag, _ := novoAgente(t, k.h, k.c, "Agente migração")
	segredos := []string{gcToken, gcSegredo}

	// os tokens só se guardam pela tela (rota HTTP); o agente testa e mapeia lojas
	expect(t, k.c.do("PUT", "/v1/migracao-gestaoclick/api/conexao", map[string]any{"access_token": gcToken, "secret_access_token": gcSegredo}), 200)
	teste := mapaMCP(t, ag, "testar_conexao_migracao_gestaoclick", map[string]any{})
	if teste["teste_ok"] != true || len(teste["lojas_gc"].([]any)) != 2 {
		t.Fatalf("teste da conexão: %v", teste)
	}
	semSegredo(t, "testar_conexao_migracao_gestaoclick", segredos, teste, "")
	if r := ag.chama("salvar_mapa_migracao_gestaoclick", map[string]any{"mapa_lojas": map[string]any{"10": "nao-e-uuid"}}); !r.IsError {
		t.Fatal("loja inválida deveria ser recusada")
	}
	mapa := mapaMCP(t, ag, "salvar_mapa_migracao_gestaoclick", map[string]any{"mapa_lojas": map[string]any{"10": k.lojaA, "20": k.lojaB}})
	if mapa["mapa_lojas"].(map[string]any)["10"] != k.lojaA {
		t.Fatalf("mapa: %v", mapa)
	}
	if r := k.c.do("GET", "/v1/migracao-gestaoclick/api/conexao", nil); r.M()["mapa_lojas"].(map[string]any)["20"] != k.lojaB {
		t.Fatalf("a rota HTTP deveria ver o mapa do MCP: %s", r.Body)
	}

	// iniciar passa sempre por uma pessoa; roda e termina; relatório, histórico e status sem token
	pend := ag.chama("iniciar_migracao_gestaoclick_api", map[string]any{"recursos": []string{"clientes", "vendas"}})
	pid := pendenteDe(t, pend)
	expect(t, k.c.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}), 200)
	var lista []map[string]any
	k.c.do("GET", "/v1/migracao-gestaoclick/api/execucoes", nil).JSON(&lista)
	if len(lista) != 1 {
		t.Fatalf("execuções: %v", lista)
	}
	execID := lista[0]["id"].(string)
	x := k.esperar(t, execID)
	if x["status"] != "concluida" {
		t.Fatalf("migração: %v", x)
	}
	rel := mapaMCP(t, ag, "relatorio_migracao_gestaoclick_api", map[string]any{"id": execID})
	// relatório da migração pela API: colunas Recurso…Motivo (o «Linha;Coluna» é o da importação por arquivo)
	if !strings.Contains(rel["conteudo"].(string), "Recurso;Loja no GestãoClick") || rel["arquivo"] == "" {
		t.Fatalf("relatório: %v", rel)
	}
	semSegredo(t, "relatorio_migracao_gestaoclick_api", segredos, rel, "")
	hist := mapaMCP(t, ag, "listar_historico_migracao_gestaoclick", map[string]any{"tipo": "venda"})
	if hist["total"].(float64) < 1 {
		t.Fatalf("histórico: %v", hist)
	}
	st := mapaMCP(t, ag, "status_migracao_gestaoclick_api", map[string]any{"execucao_id": execID})
	semSegredo(t, "status_migracao_gestaoclick_api", segredos, st, "")

	// retomar e cancelar: uma execução concluída não se retoma nem se cancela; a recusa vem do service
	if _, e := aprovada(t, k.c, ag, "retomar_migracao_gestaoclick_api", map[string]any{"id": execID}); e == "" {
		t.Fatal("migração concluída não se retoma")
	}
	if r := ag.chama("cancelar_migracao_gestaoclick_api", map[string]any{"id": execID}); !r.IsError && textoMCP(r) == "" {
		t.Fatal("cancelar sem efeito deveria dizer o motivo")
	}
	if r := ag.chama("relatorio_migracao_gestaoclick_api", map[string]any{"id": "x"}); !r.IsError {
		t.Fatal("id inválido deveria ser recusado")
	}

	// lotes da planilha: o envio é pela tela (HTTP); o MCP lista, vê e baixa o relatório
	lote := lancaMigracao(t, k.c, "tipo=pessoas&papel=cliente", "clientes.csv", []byte("Nome;CPF\nAna Teste;529.982.247-25\nSem CPF valido;111.111.111-11\n"))
	lid := lote["id"].(string)
	if !listaTemID(itensDaLista(t, ag, "listar_lotes_migracao", map[string]any{}), lid) {
		t.Fatal("o lote enviado pela tela deveria aparecer no MCP")
	}
	if v := mapaMCP(t, ag, "ver_lote_migracao", map[string]any{"id": lid}); v["arquivo"] != "clientes.csv" {
		t.Fatalf("ver_lote_migracao: %v", v)
	}
	if r := mapaMCP(t, ag, "relatorio_lote_migracao", map[string]any{"id": lid}); !strings.Contains(r["arquivo"].(string), "erros-migracao") {
		t.Fatalf("relatorio_lote_migracao: %v", r)
	}

	// a chave de leitura não grava
	leitura, _ := novoAgente(t, k.h, k.c, "Leitura migração", "mcp:read")
	for _, f := range []string{"testar_conexao_migracao_gestaoclick", "cancelar_migracao_gestaoclick_api"} {
		if r := leitura.chama(f, map[string]any{"id": execID}); !r.IsError {
			t.Fatalf("%s: chave só de leitura não grava", f)
		}
	}

	// isolamento: o agente de B não vê execução, lote, histórico, nem o mapa de lojas da A
	cb, _ := k.h.empresa("MCP Migracao B")
	regrasMCP(t, cb, true, map[string]string{"sistema": "liberar"})
	agB, _ := novoAgente(t, k.h, cb, "Agente B")
	if n := len(itensDaLista(t, agB, "listar_lotes_migracao", map[string]any{})); n != 0 {
		t.Fatalf("B viu %d lotes da A", n)
	}
	if hB := mapaMCP(t, agB, "listar_historico_migracao_gestaoclick", map[string]any{}); hB["total"].(float64) != 0 {
		t.Fatal("B viu o histórico da A")
	}
	for _, f := range []struct {
		nome string
		args map[string]any
	}{
		{"ver_lote_migracao", map[string]any{"id": lid}}, {"relatorio_lote_migracao", map[string]any{"id": lid}},
		{"relatorio_migracao_gestaoclick_api", map[string]any{"id": execID}}, {"cancelar_migracao_gestaoclick_api", map[string]any{"id": execID}},
		{"testar_conexao_migracao_gestaoclick", map[string]any{}},
		{"salvar_mapa_migracao_gestaoclick", map[string]any{"mapa_lojas": map[string]any{"10": k.lojaA}}},
	} {
		if res := agB.chama(f.nome, f.args); !res.IsError {
			t.Fatalf("%s: B não pode usar o que é da A", f.nome)
		}
	}
	if _, e := aprovada(t, cb, agB, "retomar_migracao_gestaoclick_api", map[string]any{"id": execID}); e == "" {
		t.Fatal("B não retoma migração da A")
	}
}

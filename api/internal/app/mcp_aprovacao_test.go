package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/config"
)

// P-01b: escrita de agentes (MCP) com aprovação humana.

type agenteMCP struct {
	t *testing.T
	s *mcp.ClientSession
}

func novoAgente(t *testing.T, h *harness, dono *client, nome string, escopos ...string) (*agenteMCP, string) {
	t.Helper()
	if len(escopos) == 0 {
		escopos = []string{"mcp:read", "mcp:write"}
	}
	r := dono.do("POST", "/v1/chaves-api", map[string]any{"nome": nome, "escopos": escopos})
	expect(t, r, 201)
	s, err := mcpSession(t, h, r.M()["chave"].(string))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &agenteMCP{t: t, s: s}, r.M()["id"].(string)
}

func (a *agenteMCP) chama(nome string, args map[string]any) *mcp.CallToolResult {
	a.t.Helper()
	res, err := a.s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: args})
	if err != nil {
		a.t.Fatalf("%s: %v", nome, err)
	}
	return res
}

// pendenteDe confere que a ferramenta devolveu o pedido pendente (e não o resultado) e devolve o id do pedido.
func pendenteDe(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	m, ok := res.StructuredContent.(map[string]any)
	if res.IsError || !ok || m["aguardando_aprovacao"] != true || m["estado"] != "pendente" {
		t.Fatalf("deveria ficar pendente: %+v %s", res, textoMCP(res))
	}
	return m["pedido_id"].(string)
}

// aprovarPedidoMCP aprova o pedido pendente como a pessoa `dono` (a ferramenta roda com as permissões dela) e devolve o que a ferramenta
// devolveu, em texto, para o teste conferir o mesmo que conferia quando a chamada executava direto (SEG-38).
func aprovarPedidoMCP(t *testing.T, dono *client, pedido string) string {
	t.Helper()
	r := dono.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{})
	expect(t, r, 200)
	b, err := json.Marshal(resultadoAprovado(t, r.M())) // resultadoAprovado (mcp_aux_vendas_test.go) já confere o estado «aprovada»
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func regrasMCP(t *testing.T, c *client, donoAprova bool, regras map[string]string) {
	t.Helper()
	var rs []map[string]any
	for k, v := range regras {
		rs = append(rs, map[string]any{"classe": k, "modo": v})
	}
	expect(t, c.do("PUT", "/v1/config/mcp", map[string]any{"expira_horas": 24, "dono_aprova": donoAprova, "regras": rs}), 200)
}

func totalClientes(t *testing.T, c *client, q string) int {
	t.Helper()
	var p struct{ Total int }
	c.do("GET", "/v1/clientes?q="+url.QueryEscape(q), nil).JSON(&p)
	return p.Total
}

var perfilAprovador = []string{"mcp.aprovar", "mcp.aprovacoes.ver", "cadastros.clientes.criar", "cadastros.clientes.ver"}

func TestMCPAprovacaoPedeAprovaEExecutaUmaVez(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Aprova")
	aprov, _ := usuarioNoGrupo(t, h, c, "Aprovador", perfilAprovador)
	regrasMCP(t, c, true, map[string]string{"cadastros": "pedir"})
	ag, _ := novoAgente(t, h, c, "Claude Desktop")

	res := ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente do Agente", "justificativa_pedido": "Pedido por e-mail"})
	id := pendenteDe(t, res)
	if totalClientes(t, c, "Agente") != 0 {
		t.Fatal("o pedido não pode gravar antes da aprovação")
	}
	// o mesmo pedido repetido devolve o pendente que já existe
	if id2 := pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente do Agente"})); id2 != id {
		t.Fatalf("pedido repetido deveria devolver o mesmo pendente: %s %s", id, id2)
	}
	// argumentos inválidos não abrem pedido
	if r := ag.chama("criar_cliente", map[string]any{"nome": "Sem tipo"}); !r.IsError {
		t.Fatalf("argumento inválido deveria falhar: %+v", r)
	}
	// o agente consulta o próprio pedido
	r := ag.chama("consultar_pedido_aprovacao", map[string]any{"id": id})
	if r.IsError || !strings.Contains(textoMCP(r), `"estado":"pendente"`) {
		t.Fatalf("consulta do agente: %s", textoMCP(r))
	}

	// a pessoa vê o pedido, com os argumentos exatos e o texto do agente
	var lista struct {
		Items     []map[string]any
		Total     int
		Pendentes int
	}
	aprov.do("GET", "/v1/aprovacoes-mcp?estado=pendente", nil).JSON(&lista)
	if lista.Total != 1 || lista.Pendentes != 1 || lista.Items[0]["pode_decidir"] != true || lista.Items[0]["classe"] != "cadastros" {
		t.Fatalf("fila: %+v", lista)
	}
	var det map[string]any
	aprov.do("GET", "/v1/aprovacoes-mcp/"+id, nil).JSON(&det)
	if det["justificativa"] != "Pedido por e-mail" || !strings.Contains(string(mustJSON(det["argumentos"])), "Cliente do Agente") || len(det["detalhes"].([]any)) == 0 {
		t.Fatalf("detalhe: %v", det)
	}

	// vários cliques ao mesmo tempo: executa uma vez só
	var wg sync.WaitGroup
	status := make([]int, 6)
	for i := range status {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status[i] = aprov.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}).Status
		}()
	}
	wg.Wait()
	ok := 0
	for _, s := range status {
		if s == 200 {
			ok++
		} else if s != 409 {
			t.Fatalf("status inesperado: %v", status)
		}
	}
	if ok != 1 {
		t.Fatalf("exatamente uma aprovação deveria vencer: %v", status)
	}
	if n := totalClientes(t, c, "Agente"); n != 1 {
		t.Fatalf("o cliente deveria existir uma vez só: %d", n)
	}
	expect(t, aprov.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 409)
	expect(t, aprov.do("POST", "/v1/aprovacoes-mcp/"+id+"/rejeitar", map[string]any{"motivo": "tarde demais"}), 409)

	// o agente vê o resultado; o cliente nasceu com os argumentos originais
	r = ag.chama("consultar_pedido_aprovacao", map[string]any{"id": id})
	if !strings.Contains(textoMCP(r), `"estado":"aprovada"`) || !strings.Contains(textoMCP(r), "Cliente do Agente") {
		t.Fatalf("depois de aprovar: %s", textoMCP(r))
	}
	// auditoria: pedida, aprovada e executada
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE entidade = 'mcp_pedido' AND entidade_id = $1 AND acao IN ('solicitada', 'aprovada', 'executada')`, id).Scan(&n)
	if n != 3 {
		t.Fatalf("auditoria do pedido: %d", n)
	}
	// o cliente criado foi gravado no nome de quem aprovou, pelo canal da aprovação
	var page struct{ Items []map[string]any }
	c.do("GET", "/v1/clientes?q=Agente", nil).JSON(&page)
	var ev []map[string]any
	c.do("GET", "/v1/clientes/"+page.Items[0]["id"].(string)+"/eventos", nil).JSON(&ev)
	if ev[0]["canal"] != "aprovacao" || !strings.Contains(ev[0]["ator_nome"].(string), "Aprovador") {
		t.Fatalf("auditoria da execução: %v", ev[0])
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func TestMCPAprovacaoRejeitaEExpira(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("MCP Rejeita")
	aprov, _ := usuarioNoGrupo(t, h, c, "Aprovador", perfilAprovador)
	regrasMCP(t, c, true, map[string]string{"cadastros": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente")

	id := pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Rejeitado"}))
	expect(t, aprov.do("POST", "/v1/aprovacoes-mcp/"+id+"/rejeitar", map[string]any{}), 422) // motivo obrigatório
	r := aprov.do("POST", "/v1/aprovacoes-mcp/"+id+"/rejeitar", map[string]any{"motivo": "Cliente errado"})
	expect(t, r, 200)
	if r.M()["estado"] != "rejeitada" {
		t.Fatalf("rejeição: %s", r.Body)
	}
	res := ag.chama("consultar_pedido_aprovacao", map[string]any{"id": id})
	if !strings.Contains(textoMCP(res), "Cliente errado") || !strings.Contains(textoMCP(res), `"estado":"rejeitada"`) {
		t.Fatalf("o agente deveria ver o motivo: %s", textoMCP(res))
	}
	expect(t, aprov.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 409)

	// expira: ninguém decidiu a tempo
	id = pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Expirado"}))
	if _, err := h.db.Sys.Exec(ctx, `UPDATE mcp_aprovacoes SET expira_em = now() - interval '1 minute' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	expect(t, aprov.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 409)
	// a expiração fica gravada (com o evento) mesmo com o 409 da aprovação
	var estadoExp string
	var nEv int
	h.db.Sys.QueryRow(ctx, `SELECT estado FROM mcp_aprovacoes WHERE id = $1`, id).Scan(&estadoExp)
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM eventos WHERE tipo = 'mcp_pedido.expirado' AND agregado_id = $1`, id).Scan(&nEv)
	if estadoExp != "expirada" || nEv != 1 {
		t.Fatalf("expiração deveria persistir com o evento: %s, %d eventos", estadoExp, nEv)
	}
	res = ag.chama("consultar_pedido_aprovacao", map[string]any{"id": id})
	if !strings.Contains(textoMCP(res), `"estado":"expirada"`) {
		t.Fatalf("deveria ter expirado: %s", textoMCP(res))
	}
	if totalClientes(t, c, "Expirado")+totalClientes(t, c, "Rejeitado") != 0 {
		t.Fatal("nada pode ter sido gravado")
	}
	// depois de expirar, o agente pode pedir de novo (pedido novo)
	if novo := pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Expirado"})); novo == id {
		t.Fatal("deveria ser um pedido novo")
	}
}

func TestMCPAprovacaoReconfereAprovador(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("MCP Reconfere")
	regrasMCP(t, c, true, map[string]string{"cadastros": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente")
	semPerm, _ := usuarioNoGrupo(t, h, c, "Sem Cadastro", []string{"mcp.aprovar", "mcp.aprovacoes.ver"})
	semLoja, _ := usuarioNoGrupo(t, h, c, "Sem Loja", perfilAprovador)
	semAprovar, _ := usuarioNoGrupo(t, h, c, "Só Ver", []string{"mcp.aprovacoes.ver"})

	// aprovador sem a permissão da própria ação: 403 para ele, nada é gravado e o pedido volta a «pendente» para outra pessoa decidir
	id := pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Sem Permissao"}))
	r := semPerm.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{})
	expect(t, r, 403)
	if !strings.Contains(string(r.Body), "permissão") {
		t.Fatalf("a mensagem deveria falar de permissão: %s", r.Body)
	}
	if totalClientes(t, c, "Sem Permissao") != 0 {
		t.Fatal("nada pode ser gravado")
	}
	var estado, decisor string
	h.db.Sys.QueryRow(ctx, `SELECT estado, coalesce(decisor_nome, '') FROM mcp_aprovacoes WHERE id = $1`, id).Scan(&estado, &decisor)
	if estado != "pendente" || decisor != "" {
		t.Fatalf("o pedido deveria voltar a pendente, sem decisor: %s %q", estado, decisor)
	}
	expect(t, semPerm.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 403) // continua sem poder
	r = c.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{})                   // quem tem a permissão aprova e executa
	expect(t, r, 200)
	if r.M()["estado"] != "aprovada" || totalClientes(t, c, "Sem Permissao") != 1 {
		t.Fatalf("a outra pessoa deveria conseguir aprovar: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 409) // nunca executa de novo

	// quem só vê não decide
	id = pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "So Ver"}))
	expect(t, semAprovar.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 403)
	expect(t, semAprovar.do("POST", "/v1/aprovacoes-mcp/"+id+"/rejeitar", map[string]any{"motivo": "x"}), 403)

	// loja (S-04): sem acesso à loja do pedido, o pedido nem aparece, e não se decide
	r = c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial MCP"})
	expect(t, r, 201)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE mcp_aprovacoes SET loja_id = $2 WHERE id = $1`, id, r.M()["id"]); err != nil {
		t.Fatal(err)
	}
	expect(t, semLoja.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 403)
	expect(t, semLoja.do("GET", "/v1/aprovacoes-mcp/"+id, nil), 404)
	var l struct{ Items []map[string]any }
	semLoja.do("GET", "/v1/aprovacoes-mcp", nil).JSON(&l)
	for _, x := range l.Items {
		if x["id"] == id {
			t.Fatal("sem acesso à loja não vê o pedido dela")
		}
	}
	expect(t, c.do("GET", "/v1/aprovacoes-mcp/"+id, nil), 200) // o administrador alcança todas as lojas
	h.db.Sys.QueryRow(ctx, `SELECT estado FROM mcp_aprovacoes WHERE id = $1`, id).Scan(&estado)
	if estado != "pendente" {
		t.Fatalf("estado: %s", estado)
	}
}

func TestMCPAprovacaoQuemPediuNaoAprova(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Dono")
	outro, _ := usuarioNoGrupo(t, h, c, "Outro Aprovador", perfilAprovador)
	ag, _ := novoAgente(t, h, c, "Agente do Dono")

	// padrão: quem conectou o agente pode aprovar o pedido dele (como na prévia)
	regrasMCP(t, c, true, map[string]string{"cadastros": "pedir"})
	id := pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Dono Aprova"}))
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 200)

	// a empresa pode exigir outra pessoa
	regrasMCP(t, c, false, map[string]string{"cadastros": "pedir"})
	id = pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Outro Aprova"}))
	var l struct{ Items []map[string]any }
	c.do("GET", "/v1/aprovacoes-mcp?estado=pendente", nil).JSON(&l)
	if l.Items[0]["pode_decidir"] != false {
		t.Fatalf("o dono não decide: %v", l.Items[0])
	}
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 403)
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+id+"/rejeitar", map[string]any{"motivo": "x"}), 403)
	expect(t, outro.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 200)

	// agente nunca decide: a chave não entra nas rotas de decisão e o MCP não tem ferramenta para isso
	id = pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Agente Tenta"}))
	r := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Chave direta", "escopos": []string{"mcp:read", "mcp:write"}})
	porChave := &client{h: h, token: r.M()["chave"].(string)}
	for _, x := range []resp{
		porChave.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}),
		porChave.do("POST", "/v1/aprovacoes-mcp/"+id+"/rejeitar", map[string]any{"motivo": "x"}),
		porChave.do("PUT", "/v1/config/mcp", map[string]any{"expira_horas": 1, "dono_aprova": true, "regras": []any{}}),
	} {
		if x.Status != 401 && x.Status != 403 {
			t.Fatalf("a chave não decide: %d %s", x.Status, x.Body)
		}
	}
	tools, _ := ag.s.ListTools(context.Background(), nil)
	for _, tl := range tools.Tools {
		if strings.Contains(tl.Name, "aprovar_pedido") || strings.Contains(tl.Name, "rejeitar") {
			t.Fatalf("o MCP não pode ter ferramenta de decisão: %s", tl.Name)
		}
	}
	if totalClientes(t, c, "Agente Tenta") != 0 {
		t.Fatal("nada pode ser gravado")
	}
}

func TestMCPAprovacaoRegrasLiberarBloquearEPadrao(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.MCPModoPadrao = "" }) // o padrão do produto
	c, _ := h.empresa("MCP Regras")
	ag, _ := novoAgente(t, h, c, "Agente")
	somenteLeitura, _ := novoAgente(t, h, c, "Leitura", "mcp:read")

	// sem regra nenhuma: tudo que grava pede aprovação e a nota fiscal fica bloqueada
	pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Padrao Pede"}))
	res := ag.chama("emitir_nfe", map[string]any{"id": "00000000-0000-0000-0000-000000000001"})
	if !res.IsError || !strings.Contains(textoMCP(res), "bloqueada") {
		t.Fatalf("nota fiscal deveria vir bloqueada: %s", textoMCP(res))
	}
	var cfg struct {
		ExpiraHoras int `json:"expira_horas"`
		Regras      []struct {
			Classe, Modo string
			Ferramentas  []string
		}
	}
	c.do("GET", "/v1/config/mcp", nil).JSON(&cfg)
	modos := map[string]string{}
	for _, r := range cfg.Regras {
		modos[r.Classe] = r.Modo
		if r.Classe == "cadastros" && !slices.Contains(r.Ferramentas, "criar_cliente") {
			t.Fatalf("a classe deveria listar as ferramentas: %v", r.Ferramentas)
		}
	}
	if cfg.ExpiraHoras != 24 || modos["leitura"] != "liberar" || modos["cadastros"] != "pedir" || modos["fiscal"] != "bloquear" {
		t.Fatalf("padrões: %+v", cfg)
	}
	// chave só de leitura não abre pedido
	if r := somenteLeitura.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Leitura"}); !r.IsError || !strings.Contains(textoMCP(r), "permissão") {
		t.Fatalf("chave de leitura: %s", textoMCP(r))
	}
	// ler nunca pede aprovação
	if r := ag.chama("buscar_clientes", map[string]any{}); r.IsError {
		t.Fatal("leitura passa sempre")
	}

	// a empresa libera uma classe: executa na hora
	regrasMCP(t, c, true, map[string]string{"cadastros": "liberar"})
	if r := ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Liberado Direto"}); r.IsError || totalClientes(t, c, "Liberado") != 1 {
		t.Fatalf("liberado deveria gravar na hora: %s", textoMCP(r))
	}
	// o argumento «justificativa» da própria ferramenta (cancelar_nfe) não se confunde com o texto do pedido
	regrasMCP(t, c, true, map[string]string{"fiscal": "pedir"})
	idNota := "00000000-0000-0000-0000-0000000000aa"
	pid := pendenteDe(t, ag.chama("cancelar_nfe", map[string]any{"id": idNota, "justificativa": "Cancelamento pedido pelo agente de teste", "justificativa_pedido": "O cliente desistiu"}))
	var ped map[string]any
	c.do("GET", "/v1/aprovacoes-mcp/"+pid, nil).JSON(&ped)
	if ped["justificativa"] != "O cliente desistiu" || !strings.Contains(string(mustJSON(ped["argumentos"])), "Cancelamento pedido pelo agente de teste") {
		t.Fatalf("a justificativa da nota fica nos argumentos e a do pedido à parte: %v", ped)
	}
	// SEG-23: o texto do agente com quebra de linha e caractere de controle é gravado numa linha só
	pid = pendenteDe(t, ag.chama("cancelar_nfe", map[string]any{"id": "00000000-0000-0000-0000-0000000000ab", "justificativa": "Cancelamento pedido pelo agente de teste",
		"justificativa_pedido": "\nO cliente\r\ndesistiu\u2028de novo\u0007\n"}))
	ped = nil
	c.do("GET", "/v1/aprovacoes-mcp/"+pid, nil).JSON(&ped)
	if ped["justificativa"] != "O cliente  desistiu de novo" {
		t.Fatalf("justificativa com quebra de linha: %q", ped["justificativa"])
	}
	// validações da configuração
	expect(t, c.do("PUT", "/v1/config/mcp", map[string]any{"expira_horas": 0, "dono_aprova": true, "regras": []any{}}), 422)
	expect(t, c.do("PUT", "/v1/config/mcp", map[string]any{"expira_horas": 24, "dono_aprova": true, "regras": []map[string]any{{"classe": "leitura", "modo": "bloquear"}}}), 422)
	expect(t, c.do("PUT", "/v1/config/mcp", map[string]any{"expira_horas": 24, "dono_aprova": true, "regras": []map[string]any{{"classe": "xyz", "modo": "pedir"}}}), 422)
	// quem não tem config.mcp não altera
	sem, _ := usuarioNoGrupo(t, h, c, "Sem Config", []string{"mcp.aprovar"})
	expect(t, sem.do("PUT", "/v1/config/mcp", map[string]any{"expira_horas": 24, "dono_aprova": true, "regras": []any{}}), 403)
	expect(t, sem.do("GET", "/v1/config/mcp", nil), 200)
}

func TestMCPAprovacaoVisibilidadeENotificacoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Visivel")
	aprov, _ := usuarioNoGrupo(t, h, c, "Aprovador", perfilAprovador)
	vendedor, _ := usuarioNoGrupo(t, h, c, "Atendente MCP", []string{"cadastros.clientes.ver"})
	regrasMCP(t, c, false, map[string]string{"cadastros": "pedir"})
	ag1, _ := novoAgente(t, h, c, "Agente Um")
	ag2, _ := novoAgente(t, h, c, "Agente Dois")
	limpaEventos(t, h)

	id := pendenteDe(t, ag1.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Visivel Um"}))
	// um agente não vê o pedido do outro; quem não tem permissão não vê a fila
	if r := ag2.chama("consultar_pedido_aprovacao", map[string]any{"id": id}); !r.IsError {
		t.Fatalf("o agente dois não pode ver o pedido do um: %s", textoMCP(r))
	}
	if r := ag2.chama("listar_pedidos_aprovacao", map[string]any{}); !strings.Contains(textoMCP(r), `"total":0`) {
		t.Fatalf("lista do agente dois: %s", textoMCP(r))
	}
	expect(t, vendedor.do("GET", "/v1/aprovacoes-mcp/"+id, nil), 404)
	expect(t, vendedor.do("GET", "/v1/aprovacoes-mcp", nil), 403) // quem não tem permissão não vê a fila

	// sino: quem aprova recebe; o dono não (a empresa exige outra pessoa); o desfecho volta ao dono
	entregaTudo(t, h)
	if p := notifs(t, aprov, ""); p.Total != 1 || p.Items[0].Aviso != "mcp_aprovacao_pedida" || !strings.Contains(p.Items[0].Titulo, "Criar cliente") ||
		!strings.HasPrefix(p.Items[0].Link, "/configuracoes/aprovacoes-mcp/") {
		t.Fatalf("o aprovador deveria receber o pedido: %+v", p.Items)
	}
	if p := notifs(t, c, ""); p.Total != 0 {
		t.Fatalf("o dono do agente não recebe o pedido que não pode decidir: %+v", p.Items)
	}
	if p := notifs(t, vendedor, ""); p.Total != 0 {
		t.Fatalf("quem não aprova não recebe: %+v", p.Items)
	}
	expect(t, aprov.do("POST", "/v1/aprovacoes-mcp/"+id+"/rejeitar", map[string]any{"motivo": "Já existe"}), 200)
	entregaTudo(t, h)
	if p := notifs(t, c, ""); p.Total != 1 || p.Items[0].Aviso != "mcp_aprovacao_decidida" || !strings.Contains(p.Items[0].Texto, "Já existe") {
		t.Fatalf("o dono deveria receber o desfecho: %+v", p.Items)
	}
}

func TestIsolamentoMCPAprovacoes(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, _ := h.empresa("MCP Iso A")
	b, _ := h.empresa("MCP Iso B")
	regrasMCP(t, a, true, map[string]string{"cadastros": "liberar"})
	regrasMCPPedir := map[string]string{"financeiro": "pedir"}
	regrasMCP(t, b, true, regrasMCPPedir)
	_ = regrasMCPPedir
	agA, _ := novoAgente(t, h, a, "Agente A")
	regrasMCP(t, a, true, map[string]string{"cadastros": "pedir"})
	id := pendenteDe(t, agA.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Iso A"}))

	expect(t, b.do("GET", "/v1/aprovacoes-mcp/"+id, nil), 404)
	expect(t, b.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 404)
	var l struct{ Total int }
	b.do("GET", "/v1/aprovacoes-mcp", nil).JSON(&l)
	if l.Total != 0 {
		t.Fatal("B viu o pedido da A")
	}
	var cfg struct {
		Regras []struct{ Classe, Modo string }
	}
	b.do("GET", "/v1/config/mcp", nil).JSON(&cfg)
	for _, r := range cfg.Regras {
		if r.Classe == "cadastros" && r.Modo == "pedir" {
			t.Fatalf("a regra da A vazou para a B: %+v", r)
		}
	}
	// FK composta: pedido e regra de B não apontam para a loja de A
	var tenantB, lojaA string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'MCP Iso B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT l.id::text FROM lojas l JOIN tenants t ON t.id = l.tenant_id WHERE t.nome = 'MCP Iso A' LIMIT 1`).Scan(&lojaA)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO mcp_aprovacoes (id, tenant_id, loja_id, ferramenta, classe, risco, titulo, argumentos, solicitante_tipo, hash_pedido, expira_em)
		VALUES (gen_random_uuid(), $1, $2, 'criar_cliente', 'cadastros', 'baixo', 'x', '{}', 'chave_api', 'h', now())`, tenantB, lojaA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar loja de outra empresa: %v", err)
	}
	// RLS: sem empresa na sessão, as tabelas não devolvem nada
	for _, tb := range []string{"mcp_aprovacoes", "mcp_regras", "mcp_config"} {
		var n int
		if err := h.db.App.QueryRow(ctx, fmt.Sprintf(`SELECT count(*) FROM %s`, tb)).Scan(&n); err != nil || n != 0 {
			t.Fatalf("RLS de %s: %d %v", tb, n, err)
		}
	}
}

// Financeiro (P-01b): criar e baixar conta pelo MCP só executam depois da aprovação, pelo mesmo service da tela.
func TestMCPAprovacaoFinanceiro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Financeiro")
	fin := montarFin(t, c)
	aprov, _ := usuarioNoGrupo(t, h, c, "Aprovador Fin", []string{"mcp.aprovar", "mcp.aprovacoes.ver", "financeiro.pagar.criar", "financeiro.pagar.ver", "financeiro.baixar"})
	regrasMCP(t, c, true, map[string]string{"financeiro": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente Financeiro")
	var antes struct{ Total int }
	c.do("GET", "/v1/financeiro/contas-a-pagar", nil).JSON(&antes)

	id := pendenteDe(t, ag.chama("criar_lancamento", map[string]any{"tipo": "pagar", "campos": fin.pagar(nil)}))
	var depois struct{ Total int }
	c.do("GET", "/v1/financeiro/contas-a-pagar", nil).JSON(&depois)
	if depois.Total != antes.Total {
		t.Fatal("nada pode ser criado antes da aprovação")
	}
	r := aprov.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{})
	expect(t, r, 200)
	if r.M()["estado"] != "aprovada" {
		t.Fatalf("aprovação: %s", r.Body)
	}
	c.do("GET", "/v1/financeiro/contas-a-pagar", nil).JSON(&depois)
	if depois.Total != antes.Total+1 {
		t.Fatalf("a conta deveria existir uma vez: %d -> %d", antes.Total, depois.Total)
	}
	var res map[string]any
	json.Unmarshal(mustJSON(r.M()["resultado"]), &res)
	lid, _ := res["id"].(string)
	if lid == "" {
		t.Fatalf("o resultado deveria trazer o lançamento: %s", r.Body)
	}
	// baixar: também pede, e só executa depois
	idb := pendenteDe(t, ag.chama("baixar_lancamento", map[string]any{"tipo": "pagar", "id": lid, "campos": map[string]any{}}))
	var l map[string]any
	c.do("GET", "/v1/financeiro/contas-a-pagar/"+lid, nil).JSON(&l)
	if l["situacao"] == "quitado" || l["status"] == "quitado" {
		t.Fatalf("não pode estar baixada antes da aprovação: %v", l)
	}
	expect(t, aprov.do("POST", "/v1/aprovacoes-mcp/"+idb+"/aprovar", map[string]any{}), 200)
	c.do("GET", "/v1/financeiro/contas-a-pagar/"+lid, nil).JSON(&l)
	if !strings.Contains(string(mustJSON(l)), "quitad") {
		t.Fatalf("a baixa deveria ter sido feita: %v", l)
	}
}

// O padrão «liberar» do ambiente não abre o que o produto bloqueia (nota fiscal): só a empresa decide isso.
func TestMCPAprovacaoPadraoLiberarNaoAbreFiscal(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.MCPModoPadrao = "liberar" })
	c, _ := h.empresa("MCP Padrao Liberar")
	ag, _ := novoAgente(t, h, c, "Agente")

	if r := ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Padrao Liberado"}); r.IsError || totalClientes(t, c, "Padrao Liberado") != 1 {
		t.Fatalf("o padrão liberar deveria gravar na hora: %s", textoMCP(r))
	}
	res := ag.chama("emitir_nfe", map[string]any{"id": "00000000-0000-0000-0000-000000000001"})
	if !res.IsError || !strings.Contains(textoMCP(res), "bloqueada") {
		t.Fatalf("a nota fiscal continua bloqueada com o padrão liberar: %s", textoMCP(res))
	}
	var cfg struct {
		Regras []struct{ Classe, Modo string }
	}
	c.do("GET", "/v1/config/mcp", nil).JSON(&cfg)
	for _, r := range cfg.Regras {
		if (r.Classe == "fiscal" && r.Modo != "bloquear") || (r.Classe == "cadastros" && r.Modo != "liberar") {
			t.Fatalf("regra %s: %s", r.Classe, r.Modo)
		}
	}
	// a empresa, sim, pode liberar a nota
	regrasMCP(t, c, true, map[string]string{"fiscal": "pedir"})
	pendenteDe(t, ag.chama("emitir_nfe", map[string]any{"id": "00000000-0000-0000-0000-000000000001"}))
}

// Limite de 50 pedidos pendentes por agente, e chamadas iguais ao mesmo tempo acabam no mesmo pedido.
func TestMCPAprovacaoLimitesEConcorrencia(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.MCPModoPadrao = "" })
	ctx := context.Background()
	c, _ := h.empresa("MCP Limites")
	regrasMCP(t, c, true, map[string]string{"cadastros": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente Concorrente")

	var wg sync.WaitGroup
	ids := make([]string, 6)
	erros := make([]error, 6)
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := ag.s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_cliente", Arguments: map[string]any{"tipo_pessoa": "PF", "nome": "Mesmo Pedido"}})
			if err != nil {
				erros[i] = err
				return
			}
			m, ok := res.StructuredContent.(map[string]any)
			if res.IsError || !ok {
				erros[i] = fmt.Errorf("sem pedido pendente: %s", textoMCP(res))
				return
			}
			ids[i], _ = m["pedido_id"].(string)
		}()
	}
	wg.Wait()
	for i := range ids {
		if erros[i] != nil || ids[i] == "" || ids[i] != ids[0] {
			t.Fatalf("chamadas iguais deveriam devolver o mesmo pedido: %v %v", ids, erros)
		}
	}
	var n int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM mcp_aprovacoes WHERE estado = 'pendente'`).Scan(&n)
	if n != 1 {
		t.Fatalf("deveria haver 1 pedido pendente: %d", n)
	}

	// limite por agente: 49 pedidos diferentes completam 50; o 51º recebe um erro claro
	for i := 1; i < 50; i++ {
		pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": fmt.Sprintf("Limite %02d", i)}))
	}
	res := ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Limite 51"})
	if !res.IsError || !strings.Contains(textoMCP(res), "aguardando aprovação") {
		t.Fatalf("o 51º pedido deveria ser recusado: %s", textoMCP(res))
	}
	// o pedido que já existe continua respondendo (não conta como novo)
	if id := pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Mesmo Pedido"})); id != ids[0] {
		t.Fatal("o pedido repetido devolve o pendente que já existe")
	}
	// outro agente tem a própria cota
	ag2, _ := novoAgente(t, h, c, "Outro Agente")
	pendenteDe(t, ag2.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Limite 51"}))
}

// «Executando» há mais de 15 minutos (queda do servidor) vira «falhou», com auditoria e evento, e não executa de novo.
func TestMCPAprovacaoExecutandoPresoFalha(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("MCP Preso")
	regrasMCP(t, c, true, map[string]string{"cadastros": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente")
	id := pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Preso"}))
	if _, err := h.db.Sys.Exec(ctx, `UPDATE mcp_aprovacoes SET estado = 'executando', decisor_nome = 'Aprovador', decidida_em = now() - interval '20 minutes' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	var p map[string]any
	c.do("GET", "/v1/aprovacoes-mcp/"+id, nil).JSON(&p)
	if p["estado"] != "falhou" || !strings.Contains(p["erro_execucao"].(string), "interrompida") {
		t.Fatalf("deveria virar falhou: %v", p)
	}
	var ev, au int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM eventos WHERE tipo = 'mcp_pedido.falhou' AND agregado_id = $1`, id).Scan(&ev)
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entidade = 'mcp_pedido' AND entidade_id = $1 AND acao = 'falhou'`, id).Scan(&au)
	if ev != 1 || au != 1 {
		t.Fatalf("evento e auditoria da falha: %d %d", ev, au)
	}
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 409)
	if totalClientes(t, c, "Preso") != 0 {
		t.Fatal("nada pode ser gravado")
	}
}

// PAG-02: o filtro de risco e a busca vão para a API (e para a ferramenta MCP), com o total certo além da primeira página.
func TestMCPAprovacaoFiltroRiscoEBuscaPaginados(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.MCPModoPadrao = "" })
	c, _ := h.empresa("MCP Filtro Risco")
	regrasMCP(t, c, true, map[string]string{"cadastros": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente Filtro")
	for i := 1; i <= 28; i++ {
		pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": fmt.Sprintf("Filtro %02d", i)}))
	}
	// 3 pedidos de risco alto e 2 de médio, os mais antigos
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE mcp_aprovacoes SET risco = CASE WHEN numero % 14 = 1 THEN 'alto' WHEN numero % 14 = 2 THEN 'medio' ELSE risco END`); err != nil {
		t.Fatal(err)
	}
	lista := func(query string) (total, itens int, riscos map[string]int) {
		t.Helper()
		var p struct {
			Total int
			Items []struct{ Risco string }
		}
		r := c.do("GET", "/v1/aprovacoes-mcp?estado=pendente&"+query, nil)
		expect(t, r, 200)
		r.JSON(&p)
		riscos = map[string]int{}
		for _, it := range p.Items {
			riscos[it.Risco]++
		}
		return p.Total, len(p.Items), riscos
	}
	if tot, n, _ := lista("per_page=25"); tot != 28 || n != 25 {
		t.Fatalf("sem filtro: total %d, itens %d", tot, n)
	}
	if tot, n, _ := lista("per_page=25&page=2"); tot != 28 || n != 3 {
		t.Fatalf("página 2: total %d, itens %d", tot, n)
	}
	if tot, n, r := lista("risco=alto"); tot != 2 || n != 2 || r["alto"] != 2 {
		t.Fatalf("risco=alto: total %d, itens %d, %v", tot, n, r)
	}
	// o baixo tem 24 linhas: acha o que estaria fora de uma página de 10 no navegador
	if tot, n, r := lista("risco=baixo&per_page=10&page=3"); tot != 24 || n != 4 || r["baixo"] != 4 {
		t.Fatalf("risco=baixo página 3: total %d, itens %d, %v", tot, n, r)
	}
	if tot, n, _ := lista("q=" + url.QueryEscape("Filtro 28")); tot != 1 || n != 1 {
		t.Fatalf("q: total %d, itens %d", tot, n)
	}
	// a busca e o risco se somam: o baixo é o que sobra dos achados sem o alto e o médio (o número do pedido não acompanha o do nome)
	filtro2 := "q=" + url.QueryEscape("Filtro 2")
	achados, _, _ := lista(filtro2)
	alto, _, _ := lista(filtro2 + "&risco=alto")
	medio, _, _ := lista(filtro2 + "&risco=medio")
	if tot, _, _ := lista(filtro2 + "&risco=baixo"); tot < 1 || achados >= 28 || tot != achados-alto-medio {
		t.Fatalf("q + risco: total %d de %d achados, %d de risco alto e %d de médio", tot, achados, alto, medio)
	}
	expect(t, c.do("GET", "/v1/aprovacoes-mcp?risco=nenhum", nil), 422)
	// a mesma busca pela ferramenta do agente
	txt := textoMCP(ag.chama("listar_pedidos_aprovacao", map[string]any{"estado": "pendente", "risco": "alto"}))
	if !strings.Contains(txt, `"total":2`) {
		t.Fatalf("MCP risco=alto: %s", txt)
	}
	txt = textoMCP(ag.chama("listar_pedidos_aprovacao", map[string]any{"q": "Filtro 28"}))
	if !strings.Contains(txt, `"total":1`) {
		t.Fatalf("MCP q: %s", txt)
	}
}

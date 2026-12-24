package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/config"
)

func publicarPerfilIAP37(t *testing.T, admin *client, caminho string, rascunho map[string]any) {
	t.Helper()
	var ed map[string]any
	r := admin.do("GET", caminho, nil)
	expect(t, r, 200)
	r.JSON(&ed)
	rasc := ed["rascunho"].(map[string]any)
	corpo := map[string]any{
		"versao":         rasc["versao"],
		"herda":          true,
		"modulos":        []string{},
		"propostas":      []string{},
		"canais":         []string{},
		"canais_negados": []string{},
		"dias":           0,
	}
	for k, v := range rascunho {
		corpo[k] = v
	}
	put := admin.do("PUT", caminho, corpo)
	expect(t, put, 200)
	ver := put.M()["rascunho"].(map[string]any)["versao"]
	pubPath := strings.Replace(caminho, "/acesso/ia?", "/acesso/ia/publicar?", 1)
	expect(t, admin.do("POST", pubPath, map[string]any{"versao": ver}), 200)
}

func chamadasLLM(l *llmFalso) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.n
}

func zerarLLM(l *llmFalso) {
	l.mu.Lock()
	l.n = 0
	l.reqs = nil
	l.mu.Unlock()
}

func servidorSTTFalso(t *testing.T, texto string) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		b, _ := json.Marshal(map[string]string{"text": texto})
		_, _ = w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func chamarMCPHTTP(t *testing.T, h *harness, bearer string, metodo string, params any) (int, string, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": metodo, "params": params})
	req, _ := http.NewRequest("POST", h.srv.URL+"/mcp", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(res.Body)
	return res.StatusCode, res.Header.Get("Content-Type"), buf.String()
}

// TestAcessoPERM37AppEVoz prova os canais «app» e «voz» em compat, sombra e ativo: conferência na entrada antes de chamar o provedor
// (contador falso = 0), sem criar conversa nem gastar teto, além da hierarquia grupo/pessoa e da chave geral da empresa.
func TestAcessoPERM37AppEVoz(t *testing.T) {
	h := setup(t)
	l := &llmFalso{roteiro: func(_ int, req map[string]any) string {
		if b, _ := json.Marshal(req["tools"]); strings.Contains(string(b), "traduzir_comandos") {
			return respFerramenta("traduzir_comandos", map[string]any{"comandos": []map[string]any{{"acao": "resumo"}}})
		}
		return respTexto("Resumo pronto.")
	}}
	srvSTT, sttCalls := servidorSTTFalso(t, "duas caixas de arroz")
	novoAppAtendente(t, h, l, func(cfg *config.Config) {
		cfg.STTProvedor = "openai"
		cfg.STTURL = srvSTT.URL + "/v1"
		cfg.STTChave = "chave-stt-teste"
	})
	admin, email := h.empresa("PERM37 App e Voz")
	x := p22{h: h, admin: admin, tenant: tenantDe(t, h, email)}
	vend, uid := x.pessoa(t, "Vendedor37", []string{"ia.usar", "ia.agir", "vendas.orcamentos.criar", "vendas.vendas.ver", "rotas.visitar"})
	grupo := grupoDe24(t, x, uid)
	gp := "/v1/acesso/ia?sujeito_tipo=grupo&sujeito_id=" + grupo
	up := "/v1/acesso/ia?sujeito_tipo=usuario&sujeito_id=" + uid
	ep := "/v1/acesso/ia?sujeito_tipo=empresa"

	// publica negação de app e voz no grupo ainda em compat: nada muda
	publicarPerfilIAP37(t, admin, gp, map[string]any{"canais_negados": []string{"app", "voz"}})
	zerarLLM(l)
	sttCalls.Store(0)

	expect(t, vend.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "Resumo do dia"}), 200)
	if chamadasLLM(l) == 0 {
		t.Fatal("compat deveria ter chamado o LLM")
	}
	expect(t, rawPost(vend, "/v1/ia/transcrever?duracao_ms=1000", "audio/wav", wavDe("x", 0)), 200)
	if sttCalls.Load() != 1 {
		t.Fatalf("compat deveria ter chamado o STT 1 vez, chamou %d", sttCalls.Load())
	}

	// modo sombra: ainda libera, mas registra divergência de canal
	acesso.UsarBancoSombra(h.db)
	t.Cleanup(func() { acesso.UsarBancoSombra(nil) })
	x.modo(t, `{"ia":"sombra"}`)
	expect(t, vend.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "Ainda em sombra"}), 200)
	expect(t, rawPost(vend, "/v1/ia/transcrever?duracao_ms=1000", "audio/wav", wavDe("x", 0)), 200)
	if _, err := acesso.DescarregarSombra(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := contar(t, h, `SELECT count(*) FROM acesso_divergencias WHERE tenant_id = $1 AND modulo = 'ia' AND acao IN ('ia.canal:app','ia.canal:voz')`, x.tenant); n < 2 {
		t.Fatalf("sombra deveria gravar divergências de app e voz, gravou %d", n)
	}

	// modo ativo: app negado (voz liberada) -> Conversar, ConversarStream e traduzirComIA bloqueados antes do provedor
	expect(t, admin.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"stream"}}), 200)
	x.modo(t, `{"ia":"ativo"}`)
	publicarPerfilIAP37(t, admin, gp, map[string]any{"canais_negados": []string{"app"}})
	zerarLLM(l)
	sttCalls.Store(0)
	conversasAntes := contar(t, h, `SELECT count(*) FROM ia_conversas WHERE tenant_id = $1`, x.tenant)

	r := vend.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "Bloqueado no app"})
	if r.Status != 409 || !strings.Contains(string(r.Body), "canal_ia_fora_do_perfil") {
		t.Fatalf("conversar com app negado: %d %s", r.Status, r.Body)
	}
	rs := vend.do("POST", "/v1/ia/conversar/stream", map[string]any{"mensagem": "Bloqueado no stream"})
	if rs.Status != 409 || !strings.Contains(string(rs.Body), "canal_ia_fora_do_perfil") {
		t.Fatalf("conversar stream com app negado: %d %s", rs.Status, rs.Body)
	}
	rc := vend.do("POST", "/v1/ia/pedido-vivo/comando", map[string]any{"texto": "frase que o parser local nao entende de jeito nenhum", "usar_ia": true})
	if rc.Status != 409 || !strings.Contains(string(rc.Body), "canal_ia_fora_do_perfil") {
		t.Fatalf("traduzirComIA com app negado: %d %s", rc.Status, rc.Body)
	}
	if chamadasLLM(l) != 0 {
		t.Fatalf("provedor LLM chamado %d vezes com canal app negado", chamadasLLM(l))
	}
	if depois := contar(t, h, `SELECT count(*) FROM ia_conversas WHERE tenant_id = $1`, x.tenant); depois != conversasAntes {
		t.Fatalf("conversa criada mesmo com canal app negado: antes=%d depois=%d", conversasAntes, depois)
	}
	// controle positivo: voz continua liberada
	expect(t, rawPost(vend, "/v1/ia/transcrever?duracao_ms=1000", "audio/wav", wavDe("x", 0)), 200)
	if sttCalls.Load() != 1 {
		t.Fatalf("voz liberada deveria ter chamado o STT 1 vez, chamou %d", sttCalls.Load())
	}

	// agora nega voz e libera app -> Transcrever, VisitaDitada e LerArquivoPedido(audio) bloqueados com contador STT = 0
	publicarPerfilIAP37(t, admin, gp, map[string]any{"canais_negados": []string{"voz"}})
	sttCalls.Store(0)
	for _, rota := range []string{"/v1/ia/transcrever?duracao_ms=1000", "/v1/campo/visita-ditada?duracao_ms=1000", "/v1/ia/pedido-vivo/ler-arquivo?duracao_ms=1000"} {
		rv := rawPost(vend, rota, "audio/wav", wavDe("x", 0))
		if rv.Status != 409 || !strings.Contains(string(rv.Body), "canal_ia_fora_do_perfil") {
			t.Fatalf("%s com voz negada: %d %s", rota, rv.Status, rv.Body)
		}
	}
	if sttCalls.Load() != 0 {
		t.Fatalf("provedor STT chamado %d vezes com canal voz negado", sttCalls.Load())
	}
	// controle positivo: app voltou a funcionar
	zerarLLM(l)
	expect(t, vend.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "App liberado de novo"}), 200)
	if chamadasLLM(l) == 0 {
		t.Fatal("app liberado deveria ter chamado o LLM")
	}

	// ajuste individual «liga» desfaz negação de grupo papel; mas nunca vence negação da empresa
	publicarPerfilIAP37(t, admin, up, map[string]any{"canais": []string{"voz"}})
	sttCalls.Store(0)
	expect(t, rawPost(vend, "/v1/ia/transcrever?duracao_ms=1000", "audio/wav", wavDe("x", 0)), 200)
	if sttCalls.Load() != 1 {
		t.Fatal("ajuste individual deveria liberar voz negada pelo grupo papel")
	}
	publicarPerfilIAP37(t, admin, ep, map[string]any{"canais_negados": []string{"voz"}})
	sttCalls.Store(0)
	rv := rawPost(vend, "/v1/ia/transcrever?duracao_ms=1000", "audio/wav", wavDe("x", 0))
	if rv.Status != 409 || !strings.Contains(string(rv.Body), "canal_ia_fora_do_perfil") || sttCalls.Load() != 0 {
		t.Fatalf("teto da empresa deveria vencer o ajuste individual: %d %s stt=%d", rv.Status, rv.Body, sttCalls.Load())
	}
}

// TestAcessoPERM37WhatsApp prova o canal «whatsapp» no atendente WA-02: compat, ativo negado com resposta única por número e dia
// (reiniciando no dia seguinte), contador falso zero (LLM e STT), auditoria «negado», controle positivo e teto da chave da empresa.
func TestAcessoPERM37WhatsApp(t *testing.T) {
	h := setup(t)
	l := llmSimples("Resposta do Assistente pelo WhatsApp.")
	srvSTT, sttCalls := servidorSTTFalso(t, "quanto custa o arroz")
	novoAppAtendente(t, h, l, func(cfg *config.Config) {
		cfg.STTProvedor = "openai"
		cfg.STTURL = srvSTT.URL + "/v1"
		cfg.STTChave = "chave-stt-teste"
	})
	admin, email := h.empresa("PERM37 WhatsApp")
	x := p22{h: h, admin: admin, tenant: tenantDe(t, h, email)}
	liberarWhatsApp(t, admin, true)
	vend, uid := x.pessoa(t, "Zap37", []string{"ia.usar", "ia.agir", "vendas.vendas.ver"})
	grupo := grupoDe24(t, x, uid)
	gp := "/v1/acesso/ia?sujeito_tipo=grupo&sujeito_id=" + grupo
	const num = "+5571988883701"
	expect(t, vend.do("POST", "/v1/auth/celular", map[string]any{"numero": num, "senha_atual": senhaGrupoPERM20}), 200)
	expect(t, vend.do("POST", "/v1/auth/celular/verificar", map[string]any{"codigo": codigoWhatsApp(t, h, num)}), 204)
	expect(t, vend.do("PUT", "/v1/auth/celular/atendente", map[string]any{"ligado": true}), 204)

	dia1 := time.Date(2026, 12, 21, 10, 0, 0, 0, br.Fuso)
	agora := dia1
	h.app.Atendente.Agora = func() time.Time { return agora }

	// em compat, mesmo com whatsapp negado no perfil, o atendente responde chamando o provedor
	publicarPerfilIAP37(t, admin, gp, map[string]any{"canais_negados": []string{"whatsapp"}})
	zerarLLM(l)
	if resp := diz(t, h, num, "Qual o estoque?"); !strings.Contains(resp, "Resposta do Assistente") || chamadasLLM(l) == 0 {
		t.Fatalf("compat deveria chamar o LLM: resp=%q calls=%d", resp, chamadasLLM(l))
	}

	// em ativo: 1ª mensagem do dia recebe o aviso padrão, zero chamada ao LLM/STT, registra recusa e audita negado
	x.modo(t, `{"ia":"ativo"}`)
	zerarLLM(l)
	sttCalls.Store(0)
	resp1 := diz(t, h, num, "Primeira tentativa negada")
	const esperado = "O Assistente pelo WhatsApp não está liberado para o seu perfil. Fale com o administrador."
	if resp1 != esperado {
		t.Fatalf("1ª recusa no dia: veio %q, esperava %q", resp1, esperado)
	}
	if chamadasLLM(l) != 0 || sttCalls.Load() != 0 {
		t.Fatalf("provedores chamados com whatsapp negado: llm=%d stt=%d", chamadasLLM(l), sttCalls.Load())
	}
	if n := contar(t, h, `SELECT count(*) FROM whatsapp_turnos WHERE tenant_id = $1 AND user_id = $2 AND tipo = 'recusa'`, x.tenant, uid); n != 1 {
		t.Fatalf("esperava 1 turno de recusa, veio %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade = 'whatsapp_atendente' AND acao = 'negado'`, x.tenant); n != 1 {
		t.Fatalf("esperava 1 auditoria negado, veio %d", n)
	}

	// 2ª mensagem no mesmo dia (texto) e nota de voz no mesmo dia: silenciam, sem chamar LLM nem STT
	agora = dia1.Add(3 * time.Hour)
	if resp2 := diz(t, h, num, "Segunda tentativa no mesmo dia"); resp2 != "" {
		t.Fatalf("2ª recusa no mesmo dia deveria silenciar, veio %q", resp2)
	}
	h.app.WhatsApp.Limpar()
	idAudio := fmt.Sprintf("AUD37-%d", seqMsg.Add(1))
	if st := webhook(t, h, segredoWebhook, eventoAudio(jidDe(num), idAudio, 5)); st >= 300 {
		t.Fatalf("webhook audio: %d", st)
	}
	if len(h.app.WhatsApp.Enviadas()) != 0 {
		t.Fatalf("áudio recusado no mesmo dia deveria silenciar: %+v", h.app.WhatsApp.Enviadas())
	}
	if chamadasLLM(l) != 0 || sttCalls.Load() != 0 {
		t.Fatalf("provedores chamados em repetições do dia: llm=%d stt=%d", chamadasLLM(l), sttCalls.Load())
	}

	// dia seguinte (Brasília): aviso volta a sair uma única vez
	agora = time.Date(2026, 12, 22, 0, 5, 0, 0, br.Fuso)
	if respDia2 := diz(t, h, num, "Tentativa no dia seguinte"); respDia2 != esperado {
		t.Fatalf("dia seguinte deveria avisar de novo: veio %q", respDia2)
	}
	if respDia2b := diz(t, h, num, "Repetição no dia seguinte"); respDia2b != "" {
		t.Fatalf("repetição no dia seguinte deveria silenciar: veio %q", respDia2b)
	}
	if chamadasLLM(l) != 0 || sttCalls.Load() != 0 {
		t.Fatalf("provedores chamados no dia seguinte: llm=%d stt=%d", chamadasLLM(l), sttCalls.Load())
	}

	// controle positivo: perfil libera só whatsapp (bloqueia app) -> WhatsApp responde e grava canal='whatsapp' em ia_gastos; app é barrado
	publicarPerfilIAP37(t, admin, gp, map[string]any{"canais": []string{"whatsapp"}, "canais_negados": []string{}})
	zerarLLM(l)
	if respOk := diz(t, h, num, "Agora liberado"); !strings.Contains(respOk, "Resposta do Assistente") || chamadasLLM(l) == 0 {
		t.Fatalf("whatsapp liberado deveria responder: resp=%q llm=%d", respOk, chamadasLLM(l))
	}
	if n := contar(t, h, `SELECT count(*) FROM ia_gastos WHERE tenant_id = $1 AND usuario_id = $2 AND canal = 'whatsapp'`, x.tenant, uid); n == 0 {
		t.Fatal("gasto do atendente deveria registrar canal='whatsapp'")
	}
	rApp := vend.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "App segue bloqueado"})
	if rApp.Status != 409 || !strings.Contains(string(rApp.Body), "canal_ia_fora_do_perfil") {
		t.Fatalf("app deveria seguir bloqueado quando só whatsapp foi liberado: %d %s", rApp.Status, rApp.Body)
	}

	// switch da empresa desligado (ia_config.whatsapp_ligado = false) vence o perfil que libera whatsapp
	liberarWhatsApp(t, admin, false)
	zerarLLM(l)
	if respOff := diz(t, h, num, "Empresa desligou WhatsApp"); respOff != "" || chamadasLLM(l) != 0 {
		t.Fatalf("switch da empresa desligado deveria calar sem chamar LLM: resp=%q llm=%d", respOff, chamadasLLM(l))
	}
}

// TestAcessoPERM37MCP prova o canal «mcp» no perfil de IA unificado com o motor de contexto (§15/PERM-21): compat, sombra, ativo,
// rejeição imediata de chave de API e token OAuth existentes, bloqueio na criação de chave MCP (sem afetar chave de automação) e simulador.
func TestAcessoPERM37MCP(t *testing.T) {
	x := novoP22(t, "PERM37 MCP")
	vend, uid := x.pessoa(t, "Agente37", []string{"config.chaves_api", "vendas.vendas.ver", "ia.usar"})
	grupo := grupoDe24(t, x, uid)
	gp := "/v1/acesso/ia?sujeito_tipo=grupo&sujeito_id=" + grupo

	// cria chave de API e token OAuth enquanto liberado
	chave, _ := x.h.chaveMCP(t, vend, "Chave Existente 37")
	pOAuth := oauthPedido(t, vend)
	tokResp := oauthForm(vend, "/oauth/token", oauthExchange(pOAuth, oauthCode(t, vend, pOAuth)))
	expect(t, tokResp, 200)
	oauthAccess := tokResp.M()["access_token"].(string)

	// publica negação de mcp ainda em compat: chave, OAuth, criação de chave e /mcp seguem funcionando
	publicarPerfilIAP37(t, x.admin, gp, map[string]any{"canais_negados": []string{"mcp"}})
	if st, _, body := chamarMCPHTTP(t, x.h, chave, "tools/list", map[string]any{}); st != 200 {
		t.Fatalf("compat bloqueou chave no /mcp: %d %s", st, body)
	}
	if st, _, body := chamarMCPHTTP(t, x.h, oauthAccess, "tools/list", map[string]any{}); st != 200 {
		t.Fatalf("compat bloqueou OAuth no /mcp: %d %s", st, body)
	}
	expect(t, vend.do("POST", "/v1/chaves-api", map[string]any{"nome": "Chave Compat", "escopos": []string{"mcp:read"}}), 201)

	// modo sombra: ainda libera tudo, mas registra divergência de ia.canal:mcp
	acesso.UsarBancoSombra(x.h.db)
	t.Cleanup(func() { acesso.UsarBancoSombra(nil) })
	x.modo(t, `{"ia":"sombra"}`)
	if st, _, body := chamarMCPHTTP(t, x.h, chave, "tools/list", map[string]any{}); st != 200 {
		t.Fatalf("sombra bloqueou chave no /mcp: %d %s", st, body)
	}
	expect(t, vend.do("POST", "/v1/chaves-api", map[string]any{"nome": "Chave Sombra", "escopos": []string{"mcp:read"}}), 201)
	if _, err := acesso.DescarregarSombra(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := contar(t, x.h, `SELECT count(*) FROM acesso_divergencias WHERE tenant_id = $1 AND modulo = 'ia' AND acao = 'ia.canal:mcp'`, x.tenant); n == 0 {
		t.Fatal("sombra deveria gravar divergência de ia.canal:mcp")
	}

	// modo ativo (note: config continua em compat; só ia está em ativo): rejeição IMEDIATA das credenciais existentes e criação de chave
	x.modo(t, `{"ia":"ativo"}`)
	st, ct, body := chamarMCPHTTP(t, x.h, chave, "tools/list", map[string]any{})
	if st != 403 || !strings.Contains(ct, "application/problem+json") || !strings.Contains(body, "contexto_negado") {
		t.Fatalf("chave existente deveria ser recusada na hora com 403 contexto_negado: %d %s %s", st, ct, body)
	}
	stO, ctO, bodyO := chamarMCPHTTP(t, x.h, oauthAccess, "tools/list", map[string]any{})
	if stO != 403 || !strings.Contains(ctO, "application/problem+json") || !strings.Contains(bodyO, "contexto_negado") {
		t.Fatalf("OAuth existente deveria ser recusado na hora com 403 contexto_negado: %d %s %s", stO, ctO, bodyO)
	}
	// criar nova chave MCP é recusado com 403 contexto_negado; chave de automação segue permitida
	rChave := vend.do("POST", "/v1/chaves-api", map[string]any{"nome": "Chave Bloqueada", "escopos": []string{"mcp:read"}})
	if rChave.Status != 403 || !strings.Contains(string(rChave.Body), "contexto_negado") {
		t.Fatalf("criação de chave MCP deveria falhar com 403 contexto_negado: %d %s", rChave.Status, rChave.Body)
	}
	expect(t, vend.do("POST", "/v1/chaves-api", map[string]any{"nome": "Chave Automacao", "escopos": []string{"automacao"}}), 201)
	// consentimento OAuth também é recusado
	loja := vend.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"]
	rCons := vend.do("POST", "/v1/oauth/consentimento", map[string]any{"pedido": oauthPedido(t, vend), "loja_id": loja, "permitir": true})
	if rCons.Status != 403 || !strings.Contains(string(rCons.Body), "contexto_negado") {
		t.Fatalf("consentimento OAuth deveria falhar com 403 contexto_negado: %d %s", rCons.Status, rCons.Body)
	}
	// simulador concorda com o runtime
	rSim := simular29(x, map[string]any{"sujeito": map[string]any{"usuario_id": uid}, "acao": "vendas.vendas.ver", "contexto": map[string]any{"canal": "mcp"}})
	expect(t, rSim, 200)
	if rSim.M()["permitido"] != false || rSim.M()["codigo"] != "contexto_negado" {
		t.Fatalf("simulador divergiu no canal mcp: %s", rSim.Body)
	}
	// acesso web da pessoa não é afetado
	expect(t, vend.do("GET", "/v1/auth/me", nil), 200)

	// re-libera mcp no perfil: a chave existente volta a funcionar na hora e criação de chave passa
	publicarPerfilIAP37(t, x.admin, gp, map[string]any{"canais_negados": []string{}})
	if st, _, body := chamarMCPHTTP(t, x.h, chave, "tools/list", map[string]any{}); st != 200 {
		t.Fatalf("chave deveria voltar a funcionar ao liberar mcp: %d %s", st, body)
	}
	expect(t, vend.do("POST", "/v1/chaves-api", map[string]any{"nome": "Chave Liberada", "escopos": []string{"mcp:read"}}), 201)

	// unificação com §15 (PERM-21): negar mcp via contexto do grupo (config=ativo) produz o mesmo 403 contexto_negado no /mcp
	x.modo(t, `{"config":"ativo","ia":"ativo"}`)
	expect(t, x.admin.do("PUT", "/v1/acesso/grupos/"+grupo+"/contexto", map[string]any{"nega_canais": []string{"mcp"}}), 200)
	stP21, ctP21, bodyP21 := chamarMCPHTTP(t, x.h, chave, "tools/list", map[string]any{})
	if stP21 != 403 || !strings.Contains(ctP21, "application/problem+json") || !strings.Contains(bodyP21, "contexto_negado") {
		t.Fatalf("bloqueio do §15 no /mcp deveria devolver 403 contexto_negado: %d %s %s", stP21, ctP21, bodyP21)
	}
}

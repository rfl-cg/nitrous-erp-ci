package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/whatsapp/graph"
)

// WhatsApp OFICIAL (Meta, Cloud API) como segundo transporte. Tudo contra a Graph API de mentira (graph.Falso) em HTTP de verdade;
// nenhuma mensagem sai para ninguém.

const (
	oficialToken     = "e2e-meta-token"
	oficialSecret    = "segredo-do-aplicativo-meta-e2e"
	oficialVerify    = "verify-token-do-webhook-e2e"
	oficialNumero    = "100200300100"
	oficialWABA      = "900800700600"
	oficialCliente   = "5575999990101"
	oficialClienteBR = "(75) 99999-0101"
)

func setupOficial(t *testing.T, mods ...func(*config.Config)) (*harness, *graph.FalsoGraph) {
	t.Helper()
	f := graph.NovoFalso()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	h := setupCfg(t, func(c *config.Config) {
		c.PublicURL, c.AppURL = "https://api.nitrous.test", "https://app.nitrous.test"
		c.WhatsAppGraphURL = srv.URL
		c.WhatsAppGraphFalso = true // o falso é local: o cliente só conecta à própria máquina com a chave do falso
		for _, mod := range mods {
			mod(c)
		}
	})
	return h, f
}

func camposOficial(numero, token, secret string) map[string]any {
	return map[string]any{"phone_number_id": numero, "waba_id": oficialWABA, "access_token": token, "app_secret": secret, "verify_token": oficialVerify}
}

// conectarOficial conecta a conta na Central e liga o canal de WhatsApp da empresa no provedor oficial.
func conectarOficial(t *testing.T, c *client) string {
	t.Helper()
	r := c.do("POST", "/v1/integracoes/provedores/whatsapp_oficial/conexoes", map[string]any{"ambiente": "producao", "campos": camposOficial(oficialNumero, oficialToken, oficialSecret)})
	expect(t, r, 200)
	for _, segredo := range []string{oficialToken, oficialSecret, oficialVerify} {
		if strings.Contains(string(r.Body), segredo) {
			t.Fatalf("a resposta devolveu um segredo: %s", r.Body)
		}
	}
	expect(t, c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "meta_cloud", "ativo": true, "remetente": "+55 75 99999-0000"}), 200)
	return r.M()["id"].(string)
}

func webhookMeta(t *testing.T, h *harness, corpo []byte, secret string) resp {
	t.Helper()
	req, _ := http.NewRequest("POST", h.srv.URL+"/v1/publico/whatsapp/oficial", bytes.NewReader(corpo))
	req.Header.Set("Content-Type", "application/json")
	if secret != "" {
		req.Header.Set(graph.CabecalhoAssinatura, graph.Assinar(secret, corpo))
	}
	return (&client{h: h}).send(req)
}

func cargaMeta(numero string, mensagens []map[string]any, statuses []map[string]any) []byte {
	valor := map[string]any{"messaging_product": "whatsapp", "metadata": map[string]any{"display_phone_number": "557599990000", "phone_number_id": numero},
		"contacts": []map[string]any{{"profile": map[string]any{"name": "Maria Cliente"}, "wa_id": oficialCliente}}}
	if mensagens != nil {
		valor["messages"] = mensagens
	}
	if statuses != nil {
		valor["statuses"] = statuses
	}
	b, _ := json.Marshal(map[string]any{"object": "whatsapp_business_account", "entry": []map[string]any{{"id": oficialWABA, "changes": []map[string]any{{"field": "messages", "value": valor}}}}})
	return b
}

func msgMeta(id, de, texto string, quando time.Time) map[string]any {
	return map[string]any{"from": de, "id": id, "timestamp": fmt.Sprint(quando.Unix()), "type": "text", "text": map[string]any{"body": texto}}
}

func (x cenarioMsg) rodarTudo(t *testing.T) {
	t.Helper()
	for i := 0; i < 3 && x.rodar(t) > 0; i++ {
	}
}

func TestWhatsAppOficialDesligadoPorPadrao(t *testing.T) {
	h := setup(t) // sem NITROUS_WHATSAPP_GRAPH_URL: nada do oficial liga
	c, _ := h.empresa("Oficial Desligado")
	var canais []mensageria.CanalMensagem
	c.do("GET", "/v1/canais-mensagem", nil).JSON(&canais)
	for _, ca := range canais {
		for _, p := range ca.Disponiveis {
			if p == "meta_cloud" {
				t.Fatalf("o provedor oficial apareceu sem estar ligado: %+v", ca)
			}
		}
	}
	expect(t, c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "meta_cloud", "ativo": true}), 409)
	r := c.do("GET", "/v1/canais-mensagem/whatsapp/oficial", nil)
	expect(t, r, 200)
	if r.M()["disponivel"] != false || r.M()["conectada"] != false {
		t.Fatalf("estado desligado: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/canais-mensagem/whatsapp/oficial/modelos", nil), 409)
	expect(t, c.do("POST", "/v1/integracoes/provedores/whatsapp_oficial/conexoes", map[string]any{"ambiente": "producao", "campos": camposOficial(oficialNumero, oficialToken, oficialSecret)}), 409)
	// o webhook nem existe
	req, _ := http.NewRequest("GET", h.srv.URL+"/v1/publico/whatsapp/oficial?hub.mode=subscribe&hub.verify_token=x&hub.challenge=1", nil)
	if r := (&client{h: h}).send(req); r.Status != 404 {
		t.Fatalf("webhook com o oficial desligado: %d", r.Status)
	}
	// o provedor de teste segue funcionando como sempre
	x := montarMsg(t, h, "Oficial Padrão", 0)
	x.consentir(t, "75999990101", "concedido")
	x.enfileirar(t, "padrao-1", "75999990101")
	x.rodarTudo(t)
	if len(x.fake.Enviadas()) != 1 {
		t.Fatalf("o fluxo de sempre quebrou: %+v", x.fake.Enviadas())
	}
}

func TestWhatsAppOficialConexaoCifradaETestar(t *testing.T) {
	h, f := setupOficial(t)
	c, email := h.empresa("Oficial Conexao")
	// token errado: a Meta recusa e nada é guardado
	r := c.do("POST", "/v1/integracoes/provedores/whatsapp_oficial/conexoes", map[string]any{"ambiente": "producao", "campos": camposOficial(oficialNumero, "token-errado", oficialSecret)})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "token") || strings.Contains(string(r.Body), "token-errado") {
		t.Fatalf("mensagem do token inválido: %s", r.Body)
	}
	// verify token curto e id que não é número
	expect(t, c.do("POST", "/v1/integracoes/provedores/whatsapp_oficial/conexoes", map[string]any{"ambiente": "producao", "campos": map[string]any{"phone_number_id": "abc", "waba_id": oficialWABA, "access_token": oficialToken, "app_secret": oficialSecret, "verify_token": oficialVerify}}), 422)
	curto := camposOficial(oficialNumero, oficialToken, oficialSecret)
	curto["verify_token"] = "curto"
	expect(t, c.do("POST", "/v1/integracoes/provedores/whatsapp_oficial/conexoes", map[string]any{"ambiente": "producao", "campos": curto}), 422)
	if n := contar(t, h, `SELECT count(*) FROM integracoes_conexoes WHERE provedor = 'whatsapp_oficial'`); n != 0 {
		t.Fatalf("conexão com chave recusada foi guardada: %d", n)
	}

	id := conectarOficial(t, c)
	// os segredos ficam cifrados no banco (e nenhum em claro)
	rows, err := h.db.Sys.Query(context.Background(), `SELECT campo, cifrado FROM integracoes_credenciais WHERE conexao_id = $1`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	campos := 0
	for rows.Next() {
		var campo string
		var cif []byte
		if err := rows.Scan(&campo, &cif); err != nil {
			t.Fatal(err)
		}
		campos++
		for _, claro := range []string{oficialToken, oficialSecret, oficialVerify, oficialNumero} {
			if bytes.Contains(cif, []byte(claro)) {
				t.Fatalf("o campo %s está em claro", campo)
			}
		}
	}
	if campos != 5 {
		t.Fatalf("campos guardados: %d", campos)
	}
	var ext string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT ext_conta_id FROM integracoes_conexoes WHERE id = $1`, id).Scan(&ext); err != nil || ext != oficialNumero {
		t.Fatalf("ext_conta_id (o webhook acha a empresa por ele): %q %v", ext, err)
	}
	// «Testar conexão» fala com a Meta (o falso conta) e marca a conexão como boa
	antes := f.Contagem("numero")
	r = c.do("POST", "/v1/integracoes/conexoes/"+id+"/testar", nil)
	expect(t, r, 200)
	if f.Contagem("numero") != antes+1 || r.M()["estado"] != "conectada" {
		t.Fatalf("testar conexão: %s (chamadas %d→%d)", r.Body, antes, f.Contagem("numero"))
	}
	// o token venceu na Meta: o teste acusa e a conexão fica com erro
	f.Token = "outro-token"
	r = c.do("POST", "/v1/integracoes/conexoes/"+id+"/testar", nil)
	expect(t, r, 200)
	if r.M()["estado"] != "erro" || strings.Contains(string(r.Body), oficialToken) {
		t.Fatalf("token vencido: %s", r.Body)
	}
	f.Token = oficialToken
	// o mesmo número não conecta em duas empresas
	c2, _ := h.empresa("Oficial Outra")
	expect(t, c2.do("POST", "/v1/integracoes/provedores/whatsapp_oficial/conexoes", map[string]any{"ambiente": "producao", "campos": camposOficial(oficialNumero, oficialToken, oficialSecret)}), 409)
	// a outra empresa não vê nada da primeira
	r = c2.do("GET", "/v1/canais-mensagem/whatsapp/oficial", nil)
	expect(t, r, 200)
	if r.M()["conectada"] != false || r.M()["numero_id"] != "" {
		t.Fatalf("isolamento: %s", r.Body)
	}
	_ = email
}

func TestWhatsAppOficialJanelaModeloECategoria(t *testing.T) {
	h, f := setupOficial(t)
	x := montarMsg(t, h, "Oficial Envio", 0)
	conectarOficial(t, x.c)
	r := x.c.do("GET", "/v1/canais-mensagem/whatsapp/oficial", nil)
	expect(t, r, 200)
	if r.M()["disponivel"] != true || r.M()["conectada"] != true || r.M()["em_uso"] != true || r.M()["numero_id"] != oficialNumero ||
		r.M()["webhook_url"] != "https://api.nitrous.test/v1/publico/whatsapp/oficial?pid="+oficialNumero || r.M()["janela_horas"].(float64) != 24 {
		t.Fatalf("estado: %s", r.Body)
	}
	// modelos da conta, com o que falta para enviar
	var modelos []mensageria.ModeloOficial
	r = x.c.do("GET", "/v1/canais-mensagem/whatsapp/oficial/modelos", nil)
	expect(t, r, 200)
	r.JSON(&modelos)
	if len(modelos) != 4 || modelos[0].Nome != "pedido_enviado" || modelos[0].NumVariaveis != 2 || !modelos[0].Aprovado || modelos[0].Categoria != "utility" ||
		!modelos[1].ExigeDocumento || modelos[3].Aprovado {
		t.Fatalf("modelos: %+v", modelos)
	}

	// 1. texto livre FORA da janela: erro claro, nada enfileirado, nada chega à Meta
	r = x.c.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialClienteBR, "texto": "Oi, tudo bem?"})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "24 h") || !strings.Contains(string(r.Body), "modelo") {
		t.Fatalf("o erro precisa explicar a janela e o modelo: %s", r.Body)
	}
	if contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1`, x.tenant) != 0 || len(f.Enviadas()) != 0 {
		t.Fatal("texto fora da janela foi enfileirado ou enviado")
	}
	// a automação (sem modelo) fica «bloqueada» na fila, visível, e não chega à Meta
	x.consentir(t, "75999990101", "concedido")
	m := x.enfileirar(t, "auto-fora-janela", "75999990101")
	if m.Estado != "bloqueada" || !strings.Contains(m.Erro, "modelo aprovado") || m.Categoria != "service" {
		t.Fatalf("automação fora da janela: %+v", m)
	}
	x.rodarTudo(t)
	if len(f.Enviadas()) != 0 {
		t.Fatal("automação fora da janela chegou à Meta")
	}

	// 2. modelo: validações antes de enfileirar
	envia := func(corpo map[string]any) resp {
		corpo["contato"] = oficialClienteBR
		return x.c.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", corpo)
	}
	expect(t, envia(map[string]any{"modelo": "nao_existe", "variaveis": []string{"a"}}), 422)
	expect(t, envia(map[string]any{"modelo": "em_analise"}), 422)                                                    // não aprovado
	expect(t, envia(map[string]any{"modelo": "pedido_enviado", "variaveis": []string{"Maria"}}), 422)                // faltou variável
	expect(t, envia(map[string]any{"modelo": "pedido_pdf", "variaveis": []string{"Maria"}}), 422)                    // exige documento
	expect(t, envia(map[string]any{"modelo": "pedido_enviado", "texto": "x", "variaveis": []string{"a", "b"}}), 422) // texto e modelo juntos
	expect(t, envia(map[string]any{}), 422)

	// 3. modelo fora da janela: precisa de consentimento (finalidade cliente) e sai com a categoria do modelo
	semConsent := func() resp {
		r := x.c.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": "(75) 99999-0202", "modelo": "pedido_enviado", "variaveis": []string{"João", "1234"}, "chave": "sc"})
		expect(t, r, 201)
		return r
	}()
	if semConsent.M()["estado"] != "bloqueada" || semConsent.M()["categoria"] != "utility" {
		t.Fatalf("modelo sem consentimento: %s", semConsent.Body)
	}
	r = envia(map[string]any{"modelo": "pedido_enviado", "variaveis": []string{"Maria", "1234"}, "chave": "m1"})
	expect(t, r, 201)
	if r.M()["estado"] != "pendente" || r.M()["finalidade"] != "cliente" || r.M()["categoria"] != "utility" {
		t.Fatalf("modelo com consentimento: %s", r.Body)
	}
	expect(t, envia(map[string]any{"modelo": "pedido_enviado", "variaveis": []string{"Maria", "1234"}, "chave": "m1"}), 201) // mesma chave: não duplica
	r = envia(map[string]any{"modelo": "oferta_natal", "variaveis": []string{"Maria"}, "chave": "m2"})
	expect(t, r, 201)
	if r.M()["categoria"] != "marketing" {
		t.Fatalf("categoria de marketing: %s", r.Body)
	}
	x.rodarTudo(t)
	env := f.Enviadas()
	if len(env) != 2 || env[0].Tipo != "template" || env[0].Modelo != "pedido_enviado" || env[0].Idioma != "pt_BR" || strings.Join(env[0].Variaveis, "|") != "Maria|1234" ||
		env[0].Para != oficialCliente || env[0].Token != oficialToken || env[1].Modelo != "oferta_natal" {
		t.Fatalf("o que a Meta recebeu: %+v", env)
	}
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND estado = 'enviada' AND categoria IN ('utility', 'marketing') AND modelo_nome <> ''`, x.tenant); n != 2 {
		t.Fatalf("categoria e modelo gravados na fila: %d", n)
	}
	// a conversa mostra o texto já preenchido
	pg := conversasDe(t, x.c, "")
	if pg.Total < 1 {
		t.Fatal("o envio não abriu a conversa")
	}
	var prev bool
	for _, cv := range pg.Items {
		prev = prev || strings.Contains(cv.Previa, "Maria") || strings.Contains(cv.Previa, "Natal")
	}
	if !prev {
		t.Fatalf("a conversa deveria mostrar o modelo preenchido: %+v", pg.Items)
	}

	// 4. o cliente escreve (webhook assinado): abre a janela; texto livre passa e é de categoria «service»
	expect(t, webhookMeta(t, h, cargaMeta(oficialNumero, []map[string]any{msgMeta("wamid.in1", oficialCliente, "Quero 2 caixas", time.Now())}, nil), oficialSecret), 200)
	f.AbrirJanela(oficialCliente)
	r = x.c.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialClienteBR, "texto": "Separo agora!", "chave": "livre"})
	expect(t, r, 201)
	if r.M()["finalidade"] != "resposta" || r.M()["categoria"] != "service" {
		t.Fatalf("texto livre na janela: %s", r.Body)
	}
	x.rodarTudo(t)
	env = f.Enviadas()
	if len(env) != 3 || env[2].Tipo != "text" || env[2].Texto != "Separo agora!" {
		t.Fatalf("texto livre na Meta: %+v", env)
	}
	// o recibo da Meta avança o estado e corrige a categoria cobrada
	var idExt string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id_externo FROM msg_outbox WHERE tenant_id = $1 AND chave_idempotencia = 'oficial:livre'`, x.tenant).Scan(&idExt); err != nil || idExt != env[2].ID {
		t.Fatalf("id externo: %q %v", idExt, err)
	}
	recibo := func(status, categoria string) {
		st := map[string]any{"id": idExt, "status": status, "timestamp": fmt.Sprint(time.Now().Unix()), "recipient_id": oficialCliente}
		if categoria != "" {
			st["pricing"] = map[string]any{"billable": true, "pricing_model": "CBP", "category": categoria}
		}
		expect(t, webhookMeta(t, h, cargaMeta(oficialNumero, nil, []map[string]any{st}), oficialSecret), 200)
	}
	recibo("sent", "")
	recibo("delivered", "service")
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE id_externo = $1 AND estado = 'entregue'`, idExt); n != 1 {
		t.Fatal("recibo de entrega")
	}
	recibo("read", "utility") // a Meta decidiu outra categoria: vale a dela
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE id_externo = $1 AND estado = 'lida' AND categoria = 'utility'`, idExt); n != 1 {
		t.Fatal("recibo de leitura e categoria da Meta")
	}
	recibo("delivered", "") // recibo atrasado não volta o estado
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE id_externo = $1 AND estado = 'lida'`, idExt); n != 1 {
		t.Fatal("o estado só avança")
	}

	// 5. a janela fecha entre o pedido e o envio: o envio confere de novo e barra
	r = x.c.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialClienteBR, "texto": "Outra", "chave": "livre2"})
	expect(t, r, 201)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_conversas SET ultima_entrada_em = now() - interval '25 hours' WHERE tenant_id = $1`, x.tenant); err != nil {
		t.Fatal(err)
	}
	x.rodarTudo(t)
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND chave_idempotencia = 'oficial:livre2' AND estado = 'bloqueada'`, x.tenant); n != 1 || len(f.Enviadas()) != 3 {
		t.Fatalf("janela fechada no envio: bloqueadas=%d enviadas=%d", n, len(f.Enviadas()))
	}
	// a Meta recusando por fora da janela (relógio dela diferente) vira erro definitivo com a frase certa
	f.FecharJanela(oficialCliente)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_conversas SET ultima_entrada_em = now() WHERE tenant_id = $1`, x.tenant); err != nil {
		t.Fatal(err)
	}
	r = x.c.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialClienteBR, "texto": "Terceira", "chave": "livre3"})
	expect(t, r, 201)
	x.rodarTudo(t)
	var estado, erro string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT estado, erro FROM msg_outbox WHERE tenant_id = $1 AND chave_idempotencia = 'oficial:livre3'`, x.tenant).Scan(&estado, &erro); err != nil ||
		estado != "morta" || !strings.Contains(erro, "fora_da_janela") || strings.Contains(erro, oficialToken) {
		t.Fatalf("recusa da Meta fora da janela: %s %s %v", estado, erro, err)
	}
}

func TestWhatsAppOficialTrocaDeProvedorEPermissao(t *testing.T) {
	h, f := setupOficial(t)
	x := montarMsg(t, h, "Oficial Troca", 0) // o canal começa no provedor de teste
	conectarOficial(t, x.c)                  // liga o oficial
	f.AbrirJanela(oficialCliente)
	x.consentir(t, "75999990101", "concedido")
	// volta ao provedor anterior: o oficial para de receber e o fluxo de sempre segue
	expect(t, x.c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": true}), 200)
	r := x.c.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialClienteBR, "texto": "x"})
	expect(t, r, 409)
	x.enfileirar(t, "troca-1", "75999990101")
	x.rodarTudo(t)
	if len(x.fake.Enviadas()) != 1 || len(f.Enviadas()) != 0 {
		t.Fatalf("troca de provedor: fake=%d meta=%d", len(x.fake.Enviadas()), len(f.Enviadas()))
	}
	// webhook do oficial com o canal em outro provedor: ignorado
	expect(t, webhookMeta(t, h, cargaMeta(oficialNumero, []map[string]any{msgMeta("wamid.ignorada", oficialCliente, "oi", time.Now())}, nil), oficialSecret), 200)
	if n := contar(t, h, `SELECT count(*) FROM msg_conversa_msgs WHERE direcao = 'entrada' AND id_externo = 'wamid.ignorada'`); n != 0 {
		t.Fatal("aviso da Meta gravado com o canal em outro provedor")
	}
	// quem só vê (config.canais.ver) lê o estado e os modelos, mas não envia
	expect(t, x.c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "meta_cloud", "ativo": true}), 200)
	ver, _ := usuarioComPerms(t, h, x.c, "So Ve", "sove@nitrous.test", []string{"config.canais.ver"})
	expect(t, ver.do("GET", "/v1/canais-mensagem/whatsapp/oficial", nil), 200)
	expect(t, ver.do("GET", "/v1/canais-mensagem/whatsapp/oficial/modelos", nil), 200)
	expect(t, ver.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialClienteBR, "modelo": "pedido_enviado", "variaveis": []string{"a", "b"}}), 403)
	nada, _ := usuarioComPerms(t, h, x.c, "Sem Nada", "semnada@nitrous.test", []string{"vendas.vendas.ver"})
	expect(t, nada.do("GET", "/v1/canais-mensagem/whatsapp/oficial", nil), 403)
	expect(t, nada.do("GET", "/v1/canais-mensagem/whatsapp/oficial/modelos", nil), 403)
}

func TestWhatsAppOficialWebhookVerificacao(t *testing.T) {
	h, _ := setupOficial(t)
	c, _ := h.empresa("Oficial Verifica")
	conectarOficial(t, c)
	get := func(q url.Values) resp {
		req, _ := http.NewRequest("GET", h.srv.URL+"/v1/publico/whatsapp/oficial?"+q.Encode(), nil)
		return (&client{h: h}).send(req)
	}
	ok := url.Values{"pid": {oficialNumero}, "hub.mode": {"subscribe"}, "hub.verify_token": {oficialVerify}, "hub.challenge": {"1158201444"}}
	r := get(ok)
	if r.Status != 200 || string(r.Body) != "1158201444" || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("verificação válida: %d %q %s", r.Status, r.Body, r.Header.Get("Content-Type"))
	}
	mude := func(k, v string) url.Values {
		q := url.Values{}
		for kk, vv := range ok {
			q[kk] = vv
		}
		if v == "" {
			q.Del(k)
		} else {
			q.Set(k, v)
		}
		return q
	}
	for nome, q := range map[string]url.Values{
		"token errado":     mude("hub.verify_token", "outro-token-qualquer"),
		"sem token":        mude("hub.verify_token", ""),
		"modo errado":      mude("hub.mode", "unsubscribe"),
		"número de outro":  mude("pid", "999999999999"),
		"sem número":       mude("pid", ""),
		"desafio com lixo": mude("hub.challenge", "<script>alert(1)</script>"),
		"sem desafio":      mude("hub.challenge", ""),
	} {
		if r := get(q); r.Status != 403 || strings.Contains(string(r.Body), "script") {
			t.Fatalf("%s: %d %s", nome, r.Status, r.Body)
		}
	}
}

func TestWhatsAppOficialWebhookAssinaturaERepeticao(t *testing.T) {
	h, f := setupOficial(t)
	x := montarMsg(t, h, "Oficial Webhook", 0)
	conectarOficial(t, x.c)
	// uma segunda empresa, com número e segredo PRÓPRIOS (o falso conhece os dois números): o aviso de uma não vale para a outra
	const numeroB, segredoB = "100200300999", "segredo-da-empresa-b-meta"
	f.AdicionarNumero(numeroB, "900800700999")
	y := montarMsg(t, h, "Oficial Webhook B", 0)
	rb := y.c.do("POST", "/v1/integracoes/provedores/whatsapp_oficial/conexoes", map[string]any{"ambiente": "producao", "campos": map[string]any{"phone_number_id": numeroB, "waba_id": "900800700999", "access_token": oficialToken, "app_secret": segredoB, "verify_token": oficialVerify}})
	expect(t, rb, 200)
	expect(t, y.c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "meta_cloud", "ativo": true}), 200)
	agora := time.Now()
	corpo := cargaMeta(oficialNumero, []map[string]any{msgMeta("wamid.a1", oficialCliente, "Preciso de um orçamento", agora)}, nil)

	// sem assinatura, assinatura errada, formato errado e segredo de outro: nada é gravado
	req := func(cab string) resp {
		rq, _ := http.NewRequest("POST", h.srv.URL+"/v1/publico/whatsapp/oficial", bytes.NewReader(corpo))
		rq.Header.Set("Content-Type", "application/json")
		if cab != "" {
			rq.Header.Set(graph.CabecalhoAssinatura, cab)
		}
		return (&client{h: h}).send(rq)
	}
	valida := graph.Assinar(oficialSecret, corpo)
	for nome, cab := range map[string]string{
		"sem cabeçalho":    "",
		"segredo errado":   graph.Assinar("segredo-de-outra-empresa", corpo),
		"sem sha256=":      strings.TrimPrefix(valida, "sha256="),
		"hex inválido":     "sha256=zzzz",
		"outro corpo":      graph.Assinar(oficialSecret, append(append([]byte{}, corpo...), ' ')),
		"prefixo trocado":  "sha1=" + strings.TrimPrefix(valida, "sha256="),
		"só o prefixo":     "sha256=",
		"maiúscula quebra": "SHA256=" + strings.TrimPrefix(valida, "sha256="),
	} {
		// mesma resposta de um número desconhecido (200): quem manda aviso falso não descobre quais números existem
		if r := req(cab); r.Status != 200 {
			t.Fatalf("%s: esperava 200 sem gravar nada, veio %d", nome, r.Status)
		}
	}
	if n := contar(t, h, `SELECT count(*) FROM msg_conversas WHERE tenant_id = $1`, x.tenant); n != 0 {
		t.Fatalf("aviso recusado criou conversa: %d", n)
	}

	// assinatura certa: a mensagem entra na MESMA caixa de conversas do provedor de QR
	if r := req(valida); r.Status != 200 {
		t.Fatalf("assinatura válida: %d %s", r.Status, r.Body)
	}
	pg := conversasDe(t, x.c, "")
	if pg.Total != 1 || pg.Items[0].Contato != oficialCliente || pg.Items[0].Nome != "Maria Cliente" || pg.Items[0].NaoLidas != 1 || pg.Items[0].JanelaAte == nil || pg.Items[0].Previa != "Preciso de um orçamento" {
		t.Fatalf("conversa: %+v", pg)
	}
	// repetição do MESMO aviso (a Meta reenvia, ou alguém grava e reenvia): uma mensagem só
	for i := 0; i < 3; i++ {
		if r := req(valida); r.Status != 200 {
			t.Fatalf("repetição %d: %d", i, r.Status)
		}
	}
	if n := contar(t, h, `SELECT count(*) FROM msg_conversa_msgs WHERE tenant_id = $1 AND direcao = 'entrada'`, x.tenant); n != 1 {
		t.Fatalf("a repetição duplicou a mensagem: %d", n)
	}
	if pg = conversasDe(t, x.c, ""); pg.Items[0].NaoLidas != 1 {
		t.Fatalf("a repetição subiu o contador de não lidas: %+v", pg.Items[0])
	}
	// entre empresas: aviso do número de A assinado com o segredo de B (e o contrário) não grava nada em nenhuma das duas
	cruzado := cargaMeta(oficialNumero, []map[string]any{msgMeta("wamid.cruz1", oficialCliente, "forjada para A", agora)}, nil)
	expect(t, webhookMeta(t, h, cruzado, segredoB), 200)
	cruzadoB := cargaMeta(numeroB, []map[string]any{msgMeta("wamid.cruz2", oficialCliente, "forjada para B", agora)}, nil)
	expect(t, webhookMeta(t, h, cruzadoB, oficialSecret), 200)
	if n := contar(t, h, `SELECT count(*) FROM msg_conversa_msgs WHERE id_externo IN ('wamid.cruz1', 'wamid.cruz2')`); n != 0 {
		t.Fatalf("aviso assinado com o segredo de outra empresa foi gravado: %d", n)
	}
	// e com o segredo certo, cada aviso cai só na própria empresa
	expect(t, webhookMeta(t, h, cargaMeta(numeroB, []map[string]any{msgMeta("wamid.b1", oficialCliente, "oi, sou da B", agora)}, nil), segredoB), 200)
	if n := contar(t, h, `SELECT count(*) FROM msg_conversa_msgs WHERE tenant_id = $1 AND id_externo = 'wamid.b1'`, y.tenant); n != 1 {
		t.Fatalf("aviso certo não entrou na empresa B: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM msg_conversa_msgs WHERE tenant_id = $1 AND id_externo = 'wamid.b1'`, x.tenant); n != 0 {
		t.Fatal("aviso da B apareceu na A")
	}
	// aviso velho (mais de 24 h) não vira conversa nova nem reabre a janela
	velho := cargaMeta(oficialNumero, []map[string]any{msgMeta("wamid.velha", "5511999990000", "mensagem antiga", agora.Add(-48*time.Hour))}, nil)
	expect(t, webhookMeta(t, h, velho, oficialSecret), 200)
	if n := contar(t, h, `SELECT count(*) FROM msg_conversas WHERE tenant_id = $1`, x.tenant); n != 1 {
		t.Fatalf("aviso velho criou conversa: %d", n)
	}
	// número que não é de ninguém: ignorado (200), sem revelar nada e sem gravar
	desc := cargaMeta("555000111222", []map[string]any{msgMeta("wamid.desc", oficialCliente, "oi", agora)}, nil)
	expect(t, webhookMeta(t, h, desc, oficialSecret), 200)
	if n := contar(t, h, `SELECT count(*) FROM msg_conversa_msgs WHERE id_externo = 'wamid.desc'`); n != 0 {
		t.Fatal("aviso de número desconhecido foi gravado")
	}
	// corpo que não é do WhatsApp, e JSON inválido: nada acontece
	expect(t, webhookMeta(t, h, []byte(`{"object":"page","entry":[]}`), oficialSecret), 200)
	expect(t, webhookMeta(t, h, []byte(`isto não é json`), oficialSecret), 200)
	// celular sem o nono dígito (a Meta ainda manda assim) cai na mesma conversa
	sem9 := cargaMeta(oficialNumero, []map[string]any{msgMeta("wamid.sem9", "557599990101", "sou eu de novo", agora)}, nil)
	expect(t, webhookMeta(t, h, sem9, oficialSecret), 200)
	if pg = conversasDe(t, x.c, ""); pg.Total != 1 || pg.Items[0].NaoLidas != 2 {
		t.Fatalf("o número sem nono dígito abriu outra conversa: %+v", pg)
	}
	// opt-out por «SAIR» pelo mesmo caminho da Evolution
	x.consentir(t, "75999990101", "concedido")
	sair := cargaMeta(oficialNumero, []map[string]any{msgMeta("wamid.sair", oficialCliente, "SAIR", agora)}, nil)
	expect(t, webhookMeta(t, h, sair, oficialSecret), 200)
	if ok, err := h.app.Mensageria.ContatoSaiu(x.ctx, "whatsapp", oficialCliente); err != nil || !ok {
		t.Fatalf("SAIR não revogou o consentimento: %v %v", ok, err)
	}
}

func TestWhatsAppOficialMCPLeituras(t *testing.T) {
	h, _ := setupOficial(t)
	x := montarMsg(t, h, "Oficial MCP", 0)
	conectarOficial(t, x.c)
	s := h.sessaoMCP(t, x.c, "mcp:read")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_modelos_whatsapp_oficial", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), "pedido_enviado") || strings.Contains(textoMCP(res), oficialToken) {
		t.Fatalf("listar_modelos_whatsapp_oficial: %v %s", err, textoMCP(res))
	}
	res, err = s.CallTool(context.Background(), &mcp.CallToolParams{Name: "estado_whatsapp_oficial", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"conectada":true`) || strings.Contains(textoMCP(res), oficialSecret) || strings.Contains(textoMCP(res), oficialVerify) {
		t.Fatalf("estado_whatsapp_oficial: %v %s", err, textoMCP(res))
	}
}

// F1: a empresa com DOIS números ativos: o aviso confere com o segredo do número que o recebeu e o envio sai do número do canal.
func TestWhatsAppOficialDoisNumerosNaMesmaEmpresa(t *testing.T) {
	h, f := setupOficial(t)
	x := montarMsg(t, h, "Oficial Dois Numeros", 0)
	const numero2, segredo2, waba2 = "100200300222", "segredo-do-segundo-numero-meta", "900800700222"
	f.AdicionarNumero(numero2, waba2)
	conectarOficial(t, x.c) // número 1, o mais antigo
	expect(t, x.c.do("POST", "/v1/integracoes/provedores/whatsapp_oficial/conexoes", map[string]any{"ambiente": "producao", "campos": map[string]any{"phone_number_id": numero2, "waba_id": waba2, "access_token": oficialToken, "app_secret": segredo2, "verify_token": oficialVerify}}), 200)
	agora := time.Now()
	// o aviso do número 2 só vale com o segredo do número 2
	expect(t, webhookMeta(t, h, cargaMeta(numero2, []map[string]any{msgMeta("wamid.n2err", oficialCliente, "segredo do 1", agora)}, nil), oficialSecret), 200)
	if n := contar(t, h, `SELECT count(*) FROM msg_conversa_msgs WHERE id_externo = 'wamid.n2err'`); n != 0 {
		t.Fatal("o segredo do número 1 valeu para o número 2")
	}
	expect(t, webhookMeta(t, h, cargaMeta(numero2, []map[string]any{msgMeta("wamid.n2ok", oficialCliente, "segredo do 2", agora)}, nil), segredo2), 200)
	expect(t, webhookMeta(t, h, cargaMeta(oficialNumero, []map[string]any{msgMeta("wamid.n1ok", "5575988880000", "segredo do 1", agora)}, nil), oficialSecret), 200)
	if n := contar(t, h, `SELECT count(*) FROM msg_conversa_msgs WHERE tenant_id = $1 AND id_externo IN ('wamid.n2ok', 'wamid.n1ok')`, x.tenant); n != 2 {
		t.Fatalf("os dois números deveriam receber: %d", n)
	}
	// verificação GET também pelo número (token igual nos dois: o que muda é a empresa achada pelo pid)
	req, _ := http.NewRequest("GET", h.srv.URL+"/v1/publico/whatsapp/oficial?pid="+numero2+"&hub.mode=subscribe&hub.verify_token="+oficialVerify+"&hub.challenge=77", nil)
	if r := (&client{h: h}).send(req); r.Status != 200 || string(r.Body) != "77" {
		t.Fatalf("verificação do número 2: %d %s", r.Status, r.Body)
	}
	// envio: o canal escolhe o número pelo remetente (phone_number_id); sem isso usa o mais antigo
	f.AbrirJanela(oficialCliente)
	enviarCom := func(remetente, chave string) graph.FalsoEnviada {
		expect(t, x.c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "meta_cloud", "ativo": true, "remetente": remetente}), 200)
		expect(t, x.c.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialClienteBR, "texto": "Oi " + chave, "chave": chave}), 201)
		x.rodarTudo(t)
		env := f.Enviadas()
		return env[len(env)-1]
	}
	if e := enviarCom(numero2, "do-2"); e.De != numero2 {
		t.Fatalf("remetente = número 2, mas saiu de %s", e.De)
	}
	if e := enviarCom("+55 75 99999-0000", "do-1"); e.De != oficialNumero {
		t.Fatalf("remetente de exibição cai no número mais antigo, mas saiu de %s", e.De)
	}
	if e := enviarCom(oficialNumero, "do-1b"); e.De != oficialNumero {
		t.Fatalf("remetente = número 1, mas saiu de %s", e.De)
	}
	// remetente numérico sem conexão: não cai no número mais antigo, a mensagem morre com sem_conexao e nada sai
	antes := len(f.Enviadas())
	expect(t, x.c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "meta_cloud", "ativo": true, "remetente": "100200300555"}), 200)
	expect(t, x.c.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialClienteBR, "texto": "Sem número", "chave": "sem-conexao"}), 201)
	x.rodarTudo(t)
	var estado, erro string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT estado, erro FROM msg_outbox WHERE tenant_id = $1 AND chave_idempotencia = 'oficial:sem-conexao'`, x.tenant).Scan(&estado, &erro); err != nil || estado != "morta" || !strings.Contains(erro, "sem_conexao") || len(f.Enviadas()) != antes {
		t.Fatalf("remetente numérico sem conexão: %s %s enviadas=%d→%d %v", estado, erro, antes, len(f.Enviadas()), err)
	}
	r := x.c.do("GET", "/v1/canais-mensagem/whatsapp/oficial/modelos", nil)
	expect(t, r, 409) // idem para os modelos: não consulta a conta de outro número
}

// F4: o papel sys (que acha a empresa pelo número) lê só as 5 colunas liberadas da migration 1750, e só das conexões do WhatsApp oficial.
func TestWhatsAppOficialPapelSysLeSoOQueDeve(t *testing.T) {
	h, _ := setupOficial(t)
	x := montarMsg(t, h, "Oficial Papel Sys", 0)
	conectarOficial(t, x.c)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO integracoes_conexoes (id, tenant_id, provedor, apelido, ext_conta_id, ambiente, estado) VALUES ($1, $2, 'jadlog', 'outra', 'jad-1', 'producao', 'conectada')`, uuid.New(), x.tenant); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, coluna := range []string{"config", "apelido", "ambiente", "escopos", "ultima_sync_em", "created_by", "created_at"} {
		var n int
		if err := h.api.Sys.QueryRow(ctx, `SELECT count(`+coluna+`) FROM integracoes_conexoes`).Scan(&n); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Fatalf("o papel sys não pode ler a coluna %s: %v", coluna, err)
		}
	}
	var n int
	if err := h.api.Sys.QueryRow(ctx, `SELECT count(*) FROM integracoes_conexoes WHERE provedor <> 'whatsapp_oficial'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("o papel sys não pode ver conexões de outro provedor: %d %v", n, err)
	}
	if err := h.api.Sys.QueryRow(ctx, `SELECT count(*) FROM integracoes_conexoes WHERE provedor = 'whatsapp_oficial'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("o papel sys deve achar a conexão do número: %d %v", n, err)
	}
	// as credenciais cifradas continuam fechadas
	if err := h.api.Sys.QueryRow(ctx, `SELECT count(*) FROM integracoes_credenciais`).Scan(&n); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("o papel sys não pode ler as credenciais: %v", err)
	}
}

// Um POST só olha os primeiros mensageria.MaxNumerosPorAviso números diferentes: o resto do corpo não vira consulta ao banco.
func TestWhatsAppOficialWebhookTetoDeNumerosPorAviso(t *testing.T) {
	h, _ := setupOficial(t)
	x := montarMsg(t, h, "Oficial Teto", 0)
	conectarOficial(t, x.c)
	agora := time.Now()
	carga := func(id string, antes, depois int) []byte {
		var entradas []map[string]any
		mudanca := func(pid, wamid string) map[string]any {
			return map[string]any{"field": "messages", "value": map[string]any{"messaging_product": "whatsapp", "metadata": map[string]any{"phone_number_id": pid},
				"contacts": []map[string]any{{"profile": map[string]any{"name": "Maria"}, "wa_id": oficialCliente}}, "messages": []map[string]any{msgMeta(wamid, oficialCliente, "oi", agora)}}}
		}
		for i := 0; i < antes; i++ {
			entradas = append(entradas, map[string]any{"id": oficialWABA, "changes": []map[string]any{mudanca(fmt.Sprintf("7770000%05d", i), fmt.Sprintf("wamid.lixo-a%d", i))}})
		}
		entradas = append(entradas, map[string]any{"id": oficialWABA, "changes": []map[string]any{mudanca(oficialNumero, id)}})
		for i := 0; i < depois; i++ {
			entradas = append(entradas, map[string]any{"id": oficialWABA, "changes": []map[string]any{mudanca(fmt.Sprintf("8880000%05d", i), fmt.Sprintf("wamid.lixo-d%d", i))}})
		}
		b, _ := json.Marshal(map[string]any{"object": "whatsapp_business_account", "entry": entradas})
		return b
	}
	// o número de verdade depois de 30 números inventados: passou do teto, nada é gravado
	expect(t, webhookMeta(t, h, carga("wamid.teto-fora", 30, 0), oficialSecret), 200)
	if n := contar(t, h, `SELECT count(*) FROM msg_conversa_msgs WHERE id_externo = 'wamid.teto-fora'`); n != 0 {
		t.Fatal("número além do teto foi processado")
	}
	// no começo do corpo, com muitos números inventados depois: entra normalmente
	expect(t, webhookMeta(t, h, carga("wamid.teto-dentro", 0, 30), oficialSecret), 200)
	if n := contar(t, h, `SELECT count(*) FROM msg_conversa_msgs WHERE id_externo = 'wamid.teto-dentro'`); n != 1 {
		t.Fatalf("número dentro do teto deveria entrar: %d", n)
	}
}

// WA-T1: enviar modelo aprovado de dentro da conversa: sinalização na conversa, permissão de quem só responde conversas,
// proteção de webhook_url/numero_id, janela de 24 h, consentimento e silêncio da IA após envio humano.
func TestWhatsAppOficialConversaModeloPermissoes(t *testing.T) {
	h, f := setupOficial(t)
	x := montarMsg(t, h, "Oficial WA-T1", 0)
	conectarOficial(t, x.c)

	// cliente escreve -> cria conversa com whatsapp_oficial=true e janela aberta
	expect(t, webhookMeta(t, h, cargaMeta(oficialNumero, []map[string]any{msgMeta("wamid.wat1-1", oficialCliente, "Oi, quero saber do meu pedido", time.Now())}, nil), oficialSecret), 200)
	pg := conversasDe(t, x.c, "")
	if pg.Total != 1 || !pg.Items[0].WhatsAppOficial {
		t.Fatalf("conversa oficial esperada: %+v", pg)
	}
	convID := pg.Items[0].ID.String()
	var det mensageria.ConversaContatoDetalhe
	x.c.do("GET", "/v1/conversas/"+convID, nil).JSON(&det)
	if !det.WhatsAppOficial || det.JanelaAte == nil {
		t.Fatalf("detalhe da conversa oficial: %+v", det)
	}

	// quem só vê conversas (conversas.ver) não consulta estado/modelos nem envia
	soVer, _ := usuarioComPerms(t, h, x.c, "SoVerConv", "soverconv@nitrous.test", []string{"conversas.ver"})
	expect(t, soVer.do("GET", "/v1/canais-mensagem/whatsapp/oficial", nil), 403)
	expect(t, soVer.do("GET", "/v1/canais-mensagem/whatsapp/oficial/modelos", nil), 403)
	expect(t, soVer.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialClienteBR, "modelo": "pedido_enviado", "variaveis": []string{"Maria", "10"}}), 403)

	// atendente (conversas.ver + conversas.responder, sem config.canais): vê em_uso e modelos, mas não vê numero_id nem webhook_url
	atend, _ := usuarioComPerms(t, h, x.c, "Atendente", "atendente@nitrous.test", []string{"conversas.ver", "conversas.responder"})
	r := atend.do("GET", "/v1/canais-mensagem/whatsapp/oficial", nil)
	expect(t, r, 200)
	if r.M()["em_uso"] != true || r.M()["conectada"] != true || r.M()["numero_id"] != "" || r.M()["webhook_url"] != "" {
		t.Fatalf("estado para atendente (não pode vazar numero_id/webhook_url): %s", r.Body)
	}
	expect(t, atend.do("GET", "/v1/canais-mensagem/whatsapp/oficial/modelos", nil), 200)

	// dentro da janela: modelo sai como resposta mesmo sem opt-in, e silencia a IA (ia_estado = humano)
	r = atend.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialCliente, "modelo": "pedido_enviado", "variaveis": []string{"Maria", "101"}, "chave": "wat1-dentro"})
	expect(t, r, 201)
	if r.M()["estado"] != "pendente" || r.M()["finalidade"] != "resposta" || r.M()["categoria"] != "utility" {
		t.Fatalf("modelo dentro da janela: %s", r.Body)
	}
	x.rodarTudo(t)
	if env := f.Enviadas(); len(env) != 1 || env[0].Modelo != "pedido_enviado" {
		t.Fatalf("envio na Meta: %+v", env)
	}
	x.c.do("GET", "/v1/conversas/"+convID, nil).JSON(&det)
	if det.IAEstado != "humano" {
		t.Fatalf("envio humano de modelo deve silenciar a IA: %+v", det.IAEstado)
	}

	// fora da janela de 24 h: sem consentimento fica retida; com consentimento sai
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_conversas SET ultima_entrada_em = now() - interval '25 hours' WHERE id = $1`, convID); err != nil {
		t.Fatal(err)
	}
	r = atend.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialCliente, "modelo": "pedido_enviado", "variaveis": []string{"Maria", "102"}, "chave": "wat1-sem-optin"})
	expect(t, r, 201)
	if r.M()["estado"] != "bloqueada" {
		t.Fatalf("fora da janela sem consentimento devia bloquear: %s", r.Body)
	}
	x.consentir(t, "75999990101", "concedido")
	r = atend.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialCliente, "modelo": "pedido_enviado", "variaveis": []string{"Maria", "103"}, "chave": "wat1-com-optin"})
	expect(t, r, 201)
	if r.M()["estado"] != "pendente" || r.M()["finalidade"] != "cliente" {
		t.Fatalf("fora da janela com consentimento: %s", r.Body)
	}
	x.rodarTudo(t)
	if env := f.Enviadas(); len(env) != 2 || env[1].Variaveis[1] != "103" {
		t.Fatalf("segundo modelo na Meta: %+v", env)
	}

	// marketing dentro da janela não é resposta: sem consentimento fica retido, com ele sai como mensagem a cliente
	const semOptin = "5575988887777"
	expect(t, webhookMeta(t, h, cargaMeta(oficialNumero, []map[string]any{msgMeta("wamid.wat1-mkt", semOptin, "Oi", time.Now())}, nil), oficialSecret), 200)
	mkt := map[string]any{"contato": semOptin, "modelo": "oferta_natal", "variaveis": []string{"Ana"}, "chave": "wat1-mkt-sem"}
	r = atend.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", mkt)
	expect(t, r, 201)
	if r.M()["estado"] != "bloqueada" || r.M()["finalidade"] != "cliente" {
		t.Fatalf("marketing na janela sem consentimento devia reter: %s", r.Body)
	}
	x.consentir(t, "75988887777", "concedido")
	mkt["chave"] = "wat1-mkt-com"
	r = atend.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", mkt)
	expect(t, r, 201)
	if r.M()["estado"] != "pendente" || r.M()["finalidade"] != "cliente" {
		t.Fatalf("marketing na janela com consentimento: %s", r.Body)
	}
	x.rodarTudo(t)

	// voltar para o provedor fake desliga o sinal whatsapp_oficial na conversa
	expect(t, x.c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": true}), 200)
	var comFake mensageria.ConversaContatoDetalhe // struct nova: o campo falso some do JSON (omitempty) e não apagaria o valor antigo
	x.c.do("GET", "/v1/conversas/"+convID, nil).JSON(&comFake)
	if comFake.WhatsAppOficial {
		t.Fatal("com provedor fake, whatsapp_oficial deve ser false")
	}
}

// WA-T2 (pedido/orçamento): modelo com cabeçalho de documento (PDF) sai pelo envio do pedido fora da janela de 24 h;
// dentro da janela, o fluxo direto (documento + legenda) continua idêntico.
func TestWhatsAppOficialModeloDocumentoPedido(t *testing.T) {
	h, f := setupOficial(t)
	x := montarMsg(t, h, "Oficial Pedido PDF", 0)
	conectarOficial(t, x.c)
	cen := montarVendas(t, x.c)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET celular = '(75) 99999-0101' WHERE id = $1`, cen.cliente); err != nil {
		t.Fatal(err)
	}
	r := x.c.do("POST", "/v1/vendas", map[string]any{"cliente_id": cen.cliente, "data": "2026-12-01", "situacao_id": cen.sitVen["Em aberto"], "itens": []map[string]any{{"item_id": cen.arroz, "quantidade": "2"}}})
	expect(t, r, 201)
	venda := r.M()["id"].(string)
	x.consentir(t, "75999990101", "concedido")

	// 1) fora da janela sem modelo: retida com aviso explicando o modelo com documento, nada chega à Meta
	r = x.c.do("POST", "/v1/vendas/"+venda+"/enviar-whatsapp", map[string]any{"chave": "ped-fora-sem-mod"})
	expect(t, r, 201)
	if r.M()["bloqueada"] != true || !strings.Contains(r.M()["aviso"].(string), "modelo aprovado") {
		t.Fatalf("fora da janela sem modelo: %s", r.Body)
	}
	x.rodarTudo(t)
	if len(f.Enviadas()) != 0 {
		t.Fatalf("fora da janela sem modelo não pode ir à Meta: %+v", f.Enviadas())
	}
	// WA-CLOUD-04: o histórico de envios mostra a mensagem retida como retida, nunca como enviada
	hist := x.c.do("GET", "/v1/vendas/"+venda+"/envios", nil)
	expect(t, hist, 200)
	if !strings.Contains(string(hist.Body), `"status":"retido"`) || strings.Contains(string(hist.Body), `"status":"enviado"`) {
		t.Fatalf("histórico da mensagem retida: %s", hist.Body)
	}

	// 2) validações de modelo de documento no envio do pedido
	expect(t, x.c.do("POST", "/v1/vendas/"+venda+"/enviar-whatsapp", map[string]any{"modelo_oficial": "pedido_enviado", "modelo_variaveis": []string{"Maria", "1"}, "chave": "v1"}), 422) // sem cabeçalho PDF
	expect(t, x.c.do("POST", "/v1/vendas/"+venda+"/enviar-whatsapp", map[string]any{"modelo_oficial": "em_analise", "chave": "v2"}), 422)                                                 // não aprovado
	expect(t, x.c.do("POST", "/v1/vendas/"+venda+"/enviar-whatsapp", map[string]any{"modelo_oficial": "pedido_pdf", "modelo_variaveis": []string{}, "chave": "v3"}), 422)                 // faltou variável
	expect(t, x.c.do("POST", "/v1/vendas/"+venda+"/enviar-whatsapp", map[string]any{"modelo_oficial": "pedido_pdf", "modelo_variaveis": []string{"Maria"}, "texto": "oi", "chave": "v4"}), 422)

	// 3) fora da janela COM modelo aprovado de documento (pedido_pdf): vendedor com vendas.vendas.editar lista modelos e envia template + PDF
	vend, _ := usuarioComPerms(t, h, x.c, "Vendedor PDF", "vendpdf@nitrous.test", []string{"vendas.vendas.ver", "vendas.vendas.editar"})
	expect(t, vend.do("GET", "/v1/canais-mensagem/whatsapp/oficial/modelos", nil), 200)
	r = vend.do("POST", "/v1/vendas/"+venda+"/enviar-whatsapp", map[string]any{"modelo_oficial": "pedido_pdf", "modelo_variaveis": []string{"Maria"}, "chave": "ped-mod-1"})
	expect(t, r, 201)
	if r.M()["bloqueada"] != false {
		t.Fatalf("envio com modelo de documento bloqueou: %s", r.Body)
	}
	msgMap := r.M()["mensagem"].(map[string]any)
	if msgMap["estado"] != "pendente" || msgMap["categoria"] != "utility" || msgMap["tipo"] != "documento" {
		t.Fatalf("mensagem enfileirada: %s", r.Body)
	}
	// idempotência: mesma chave devolve duplicada=true e não envia duas vezes
	dup := vend.do("POST", "/v1/vendas/"+venda+"/enviar-whatsapp", map[string]any{"modelo_oficial": "pedido_pdf", "modelo_variaveis": []string{"Maria"}, "chave": "ped-mod-1"})
	expect(t, dup, 201)
	if dup.M()["mensagem"].(map[string]any)["duplicada"] != true {
		t.Fatalf("idempotência esperada: %s", dup.Body)
	}
	x.rodarTudo(t)
	env := f.Enviadas()
	if len(env) != 1 || f.Contagem("midia") != 1 || env[0].Tipo != "template" || env[0].Modelo != "pedido_pdf" || env[0].MidiaID == "" || strings.Join(env[0].Variaveis, "|") != "Maria" {
		t.Fatalf("template+PDF na Meta: midia=%d enviadas=%+v", f.Contagem("midia"), env)
	}

	// 4) MCP enviar_pedido_whatsapp com modelo_oficial (sob aprovação) passa pelo mesmo service
	ag, _ := novoAgente(t, h, x.c, "Vendas Oficial")
	ped := pendenteDe(t, ag.chama("enviar_pedido_whatsapp", map[string]any{"id": venda, "etapa": "venda", "chave": "ped-mcp-1", "modelo_oficial": "pedido_pdf", "modelo_variaveis": []string{"Maria MCP"}}))
	aprovarPedidoMCP(t, x.c, ped)
	x.rodarTudo(t)
	env = f.Enviadas()
	if len(env) != 2 || env[1].Tipo != "template" || env[1].Modelo != "pedido_pdf" || env[1].MidiaID == "" || env[1].Variaveis[0] != "Maria MCP" {
		t.Fatalf("MCP template+PDF na Meta: %+v", env)
	}

	// 5) dentro da janela de 24 h sem modelo: envio direto de documento (PDF + legenda), igual ao de sempre
	expect(t, webhookMeta(t, h, cargaMeta(oficialNumero, []map[string]any{msgMeta("wamid.ped-in", oficialCliente, "Pode mandar o pedido", time.Now())}, nil), oficialSecret), 200)
	f.AbrirJanela(oficialCliente)
	r = x.c.do("POST", "/v1/vendas/"+venda+"/enviar-whatsapp", map[string]any{"chave": "ped-dentro-1"})
	expect(t, r, 201)
	if r.M()["bloqueada"] != false {
		t.Fatalf("dentro da janela sem modelo: %s", r.Body)
	}
	x.rodarTudo(t)
	env = f.Enviadas()
	if len(env) != 3 || env[2].Tipo != "document" || env[2].MidiaID == "" {
		t.Fatalf("dentro da janela deveria enviar document direto: %+v", env)
	}
}

// WA-T2 (boleto): modelo com cabeçalho de documento (PDF) envia o PDF do boleto fora da janela de 24 h (unitário e lote);
// dentro da janela sem modelo continua enviando o texto com linha digitável; LimparPDFs também limpa os PDFs de boleto vencidos.
func TestWhatsAppOficialModeloDocumentoBoleto(t *testing.T) {
	h, f := setupOficial(t, func(c *config.Config) { c.MensageriaSituacao = true }) // o boleto por WhatsApp fica atrás da chave geral
	e := montarBoletos(t, h, "Oficial Boleto PDF")
	conectarOficial(t, e.c)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET celular = '(75) 99999-0101' WHERE id = $1`, e.cliente); err != nil {
		t.Fatal(err)
	}
	expect(t, e.c.do("POST", "/v1/canais-mensagem/consentimentos", map[string]any{"canal": "whatsapp", "contato": oficialClienteBR, "situacao": "concedido", "origem": "formulario"}), 201)
	id1, id2, id3 := e.receber(t, nil)[0], e.receber(t, nil)[0], e.receber(t, nil)[0]
	e.gerar(t, id1, id2, id3)

	rodar := func() {
		for i := 0; i < 3; i++ {
			n, err := h.app.Mensageria.Rodada(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if n == 0 {
				break
			}
		}
	}

	// validações: modelo oficial no canal e-mail (422) e modelo sem cabeçalho de documento (422)
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+id1+"/enviar-boleto", map[string]any{"canal": "email", "modelo_oficial": "pedido_pdf", "modelo_variaveis": []string{"x"}}), 422)
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+id1+"/enviar-boleto", map[string]any{"canal": "whatsapp", "modelo_oficial": "pedido_enviado", "modelo_variaveis": []string{"a", "b"}}), 422)

	// 1) unitário fora da janela com modelo de documento e placeholder [cliente]: sobe o PDF do boleto e envia o template
	r := e.c.do("POST", "/v1/financeiro/contas-a-receber/"+id1+"/enviar-boleto", map[string]any{"canal": "whatsapp", "modelo_oficial": "pedido_pdf", "modelo_variaveis": []string{"[cliente]"}})
	expect(t, r, 200)
	if r.M()["status"] != "enviado" || !strings.Contains(r.M()["mensagem"].(string), "PDF") {
		t.Fatalf("envio boleto template PDF: %s", r.Body)
	}
	// idempotência do boleto: repetir sem reenviar=true devolve 409
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+id1+"/enviar-boleto", map[string]any{"canal": "whatsapp", "modelo_oficial": "pedido_pdf", "modelo_variaveis": []string{"[cliente]"}}), 409)
	rodar()
	env := f.Enviadas()
	if len(env) != 1 || f.Contagem("midia") != 1 || env[0].Tipo != "template" || env[0].Modelo != "pedido_pdf" || env[0].MidiaID == "" || env[0].Variaveis[0] != "Mercado Exemplo LTDA" { // [cliente] é o nome do pagador do boleto (razão social)
		t.Fatalf("boleto template+PDF na Meta: midia=%d enviadas=%+v", f.Contagem("midia"), env)
	}

	// 2) lote fora da janela com modelo de documento
	lote := e.c.do("POST", "/v1/financeiro/contas-a-receber/enviar-boleto-lote", map[string]any{"lancamento_ids": []string{id2}, "canal": "whatsapp", "modelo_oficial": "pedido_pdf", "modelo_variaveis": []string{"[cliente]"}})
	expect(t, lote, 200)
	if lote.M()["enviados"].(float64) != 1 {
		t.Fatalf("lote boleto template PDF: %s", lote.Body)
	}
	rodar()
	env = f.Enviadas()
	if len(env) != 2 || env[1].Tipo != "template" || env[1].Modelo != "pedido_pdf" || env[1].MidiaID == "" {
		t.Fatalf("lote boleto na Meta: %+v", env)
	}

	// 3) dentro da janela sem modelo: envio de texto tradicional inalterado
	expect(t, webhookMeta(t, h, cargaMeta(oficialNumero, []map[string]any{msgMeta("wamid.bol-in", oficialCliente, "Manda o boleto", time.Now())}, nil), oficialSecret), 200)
	f.AbrirJanela(oficialCliente)
	r = e.c.do("POST", "/v1/financeiro/contas-a-receber/"+id3+"/enviar-boleto", map[string]any{"canal": "whatsapp"})
	expect(t, r, 200)
	rodar()
	env = f.Enviadas()
	if len(env) != 3 || env[2].Tipo != "text" || !strings.Contains(env[2].Texto, "Linha digitável") {
		t.Fatalf("dentro da janela sem modelo devia mandar texto: %+v", env)
	}

	// retido fora da janela sem modelo não é «enviado»: 409 com o motivo, registro «falhou», sem gastar cota, e o envio com modelo sai sem reenviar
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_conversas SET ultima_entrada_em = now() - interval '25 hours'`); err != nil {
		t.Fatal(err)
	}
	id4 := e.receber(t, nil)[0]
	e.gerar(t, id4)
	r = e.c.do("POST", "/v1/financeiro/contas-a-receber/"+id4+"/enviar-boleto", map[string]any{"canal": "whatsapp"})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "fora da janela") {
		t.Fatalf("motivo do boleto retido: %s", r.Body)
	}
	if n := contar(t, h, `SELECT count(*) FROM boleto_envios WHERE lancamento_id = $1 AND status = 'falhou' AND erro LIKE '%fora da janela%'`, id4); n != 1 {
		t.Fatalf("o retido devia ficar como falhou: %d", n)
	}
	if ev := e.c.do("GET", "/v1/financeiro/contas-a-receber/"+id4+"/eventos", nil); strings.Contains(string(ev.Body), "boleto_enviado") {
		t.Fatalf("o retido não pode ser auditado como enviado: %s", ev.Body)
	}
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+id4+"/enviar-boleto", map[string]any{"canal": "whatsapp", "modelo_oficial": "pedido_pdf", "modelo_variaveis": []string{"[cliente]"}}), 200)

	// 4) limpeza de retenção também apaga os PDFs de boleto vencidos
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_outbox SET criado_em = now() - interval '95 days' WHERE origem = 'boleto' AND tipo_mensagem = 'documento'`); err != nil {
		t.Fatal(err)
	}
	apagados, err := h.app.Mensageria.LimparPDFs(context.Background())
	if err != nil || apagados != 2 {
		t.Fatalf("LimparPDFs para boletos: apagados=%d err=%v", apagados, err)
	}
}

// WA-T3: visão de uso e gasto estimado do WhatsApp oficial por categoria da Meta e período, com isolamento, permissões e MCP.
func TestWhatsAppOficialUsoPorCategoria(t *testing.T) {
	h, f := setupOficial(t)
	x := montarMsg(t, h, "Oficial Uso A", 0)
	conectarOficial(t, x.c)
	x.consentir(t, "75999990101", "concedido")

	// 1) gera mensagens reais nas categorias utility, marketing, service + 1 bloqueada + 1 morta
	expect(t, x.c.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialClienteBR, "modelo": "pedido_enviado", "variaveis": []string{"Maria", "1"}, "chave": "uso-u1"}), 201)
	expect(t, x.c.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialClienteBR, "modelo": "oferta_natal", "variaveis": []string{"Maria"}, "chave": "uso-m1"}), 201)
	// bloqueada (sem consentimento, fora da janela): não pode entrar no gasto
	expect(t, x.c.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": "(75) 99999-0303", "modelo": "pedido_enviado", "variaveis": []string{"Ana", "2"}, "chave": "uso-bloq"}), 201)
	// cliente escreve -> janela aberta -> service
	expect(t, webhookMeta(t, h, cargaMeta(oficialNumero, []map[string]any{msgMeta("wamid.uso-in", oficialCliente, "Oi", time.Now())}, nil), oficialSecret), 200)
	f.AbrirJanela(oficialCliente)
	expect(t, x.c.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialClienteBR, "texto": "Olá!", "chave": "uso-s1"}), 201)
	x.rodarTudo(t)

	// recibos: utility entregue, service lida
	var idU, idS string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id_externo FROM msg_outbox WHERE tenant_id = $1 AND chave_idempotencia = 'oficial:uso-u1'`, x.tenant).Scan(&idU); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id_externo FROM msg_outbox WHERE tenant_id = $1 AND chave_idempotencia = 'oficial:uso-s1'`, x.tenant).Scan(&idS); err != nil {
		t.Fatal(err)
	}
	expect(t, webhookMeta(t, h, cargaMeta(oficialNumero, nil, []map[string]any{
		{"id": idU, "status": "delivered", "timestamp": fmt.Sprint(time.Now().Unix()), "recipient_id": oficialCliente},
		{"id": idS, "status": "read", "timestamp": fmt.Sprint(time.Now().Unix()), "recipient_id": oficialCliente},
	}), oficialSecret), 200)

	// a Meta cobra na entrega: o marketing já saiu, mas sem recibo ainda não entra na estimativa
	var semEntrega mensageria.UsoWhatsAppOficial
	resposta := x.c.do("GET", "/v1/canais-mensagem/whatsapp/oficial/uso", nil)
	expect(t, resposta, 200)
	resposta.JSON(&semEntrega)
	if semEntrega.TotalMensagens != 3 || semEntrega.EstimadoMicroUSD != 6_800 {
		t.Fatalf("estimativa só das entregues: %+v", semEntrega)
	}
	var idM string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id_externo FROM msg_outbox WHERE tenant_id = $1 AND chave_idempotencia = 'oficial:uso-m1'`, x.tenant).Scan(&idM); err != nil {
		t.Fatal(err)
	}
	expect(t, webhookMeta(t, h, cargaMeta(oficialNumero, nil, []map[string]any{
		{"id": idM, "status": "delivered", "timestamp": fmt.Sprint(time.Now().Unix()), "recipient_id": oficialCliente},
	}), oficialSecret), 200)

	// 1 mensagem morta (fora da janela no lado da Meta): não pode entrar no gasto
	f.FecharJanela(oficialCliente)
	expect(t, x.c.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialClienteBR, "texto": "Vai falhar", "chave": "uso-morta"}), 201)
	x.rodarTudo(t)

	// 1 mensagem de utilidade há 40 dias: fica fora do mês atual (padrão) e entra quando o período a inclui
	expect(t, x.c.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialClienteBR, "modelo": "pedido_enviado", "variaveis": []string{"Maria", "99"}, "chave": "uso-antiga"}), 201)
	x.rodarTudo(t)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_outbox SET estado = 'entregue', criado_em = now() - interval '40 days', enviado_em = now() - interval '40 days' WHERE tenant_id = $1 AND chave_idempotencia = 'oficial:uso-antiga'`, x.tenant); err != nil {
		t.Fatal(err)
	}

	// consulta padrão (mês atual): 3 enviadas (1 service, 1 utility, 1 marketing), 1 bloqueada, 1 falha, estimado = 0 + 6800 + 62500 = 69300
	var uso mensageria.UsoWhatsAppOficial
	r := x.c.do("GET", "/v1/canais-mensagem/whatsapp/oficial/uso", nil)
	expect(t, r, 200)
	r.JSON(&uso)
	if uso.TotalMensagens != 3 || uso.Bloqueadas != 1 || uso.Falhas != 1 || uso.EstimadoMicroUSD != 69_300 || len(uso.Categorias) != 4 {
		t.Fatalf("uso mês atual: %+v", uso)
	}
	porCat := map[string]mensageria.UsoCategoriaWhatsApp{}
	for _, c := range uso.Categorias {
		porCat[c.Categoria] = c
	}
	if porCat["service"].Mensagens != 1 || porCat["service"].Lidas != 1 || porCat["service"].EstimadoMicroUSD != 0 ||
		porCat["utility"].Mensagens != 1 || porCat["utility"].Entregues != 1 || porCat["utility"].EstimadoMicroUSD != 6_800 ||
		porCat["marketing"].Mensagens != 1 || porCat["marketing"].EstimadoMicroUSD != 62_500 ||
		porCat["authentication"].Mensagens != 0 {
		t.Fatalf("categorias no mês atual: %+v", porCat)
	}

	// consulta com período amplo (inclui a mensagem de 40 dias atrás): total sobe para 4 e estimado para 76100
	deAntigo := diaRelogio(-45)
	ateHoje := diaRelogio(0)
	r = x.c.do("GET", "/v1/canais-mensagem/whatsapp/oficial/uso?de="+deAntigo+"&ate="+ateHoje, nil)
	expect(t, r, 200)
	r.JSON(&uso)
	if uso.TotalMensagens != 4 || uso.EstimadoMicroUSD != 76_100 {
		t.Fatalf("uso período 45 dias: %+v", uso)
	}

	// validações de datas
	expect(t, x.c.do("GET", "/v1/canais-mensagem/whatsapp/oficial/uso?de=invalida", nil), 422)
	expect(t, x.c.do("GET", "/v1/canais-mensagem/whatsapp/oficial/uso?de="+ateHoje+"&ate="+deAntigo, nil), 422)
	expect(t, x.c.do("GET", "/v1/canais-mensagem/whatsapp/oficial/uso?de=2024-01-01&ate=2026-12-01", nil), 422)

	// isolamento: outra empresa vê zero
	y := montarMsg(t, h, "Oficial Uso B", 0)
	var usoB mensageria.UsoWhatsAppOficial
	r = y.c.do("GET", "/v1/canais-mensagem/whatsapp/oficial/uso?de="+deAntigo+"&ate="+ateHoje, nil)
	expect(t, r, 200)
	r.JSON(&usoB)
	if usoB.TotalMensagens != 0 || usoB.Bloqueadas != 0 || usoB.Falhas != 0 || usoB.EstimadoMicroUSD != 0 {
		t.Fatalf("isolamento empresa B: %+v", usoB)
	}

	// permissões: config.canais.ver pode ler; conversas.responder e vendas.vendas.ver recebem 403
	ver, _ := usuarioComPerms(t, h, x.c, "SoVeUso", "soveuso@nitrous.test", []string{"config.canais.ver"})
	expect(t, ver.do("GET", "/v1/canais-mensagem/whatsapp/oficial/uso", nil), 200)
	atend, _ := usuarioComPerms(t, h, x.c, "AtendUso", "atenduso@nitrous.test", []string{"conversas.ver", "conversas.responder"})
	expect(t, atend.do("GET", "/v1/canais-mensagem/whatsapp/oficial/uso", nil), 403)
	semPerm, _ := usuarioComPerms(t, h, x.c, "SemUso", "semuso@nitrous.test", []string{"vendas.vendas.ver"})
	expect(t, semPerm.do("GET", "/v1/canais-mensagem/whatsapp/oficial/uso", nil), 403)

	// MCP: uso_whatsapp_oficial (mcp:read) devolve os mesmos totais
	s := h.sessaoMCP(t, x.c, "mcp:read")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "uso_whatsapp_oficial", Arguments: map[string]any{"de": deAntigo, "ate": ateHoje}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"total_mensagens":4`) || !strings.Contains(textoMCP(res), `"estimado_microusd":76100`) {
		t.Fatalf("uso_whatsapp_oficial MCP: %v %s", err, textoMCP(res))
	}

	// franquia de serviço: conta o mês civil inteiro contra 1.000; o excedente aparece à parte e não entra na estimativa
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO msg_outbox (id, tenant_id, canal_id, canal_tipo, finalidade, tipo_mensagem, destino, texto, chave_idempotencia, estado, categoria, enviado_em)
		SELECT gen_random_uuid(), tenant_id, canal_id, canal_tipo, finalidade, tipo_mensagem, destino, texto, 'franquia-' || n, 'entregue', 'service', now()
		FROM msg_outbox, generate_series(1, 1000) n WHERE tenant_id = $1 AND chave_idempotencia = 'oficial:uso-s1'`, x.tenant); err != nil {
		t.Fatal(err)
	}
	r = x.c.do("GET", "/v1/canais-mensagem/whatsapp/oficial/uso", nil)
	expect(t, r, 200)
	r.JSON(&uso)
	if len(uso.ServicoPorMes) != 1 || uso.ServicoPorMes[0].Mensagens != 1001 || uso.ServicoPorMes[0].Franquia != 1000 || uso.ServicoPorMes[0].Excedente != 1 || uso.EstimadoMicroUSD != 69_300 {
		t.Fatalf("franquia de serviço: %+v", uso)
	}
}

// WA-CLOUD-03: o modelo aprovado enfileirado como resposta não é retido quando a janela de 24 h fecha antes do envio.
func TestWhatsAppOficialModeloDeRespostaSaiForaDaJanela(t *testing.T) {
	h, f := setupOficial(t)
	x := montarMsg(t, h, "Oficial Modelo Resposta", 0)
	conectarOficial(t, x.c)
	expect(t, webhookMeta(t, h, cargaMeta(oficialNumero, []map[string]any{msgMeta("wamid.resp-in", oficialCliente, "Oi", time.Now())}, nil), oficialSecret), 200)
	f.AbrirJanela(oficialCliente)
	expect(t, x.c.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialClienteBR, "modelo": "pedido_enviado", "variaveis": []string{"Maria", "1"}, "chave": "resp-modelo"}), 201)
	expect(t, x.c.do("POST", "/v1/canais-mensagem/whatsapp/oficial/enviar", map[string]any{"contato": oficialClienteBR, "texto": "Olá!", "chave": "resp-texto"}), 201)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_conversas SET ultima_entrada_em = now() - interval '25 hours' WHERE tenant_id = $1`, x.tenant); err != nil {
		t.Fatal(err)
	}
	f.FecharJanela(oficialCliente)
	x.rodarTudo(t)
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND chave_idempotencia = 'oficial:resp-modelo' AND finalidade = 'resposta' AND estado = 'enviada'`, x.tenant); n != 1 {
		t.Fatal("o modelo de resposta foi retido")
	}
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND chave_idempotencia = 'oficial:resp-texto' AND estado = 'bloqueada'`, x.tenant); n != 1 {
		t.Fatal("o texto livre saiu fora da janela")
	}
}

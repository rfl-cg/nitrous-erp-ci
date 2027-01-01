package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/telegram"
)

// CON-11: Telegram pela Bot API. Tudo contra o Telegram FALSO (telegram.ServidorFalso) e o provedor de IA falso: nada sai para a rede.

const (
	tgTokenPlat = "111111:plataforma-token-de-teste-abcdefghij"
	tgSegredo   = "segredo-telegram-de-teste_com-mais-de-32"
)

var tgSeq atomic.Int64

func novoTelegram(t *testing.T, resposta string) (*harness, *telegram.ServidorFalso) {
	t.Helper()
	return telegramComIA(t, llmSimples(resposta))
}

func telegramComIA(t *testing.T, modelo *llmFalso) (*harness, *telegram.ServidorFalso) {
	t.Helper()
	f := telegram.NovoFalso(map[string]telegram.Usuario{tgTokenPlat: {ID: 111111, Username: "nitrous_bot"}})
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	h := setup(t)
	novoAppAtendente(t, h, modelo, func(c *config.Config) {
		c.TelegramBotToken, c.TelegramWebhookSegredo, c.TelegramAPIURL = tgTokenPlat, tgSegredo, srv.URL
		c.PublicURL, c.MensageriaSituacao = "http://exemplo.test", true
	})
	h.app.Telegram.Sincrono = true
	h.app.Telegram.Cliente().SemEspera()
	return h, f
}

func tgPost(t *testing.T, h *harness, webhook string, segredo *string, upd map[string]any) int {
	t.Helper()
	b, _ := json.Marshal(upd)
	req, _ := http.NewRequest("POST", h.srv.URL+"/v1/publico/telegram/"+webhook, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if segredo != nil {
		req.Header.Set("X-Telegram-Bot-Api-Secret-Token", *segredo)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func tgSegredoOK() *string { s := tgSegredo; return &s }

// tgDiz manda uma mensagem do chat e devolve o que o bot respondeu (as mensagens novas, em ordem).
func tgDiz(t *testing.T, h *harness, f *telegram.ServidorFalso, chat int64, texto string) []telegram.EnviadaFalsa {
	t.Helper()
	antes := len(f.Enviadas(strconv.FormatInt(chat, 10)))
	if st := tgPost(t, h, "plataforma", tgSegredoOK(), telegram.UpdateTexto(tgSeq.Add(1), chat, chat, "fulano", texto)); st != 204 {
		t.Fatalf("webhook: %d", st)
	}
	return f.Enviadas(strconv.FormatInt(chat, 10))[antes:]
}

func tgClica(t *testing.T, h *harness, f *telegram.ServidorFalso, chat int64, dados string) []telegram.EnviadaFalsa {
	t.Helper()
	antes := len(f.Enviadas(strconv.FormatInt(chat, 10)))
	id := tgSeq.Add(1)
	if st := tgPost(t, h, "plataforma", tgSegredoOK(), telegram.UpdateCallback(id, chat, chat, fmt.Sprintf("cb%d", id), dados, 1)); st != 204 {
		t.Fatalf("webhook: %d", st)
	}
	return f.Enviadas(strconv.FormatInt(chat, 10))[antes:]
}

func tgTextos(m []telegram.EnviadaFalsa) string {
	var p []string
	for _, x := range m {
		p = append(p, x.Texto)
	}
	return strings.Join(p, "\n---\n")
}

func tgCodigo(link string) string { return link[strings.Index(link, "?start=")+len("?start="):] }

// tgConecta liga a empresa, gera o link da pessoa e conecta o chat. Devolve a resposta do bot.
func tgConecta(t *testing.T, h *harness, f *telegram.ServidorFalso, c *client, chat int64) string {
	t.Helper()
	var l map[string]any
	r := c.do("POST", "/v1/telegram/conectar", nil)
	expect(t, r, 200)
	r.JSON(&l)
	return tgTextos(tgDiz(t, h, f, chat, "/start "+tgCodigo(l["link"].(string))))
}

func tgLigaEmpresa(t *testing.T, c *client) {
	t.Helper()
	expect(t, c.do("PUT", "/v1/telegram/empresa", map[string]any{"modo": "plataforma", "ativo": true}), 200)
}

func TestTelegramVinculoWebhookESair(t *testing.T) {
	// A resposta sobre estoque exige uma leitura real, inclusive pelo Telegram.
	h, f := telegramComIA(t, &llmFalso{roteiro: func(n int, _ map[string]any) string {
		if n == 1 {
			return respFerramenta("buscar_produtos", map[string]any{"busca": "parafuso"})
		}
		return respTexto("Temos 10 unidades.")
	}})
	c, _ := h.empresa("Telegram Vinculo")
	b := carregarBase(t, c)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Parafuso", map[string]any{"custo": "2", "lojas": []map[string]any{{"loja_id": b.loja, "atual": "10"}}})), 201)

	// com a chave da empresa desligada ninguém conecta
	expect(t, c.do("POST", "/v1/telegram/conectar", nil), 409)
	tgLigaEmpresa(t, c)
	var est map[string]any
	c.do("GET", "/v1/telegram", nil).JSON(&est)
	if est["disponivel"] != true || est["bot"] != "@nitrous_bot" || est["conectado"] != false {
		t.Fatalf("estado: %v", est)
	}

	// o webhook exige o segredo (sem ele e com segredo errado: 401; endereço desconhecido: 404)
	upd := telegram.UpdateTexto(tgSeq.Add(1), 1001, 1001, "fulano", "oi")
	errado := "outro-segredo"
	if st := tgPost(t, h, "plataforma", nil, upd); st != 401 {
		t.Fatalf("sem segredo: %d", st)
	}
	if st := tgPost(t, h, "plataforma", &errado, upd); st != 401 {
		t.Fatalf("segredo errado: %d", st)
	}
	if st := tgPost(t, h, "naoexiste-123456", tgSegredoOK(), upd); st != 404 {
		t.Fatalf("webhook desconhecido: %d", st)
	}

	// chat desconhecido: silêncio, exceto /start sem código (instrução fixa)
	if r := tgDiz(t, h, f, 1001, "quanto temos de parafuso?"); len(r) != 0 {
		t.Fatalf("chat desconhecido não recebe resposta: %s", tgTextos(r))
	}
	if r := tgTextos(tgDiz(t, h, f, 1001, "/start")); !strings.Contains(r, "Conectar Telegram") {
		t.Fatalf("/start sem código: %s", r)
	}

	// link de uso único
	if r := tgConecta(t, h, f, c, 1001); !strings.Contains(r, "Conectado") {
		t.Fatalf("conexão: %s", r)
	}
	var l map[string]any
	c.do("POST", "/v1/telegram/conectar", nil).JSON(&l)
	codigo := tgCodigo(l["link"].(string))
	if !strings.HasPrefix(l["link"].(string), "https://t.me/nitrous_bot?start=") {
		t.Fatalf("link: %v", l)
	}
	// o link autentica a pessoa, não o chat: outro chat que o use vira o Telegram dela (o vínculo antigo sai) e o código se consome
	if r := tgTextos(tgDiz(t, h, f, 1002, "/start "+codigo)); !strings.Contains(r, "Conectado") {
		t.Fatalf("o link novo deveria conectar o outro chat: %s", r)
	}
	var n int
	if r := tgTextos(tgDiz(t, h, f, 1002, "/start "+codigo)); strings.Contains(r, "Conectado") {
		t.Fatalf("código reutilizado: %s", r)
	}
	if r := tgDiz(t, h, f, 1001, "oi"); len(r) != 0 {
		t.Fatalf("o chat antigo volta a ser desconhecido: %s", tgTextos(r))
	}
	// só guardamos o hash do código
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM telegram_codigos WHERE hash::text LIKE '%' || $1 || '%'`, codigo).Scan(&n)
	if n != 0 {
		t.Fatal("o código não pode ficar guardado em claro")
	}

	// o Assistente responde pelo mesmo service do WhatsApp
	if r := tgTextos(tgDiz(t, h, f, 1002, "quanto temos de parafuso?")); !strings.Contains(r, "Temos 10 unidades.") {
		t.Fatalf("assistente: %s", r)
	}
	c.do("GET", "/v1/telegram", nil).JSON(&est)
	if est["conectado"] != true || est["chat_final"] == "1002" {
		t.Fatalf("estado conectado (chat mascarado): %v", est)
	}

	// /sair desconecta
	if r := tgTextos(tgDiz(t, h, f, 1002, "/sair")); !strings.Contains(r, "desconectado") {
		t.Fatalf("/sair: %s", r)
	}
	c.do("GET", "/v1/telegram", nil).JSON(&est)
	if est["conectado"] != false {
		t.Fatal("deveria estar desconectado")
	}
	if r := tgDiz(t, h, f, 1002, "oi de novo"); len(r) != 0 {
		t.Fatalf("depois do /sair o chat volta a ser desconhecido: %s", tgTextos(r))
	}

	// chave de API nunca conecta
	k := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "kk", "escopos": []string{"mcp:read"}})
	expect(t, k, 201)
	porChave := &client{h: h, token: k.M()["chave"].(string)}
	if r := porChave.do("POST", "/v1/telegram/conectar", nil); r.Status != 403 && r.Status != 401 {
		t.Fatalf("chave de API: %d", r.Status)
	}
}

func TestTelegramEspelhoEAprovacaoComBotoes(t *testing.T) {
	h, f := novoTelegram(t, "ok")
	ctx := context.Background()
	c, _ := h.empresa("Telegram Aprova")
	tgLigaEmpresa(t, c)
	regrasMCP(t, c, true, map[string]string{"cadastros": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente")
	aprov, _ := usuarioNoGrupo(t, h, c, "Aprovador Tg", perfilAprovador)
	semPerm, _ := usuarioNoGrupo(t, h, c, "Leitor Tg", []string{"mcp.aprovacoes.ver", "cadastros.clientes.ver"})
	tgConecta(t, h, f, aprov, 2001)
	tgConecta(t, h, f, semPerm, 2002)

	// opt-in: conectado, mas sem ligar o espelho, nada do sino vai para o Telegram
	pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Primeiro Pedido Tg"}))
	entregaTudo(t, h)
	if _, err := h.app.Mensageria.Rodada(ctx); err != nil {
		t.Fatal(err)
	}
	for _, m := range f.Enviadas("2001") {
		if strings.Contains(m.Texto, "Aprovação pedida") {
			t.Fatalf("o espelho começa desligado: %s", m.Texto)
		}
	}
	var est map[string]any
	aprov.do("GET", "/v1/telegram", nil).JSON(&est)
	if est["espelhar"] != false {
		t.Fatalf("espelhar deveria começar desligado: %v", est)
	}
	for _, c := range est["categorias"].([]any) {
		if c.(map[string]any)["ativo"] != false {
			t.Fatalf("as categorias começam desligadas: %v", c)
		}
	}
	for _, u := range []*client{aprov, semPerm} {
		expect(t, u.do("PUT", "/v1/telegram/preferencias", map[string]any{"espelhar": true, "categorias": []map[string]any{{"categoria": "sistema", "ativo": true}}}), 200)
	}

	// o pedido do agente chega ao sino e é espelhado só para quem pode aprová-lo, com botões assinados
	pedido := pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Telegram"}))
	entregaTudo(t, h)
	if _, err := h.app.Mensageria.Rodada(ctx); err != nil {
		t.Fatal(err)
	}
	msgs := f.Enviadas("2001")
	var aviso telegram.EnviadaFalsa
	for _, m := range msgs {
		if strings.Contains(m.Texto, "Aprovação pedida") && len(m.Botoes) > 0 {
			aviso = m
		}
	}
	if aviso.MessageID == 0 || len(aviso.Botoes[0]) != 2 {
		t.Fatalf("o aprovador deveria receber o aviso com os botões: %+v", msgs)
	}
	for _, m := range f.Enviadas("2002") {
		if strings.Contains(m.Texto, "Aprovação pedida") {
			t.Fatal("quem não pode aprovar não recebe o pedido")
		}
	}
	aprovar, rejeitar := aviso.Botoes[0][0].CallbackData, aviso.Botoes[0][1].CallbackData
	if len(aprovar) > 64 {
		t.Fatalf("callback_data passa de 64 bytes: %d", len(aprovar))
	}
	estado := func() string {
		var e string
		h.db.Sys.QueryRow(ctx, `SELECT estado FROM mcp_aprovacoes WHERE id = $1`, pedido).Scan(&e)
		return e
	}

	// adulterar os dados, ou repassar o botão a outro chat, não decide nada
	adulterado := aprovar[:4] + "n" + aprovar[5:] // troca aprovar por rejeitar sem refazer o HMAC
	for _, x := range []struct {
		chat  int64
		dados string
	}{{2001, adulterado}, {2001, "t1.my" + strings.Repeat("A", 38)}, {2002, aprovar}, {2001, "lixo"}} {
		tgClica(t, h, f, x.chat, x.dados)
		if estado() != "pendente" {
			t.Fatalf("botão inválido decidiu o pedido (%d %s): %s", x.chat, x.dados, estado())
		}
	}
	if len(f.Respondidos()) == 0 {
		t.Fatal("todo clique precisa ser respondido ao Telegram")
	}

	// as permissões são conferidas de novo no clique: perdeu a permissão depois do aviso, o botão não vale
	var grupo string
	h.db.Sys.QueryRow(ctx, `SELECT g.id::text FROM grupos_acesso g WHERE g.nome = 'Aprovador Tg'`).Scan(&grupo)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE grupos_acesso SET permissoes = ARRAY['mcp.aprovacoes.ver'] WHERE id = $1`, grupo); err != nil {
		t.Fatal(err)
	}
	r := tgTextos(tgClica(t, h, f, 2001, aprovar))
	if estado() != "pendente" || !strings.Contains(r, "Não foi possível") {
		t.Fatalf("sem permissão o botão não decide: %s %s", estado(), r)
	}
	if totalClientes(t, c, "Cliente Telegram") != 0 {
		t.Fatal("nada pode ser gravado")
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE grupos_acesso SET permissoes = $2 WHERE id = $1`, grupo, perfilAprovador); err != nil {
		t.Fatal(err)
	}

	// com a permissão de volta, aprova e executa UMA vez só
	r = tgTextos(tgClica(t, h, f, 2001, aprovar))
	if estado() != "aprovada" || !strings.Contains(r, "Aprovado") || totalClientes(t, c, "Cliente Telegram") != 1 {
		t.Fatalf("aprovação pelo botão: %s %s", estado(), r)
	}
	tgClica(t, h, f, 2001, aprovar)
	tgClica(t, h, f, 2001, rejeitar)
	if totalClientes(t, c, "Cliente Telegram") != 1 || estado() != "aprovada" {
		t.Fatal("o clique repetido não pode executar de novo nem mudar a decisão")
	}

	// preferência por categoria: desligar «sistema» (onde está o pedido do agente) para o espelho
	expect(t, aprov.do("PUT", "/v1/telegram/preferencias", map[string]any{"espelhar": true, "categorias": []map[string]any{{"categoria": "sistema", "ativo": false}}}), 200)
	antes := len(f.Enviadas("2001"))
	pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Outro Cliente Tg"}))
	entregaTudo(t, h)
	h.app.Mensageria.Rodada(ctx)
	for _, m := range f.Enviadas("2001")[antes:] {
		if strings.Contains(m.Texto, "Aprovação pedida") {
			t.Fatalf("categoria desligada continuou espelhando: %s", m.Texto)
		}
	}
}

func TestTelegramClienteComConsentimento(t *testing.T) {
	h, f := novoTelegram(t, "ok")
	ctx := context.Background()
	c, _ := h.empresa("Telegram Cliente")
	tgLigaEmpresa(t, c)
	r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente do Bot"})
	expect(t, r, 201)
	pessoa := r.M()["id"].(string)
	var tenant uuid.UUID
	h.db.Sys.QueryRow(ctx, `SELECT id FROM tenants WHERE nome = 'Telegram Cliente'`).Scan(&tenant)
	pid := uuid.MustParse(pessoa)
	empresaCtx := authctx.With(ctx, authctx.Principal{TenantID: tenant, Tipo: "sistema", Nome: "teste"})

	// convite só para cliente vivo e no escopo de quem convida: fornecedor, excluído e cliente de outra carteira são 404
	novo := func(rota, nome string) string {
		r := c.do("POST", rota, map[string]any{"tipo_pessoa": "PF", "nome": nome})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	excluido := novo("/v1/clientes", "Cliente Excluído")
	expect(t, c.do("DELETE", "/v1/clientes/"+excluido, nil), 204)
	for _, id := range []string{novo("/v1/fornecedores", "Fornecedor do Bot"), excluido} {
		expect(t, c.do("POST", "/v1/telegram/clientes/"+id+"/convite", nil), 404)
	}
	restrito, _ := usuarioNoGrupo(t, h, c, "Só a carteira", []string{"cadastros.clientes.ver", "cadastros.clientes.editar"})
	for _, sql := range []string{
		`INSERT INTO escopos_registro (tenant_id, sujeito_tipo, sujeito_id, dominio, operacao, nivel, papel_regra)
			SELECT tenant_id, 'usuario', id, 'clientes', '*', 'proprio', 'concede' FROM users WHERE tenant_id = $1 AND nome = 'Usuário Só a carteira'`,
		`UPDATE acesso_config SET modo = '{"clientes":"ativo"}'::jsonb WHERE tenant_id = $1`,
	} {
		if _, err := h.db.Sys.Exec(ctx, sql, tenant); err != nil {
			t.Fatal(err)
		}
	}
	expect(t, restrito.do("POST", "/v1/telegram/clientes/"+pessoa+"/convite", nil), 404)

	var conv map[string]any
	r = c.do("POST", "/v1/telegram/clientes/"+pessoa+"/convite", nil)
	expect(t, r, 200)
	r.JSON(&conv)
	codigo := tgCodigo(conv["link"].(string))

	// abrir o link NÃO conecta nem consente: só mostra o aviso com os botões
	m := tgDiz(t, h, f, 3001, "/start "+codigo)
	if len(m) != 1 || len(m[0].Botoes) != 1 || len(m[0].Botoes[0]) != 2 || !strings.Contains(m[0].Texto, "/sair") {
		t.Fatalf("pedido de consentimento: %+v", m)
	}
	var st map[string]any
	c.do("GET", "/v1/telegram/clientes/"+pessoa, nil).JSON(&st)
	if st["conectado"] != false || st["consentimento"] != false {
		t.Fatalf("antes do aceite: %v", st)
	}
	if ok, _ := h.app.Telegram.AvisarCliente(empresaCtx, pid, "b1", "Seu boleto vence amanhã."); ok {
		t.Fatal("sem aceite não se enfileira nada")
	}
	// recusa não conecta
	if r := tgTextos(tgClica(t, h, f, 3001, m[0].Botoes[0][1].CallbackData)); !strings.Contains(r, "nenhum aviso será enviado") {
		t.Fatalf("recusa: %s", r)
	}
	c.do("GET", "/v1/telegram/clientes/"+pessoa, nil).JSON(&st)
	if st["conectado"] != false {
		t.Fatal("recusar não pode conectar")
	}
	// botão assinado para o chat 3001 não vale no 3002
	tgClica(t, h, f, 3002, m[0].Botoes[0][0].CallbackData)
	c.do("GET", "/v1/telegram/clientes/"+pessoa, nil).JSON(&st)
	if st["conectado"] != false {
		t.Fatal("botão de outro chat conectou")
	}

	// aceite
	tgClica(t, h, f, 3001, m[0].Botoes[0][0].CallbackData)
	c.do("GET", "/v1/telegram/clientes/"+pessoa, nil).JSON(&st)
	if st["conectado"] != true || st["consentimento"] != true {
		t.Fatalf("depois do aceite: %v", st)
	}
	var origem string
	h.db.Sys.QueryRow(ctx, `SELECT origem FROM msg_consentimentos WHERE contato = '3001' AND situacao = 'concedido'`).Scan(&origem)
	if origem != "resposta_do_contato" {
		t.Fatalf("consentimento gravado com origem %q", origem)
	}
	// o cliente não conversa com o ERP: só recebe avisos
	if r := tgTextos(tgDiz(t, h, f, 3001, "quanto devo?")); !strings.Contains(r, "só envia avisos") {
		t.Fatalf("cliente conversando: %s", r)
	}

	// aviso de boleto sai pela fila, com consentimento
	if ok, err := h.app.Telegram.AvisarCliente(empresaCtx, pid, "b1", "Seu boleto vence amanhã."); !ok || err != nil {
		t.Fatalf("aviso: %v %v", ok, err)
	}
	if _, err := h.app.Mensageria.Rodada(ctx); err != nil {
		t.Fatal(err)
	}
	if r := tgTextos(f.Enviadas("3001")); !strings.Contains(r, "Seu boleto vence amanhã.") {
		t.Fatalf("o cliente deveria receber o aviso: %s", r)
	}

	// /sair revoga o consentimento e some o vínculo
	tgDiz(t, h, f, 3001, "/sair")
	c.do("GET", "/v1/telegram/clientes/"+pessoa, nil).JSON(&st)
	if st["conectado"] != false || st["consentimento"] != false {
		t.Fatalf("depois do /sair: %v", st)
	}
	var sit string
	h.db.Sys.QueryRow(ctx, `SELECT situacao FROM msg_consentimentos WHERE contato = '3001' ORDER BY registrado_em DESC, id DESC LIMIT 1`).Scan(&sit)
	if sit != "revogado" {
		t.Fatalf("última situação: %s", sit)
	}
	antes := len(f.Enviadas("3001"))
	if ok, _ := h.app.Telegram.AvisarCliente(empresaCtx, pid, "b2", "Outro aviso"); ok {
		t.Fatal("depois do /sair nada é enfileirado")
	}
	h.app.Mensageria.Rodada(ctx)
	if len(f.Enviadas("3001")) != antes {
		t.Fatal("nada pode sair depois do /sair")
	}
}

func TestTelegramBotProprioEIsolamento(t *testing.T) {
	h, f := novoTelegram(t, "Resposta do bot próprio.")
	ctx := context.Background()
	a, _ := h.empresa("Telegram Proprio A")
	b, _ := h.empresa("Telegram Proprio B")
	tokProprio := "222222:token-do-bot-proprio-da-empresa-a"
	f.AdicionarBot(tokProprio, telegram.Usuario{ID: 222222, Username: "loja_a_bot"})

	// token inválido é recusado e nada é guardado
	expect(t, a.do("PUT", "/v1/telegram/empresa", map[string]any{"modo": "proprio", "ativo": true, "token": "999:nao-existe-no-telegram-falso-xxxx"}), 422)
	r := a.do("PUT", "/v1/telegram/empresa", map[string]any{"modo": "proprio", "ativo": true, "token": tokProprio})
	expect(t, r, 200)
	if strings.Contains(string(r.Body), tokProprio) || r.M()["tem_token"] != true || r.M()["bot"] != "@loja_a_bot" {
		t.Fatalf("o token nunca volta: %s", r.Body)
	}
	var cifrado []byte
	h.db.Sys.QueryRow(ctx, `SELECT credenciais_cifradas FROM msg_canais WHERE tipo = 'telegram' AND ativo`).Scan(&cifrado)
	if len(cifrado) == 0 || bytes.Contains(cifrado, []byte(tokProprio)) {
		t.Fatal("o token deveria estar cifrado no cofre")
	}
	url, segredo, ok := f.Webhook(tokProprio)
	if !ok || !strings.Contains(url, "/v1/publico/telegram/") || segredo == "" {
		t.Fatalf("webhook do bot próprio: %s %s %v", url, segredo, ok)
	}
	webhook := url[strings.LastIndex(url, "/")+1:]

	// o bot próprio usa o próprio segredo (o da plataforma não vale) e o próprio token para responder
	var l map[string]any
	a.do("POST", "/v1/telegram/conectar", nil).JSON(&l)
	if !strings.HasPrefix(l["link"].(string), "https://t.me/loja_a_bot?start=") {
		t.Fatalf("link do bot próprio: %v", l)
	}
	upd := telegram.UpdateTexto(tgSeq.Add(1), 4001, 4001, "fulano", "/start "+tgCodigo(l["link"].(string)))
	if st := tgPost(t, h, webhook, tgSegredoOK(), upd); st != 401 {
		t.Fatalf("o segredo da plataforma não vale no bot próprio: %d", st)
	}
	if st := tgPost(t, h, webhook, &segredo, upd); st != 204 {
		t.Fatalf("bot próprio: %d", st)
	}
	var enviadas []telegram.EnviadaFalsa
	for _, m := range f.Enviadas("4001") {
		if m.Token == tokProprio {
			enviadas = append(enviadas, m)
		}
	}
	if len(enviadas) != 1 || !strings.Contains(enviadas[0].Texto, "Conectado") {
		t.Fatalf("a resposta tem de sair pelo bot próprio: %+v", f.Enviadas("4001"))
	}
	// o mesmo código no bot da plataforma não conecta (o código é do bot próprio)
	// isolamento: a empresa B não enxerga nada da A
	for _, tabela := range []string{"telegram_vinculos", "telegram_codigos", "telegram_bots", "telegram_preferencias"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem empresa", tabela, n)
		}
	}
	var est map[string]any
	b.do("GET", "/v1/telegram", nil).JSON(&est)
	if est["conectado"] != false || est["disponivel"] != false {
		t.Fatalf("B não pode herdar nada da A: %v", est)
	}
	expect(t, b.do("GET", "/v1/telegram/empresa", nil), 200)
	var emp map[string]any
	b.do("GET", "/v1/telegram/empresa", nil).JSON(&emp)
	if emp["modo"] != "plataforma" || emp["tem_token"] != false || emp["vinculos_equipe"].(float64) != 0 {
		t.Fatalf("B viu a configuração da A: %v", emp)
	}
	// voltar ao bot da plataforma desconecta e apaga o webhook próprio
	expect(t, a.do("PUT", "/v1/telegram/empresa", map[string]any{"modo": "plataforma", "ativo": true}), 200)
	if _, _, ok := f.Webhook(tokProprio); ok {
		t.Fatal("o webhook do bot próprio deveria ter sido removido")
	}
	a.do("GET", "/v1/telegram", nil).JSON(&est)
	if est["conectado"] != false || est["bot"] != "@nitrous_bot" {
		t.Fatalf("depois de voltar à plataforma: %v", est)
	}
	if st := tgPost(t, h, webhook, &segredo, upd); st != 404 {
		t.Fatalf("o webhook antigo deveria sumir: %d", st)
	}
	// a linha do bot próprio some: a empresa NÃO fica em modo próprio sem token, e dá para conectar de novo
	var linhas int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM telegram_bots`).Scan(&linhas)
	if linhas != 0 {
		t.Fatalf("telegram_bots deveria estar vazio depois de voltar à plataforma: %d", linhas)
	}
	var emp2 map[string]any
	a.do("GET", "/v1/telegram/empresa", nil).JSON(&emp2)
	if emp2["modo"] != "plataforma" || emp2["tem_token"] != false {
		t.Fatalf("modo depois de voltar: %v", emp2)
	}
	var l2 map[string]any
	r2 := a.do("POST", "/v1/telegram/conectar", nil)
	expect(t, r2, 200)
	r2.JSON(&l2)
	if !strings.HasPrefix(l2["link"].(string), "https://t.me/nitrous_bot?start=") {
		t.Fatalf("depois de voltar, o link é do bot da plataforma: %v", l2)
	}
	// e de novo para o bot próprio: pede o token (o antigo foi apagado) e registra webhook novo
	expect(t, a.do("PUT", "/v1/telegram/empresa", map[string]any{"modo": "proprio", "ativo": true}), 422)
	expect(t, a.do("PUT", "/v1/telegram/empresa", map[string]any{"modo": "proprio", "ativo": true, "token": tokProprio}), 200)
	url2, seg2, ok2 := f.Webhook(tokProprio)
	if !ok2 || url2 == url || seg2 == segredo {
		t.Fatalf("webhook novo e segredo novo: %s %s %v", url2, seg2, ok2)
	}
}

// Recusas no webhook gastam um limite por IP e o endereço inexistente entra em cache negativo.
func TestTelegramWebhookLimitaRecusas(t *testing.T) {
	h, _ := novoTelegram(t, "ok")
	upd := telegram.UpdateTexto(tgSeq.Add(1), 1, 1, "x", "oi")
	errado := "errado"
	var ultimo int
	for i := 0; i < 25; i++ {
		ultimo = tgPost(t, h, "plataforma", &errado, upd)
	}
	if ultimo != 429 {
		t.Fatalf("depois de várias recusas o IP deveria tomar 429, veio %d", ultimo)
	}
	// o segredo certo do mesmo IP também espera (a janela é por IP): é o preço de errar muito
	if st := tgPost(t, h, "plataforma", tgSegredoOK(), upd); st != 429 {
		t.Fatalf("IP bloqueado: %d", st)
	}
}

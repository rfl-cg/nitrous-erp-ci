package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mail"
)

// COM-01: envio do pedido de compra ao fornecedor. Só e-mail em memória e WhatsApp falso: nada sai de verdade (regra 9).

type cenarioPedido struct {
	c      *client
	forn   string
	compra string
	x      cenarioAlcada
}

func montarPedido(t *testing.T, c *client, qtd string) cenarioPedido {
	t.Helper()
	x := montarAlcada(t, c)
	r := c.do("POST", "/v1/compras-produtos", x.compra(x.emAberto, qtd))
	expect(t, r, 201)
	return cenarioPedido{c: c, forn: x.forn, compra: r.M()["id"].(string), x: x}
}

func emailsDoPedido(h *harness, para string) []mail.Msg {
	var out []mail.Msg
	for _, m := range h.app.Mail.(*mail.Memoria).Todas() {
		if m.Para == para {
			out = append(out, m)
		}
	}
	return out
}

func tokenDoLink(link string) string { return link[strings.LastIndex(link, "/")+1:] }

func envios(t *testing.T, c *client, compra string) []map[string]any {
	t.Helper()
	var l []map[string]any
	r := c.do("GET", "/v1/compras-produtos/"+compra+"/envios", nil)
	expect(t, r, 200)
	r.JSON(&l)
	return l
}

func TestPedidoCompraEnvio(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Pedido")
	p := montarPedido(t, c, "12")
	para := "espumil@empresa.com.br"

	// o PDF de conferência é o mesmo que vai por e-mail
	r := c.do("GET", "/v1/compras-produtos/"+p.compra+"/pedido-pdf", nil)
	expect(t, r, 200)
	if !strings.HasPrefix(string(r.Body), "%PDF") || r.Header.Get("Content-Type") != "application/pdf" {
		t.Fatalf("PDF de conferência: %s %q", r.Header.Get("Content-Type"), r.Body[:min(8, len(r.Body))])
	}
	expect(t, c.do("GET", "/v1/compras-servicos/"+p.compra+"/pedido-pdf", nil), 404) // compra de produto não abre pela rota de serviço

	// envio por e-mail: PDF em anexo e link de confirmação no corpo
	r = c.do("POST", "/v1/compras-produtos/"+p.compra+"/enviar", map[string]any{"prazo_entrega": "2026-12-20", "mensagem": "Entregar pela doca 2"})
	expect(t, r, 200)
	var res struct {
		Enviados int
		Avisos   []string
		Envios   []map[string]any
	}
	r.JSON(&res)
	if res.Enviados != 1 || len(res.Envios) != 1 || res.Envios[0]["estado"] != "enviado" || res.Envios[0]["destinatario"] != para {
		t.Fatalf("envio: %s", r.Body)
	}
	msgs := emailsDoPedido(h, para)
	if len(msgs) != 1 || len(msgs[0].Anexos) != 1 || !strings.HasPrefix(string(msgs[0].Anexos[0].Dados), "%PDF") || msgs[0].Anexos[0].Tipo != "application/pdf" {
		t.Fatalf("e-mail do pedido: %+v", msgs)
	}
	link := res.Envios[0]["link"].(string)
	if !strings.Contains(msgs[0].Corpo, link) || !strings.Contains(link, "/pedido/") || !strings.Contains(msgs[0].Corpo, "Entregar pela doca 2") || !strings.Contains(msgs[0].Corpo, "20/12/2026") {
		t.Fatalf("corpo do e-mail: %s", msgs[0].Corpo)
	}
	tok := tokenDoLink(link)
	// o link não fica guardado: o banco só tem o hash
	var guardado int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM compra_envios WHERE token_hash = $1 OR token_hash LIKE '%' || $1 || '%'`, tok).Scan(&guardado)
	if guardado != 0 {
		t.Fatal("o token não pode ficar no banco em claro")
	}

	// reenvio idempotente: o mesmo pedido para o mesmo destino não sai duas vezes
	r = c.do("POST", "/v1/compras-produtos/"+p.compra+"/enviar", map[string]any{"prazo_entrega": "2026-12-20", "mensagem": "Entregar pela doca 2"})
	expect(t, r, 200)
	r.JSON(&res)
	if res.Enviados != 0 || len(res.Envios) != 1 || res.Envios[0]["duplicado"] != true {
		t.Fatalf("reenvio deveria ser duplicado: %s", r.Body)
	}
	if len(emailsDoPedido(h, para)) != 1 || len(envios(t, c, p.compra)) != 1 {
		t.Fatal("o reenvio idêntico mandou e-mail ou criou registro")
	}

	// o fornecedor abre o link sem login: vê o pedido, sem dado interno, e a abertura fica registrada
	anon := h.anon()
	r = anon.do("GET", "/v1/publico/pedidos-compra/"+tok, nil)
	expect(t, r, 200)
	var pub struct {
		Empresa, Fornecedor, Total, Mensagem string
		PrazoEntrega                         string `json:"prazo_entrega"`
		Numero                               int
		Itens                                []map[string]any
	}
	r.JSON(&pub)
	if pub.Empresa != "Mercado Pedido" || pub.Fornecedor != "Espumil LTDA" || pub.Total != "120.00" || len(pub.Itens) != 1 || pub.PrazoEntrega != "2026-12-20" || pub.Mensagem != "Entregar pela doca 2" {
		t.Fatalf("página pública: %s", r.Body)
	}
	for _, proibido := range []string{"observacoes_internas", "centro_custo", "fornecedor_id", "campos_extras", "situacao"} {
		if strings.Contains(string(r.Body), proibido) {
			t.Fatalf("a página pública vazou %q: %s", proibido, r.Body)
		}
	}
	anon.do("GET", "/v1/publico/pedidos-compra/"+tok, nil)
	l := envios(t, c, p.compra)
	if l[0]["aberto_em"] == nil || l[0]["aberturas"].(float64) != 1 || l[0]["confirmado_em"] != nil {
		t.Fatalf("abertura registrada: %v", l[0])
	}
	rp := anon.do("GET", "/v1/publico/pedidos-compra/"+tok+"/pdf", nil)
	expect(t, rp, 200)
	if !strings.HasPrefix(string(rp.Body), "%PDF") {
		t.Fatal("PDF público")
	}

	// confirmação opcional, com previsão; confirmar de novo mantém a data da primeira e atualiza a previsão
	expect(t, anon.do("POST", "/v1/publico/pedidos-compra/"+tok+"/confirmar", map[string]any{"previsao_entrega": "dezembro"}), 422)
	expect(t, anon.do("POST", "/v1/publico/pedidos-compra/"+tok+"/confirmar", map[string]any{"previsao_entrega": "2026-12-18", "observacoes": "Saímos dia 17"}), 200)
	primeira := envios(t, c, p.compra)[0]["confirmado_em"]
	expect(t, anon.do("POST", "/v1/publico/pedidos-compra/"+tok+"/confirmar", map[string]any{"previsao_entrega": "2026-12-19"}), 200)
	l = envios(t, c, p.compra)
	if primeira == nil || l[0]["confirmado_em"] != primeira || l[0]["previsao_entrega"] != "2026-12-19" {
		t.Fatalf("confirmação: %v (primeira %v)", l[0], primeira)
	}
	var ev []map[string]any
	c.do("GET", "/v1/compras-produtos/"+p.compra+"/eventos", nil).JSON(&ev)
	acoes := ""
	for _, e := range ev {
		acoes += " " + e["acao"].(string)
	}
	if !strings.Contains(acoes, "pedido_enviado") || !strings.Contains(acoes, "pedido_aberto") || !strings.Contains(acoes, "pedido_confirmado") || strings.Count(acoes, "pedido_confirmado") != 1 {
		t.Fatalf("histórico da compra: %s", acoes)
	}

	// reenviar de propósito: novo e-mail, novo link, e o antigo deixa de abrir
	r = c.do("POST", "/v1/compras-produtos/"+p.compra+"/enviar", map[string]any{"prazo_entrega": "2026-12-20", "mensagem": "Entregar pela doca 2", "reenviar": true})
	expect(t, r, 200)
	r.JSON(&res)
	novo := tokenDoLink(res.Envios[0]["link"].(string))
	if res.Enviados != 1 || novo == tok || len(emailsDoPedido(h, para)) != 2 {
		t.Fatalf("reenviar: %s", r.Body)
	}
	expect(t, anon.do("GET", "/v1/publico/pedidos-compra/"+tok, nil), 404)
	expect(t, anon.do("GET", "/v1/publico/pedidos-compra/"+novo, nil), 200)

	// sem o link: só o PDF no e-mail
	r = c.do("POST", "/v1/compras-produtos/"+p.compra+"/enviar", map[string]any{"email": "financeiro@espumil.nitrous.test", "com_link": false})
	expect(t, r, 200)
	res.Envios = nil // sem isto o JSON reaproveita os mapas da resposta anterior e o «link» antigo sobra
	r.JSON(&res)
	m := emailsDoPedido(h, "financeiro@espumil.nitrous.test")
	if res.Enviados != 1 || res.Envios[0]["com_link"] != false || res.Envios[0]["link"] != nil || len(m) != 1 || strings.Contains(m[0].Corpo, "/pedido/") || strings.Contains(m[0].Corpo, "[link]") {
		t.Fatalf("sem link: %s %+v", r.Body, m)
	}
}

func TestPedidoCompraLinkSeguro(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	ca, _ := h.empresa("Pedido Seguro A")
	cb, _ := h.empresa("Pedido Seguro B")
	pa := montarPedido(t, ca, "5")
	pb := montarPedido(t, cb, "7")
	var res struct{ Envios []map[string]any }
	for _, p := range []cenarioPedido{pa, pb} {
		r := p.c.do("POST", "/v1/compras-produtos/"+p.compra+"/enviar", map[string]any{})
		expect(t, r, 200)
	}
	r := ca.do("POST", "/v1/compras-produtos/"+pa.compra+"/enviar", map[string]any{"reenviar": true})
	r.JSON(&res)
	tokA := tokenDoLink(res.Envios[0]["link"].(string))
	r = cb.do("POST", "/v1/compras-produtos/"+pb.compra+"/enviar", map[string]any{"reenviar": true})
	r.JSON(&res)
	tokB := tokenDoLink(res.Envios[0]["link"].(string))

	anon := h.anon()
	// cada link abre só o pedido da própria empresa
	var pub map[string]any
	anon.do("GET", "/v1/publico/pedidos-compra/"+tokA, nil).JSON(&pub)
	if pub["empresa"] != "Pedido Seguro A" || pub["total"] != "50.00" {
		t.Fatalf("link da A: %v", pub)
	}
	anon.do("GET", "/v1/publico/pedidos-compra/"+tokB, nil).JSON(&pub)
	if pub["empresa"] != "Pedido Seguro B" || pub["total"] != "70.00" {
		t.Fatalf("link da B: %v", pub)
	}

	// sem enumeração: token inexistente, malformado, vencido e revogado respondem igual (mesmo status e mesmo corpo)
	corpoNaoAchado := anon.do("GET", "/v1/publico/pedidos-compra/"+strings.Repeat("a", 32), nil)
	expect(t, corpoNaoAchado, 404)
	h.db.Sys.Exec(ctx, `UPDATE compra_envios SET expira_em = now() - interval '1 hour' WHERE tenant_id = (SELECT id FROM tenants WHERE nome = 'Pedido Seguro A') AND revogado_em IS NULL`)
	for nome, tok := range map[string]string{"vencido": tokA, "curto": "abc", "longo": strings.Repeat("b", 90), "símbolos": strings.Repeat("-", 30)} {
		rr := anon.do("GET", "/v1/publico/pedidos-compra/"+tok, nil)
		if rr.Status != 404 || string(rr.Body) != string(corpoNaoAchado.Body) {
			t.Fatalf("%s deveria ser o mesmo 404 sem detalhe: %d %s (esperado %s)", nome, rr.Status, rr.Body, corpoNaoAchado.Body)
		}
	}
	expect(t, anon.do("GET", "/v1/publico/pedidos-compra/"+tokA+"/pdf", nil), 404)
	expect(t, anon.do("POST", "/v1/publico/pedidos-compra/"+tokA+"/confirmar", map[string]any{}), 404)
	// o link revogado (substituído por um reenvio) também não abre
	r = cb.do("POST", "/v1/compras-produtos/"+pb.compra+"/enviar", map[string]any{"reenviar": true})
	expect(t, r, 200)
	expect(t, anon.do("GET", "/v1/publico/pedidos-compra/"+tokB, nil), 404)
	// compra excluída: o link para de abrir
	r = cb.do("POST", "/v1/compras-produtos/"+pb.compra+"/enviar", map[string]any{"reenviar": true})
	r.JSON(&res)
	tokB = tokenDoLink(res.Envios[0]["link"].(string))
	expect(t, cb.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{pb.compra}}), 200)
	expect(t, anon.do("GET", "/v1/publico/pedidos-compra/"+tokB, nil), 404)

	// isolamento: a B não vê nem manda o pedido da A
	expect(t, cb.do("GET", "/v1/compras-produtos/"+pa.compra+"/envios", nil), 404)
	expect(t, cb.do("POST", "/v1/compras-produtos/"+pa.compra+"/enviar", map[string]any{}), 404)
	expect(t, cb.do("GET", "/v1/compras-produtos/"+pa.compra+"/pedido-pdf", nil), 404)
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM compra_envios`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS: o papel da aplicação sem empresa não pode ver envios: %d %v", n, err)
	}
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Pedido Seguro B'`).Scan(&tenantB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO compra_envios (tenant_id, compra_id, canal, destinatario, chave) VALUES ($1, $2, 'email', 'x@nitrous.test', repeat('a', 64))`, tenantB, pa.compra)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar envio da B para compra da A: %v", err)
	}
}

func TestPedidoCompraAvisosEPermissao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Pedido Avisos")
	p := montarPedido(t, c, "3")

	// fornecedor sem e-mail: avisa, não envia e não grava nada; informar o e-mail resolve
	f := clientePJ("11222333000181", "Sem Correio")
	f["email"] = ""
	r := c.do("POST", "/v1/fornecedores", f)
	expect(t, r, 201)
	semEmail := r.M()["id"].(string)
	comp := p.x.compra(p.x.emAberto, "3")
	comp["fornecedor_id"] = semEmail
	r = c.do("POST", "/v1/compras-produtos", comp)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	antes := len(h.app.Mail.(*mail.Memoria).Todas())
	r = c.do("POST", "/v1/compras-produtos/"+id+"/enviar", map[string]any{})
	expect(t, r, 200)
	var res struct {
		Enviados int
		Avisos   []string
		Envios   []map[string]any
	}
	r.JSON(&res)
	if res.Enviados != 0 || len(res.Envios) != 0 || len(res.Avisos) != 1 || !strings.Contains(res.Avisos[0], "não tem e-mail") || len(h.app.Mail.(*mail.Memoria).Todas()) != antes {
		t.Fatalf("sem e-mail: %s", r.Body)
	}
	r = c.do("POST", "/v1/compras-produtos/"+id+"/enviar", map[string]any{"email": "compras@semcorreio.nitrous.test"})
	expect(t, r, 200)
	r.JSON(&res)
	if res.Enviados != 1 || len(emailsDoPedido(h, "compras@semcorreio.nitrous.test")) != 1 {
		t.Fatalf("com e-mail informado: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/enviar", map[string]any{"email": "sem-arroba"}), 422)
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/enviar", map[string]any{"canais": []string{"sms"}}), 422)
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/enviar", map[string]any{"prazo_entrega": "amanhã"}), 422)

	// WhatsApp fica desligado atrás da chave geral
	r = c.do("POST", "/v1/compras-produtos/"+id+"/enviar", map[string]any{"canais": []string{"whatsapp"}, "celular": "75999990005"})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "WhatsApp") {
		t.Fatalf("mensagem: %s", r.Body)
	}

	// quem só vê a compra não envia
	leitor, _ := usuarioNoGrupo(t, h, c, "Só vê compras", []string{"estoque.compras.ver"})
	expect(t, leitor.do("POST", "/v1/compras-produtos/"+p.compra+"/enviar", map[string]any{}), 403)
	expect(t, leitor.do("GET", "/v1/compras-produtos/"+p.compra+"/envios", nil), 200)
}

func TestPedidoCompraAlcada(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Pedido Alçada")
	p := montarPedido(t, c, "12") // R$ 120,00
	aprovador, _ := usuarioNoGrupo(t, h, c, "Aprovador", []string{"alcada.aprovar", "alcada.ver"})
	definirAlcada(t, c, "compra", "100,00", true, nil)

	r := c.do("POST", "/v1/compras-produtos/"+p.compra+"/enviar", map[string]any{})
	expect(t, r, 409)
	if r.M()["code"] != "aprovacao_necessaria" && !strings.Contains(string(r.Body), "aprovação") {
		t.Fatalf("a alçada deveria bloquear o envio: %s", r.Body)
	}
	if !strings.Contains(string(r.Body), "só é enviado ao fornecedor depois de aprovado") {
		t.Fatalf("mensagem do envio: %s", r.Body)
	}
	if len(emailsDoPedido(h, "espumil@empresa.com.br")) != 0 || len(envios(t, c, p.compra)) != 0 {
		t.Fatal("nada pode sair nem ser registrado com a alçada bloqueando")
	}
	expect(t, c.do("GET", "/v1/compras-produtos/"+p.compra+"/pedido-pdf", nil), 200) // conferir o PDF não é enviar

	ap := solicitar(t, c, "compra", p.compra)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{"motivo": "ok"}), 200)
	expect(t, c.do("POST", "/v1/compras-produtos/"+p.compra+"/enviar", map[string]any{}), 200)
	if len(emailsDoPedido(h, "espumil@empresa.com.br")) != 1 {
		t.Fatal("aprovada, o pedido deveria sair")
	}
	// enviar não gasta a aprovação: ela ainda vale para lançar a compra
	expect(t, c.do("PUT", "/v1/compras-produtos/"+p.compra+"/situacao", map[string]any{"situacao_id": p.x.confirm}), 200)
}

func TestPedidoCompraWhatsApp(t *testing.T) {
	h := setupCfg(t, func(cfg *config.Config) { cfg.MensageriaSituacao = true })
	x := montarMsg(t, h, "Pedido WhatsApp", 0)
	p := montarPedido(t, x.c, "4")

	// contato sem consentimento: a mensagem fica bloqueada e nada sai
	r := x.c.do("POST", "/v1/compras-produtos/"+p.compra+"/enviar", map[string]any{"canais": []string{"whatsapp"}, "celular": "(75) 99999-0005"})
	expect(t, r, 200)
	var res struct {
		Enviados int
		Avisos   []string
		Envios   []map[string]any
	}
	r.JSON(&res)
	if res.Enviados != 0 || res.Envios[0]["estado"] != "bloqueado" || len(res.Avisos) != 1 {
		t.Fatalf("sem consentimento: %s", r.Body)
	}
	x.rodar(t)
	if len(x.fake.Enviadas()) != 0 {
		t.Fatal("saiu WhatsApp sem consentimento")
	}

	// com consentimento: enfileira com o link e o provedor falso entrega
	x.consentir(t, "75999990005", "concedido")
	r = x.c.do("POST", "/v1/compras-produtos/"+p.compra+"/enviar", map[string]any{"canais": []string{"whatsapp"}, "celular": "75999990005"})
	expect(t, r, 200)
	r.JSON(&res)
	if res.Enviados != 1 || res.Envios[0]["estado"] != "na_fila" || res.Envios[0]["com_link"] != true {
		t.Fatalf("com consentimento: %s", r.Body)
	}
	x.rodar(t)
	env := x.fake.Enviadas()
	if len(env) != 1 || !strings.Contains(env[0].Mensagem.Texto, "/pedido/") || !strings.Contains(env[0].Mensagem.Texto, "pedido de compra nº 1") || env[0].Mensagem.Destino != "5575999990005" {
		t.Fatalf("mensagem: %+v", env)
	}
	// o mesmo pedido de novo não enfileira outra
	r = x.c.do("POST", "/v1/compras-produtos/"+p.compra+"/enviar", map[string]any{"canais": []string{"whatsapp"}, "celular": "75999990005"})
	expect(t, r, 200)
	r.JSON(&res)
	if res.Enviados != 0 || res.Envios[0]["duplicado"] != true {
		t.Fatalf("duplicado: %s", r.Body)
	}
	x.rodar(t)
	if len(x.fake.Enviadas()) != 1 {
		t.Fatal("WhatsApp repetido")
	}
}

func TestPedidoCompraMCP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Pedido MCP")
	p := montarPedido(t, c, "2")
	regrasMCP(t, c, true, map[string]string{"estoque": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente compras")
	// o pedido vai a um fornecedor de fora: sempre espera uma pessoa, mesmo com a classe em «liberar»; ao aprovar, sai pelo mesmo service
	res := ag.chama("enviar_pedido_compra", map[string]any{"compra_id": p.compra, "com_link": false})
	pedido := pendenteDe(t, res)
	if n := len(emailsDoPedido(h, "espumil@empresa.com.br")); n != 0 {
		t.Fatalf("o e-mail não pode sair antes da aprovação: %d", n)
	}
	if txt := aprovarPedidoMCP(t, c, pedido); !strings.Contains(txt, `"enviados":1`) {
		t.Fatalf("enviar_pedido_compra: %s", txt)
	}
	if len(emailsDoPedido(h, "espumil@empresa.com.br")) != 1 {
		t.Fatal("o MCP deveria enviar pelo mesmo service")
	}
	out := aprovadaOK(t, c, ag, "enviar_pedido_compra", map[string]any{"compra_id": p.compra, "com_link": false})
	if !strings.Contains(fmt.Sprint(out), "duplicado:true") || len(emailsDoPedido(h, "espumil@empresa.com.br")) != 1 {
		t.Fatalf("reenvio idêntico pelo MCP: %v", out)
	}
	if _, e := aprovada(t, c, ag, "enviar_pedido_compra", map[string]any{"compra_id": "x"}); e == "" {
		t.Fatal("compra_id inválido deveria falhar")
	}
	envios := ag.chama("listar_envios_pedido_compra", map[string]any{"compra_id": p.compra})
	if envios.IsError || !strings.Contains(textoMCP(envios), "espumil@empresa.com.br") {
		t.Fatalf("listar_envios_pedido_compra: %s", textoMCP(envios))
	}
}

// Revisão COM-01 (M1): editar a compra e enviar de novo revoga os links de TODOS os destinos; o histórico mostra «substituído»
// e o link velho continua dando o mesmo 404.
func TestPedidoCompraMudancaRevogaLinks(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Pedido Versao")
	p := montarPedido(t, c, "12")
	var res struct{ Envios []map[string]any }
	r := c.do("POST", "/v1/compras-produtos/"+p.compra+"/enviar", map[string]any{})
	expect(t, r, 200)
	r.JSON(&res)
	tokA := tokenDoLink(res.Envios[0]["link"].(string))
	r = c.do("POST", "/v1/compras-produtos/"+p.compra+"/enviar", map[string]any{"email": "outro@espumil.nitrous.test"})
	expect(t, r, 200)
	r.JSON(&res)
	tokB := tokenDoLink(res.Envios[0]["link"].(string))
	// nada mudou: o envio a outro destino não derruba o link do primeiro
	anon := h.anon()
	expect(t, anon.do("GET", "/v1/publico/pedidos-compra/"+tokA, nil), 200)
	expect(t, anon.do("GET", "/v1/publico/pedidos-compra/"+tokB, nil), 200)

	// a compra muda (13 unidades) e o pedido vai a um terceiro destino: os dois links antigos deixam de abrir
	expect(t, c.do("PUT", "/v1/compras-produtos/"+p.compra, p.x.compra(p.x.emAberto, "13")), 200)
	r = c.do("POST", "/v1/compras-produtos/"+p.compra+"/enviar", map[string]any{"email": "terceiro@espumil.nitrous.test"})
	expect(t, r, 200)
	r.JSON(&res)
	tokC := tokenDoLink(res.Envios[0]["link"].(string))
	nao := anon.do("GET", "/v1/publico/pedidos-compra/"+strings.Repeat("a", 32), nil)
	for _, tok := range []string{tokA, tokB} {
		rr := anon.do("GET", "/v1/publico/pedidos-compra/"+tok, nil)
		if rr.Status != 404 || string(rr.Body) != string(nao.Body) {
			t.Fatalf("link antigo deveria dar o mesmo 404: %d %s", rr.Status, rr.Body)
		}
	}
	var pub map[string]any
	anon.do("GET", "/v1/publico/pedidos-compra/"+tokC, nil).JSON(&pub)
	if pub["total"] != "130.00" {
		t.Fatalf("o link novo mostra a versão nova: %v", pub)
	}
	subst := 0
	for _, e := range envios(t, c, p.compra) {
		if e["revogado"] == true {
			subst++
		}
	}
	if subst != 2 {
		t.Fatalf("o histórico deveria mostrar 2 substituídos: %d", subst)
	}
}

// Revisão COM-01 (L1): compra cancelada fecha o link (mesmo 404); compra já recebida/lançada vira só leitura.
func TestPedidoCompraCanceladaERecebida(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Pedido Fechado")
	p := montarPedido(t, c, "5")
	var res struct{ Envios []map[string]any }
	r := c.do("POST", "/v1/compras-produtos/"+p.compra+"/enviar", map[string]any{})
	expect(t, r, 200)
	r.JSON(&res)
	tok := tokenDoLink(res.Envios[0]["link"].(string))
	anon := h.anon()
	expect(t, anon.do("POST", "/v1/publico/pedidos-compra/"+tok+"/confirmar", map[string]any{}), 200)

	// lançada (estoque entrou): continua legível, mas não confirma mais
	expect(t, c.do("PUT", "/v1/compras-produtos/"+p.compra+"/situacao", map[string]any{"situacao_id": p.x.confirm}), 200)
	r = anon.do("GET", "/v1/publico/pedidos-compra/"+tok, nil)
	expect(t, r, 200)
	if r.M()["fechado"] != true {
		t.Fatalf("deveria vir fechado: %s", r.Body)
	}
	expect(t, anon.do("POST", "/v1/publico/pedidos-compra/"+tok+"/confirmar", map[string]any{"previsao_entrega": "2030-01-01"}), 409)

	// cancelada: o link some
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	var cancelada string
	for _, st := range sits {
		if st["nome"] == "Cancelada" {
			cancelada = st["id"].(string)
		}
	}
	expect(t, c.do("PUT", "/v1/compras-produtos/"+p.compra+"/situacao", map[string]any{"situacao_id": cancelada}), 200)
	expect(t, anon.do("GET", "/v1/publico/pedidos-compra/"+tok, nil), 404)
	expect(t, anon.do("GET", "/v1/publico/pedidos-compra/"+tok+"/pdf", nil), 404)
}

// Revisão COM-01 (L4): limite de envios por usuário.
func TestPedidoCompraLimiteDeEnvios(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Pedido Limite")
	p := montarPedido(t, c, "1")
	for i := 0; i < 30; i++ {
		expect(t, c.do("POST", "/v1/compras-produtos/"+p.compra+"/enviar", map[string]any{"com_link": false}), 200)
	}
	r := c.do("POST", "/v1/compras-produtos/"+p.compra+"/enviar", map[string]any{"com_link": false})
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" {
		t.Fatal("falta o Retry-After")
	}
}

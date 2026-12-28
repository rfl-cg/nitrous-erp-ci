package app_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mail"
	platformtexto "nitrous/api/internal/platform/texto"
)

// CLI-01: portal do cliente. Nada aqui envia e-mail ou mensagem de verdade: o e-mail vai para a memória e o WhatsApp para o provedor falso.

var reLinkPortal = regexp.MustCompile(`/portal/([A-Za-z0-9_-]{22})\b`)

type logSeguro struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logSeguro) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *logSeguro) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

type cenarioPortal struct {
	h              *harness
	e              boletoEnv
	c1, c2         string // clientes da mesma empresa
	email1, email2 string
	tenant, loja   uuid.UUID
}

func novoCenarioPortal(t *testing.T, h *harness, nome string) cenarioPortal {
	t.Helper()
	e := montarBoletos(t, h, nome)
	x := cenarioPortal{h: h, e: e, email1: "portal1@nitrous.test", email2: "portal2@nitrous.test"}
	novo := func(doc, nm, email, cel string) string {
		m := clientePJ(doc, nm)
		m["email"], m["celular"] = email, cel
		r := e.c.do("POST", "/v1/clientes", m)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	x.c1 = novo("04221987000125", "Mercado Aurora", x.email1, "75999990001")
	x.c2 = novo("11222333000181", "Padaria Boreal", x.email2, "75999990002")
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id, id FROM lojas WHERE nome IS NOT NULL AND tenant_id = (SELECT tenant_id FROM pessoas WHERE id = $1) ORDER BY created_at LIMIT 1`, x.c1).Scan(&x.tenant, &x.loja); err != nil {
		t.Fatal(err)
	}
	return x
}

// boleto emite um boleto de uma conta a receber do cliente e devolve o id do boleto.
func (x cenarioPortal) boleto(t *testing.T, cliente string) string {
	t.Helper()
	ids := x.e.receber(t, map[string]any{"pessoa_id": cliente, "valor": "150,00"})
	res := x.e.gerar(t, ids...)
	return res["gerados"].([]any)[0].(map[string]any)["id"].(string)
}

func (x cenarioPortal) nota(t *testing.T, cliente, xml string, numero int) string {
	t.Helper()
	id := uuid.New()
	if _, err := x.h.db.Sys.Exec(context.Background(), `INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, serie, numero, status, token, destinatario_id, xml, chave, total)
		VALUES ($1, $2, $3, 55, 1, $4, 'autorizada', $5, $6, $7, $8, 20)`, id, x.tenant, x.loja, numero, "tok-nota-"+id.String(), cliente, xml, fmt.Sprintf("%044d", numero)); err != nil {
		t.Fatal(err)
	}
	return id.String()
}

func (x cenarioPortal) enviar(t *testing.T, cliente string, corpo map[string]any) (resp, string) {
	t.Helper()
	x.envelhecer(t, cliente)
	r := x.e.c.do("POST", "/v1/clientes/"+cliente+"/portal", corpo)
	if r.Status != 200 {
		return r, ""
	}
	if u, ok := r.M()["url"].(string); ok {
		return r, reLinkPortal.FindStringSubmatch(u)[1]
	}
	msgs := x.h.app.Mail.(*mail.Memoria).Todas()
	m := reLinkPortal.FindStringSubmatch(msgs[len(msgs)-1].Corpo)
	if m == nil {
		t.Fatalf("o e-mail não trouxe o link: %s", msgs[len(msgs)-1].Corpo)
	}
	return r, m[1]
}

// envelhecer passa os links do cliente para mais de um minuto atrás (o envio tem intervalo mínimo de 1 min por cliente).
func (x cenarioPortal) envelhecer(t *testing.T, cliente string) {
	t.Helper()
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE cliente_portal_links SET created_at = created_at - interval '5 minutes' WHERE pessoa_id = $1`, cliente); err != nil {
		t.Fatal(err)
	}
}

func mesmoErro(t *testing.T, a, b resp) {
	t.Helper()
	if a.Status != b.Status || a.M()["title"] != b.M()["title"] || a.M()["detail"] != b.M()["detail"] {
		t.Fatalf("os 404 deveriam ser idênticos:\n%d %s\n%d %s", a.Status, a.Body, b.Status, b.Body)
	}
}

func TestPortalClienteLinkSeguroEDados(t *testing.T) {
	logs := &logSeguro{}
	antigo := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	defer slog.SetDefault(antigo)

	h := setupCfg(t, func(c *config.Config) { c.AppURL = "http://app.nitrous.test" })
	x := novoCenarioPortal(t, h, "Portal Dados")
	b1, b2 := x.boleto(t, x.c1), x.boleto(t, x.c2)
	n1, n2 := x.nota(t, x.c1, "<nfeProc>um</nfeProc>", 101), x.nota(t, x.c2, "<nfeProc>dois</nfeProc>", 102)
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO vales_compra (id, tenant_id, codigo, cliente_id, valor_inicial, saldo, origem) VALUES
		($1, $3, 'VALE-C1', $4, 50, 30, 'avulso'), ($2, $3, 'VALE-C2', $5, 70, 70, 'avulso')`, uuid.New(), uuid.New(), x.tenant, x.c1, x.c2); err != nil {
		t.Fatal(err)
	}
	// três situações: compartilhável (não edita), rascunho (edita, sem lançar nada) e cancelada
	sit := map[string]uuid.UUID{}
	for nome, edita := range map[string]bool{"Aprovado portal": false, "Rascunho portal": true, "Cancelado": false} {
		id := uuid.New()
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO situacoes_pedido (id, tenant_id, etapa, nome, permite_edicao) VALUES ($1, $2, 'orcamento', $3, $4) ON CONFLICT (tenant_id, etapa, nome) DO UPDATE SET permite_edicao = $4 RETURNING id`, id, x.tenant, nome, edita); err != nil {
			t.Fatal(err)
		}
		if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM situacoes_pedido WHERE tenant_id = $1 AND etapa = 'orcamento' AND nome = $2`, x.tenant, nome).Scan(&id); err != nil {
			t.Fatal(err)
		}
		sit[nome] = id
	}
	pedido := func(numero int, cliente string, situacao string, tok string) uuid.UUID {
		id := uuid.New()
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO pedidos (id, tenant_id, loja_id, etapa, numero_orcamento, cliente_id, token, total, data_orcamento, situacao_orcamento_id) VALUES ($1, $2, $3, 'orcamento', $4, $5, $6, 88, current_date, $7)`,
			id, x.tenant, x.loja, numero, cliente, tok, sit[situacao]); err != nil {
			t.Fatal(err)
		}
		return id
	}
	pedido(9001, x.c1, "Aprovado portal", "tok-pedido-c1")
	pedido(9002, x.c2, "Aprovado portal", "tok-pedido-c2")
	rascunho := pedido(9003, x.c1, "Rascunho portal", "tok-rascunho-c1")
	pedido(9004, x.c1, "Cancelado", "tok-cancelado-c1")
	pedido(9005, x.c1, "Aprovado portal", "tok-excluido-c1")
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pedidos SET deleted_at = now() WHERE token = 'tok-excluido-c1'`); err != nil {
		t.Fatal(err)
	}

	// sem login: 401; o envio por e-mail chega só ao e-mail do cliente e não devolve o link
	expect(t, h.anon().do("POST", "/v1/clientes/"+x.c1+"/portal", map[string]any{"canal": "email"}), 401)
	r, tok := x.enviar(t, x.c1, map[string]any{"canal": "email", "validade_dias": 30})
	expect(t, r, 200)
	if _, tem := r.M()["url"]; tem || strings.Contains(string(r.Body), tok) {
		t.Fatalf("o link não pode voltar na resposta do envio por e-mail: %s", r.Body)
	}
	msgs := h.app.Mail.(*mail.Memoria).Todas()
	if len(msgs) == 0 || msgs[len(msgs)-1].Para != x.email1 {
		t.Fatalf("e-mail enviado ao endereço errado: %+v", msgs)
	}

	// só o hash fica no banco
	var guardado string
	if err := h.db.Sys.QueryRow(ctx, `SELECT token_hash FROM cliente_portal_links WHERE pessoa_id = $1`, x.c1).Scan(&guardado); err != nil {
		t.Fatal(err)
	}
	if len(guardado) != 64 || guardado == tok || contar(t, h, `SELECT count(*) FROM cliente_portal_links WHERE token_hash = $1 OR destino LIKE '%'||$1||'%'`, tok) != 0 {
		t.Fatal("o token não pode ficar gravado")
	}

	// o portal mostra só o que é do cliente 1; rascunho, cancelado e excluído não aparecem (nem os tokens deles)
	pub := h.anon()
	r = pub.do("GET", "/v1/publico/portal/"+tok, nil)
	expect(t, r, 200)
	if r.Header.Get("Cache-Control") != "private, no-store" || r.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("cabeçalhos do portal: %v", r.Header)
	}
	var v struct {
		Cliente string
		Empresa string
		Boletos []map[string]any
		Notas   []map[string]any
		Pedidos []map[string]any
		Vales   []map[string]any
	}
	r.JSON(&v)
	if len(v.Boletos) != 1 || v.Boletos[0]["id"] != b1 || v.Boletos[0]["linha_digitavel"] == "" || len(v.Notas) != 1 || v.Notas[0]["id"] != n1 || len(v.Pedidos) != 1 || v.Pedidos[0]["token"] != "tok-pedido-c1" ||
		len(v.Vales) != 1 || v.Vales[0]["codigo"] != "VALE-C1" || v.Empresa != "Portal Dados" {
		t.Fatalf("portal do cliente 1: %s", r.Body)
	}
	// VALE-03: vale sem validade não vence; o que passou da validade aparece como vencido, com a data (o saldo continua)
	if v.Vales[0]["vencido"] != false || v.Vales[0]["validade"] != nil {
		t.Fatalf("vale sem validade no portal: %v", v.Vales[0])
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE vales_compra SET validade = $2::date WHERE tenant_id = $1 AND codigo = 'VALE-C1'`, x.tenant, diaRelogio(-1)); err != nil {
		t.Fatal(err)
	}
	var vv struct{ Vales []map[string]any }
	pub.do("GET", "/v1/publico/portal/"+tok, nil).JSON(&vv)
	if len(vv.Vales) != 1 || vv.Vales[0]["vencido"] != true || vv.Vales[0]["validade"] != diaRelogio(-1) || vv.Vales[0]["saldo"] != "30.00" {
		t.Fatalf("vale vencido no portal: %v", vv.Vales)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE vales_compra SET validade = NULL WHERE tenant_id = $1 AND codigo = 'VALE-C1'`, x.tenant); err != nil {
		t.Fatal(err)
	}
	for _, proibido := range []string{"Padaria Boreal", "VALE-C2", "tok-pedido-c2", "tok-rascunho-c1", "tok-cancelado-c1", "tok-excluido-c1", n2, b2, "custo", "margem", "plano_conta_nome\":\"1"} {
		if strings.Contains(string(r.Body), proibido) {
			t.Fatalf("o portal vazou %q: %s", proibido, r.Body)
		}
	}

	// o rascunho enviado ao cliente (registro em pedido_envios) passa a aparecer
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO pedido_envios (id, tenant_id, pedido_id, canal, destino, assunto, status, ator_nome) VALUES ($1, $2, $3, 'email', 'x@nitrous.test', 'x', 'enviado', 'T')`, uuid.New(), x.tenant, rascunho); err != nil {
		t.Fatal(err)
	}
	r = pub.do("GET", "/v1/publico/portal/"+tok, nil)
	if !strings.Contains(string(r.Body), "tok-rascunho-c1") {
		t.Fatalf("rascunho enviado deveria aparecer: %s", r.Body)
	}

	// 2ª via do boleto: o dele abre; o de outro cliente é 404; o que é interno não sai
	r = pub.do("GET", "/v1/publico/portal/"+tok+"/boletos/"+b1, nil)
	expect(t, r, 200)
	if r.Header.Get("Cache-Control") != "private, no-store" || r.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("cabeçalhos do boleto: %v", r.Header)
	}
	if r.M()["linha_digitavel"] == "" || r.M()["plano_conta_nome"] != "" || r.M()["centro_custo_nome"] != "" {
		t.Fatalf("boleto: %s", r.Body)
	}
	expect(t, pub.do("GET", "/v1/publico/portal/"+tok+"/boletos/"+b2, nil), 404)
	expect(t, pub.do("GET", "/v1/publico/portal/"+tok+"/boletos/nao-e-uuid", nil), 404)

	// XML da nota: a dele baixa; a de outro cliente é 404
	r = pub.do("GET", "/v1/publico/portal/"+tok+"/notas/"+n1+"/xml", nil)
	expect(t, r, 200)
	if string(r.Body) != "<nfeProc>um</nfeProc>" || r.Header.Get("Content-Type") != "application/xml" || r.Header.Get("Cache-Control") != "private, no-store" || !strings.Contains(r.Header.Get("Content-Disposition"), "-nfe.xml") {
		t.Fatalf("XML: %v %s", r.Header, r.Body)
	}
	expect(t, pub.do("GET", "/v1/publico/portal/"+tok+"/notas/"+n2+"/xml", nil), 404)
	expect(t, pub.do("GET", "/v1/publico/portal/"+tok+"/notas/"+n2+"/danfe/pdf", nil), 404)

	// link errado, vencido e revogado: o mesmo 404, em todas as rotas
	errado := pub.do("GET", "/v1/publico/portal/AAAAAAAAAAAAAAAAAAAAAA", nil)
	expect(t, errado, 404)
	curto := pub.do("GET", "/v1/publico/portal/x", nil)
	expect(t, curto, 404)
	mesmoErro(t, errado, curto)
	_, tokVelho := x.enviar(t, x.c1, map[string]any{"canal": "manual", "validade_dias": 7, "revogar_anteriores": false})
	if _, err := h.db.Sys.Exec(ctx, `UPDATE cliente_portal_links SET expira_em = now() - interval '1 minute' WHERE destino = '' AND pessoa_id = $1`, x.c1); err != nil {
		t.Fatal(err)
	}
	vencido := pub.do("GET", "/v1/publico/portal/"+tokVelho, nil)
	expect(t, vencido, 404)
	mesmoErro(t, errado, vencido)
	expect(t, pub.do("GET", "/v1/publico/portal/"+tokVelho+"/boletos/"+b1, nil), 404)
	expect(t, pub.do("GET", "/v1/publico/portal/"+tokVelho+"/notas/"+n1+"/xml", nil), 404)

	// o último acesso fica registrado, e a lista nunca mostra o token
	r = x.e.c.do("GET", "/v1/clientes/"+x.c1+"/portal", nil)
	expect(t, r, 200)
	var links []map[string]any
	r.JSON(&links)
	if len(links) != 2 || strings.Contains(string(r.Body), tok) {
		t.Fatalf("lista: %s", r.Body)
	}
	var primeiro, segundo map[string]any = links[1], links[0] // do mais novo para o mais antigo
	if primeiro["ultimo_acesso_em"] == nil || primeiro["situacao"] != "ativo" || segundo["situacao"] != "expirado" || primeiro["canal"] != "email" || !strings.Contains(primeiro["destino"].(string), "•••") || strings.Contains(primeiro["destino"].(string), "portal1") {
		t.Fatalf("lista: %s", r.Body)
	}

	// novo envio revoga o anterior (padrão); revogar um a um e todos
	_, tok2 := x.enviar(t, x.c1, map[string]any{"canal": "email"})
	r = pub.do("GET", "/v1/publico/portal/"+tok, nil)
	expect(t, r, 404)
	mesmoErro(t, errado, r)
	expect(t, pub.do("GET", "/v1/publico/portal/"+tok2, nil), 200)
	r = x.e.c.do("GET", "/v1/clientes/"+x.c1+"/portal", nil)
	r.JSON(&links)
	rev := x.e.c.do("DELETE", "/v1/clientes/"+x.c1+"/portal/"+links[0]["id"].(string), nil)
	expect(t, rev, 200)
	if rev.M()["situacao"] != "revogado" {
		t.Fatalf("revogar: %s", rev.Body)
	}
	revogado := pub.do("GET", "/v1/publico/portal/"+tok2, nil)
	expect(t, revogado, 404)
	mesmoErro(t, errado, revogado)
	_, tok3 := x.enviar(t, x.c1, map[string]any{"canal": "manual", "revogar_anteriores": false})
	r = x.e.c.do("DELETE", "/v1/clientes/"+x.c1+"/portal", nil)
	expect(t, r, 200)
	if r.M()["revogados"].(float64) != 1 {
		t.Fatalf("revogar todos: %s", r.Body)
	}
	expect(t, pub.do("GET", "/v1/publico/portal/"+tok3, nil), 404)

	// cliente inativo: o link deixa de abrir
	_, tok4 := x.enviar(t, x.c1, map[string]any{"canal": "manual"})
	expect(t, pub.do("GET", "/v1/publico/portal/"+tok4, nil), 200)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pessoas SET ativo = false WHERE id = $1`, x.c1); err != nil {
		t.Fatal(err)
	}
	expect(t, pub.do("GET", "/v1/publico/portal/"+tok4, nil), 404)
	expect(t, pub.do("GET", "/v1/publico/portal/"+tok4+"/boletos/"+b1, nil), 404)
	expect(t, pub.do("GET", "/v1/publico/portal/"+tok4+"/notas/"+n1+"/xml", nil), 404)
	expect(t, pub.do("GET", "/v1/publico/portal/"+tok4+"/notas/"+n1+"/danfe/pdf", nil), 404)
	if contar(t, h, `SELECT count(*) FROM cliente_portal_links WHERE pessoa_id = $1 AND revogado_em IS NOT NULL AND ultimo_acesso_em > revogado_em`, x.c1) != 0 {
		t.Fatal("acesso registrado depois de o cliente ser inativado")
	}
	if contar(t, h, `SELECT count(*) FROM cliente_portal_links WHERE pessoa_id = $1 AND revogado_em IS NULL`, x.c1) != 0 {
		t.Fatal("inativar o cliente deveria revogar os links dele")
	}

	// intervalo mínimo de 1 minuto por cliente; conta de outro cliente não vale como motivo do envio
	expect(t, x.e.c.do("POST", "/v1/clientes/"+x.c2+"/portal", map[string]any{"canal": "manual"}), 200)
	expect(t, x.e.c.do("POST", "/v1/clientes/"+x.c2+"/portal", map[string]any{"canal": "manual"}), 429)
	x.envelhecer(t, x.c2)
	contaC1 := x.e.receber(t, map[string]any{"pessoa_id": x.c1, "valor": "10,00"})[0]
	expect(t, x.e.c.do("POST", "/v1/clientes/"+x.c2+"/portal", map[string]any{"canal": "manual", "lancamento_id": contaC1}), 404)
	expect(t, x.e.c.do("POST", "/v1/clientes/"+x.c2+"/portal", map[string]any{"canal": "manual", "lancamento_id": uuid.NewString()}), 404)

	// entradas inválidas
	expect(t, x.e.c.do("POST", "/v1/clientes/"+x.c2+"/portal", map[string]any{"canal": "email", "validade_dias": 15}), 422)
	expect(t, x.e.c.do("POST", "/v1/clientes/"+x.c2+"/portal", map[string]any{"canal": "pombo"}), 422)
	expect(t, x.e.c.do("POST", "/v1/clientes/"+uuid.NewString()+"/portal", map[string]any{"canal": "email"}), 404)
	// WhatsApp desligado neste servidor (chave geral): nada é criado
	antes := contar(t, h, `SELECT count(*) FROM cliente_portal_links WHERE pessoa_id = $1`, x.c2)
	expect(t, x.e.c.do("POST", "/v1/clientes/"+x.c2+"/portal", map[string]any{"canal": "whatsapp"}), 409)
	if contar(t, h, `SELECT count(*) FROM cliente_portal_links WHERE pessoa_id = $1`, x.c2) != antes {
		t.Fatal("o envio recusado deixou um link vivo")
	}

	// nenhum segredo nem dado pessoal nos logs
	saida := logs.String()
	for _, segredo := range []string{tok, tok2, tok3, tok4, tokVelho, x.email1, "portal1@", "Mercado Aurora", "75999990001"} {
		if strings.Contains(saida, segredo) {
			t.Fatalf("o log guardou %q", segredo)
		}
	}
	if !strings.Contains(saida, "/v1/publico/portal/{token}") {
		t.Fatalf("o acesso ao portal deveria aparecer mascarado no log: %.600s", saida)
	}
}

func TestPortalClienteLimitePorIP(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteIPPorMin = 5 })
	var ultimo resp
	vistos := 0
	for i := 0; i < 8; i++ {
		ultimo = h.anon().do("GET", "/v1/publico/portal/AAAAAAAAAAAAAAAAAAAA"+fmt.Sprint(i%10)+"A", nil)
		if ultimo.Status == 404 {
			vistos++
		}
	}
	if ultimo.Status != 429 || vistos == 0 || vistos > 5 {
		t.Fatalf("o limite por IP deveria barrar a tentativa em série (404 vistos: %d, último: %d)", vistos, ultimo.Status)
	}
}

// O destino do link por e-mail sai com a máscara das telas («p•••@dominio»), sem revelar o tamanho do endereço.
func TestPortalClienteEmailMascaradoNaLista(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.AppURL = "http://app.nitrous.test" })
	x := novoCenarioPortal(t, h, "Portal Mascara")
	x.enviar(t, x.c1, map[string]any{"canal": "email"})

	r := x.e.c.do("GET", "/v1/clientes/"+x.c1+"/portal", nil)
	expect(t, r, 200)
	var links []map[string]any
	r.JSON(&links)
	if len(links) != 1 {
		t.Fatalf("lista: %s", r.Body)
	}
	want := platformtexto.MascararEmail(x.email1)
	if want != "p•••@nitrous.test" {
		t.Fatalf("máscara inesperada: %q", want)
	}
	if links[0]["destino"] != want {
		t.Fatalf("destino = %v, esperava %q: %s", links[0]["destino"], want, r.Body)
	}
	if strings.Contains(string(r.Body), "portal1") || strings.Contains(string(r.Body), "*") {
		t.Fatalf("o endereço ou a máscara antiga vazaram na lista: %s", r.Body)
	}
}

func TestPortalClienteWhatsAppAtrasDaChaveEDoConsentimento(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.AppURL = "http://app.nitrous.test"; c.MensageriaSituacao = true })
	x := novoCenarioPortal(t, h, "Portal Zap")
	h.app.MensageriaFake.Reiniciar()
	zap := map[string]any{"canal": "whatsapp"}

	// canal da empresa desligado
	expect(t, x.e.c.do("POST", "/v1/clientes/"+x.c1+"/portal", zap), 409)
	expect(t, x.e.c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": true, "remetente": "5575900000000", "credenciais": map[string]string{"token": "segredo-do-bot-123"}}), 200)

	// sem consentimento: a mensagem fica bloqueada e o link não fica vivo
	expect(t, x.e.c.do("POST", "/v1/clientes/"+x.c1+"/portal", zap), 409)
	x.envelhecer(t, x.c1)
	if contar(t, h, `SELECT count(*) FROM cliente_portal_links WHERE pessoa_id = $1 AND revogado_em IS NULL`, x.c1) != 0 {
		t.Fatal("link vivo sem ter chegado ao cliente")
	}
	if n := len(h.app.MensageriaFake.Enviadas()); n != 0 {
		t.Fatalf("mensagem saiu sem consentimento: %d", n)
	}

	// com consentimento: entra na fila (o provedor falso é o único que existe aqui)
	expect(t, x.e.c.do("POST", "/v1/canais-mensagem/consentimentos", map[string]any{"canal": "whatsapp", "contato": "75999990001", "situacao": "concedido", "origem": "manual"}), 201)
	r := x.e.c.do("POST", "/v1/clientes/"+x.c1+"/portal", zap)
	expect(t, r, 200)
	if _, tem := r.M()["url"]; tem {
		t.Fatalf("o link não pode voltar na resposta: %s", r.Body)
	}
	if contar(t, h, `SELECT count(*) FROM msg_outbox WHERE origem = 'portal_cliente' AND estado = 'pendente'`) != 1 {
		t.Fatal("a mensagem deveria estar na fila")
	}
	// a lista mostra o destino mascarado
	r = x.e.c.do("GET", "/v1/clientes/"+x.c1+"/portal", nil)
	if strings.Contains(string(r.Body), "75999990001") {
		t.Fatalf("destino sem máscara: %s", r.Body)
	}
}

func TestPortalClienteDanfePDFDoCliente(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Mercado Portal PDF", nil, true)
	n := novaNFe(t, c, x, nil)
	emitida := c.do("POST", "/v1/fiscal/nfe/"+n["id"].(string)+"/emitir", nil)
	expect(t, emitida, 200)
	id := n["id"].(string)
	mk := func(doc, nome string) string {
		m := clientePJ(doc, nome)
		r := c.do("POST", "/v1/clientes", m)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	dono, outro := mk("04221987000125", "Cliente Dono"), mk("11222333000181", "Cliente Outro")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET destinatario_id = $2 WHERE id = $1`, id, dono); err != nil {
		t.Fatal(err)
	}
	gerar := func(cliente string) string {
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE cliente_portal_links SET created_at = created_at - interval '5 minutes' WHERE pessoa_id = $1`, cliente); err != nil {
			t.Fatal(err)
		}
		r := c.do("POST", "/v1/clientes/"+cliente+"/portal", map[string]any{"canal": "manual"})
		expect(t, r, 200)
		return reLinkPortal.FindStringSubmatch(r.M()["url"].(string))[1]
	}
	pdf := h.anon().do("GET", "/v1/publico/portal/"+gerar(dono)+"/notas/"+id+"/danfe/pdf", nil)
	expect(t, pdf, 200)
	if !bytes.HasPrefix(pdf.Body, []byte("%PDF-")) || pdf.Header.Get("Content-Type") != "application/pdf" {
		t.Fatalf("PDF inválido: %v", pdf.Header)
	}
	xml := h.anon().do("GET", "/v1/publico/portal/"+gerar(dono)+"/notas/"+id+"/xml", nil)
	expect(t, xml, 200)
	if !bytes.Contains(xml.Body, []byte("<")) {
		t.Fatal("XML vazio")
	}
	// o link de outro cliente da mesma empresa não alcança a nota
	tokOutro := gerar(outro)
	expect(t, h.anon().do("GET", "/v1/publico/portal/"+tokOutro+"/notas/"+id+"/danfe/pdf", nil), 404)
	expect(t, h.anon().do("GET", "/v1/publico/portal/"+tokOutro+"/notas/"+id+"/xml", nil), 404)
}

func TestIsolamentoPortalCliente(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.AppURL = "http://app.nitrous.test" })
	a := novoCenarioPortal(t, h, "Portal Iso A")
	b := novoCenarioPortal(t, h, "Portal Iso B")
	_, tokA := a.enviar(t, a.c1, map[string]any{"canal": "manual"})
	var linkA string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM cliente_portal_links WHERE tenant_id = $1`, a.tenant).Scan(&linkA); err != nil {
		t.Fatal(err)
	}

	// B não vê, não envia e não revoga nada da A
	expect(t, b.e.c.do("GET", "/v1/clientes/"+a.c1+"/portal", nil), 404)
	expect(t, b.e.c.do("POST", "/v1/clientes/"+a.c1+"/portal", map[string]any{"canal": "manual"}), 404)
	expect(t, b.e.c.do("DELETE", "/v1/clientes/"+a.c1+"/portal/"+linkA, nil), 404)
	expect(t, b.e.c.do("DELETE", "/v1/clientes/"+a.c1+"/portal", nil), 404)
	expect(t, b.e.c.do("DELETE", "/v1/clientes/"+b.c1+"/portal/"+linkA, nil), 404)
	expect(t, h.anon().do("GET", "/v1/publico/portal/"+tokA, nil), 200) // o link da A segue vivo
	// o link da A só enxerga dados da A
	r := h.anon().do("GET", "/v1/publico/portal/"+tokA, nil)
	if strings.Contains(string(r.Body), "Portal Iso B") {
		t.Fatalf("vazou dado da B: %s", r.Body)
	}

	txEmpresa(t, h, b.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		var outras int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM cliente_portal_links WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
			return err
		}
		if outras != 0 {
			return fmt.Errorf("a empresa B enxerga %d link(s) da A", outras)
		}
		return nil
	})
	// FK composta: o link da B não aponta para cliente da A
	_, err := h.db.Sys.Exec(context.Background(), `INSERT INTO cliente_portal_links (tenant_id, pessoa_id, token_hash, expira_em, canal) VALUES ($1, $2, repeat('a', 64), now() + interval '1 day', 'manual')`, b.tenant, a.c1)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar o cliente de outra empresa: %v", err)
	}
	txEmpresa(t, h, b.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO cliente_portal_links (tenant_id, pessoa_id, token_hash, expira_em, canal) VALUES ($1, $2, repeat('b', 64), now() + interval '1 day', 'manual')`, a.tenant, a.c1); err == nil {
			return fmt.Errorf("B gravou link em nome da A")
		}
		return nil
	})
}

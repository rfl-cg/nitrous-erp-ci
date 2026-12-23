package app_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mail/mailtest"
)

// LINK-01: validade, cancelamento e renovação dos links públicos por token.

const msgLinkIndisponivel = "Este link não existe mais ou venceu. Peça um novo à loja."

// emDias é o «vale até» de um link com tantos dias a partir de hoje (America/Sao_Paulo).
func emDias(dias int) string { return diaRelogio(dias) }

type situacaoLink struct {
	Link     string `json:"link"`
	ValeAte  string `json:"vale_ate"`
	Situacao string `json:"situacao"`
}

func linkDe(t *testing.T, c *client, metodo, base string) situacaoLink {
	t.Helper()
	r := c.do(metodo, base+"/link", nil)
	expect(t, r, 200)
	var s situacaoLink
	r.JSON(&s)
	return s
}

// semLink confere que o endereço público responde o mesmo 404 de um endereço que nunca existiu, sem dado da empresa.
func semLink(t *testing.T, h *harness, caminho, inexistente, proibido string) {
	t.Helper()
	r, base := h.anon().do("GET", caminho, nil), h.anon().do("GET", inexistente, nil)
	if r.Status != 404 || !strings.Contains(string(r.Body), msgLinkIndisponivel) {
		t.Fatalf("%s: esperava 404 com o aviso de link, veio %d %s", caminho, r.Status, r.Body)
	}
	if semIds(r.Body) != semIds(base.Body) || r.Status != base.Status {
		t.Errorf("%s: difere do link inexistente: %s x %s", caminho, r.Body, base.Body)
	}
	if proibido != "" && strings.Contains(string(r.Body), proibido) {
		t.Errorf("%s: vazou %q", caminho, proibido)
	}
}

func sqlLink(t *testing.T, h *harness, sql string, args ...any) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func TestLinkPublicoPedido(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Link Pedido")
	x := montarVendas(t, c)
	id, tok := novoOrcamentoAss(t, c, x, x.cliente, "")
	pub := func(tk string) string { return "/v1/publico/pedidos/" + tk }
	nada := pub("zzzzzzzzzzzzzzzzzzzzzzzzzz")

	expect(t, h.anon().do("GET", pub(tok), nil), 200)
	s := linkDe(t, c, "GET", "/v1/orcamentos/"+id)
	if s.Situacao != "ativo" || s.ValeAte != emDias(90) || !strings.HasSuffix(s.Link, "/"+tok) {
		t.Fatalf("link novo: %+v (token %s)", s, tok)
	}
	if n := contar(t, h, `SELECT count(*) FROM pedidos WHERE id = $1 AND token IS NULL`, id); n != 1 {
		t.Fatal("o token não deveria ficar em claro no pedido")
	}

	// vencido: o mesmo 404 de um link inexistente, na página, na abertura, na assinatura e nos opcionais
	sqlLink(t, h, `UPDATE links_publicos SET expira_em = now() - interval '1 minute' WHERE pedido_id = $1`, id)
	semLink(t, h, pub(tok), nada, "Mercado Serra")
	expect(t, abrir(h, tok, "sessao-link-vencido01", uaPessoa, "203.0.113.9", nil), 404)
	if s = linkDe(t, c, "GET", "/v1/orcamentos/"+id); s.Situacao != "vencido" {
		t.Fatalf("vencido: %+v", s)
	}

	// enviar de novo renova o mesmo endereço
	expect(t, c.do("POST", "/v1/orcamentos/enviar", map[string]any{"ids": []string{id}, "para": "compras@serra.nitrous.test"}), 200)
	if s = linkDe(t, c, "GET", "/v1/orcamentos/"+id); s.Situacao != "ativo" || s.ValeAte != emDias(90) || !strings.HasSuffix(s.Link, "/"+tok) {
		t.Fatalf("renovado: %+v", s)
	}
	expect(t, h.anon().do("GET", pub(tok), nil), 200)

	// cancelar: para na hora; gerar: outro endereço, o antigo continua fora
	if s = linkDe(t, c, "DELETE", "/v1/orcamentos/"+id); s.Situacao != "cancelado" || s.Link != "" {
		t.Fatalf("cancelado: %+v", s)
	}
	semLink(t, h, pub(tok), nada, "Mercado Serra")
	r := c.do("GET", "/v1/orcamentos/"+id, nil)
	expect(t, r, 200)
	if r.M()["link"] != "" || r.M()["token"] != "" {
		t.Fatalf("o pedido ainda mostra o link cancelado: %v %v", r.M()["link"], r.M()["token"])
	}
	s = linkDe(t, c, "POST", "/v1/orcamentos/"+id)
	novo := tokenDoLink(s.Link)
	if s.Situacao != "ativo" || novo == "" || novo == tok {
		t.Fatalf("gerado: %+v", s)
	}
	expect(t, h.anon().do("GET", pub(novo), nil), 200)
	semLink(t, h, pub(tok), nada, "")
	for _, acao := range []string{"link_gerado", "link_cancelado"} {
		if contar(t, h, `SELECT count(*) FROM audit_log WHERE entidade = 'pedido' AND entidade_id = $1 AND acao = $2`, id, acao) != 1 {
			t.Errorf("auditoria %s", acao)
		}
	}
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE strpos(dados::text, $1) > 0 OR strpos(dados::text, $2) > 0`, tok, novo); n != 0 {
		t.Errorf("token na auditoria: %d", n)
	}

	// link já enviado antes desta versão (token em claro na linha): continua abrindo, com 90 dias, e é cifrado no primeiro uso
	const antigo = "linkantigojaenviado0000001"
	sqlLink(t, h, `UPDATE pedidos SET token = $2 WHERE id = $1`, id, antigo)
	expect(t, h.anon().do("GET", pub(antigo), nil), 200)
	if contar(t, h, `SELECT count(*) FROM pedidos WHERE id = $1 AND token IS NULL`, id) != 1 {
		t.Error("o link antigo não foi cifrado no primeiro uso")
	}
	expect(t, h.anon().do("GET", pub(antigo), nil), 200)
	if s = linkDe(t, c, "GET", "/v1/orcamentos/"+id); s.ValeAte != emDias(90) || !strings.HasSuffix(s.Link, antigo) {
		t.Fatalf("link antigo: %+v", s)
	}

	// o orçamento nunca vence antes da própria validade
	sqlLink(t, h, `UPDATE pedidos SET validade_ate = $2::date WHERE id = $1`, id, emDias(200))
	if s = linkDe(t, c, "GET", "/v1/orcamentos/"+id); s.ValeAte != emDias(200) {
		t.Fatalf("validade do orçamento: %+v", s)
	}

	// outra empresa não vê nem mexe
	b, _ := h.empresa("Link Pedido B")
	for _, m := range []string{"GET", "POST", "DELETE"} {
		expect(t, b.do(m, "/v1/orcamentos/"+id+"/link", nil), 404)
	}
	expect(t, h.anon().do("GET", pub(antigo), nil), 200)

	// quem só vê consulta; quem edita cancela
	soVe := pixUsuario(t, h, c, "SoVeLink", "vendas.orcamentos.ver")
	expect(t, soVe.do("GET", "/v1/orcamentos/"+id+"/link", nil), 200)
	expect(t, soVe.do("POST", "/v1/orcamentos/"+id+"/link", nil), 403)
	expect(t, soVe.do("DELETE", "/v1/orcamentos/"+id+"/link", nil), 403)
}

// Orçamento assinado continua assinado depois de o link vencer.
func TestLinkPublicoPedidoAssinado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Link Assinado")
	x := montarVendas(t, c)
	id, tok := novoOrcamentoAss(t, c, x, x.cliente, "")
	r := c.do("GET", "/v1/orcamentos/"+id, nil)
	sit := r.M()["situacao"].(map[string]any)["id"].(string)
	ligarAssinatura(t, c, "/v1/situacoes-pedido?etapa=orcamento", "/v1/situacoes-pedido/orcamento/"+sit)
	hash := assinaturaDe(h.anon().do("GET", "/v1/publico/pedidos/"+tok, nil))["hash_atual"]
	expect(t, aceite(h, "/v1/publico/pedidos/"+tok+"/assinar", map[string]any{"nome": "Ana Paula Lima", "concordo": true, "hash": hash}), 200)
	sqlLink(t, h, `UPDATE links_publicos SET expira_em = now() - interval '1 minute' WHERE pedido_id = $1`, id)
	expect(t, h.anon().do("GET", "/v1/publico/pedidos/"+tok, nil), 404)
	expect(t, aceite(h, "/v1/publico/pedidos/"+tok+"/assinar", map[string]any{"nome": "Ana Paula Lima", "concordo": true, "hash": hash}), 404)
	r = c.do("GET", "/v1/orcamentos/"+id, nil)
	if a := assinaturaDe(r); a["nome"] != "Ana Paula Lima" || a["assinado_em"] == nil {
		t.Fatalf("assinatura perdida: %v", a)
	}
}

func TestLinkPublicoLojas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Link Lojas")
	v := montarVendas(t, x.admin)
	r := x.adminB.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": v.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": v.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	id, tok := r.M()["id"].(string), r.M()["token"].(string)
	for _, m := range []string{"GET", "POST", "DELETE"} {
		if rr := x.soA.do(m, "/v1/orcamentos/"+id+"/link", nil); rr.Status != 403 && rr.Status != 404 {
			t.Errorf("%s de outra loja: %d %s", m, rr.Status, rr.Body)
		}
	}
	expect(t, h.anon().do("GET", "/v1/publico/pedidos/"+tok, nil), 200)
}

func TestLinkPublicoDanfe(t *testing.T) {
	h := setup(t)
	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: true, Mail: h.app.Mail, AppURL: "https://erp.nitrous.test"}) // o link leva o endereço do sistema
	cen := semearPacote(t, h, "Link Danfe")
	c := cen.x.admin
	var id string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM notas_fiscais WHERE tenant_id = $1 AND chave = $2`, cen.tenant, cen.chaveNFeA).Scan(&id); err != nil {
		t.Fatal(err)
	}
	tok := "tok" + id
	pub := func(tk string) string { return "/v1/publico/notas/" + tk + "/danfe" }
	nada := pub("zzzzzzzzzzzzzzzzzzzzzzzzzz")
	base := "/v1/fiscal/nfe/" + id

	expect(t, h.anon().do("GET", pub(tok), nil), 200)
	s := linkDe(t, c, "GET", base)
	if s.Situacao != "ativo" || s.ValeAte != emDias(365) || !strings.Contains(s.Link, tok) {
		t.Fatalf("link da nota já enviada: %+v", s)
	}
	sqlLink(t, h, `UPDATE links_publicos SET expira_em = now() - interval '1 minute' WHERE nota_id = $1`, id)
	semLink(t, h, pub(tok), nada, "Cliente Teste")
	semLink(t, h, pub(tok)+"/pdf", nada+"/pdf", "")
	if s = linkDe(t, c, "DELETE", base); s.Situacao != "cancelado" || s.Link != "" {
		t.Fatalf("cancelado: %+v", s)
	}
	s = linkDe(t, c, "POST", base)
	novo := tokenDoLink(strings.TrimSuffix(s.Link, "/danfe"))
	if s.Situacao != "ativo" || novo == "" || novo == tok {
		t.Fatalf("gerado: %+v", s)
	}
	expect(t, h.anon().do("GET", pub(novo), nil), 200)
	semLink(t, h, pub(tok), nada, "")
	// a NFC-e não responde pela rota da NF-e
	expect(t, c.do("GET", "/v1/fiscal/nfce/"+id+"/link", nil), 404)
	outro, _ := h.empresa("Link Danfe B")
	for _, m := range []string{"GET", "POST", "DELETE"} {
		expect(t, outro.do(m, base+"/link", nil), 404)
	}
	soVe := pixUsuario(t, h, c, "SoVeDanfe", "fiscal.notas.ver")
	expect(t, soVe.do("GET", base+"/link", nil), 200)
	expect(t, soVe.do("DELETE", base+"/link", nil), 403)
}

func TestLinkPublicoCotacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Link Cotacao")
	base := carregarBase(t, c)
	f1 := fornecedor(t, c, "04221987000125", "Fornecedor Um")
	f2 := fornecedor(t, c, "11222333000181", "Fornecedor Dois")
	rp := c.do("POST", "/v1/produtos", produto(base, "Item cotado", nil))
	expect(t, rp, 201)
	r := c.do("POST", "/v1/cotacoes", map[string]any{"data": emDias(0), "prazo": emDias(10),
		"fornecedores": []map[string]any{{"fornecedor_id": f1, "email": "f1@nitrous.test"}, {"fornecedor_id": f2, "email": "f2@nitrous.test"}},
		"itens":        []map[string]any{{"item_id": rp.M()["id"], "quantidade": "2"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	rota := func(f string) string { return "/v1/cotacoes/" + id + "/fornecedores/" + f }
	pub := func(tk string) string { return "/v1/publico/cotacoes/" + tk }
	nada := pub("zzzzzzzzzzzzzzzzzzzzzzzzzz")

	s1, s2 := linkDe(t, c, "GET", rota(f1)), linkDe(t, c, "GET", rota(f2))
	if s1.Situacao != "ativo" || s1.ValeAte != emDias(10) || s2.Link == "" {
		t.Fatalf("o link vale até o prazo de resposta: %+v %+v", s1, s2)
	}
	tok1, tok2 := tokenDoLink(s1.Link), tokenDoLink(s2.Link)
	expect(t, h.anon().do("GET", pub(tok1), nil), 200)
	linkDe(t, c, "DELETE", rota(f1))
	semLink(t, h, pub(tok1), nada, "Fornecedor Um")
	expect(t, h.anon().do("GET", pub(tok2), nil), 200)

	// sem prazo de resposta vale o prazo configurado
	sqlLink(t, h, `UPDATE cotacoes SET prazo = NULL WHERE id = $1`, id)
	if s := linkDe(t, c, "GET", rota(f2)); s.ValeAte != emDias(30) {
		t.Fatalf("sem prazo: %+v", s)
	}
	// enviar de novo renova o cancelado com outro endereço
	expect(t, c.do("POST", "/v1/cotacoes/"+id+"/enviar", map[string]any{}), 200)
	novo := linkDe(t, c, "GET", rota(f1))
	if novo.Situacao != "ativo" || tokenDoLink(novo.Link) == tok1 {
		t.Fatalf("reenviado: %+v", novo)
	}
	expect(t, h.anon().do("GET", pub(tokenDoLink(novo.Link)), nil), 200)
	semLink(t, h, pub(tok1), nada, "")

	outro, _ := h.empresa("Link Cotacao B")
	expect(t, outro.do("DELETE", rota(f2)+"/link", nil), 404)
	soVe := pixUsuario(t, h, c, "SoVeCot", "estoque.cotacoes.ver")
	expect(t, soVe.do("GET", rota(f2)+"/link", nil), 200)
	expect(t, soVe.do("DELETE", rota(f2)+"/link", nil), 403)
}

func TestLinkPublicoPacoteContador(t *testing.T) {
	h := setup(t)
	cen := semearPacote(t, h, "Link Pacote")
	c := cen.x.admin
	r := c.do("POST", "/v1/fiscal/pacote-contador", map[string]any{"mes": mesPacote})
	expect(t, r, 200)
	id := r.M()["id"].(string)
	esperarPacote(t, c, id)
	base := "/v1/fiscal/pacote-contador/" + id

	if s := linkDe(t, c, "GET", base); s.Situacao != "sem_link" {
		t.Fatalf("nunca enviado: %+v", s)
	}
	s := linkDe(t, c, "POST", base)
	if s.Situacao != "ativo" || s.ValeAte != emDias(90) {
		t.Fatalf("gerado: %+v", s)
	}
	caminho := s.Link[strings.Index(s.Link, "/v1/publico/"):]
	expect(t, h.anon().do("GET", caminho, nil), 200)
	if s = linkDe(t, c, "DELETE", base); s.Situacao != "cancelado" {
		t.Fatalf("cancelado: %+v", s)
	}
	semLink(t, h, caminho, "/v1/publico/pacote-contador/qualquer.coisa", "")
	expect(t, c.do("PUT", "/v1/configuracoes/links-publicos", map[string]any{"pedido": 90, "nota": 365, "cotacao": 30, "pacote": 7, "promocao": 365}), 200)
	s = linkDe(t, c, "POST", base)
	if s.ValeAte != emDias(7) {
		t.Fatalf("prazo configurado: %+v", s)
	}
	novo := s.Link[strings.Index(s.Link, "/v1/publico/"):]
	expect(t, h.anon().do("GET", novo, nil), 200)
	semLink(t, h, caminho, "/v1/publico/pacote-contador/qualquer.coisa", "")

	outro, _ := h.empresa("Link Pacote B")
	expect(t, outro.do("DELETE", base+"/link", nil), 404)
	soB := usuarioComLojas(t, h, c, "Pacote Link So B", []string{"fiscal.pacote_contador"}, []string{cen.x.lojaB})
	if rr := soB.do("DELETE", base+"/link", nil); rr.Status != 403 && rr.Status != 404 {
		t.Errorf("pacote de outra loja: %d %s", rr.Status, rr.Body)
	}
}

func TestLinkPublicoValidades(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Link Validades")
	const rota = "/v1/configuracoes/links-publicos"
	ler := func(cli *client) string {
		r := cli.do("GET", rota, nil)
		expect(t, r, 200)
		m := r.M()
		return fmt.Sprint(m["pedido"], m["nota"], m["cotacao"], m["pacote"], m["promocao"])
	}
	if v := ler(c); v != "90 365 30 90 365" {
		t.Fatalf("padrões: %s", v)
	}
	corpo := func(pedido, nota int) map[string]any {
		return map[string]any{"pedido": pedido, "nota": nota, "cotacao": 30, "pacote": 90, "promocao": 365}
	}
	for _, v := range [][2]int{{6, 365}, {366, 365}, {90, 1826}, {90, 6}} {
		expect(t, c.do("PUT", rota, corpo(v[0], v[1])), 422)
	}
	expect(t, c.do("PUT", rota, corpo(10, 1825)), 200)
	if v := ler(c); v != "10 1825 30 90 365" {
		t.Fatalf("salvos: %s", v)
	}
	x := montarVendas(t, c)
	id, _ := novoOrcamentoAss(t, c, x, x.cliente, "")
	if s := linkDe(t, c, "GET", "/v1/orcamentos/"+id); s.ValeAte != emDias(10) {
		t.Fatalf("orçamento novo: %+v", s)
	}
	sem := pixUsuario(t, h, c, "SemConfigLink", "vendas.orcamentos.ver")
	expect(t, sem.do("GET", rota, nil), 403)
	expect(t, sem.do("PUT", rota, corpo(20, 365)), 403)
	b, _ := h.empresa("Link Validades B")
	if v := ler(b); v != "90 365 30 90 365" {
		t.Fatalf("a outra empresa viu os prazos: %s", v)
	}
}

func TestIsolamentoLinksPublicos(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Link Isolamento")
	x := montarVendas(t, c)
	novoOrcamentoAss(t, c, x, x.cliente, "")
	expect(t, c.do("PUT", "/v1/configuracoes/links-publicos", map[string]any{"pedido": 30, "nota": 365, "cotacao": 30, "pacote": 90, "promocao": 365}), 200)
	for _, tabela := range []string{"links_publicos", "links_publicos_validade"} {
		if contar(t, h, `SELECT count(*) FROM `+tabela) == 0 {
			t.Fatalf("%s sem linhas para conferir", tabela)
		}
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem empresa", tabela, n)
		}
	}
}

func TestMCPLinkPublico(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Link MCP")
	x := montarVendas(t, c)
	id, tok := novoOrcamentoAss(t, c, x, x.cliente, "")
	regrasMCP(t, c, true, map[string]string{"sistema": "liberar"})
	s := h.sessaoMCPNome(t, c, "Agente links", "mcp:read", "mcp:write")
	chamar := func(nome string, args map[string]any) string {
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			t.Fatalf("%s: %s", nome, textoMCP(res))
		}
		return textoMCP(res)
	}
	alvo := map[string]any{"tipo": "orcamento", "id": id}
	if txt := chamar("ver_link_publico", alvo); !strings.Contains(txt, `"situacao":"ativo"`) || !strings.Contains(txt, tok) {
		t.Fatalf("ver: %s", txt)
	}
	if txt := chamar("cancelar_link_publico", alvo); !strings.Contains(txt, `"situacao":"cancelado"`) {
		t.Fatalf("cancelar: %s", txt)
	}
	expect(t, h.anon().do("GET", "/v1/publico/pedidos/"+tok, nil), 404)
	if txt := chamar("gerar_link_publico", alvo); !strings.Contains(txt, `"situacao":"ativo"`) || strings.Contains(txt, tok) {
		t.Fatalf("gerar: %s", txt)
	}
	leitura := h.sessaoMCPNome(t, c, "Agente links leitura", "mcp:read")
	res, err := leitura.CallTool(context.Background(), &mcp.CallToolParams{Name: "cancelar_link_publico", Arguments: alvo})
	if err == nil && !res.IsError {
		t.Fatalf("chave de leitura cancelou: %s", textoMCP(res))
	}
}

// Cancelar o link de uma promoção para o «ver no navegador» já enviado.
func TestLinkPublicoPromocao(t *testing.T) {
	smtp := servidorFalso(t, mailtest.Opcoes{})
	h := setupCfg(t, func(cfg *config.Config) {
		cfg.SMTPAddr = fmt.Sprintf("%s:%d", smtp.Host, smtp.Porta)
		cfg.SMTPFrom = "envio@nitrous.test"
		cfg.MarketingMailpit = true
		cfg.PublicURL = "https://api.nitrous.test"
		cfg.AppURL = "https://app.nitrous.test"
		cfg.SMTPBrevoWebhookSecret = "segredo-webhook-campanha"
	})
	ctx := context.Background()
	sqlLink(t, h, "TRUNCATE mk_cota_diaria")
	a, _ := h.empresa("Link Promocao")
	cli := clienteMarketing(t, a, "promo-link@nitrous.test")
	expect(t, a.do("PUT", "/v1/clientes/"+cli+"/consentimento-email", map[string]any{"ativo": true, "origem": "campo"}), 200)
	r := a.do("POST", "/v1/marketing/campanhas", map[string]any{"nome": "Oferta", "assunto": "Ofertas", "combinar": "e", "condicoes": []any{},
		"blocos": []any{map[string]any{"tipo": "texto", "texto": "Olá"}}})
	expect(t, r, 200)
	id := r.M()["id"].(string)
	base := "/v1/marketing/campanhas/" + id
	bahia := time.FixedZone("Bahia", -3*60*60)
	hoje := relogioFixo(t).In(bahia)
	inicio := time.Date(hoje.Year(), hoje.Month(), hoje.Day()+1, 8, 0, 0, 0, bahia)
	expect(t, a.do("POST", base+"/enviar", map[string]any{"versao": r.M()["versao"], "agendada_para": inicio}), 200)
	for i := 0; i <= 3; i++ {
		if _, err := h.app.Marketing.RodarFila(ctx, inicio.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	msgs := smtp.Mensagens()
	if len(msgs) != 1 {
		t.Fatalf("envios: %d", len(msgs))
	}
	caminho := regexp.MustCompile(`/v1/publico/marketing/mensagem/[A-Za-z0-9._-]+`).FindString(msgs[0].Dados)
	if caminho == "" {
		t.Fatalf("sem o link de ver no navegador: %s", msgs[0].Dados)
	}
	expect(t, h.anon().do("GET", caminho, nil), 200)
	// a fila do teste roda com o relógio de amanhã (janela de envio); em produção o envio é registrado com a hora real
	sqlLink(t, h, `UPDATE mk_envios SET enviado_em = now() WHERE campanha_id = $1`, id)
	if s := linkDe(t, a, "GET", base); s.Situacao != "ativo" || s.ValeAte != emDias(365) {
		t.Fatalf("campanha: %+v", s)
	}
	if rr := a.do("POST", base+"/link", nil); rr.Status != 404 && rr.Status != 405 {
		t.Errorf("promoção não gera link: %d", rr.Status)
	}
	if s := linkDe(t, a, "DELETE", base); s.Situacao != "cancelado" {
		t.Fatalf("cancelada: %+v", s)
	}
	semLink(t, h, caminho, "/v1/publico/marketing/mensagem/qualquer.coisa", "")
	outro, _ := h.empresa("Link Promocao B")
	expect(t, outro.do("DELETE", base+"/link", nil), 404)
}

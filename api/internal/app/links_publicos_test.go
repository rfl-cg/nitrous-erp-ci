package app_test

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pressly/goose/v3"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/mail/mailtest"
	"nitrous/api/migrations"
)

// LINK-01: validade, cancelamento e renovação dos links públicos por token.

const msgLinkIndisponivel = "Este link não existe mais ou venceu. Solicite um novo à loja."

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
	var marcador string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT token FROM pedidos WHERE id = $1`, id).Scan(&marcador); err != nil || !strings.HasPrefix(marcador, "~") {
		t.Fatalf("o token não deveria ficar em claro no pedido: %q %v", marcador, err)
	}
	semLink(t, h, pub(marcador), nada, "") // o marcador não abre nada
	if contar(t, h, `SELECT count(*) FROM links_publicos l WHERE pedido_id = $1 AND (app_link_vence(l) AT TIME ZONE 'America/Sao_Paulo')::time = '00:00'`, id) != 1 {
		t.Error("o link vale o dia inteiro do «vale até»")
	}

	// vencido: o mesmo 404 de um link inexistente, na página, na abertura, na assinatura e nos opcionais
	sqlLink(t, h, `UPDATE links_publicos SET expira_em = now() - interval '2 days' WHERE pedido_id = $1`, id)
	semLink(t, h, pub(tok), nada, "Mercado Serra")
	expect(t, abrir(h, tok, "sessao-link-vencido01", uaPessoa, "203.0.113.9", nil), 404)
	if s = linkDe(t, c, "GET", "/v1/orcamentos/"+id); s.Situacao != "vencido" {
		t.Fatalf("vencido: %+v", s)
	}
	if m := c.do("GET", "/v1/orcamentos/"+id, nil).M(); m["link"] != "" || m["token"] != "" {
		t.Fatalf("o documento não mostra o endereço vencido: %v %v", m["link"], m["token"])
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
	if contar(t, h, `SELECT count(*) FROM pedidos WHERE id = $1 AND left(token, 1) = '~'`, id) != 1 {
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
	sqlLink(t, h, `UPDATE links_publicos SET expira_em = now() - interval '2 days' WHERE pedido_id = $1`, id)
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
	sqlLink(t, h, `UPDATE links_publicos SET expira_em = now() - interval '2 days' WHERE nota_id = $1`, id)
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

	// o prazo conta da autorização: o rascunho cujo link já passou, autorizado hoje, abre por 365 dias
	var rascunho string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM notas_fiscais WHERE tenant_id = $1 AND status = 'rascunho' AND numero = 5`, cen.tenant).Scan(&rascunho); err != nil {
		t.Fatal(err)
	}
	sqlLink(t, h, `UPDATE links_publicos SET expira_em = now() - interval '2 days' WHERE nota_id = $1`, rascunho)
	sqlLink(t, h, `UPDATE notas_fiscais SET status = 'autorizada' WHERE id = $1`, rascunho)
	if s = linkDe(t, c, "GET", "/v1/fiscal/nfe/"+rascunho); s.Situacao != "ativo" || s.ValeAte != emDias(365) {
		t.Fatalf("prazo do DANFE desde a autorização: %+v", s)
	}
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

// Enviar o portal estende só o que ele mostra, nas lojas de quem envia; nunca revive link cancelado ou vencido.
func TestLinkPublicoPortal(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.AppURL = "http://app.nitrous.test" })
	x := novoCenarioPortal(t, h, "Link Portal")
	ctx := context.Background()
	r := x.e.c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial B", "cnpj": "11222333000181"})
	expect(t, r, 201)
	lojaB := r.M()["id"].(string)
	soA := usuarioComLojas(t, h, x.e.c, "So A Portal", gruposAmplos, []string{x.loja.String()})

	situacao := func(nome string, edita bool) string {
		var id string
		if err := h.db.Sys.QueryRow(ctx, `INSERT INTO situacoes_pedido (id, tenant_id, etapa, nome, permite_edicao) VALUES (gen_random_uuid(), $1, 'orcamento', $2, $3)
			ON CONFLICT (tenant_id, etapa, nome) DO UPDATE SET permite_edicao = $3 RETURNING id::text`, x.tenant, nome, edita).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	aprovado, rascunho := situacao("Aprovado portal", false), situacao("Rascunho portal", true)
	numero := 9100
	pedido := func(cliente, loja, sit string) string {
		numero++
		var id string
		if err := h.db.Sys.QueryRow(ctx, `INSERT INTO pedidos (id, tenant_id, loja_id, etapa, numero_orcamento, cliente_id, token, total, data_orcamento, situacao_orcamento_id)
			VALUES (gen_random_uuid(), $1, $2, 'orcamento', $3, $4, $5, 88, current_date, $6) RETURNING id::text`,
			x.tenant, loja, numero, cliente, fmt.Sprintf("tok-portal-link-%d", numero), sit).Scan(&id); err != nil {
			t.Fatal(err)
		}
		sqlLink(t, h, `UPDATE links_publicos SET expira_em = now() + interval '1 day' WHERE pedido_id = $1`, id)
		return id
	}
	a := x.loja.String()
	vivo, vencido, cancelado := pedido(x.c1, a, aprovado), pedido(x.c1, a, aprovado), pedido(x.c1, a, aprovado)
	nunca, outraLoja := pedido(x.c1, a, rascunho), pedido(x.c1, lojaB, aprovado)
	sqlLink(t, h, `UPDATE links_publicos SET expira_em = now() - interval '2 days' WHERE pedido_id = $1`, vencido)
	expect(t, x.e.c.do("DELETE", "/v1/orcamentos/"+cancelado+"/link", nil), 200)

	longo := func(id string) bool {
		return contar(t, h, `SELECT count(*) FROM links_publicos l WHERE pedido_id = $1 AND revogado_em IS NULL AND app_link_vence(l) > now() + interval '20 days'`, id) == 1
	}
	enviar := func(c *client, cliente string) {
		y := x
		y.e.c = c
		r, _ := y.enviar(t, cliente, map[string]any{"canal": "manual", "validade_dias": 30})
		expect(t, r, 200)
	}
	confere := func(quando string, esperado map[string]bool) {
		t.Helper()
		for nome, id := range map[string]string{"vivo": vivo, "vencido": vencido, "cancelado": cancelado, "rascunho": nunca, "outra loja": outraLoja} {
			if longo(id) != esperado[nome] {
				t.Errorf("%s: %s estendido=%v, esperava %v", quando, nome, !esperado[nome], esperado[nome])
			}
		}
		if contar(t, h, `SELECT count(*) FROM links_publicos WHERE pedido_id = $1 AND expira_em < now()`, vencido) != 1 {
			t.Errorf("%s: o link vencido voltou a valer", quando)
		}
		if contar(t, h, `SELECT count(*) FROM links_publicos WHERE pedido_id = $1 AND revogado_em IS NOT NULL`, cancelado) != 1 {
			t.Errorf("%s: o link cancelado voltou", quando)
		}
	}
	// portal sem «pedidos» no escopo: nenhum documento é estendido (o escopo vem do próprio link gravado)
	t.Cleanup(func() {
		sqlLink(t, h, `ALTER TABLE cliente_portal_links ALTER COLUMN escopo SET DEFAULT '{boletos,notas,pedidos,vales}'`)
	})
	sqlLink(t, h, `ALTER TABLE cliente_portal_links ALTER COLUMN escopo SET DEFAULT '{boletos}'`)
	enviar(x.e.c, x.c1)
	confere("sem pedidos no escopo", map[string]bool{})
	sqlLink(t, h, `ALTER TABLE cliente_portal_links ALTER COLUMN escopo SET DEFAULT '{boletos,notas,pedidos,vales}'`)
	enviar(soA, x.c1)
	confere("quem só tem a loja A", map[string]bool{"vivo": true})
	enviar(x.e.c, x.c1)
	confere("quem tem as duas lojas", map[string]bool{"vivo": true, "outra loja": true})
}

// Anonimizar o cliente cancela o link (o cancelado continua cancelado) e não deixa token em claro.
func TestLinkPublicoAnonimizacao(t *testing.T) {
	h := setup(t)
	k := cenPrivacidade(t, h, "Link Anonimiza")
	cancelada, viva := k.venda(t, k.origem), k.venda(t, k.origem)
	tok := tokenDoLink(linkDe(t, k.c, "GET", "/v1/vendas/"+viva).Link)
	linkDe(t, k.c, "DELETE", "/v1/vendas/"+cancelada)
	expect(t, h.anon().do("GET", "/v1/publico/pedidos/"+tok, nil), 200)
	k.quitaContas(t, h, k.origem)
	var cod int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT codigo FROM pessoas WHERE id = $1`, k.origem).Scan(&cod); err != nil {
		t.Fatal(err)
	}
	expect(t, k.c.do("POST", "/v1/clientes/"+k.origem+"/privacidade/anonimizar", map[string]any{"confirmacao": "ANONIMIZAR " + itoa(cod)}), 200)
	for _, id := range []string{cancelada, viva} {
		if s := linkDe(t, k.c, "GET", "/v1/vendas/"+id); s.Situacao != "cancelado" || s.Link != "" {
			t.Errorf("depois de anonimizar: %+v", s)
		}
		if contar(t, h, `SELECT count(*) FROM pedidos WHERE id = $1 AND left(token, 1) = '~'`, id) != 1 {
			t.Error("sobrou token em claro")
		}
	}
	expect(t, h.anon().do("GET", "/v1/publico/pedidos/"+tok, nil), 404)
}

// A migration 1890 sobre links já enviados (token em claro nas três tabelas): eles continuam abrindo, com o prazo contado dela,
// a assinatura fica, e o código anterior ainda lê as colunas. O Down não apaga link cifrado sem avisar.
func TestMigracaoLinksJaEnviados(t *testing.T) {
	ctx := context.Background()
	h := setupCfg(t, func(c *config.Config) { c.AppURL = "http://app.nitrous.test" })
	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: true, Mail: h.app.Mail, AppURL: "https://erp.nitrous.test"})
	cen := semearPacote(t, h, "Link Migracao") // notas com token em claro «tok<id>»
	c := cen.x.admin
	x := montarVendas(t, c)
	pedido, tokPedido := novoOrcamentoAss(t, c, x, x.cliente, "")
	sit := c.do("GET", "/v1/orcamentos/"+pedido, nil).M()["situacao"].(map[string]any)["id"].(string)
	ligarAssinatura(t, c, "/v1/situacoes-pedido?etapa=orcamento", "/v1/situacoes-pedido/orcamento/"+sit)
	hash := assinaturaDe(h.anon().do("GET", "/v1/publico/pedidos/"+tokPedido, nil))["hash_atual"]
	expect(t, aceite(h, "/v1/publico/pedidos/"+tokPedido+"/assinar", map[string]any{"nome": "Ana Paula Lima", "concordo": true, "hash": hash}), 200)

	base := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Fornecedor Antigo")
	rp := c.do("POST", "/v1/produtos", produto(base, "Item cotado antigo", nil))
	expect(t, rp, 201)
	r := c.do("POST", "/v1/cotacoes", map[string]any{"data": emDias(0), "prazo": emDias(10),
		"fornecedores": []map[string]any{{"fornecedor_id": forn, "email": "forn@nitrous.test"}},
		"itens":        []map[string]any{{"item_id": rp.M()["id"], "quantidade": "2"}}})
	expect(t, r, 201)
	cotacao := r.M()["id"].(string)
	var nota string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM notas_fiscais WHERE tenant_id = $1 AND chave = $2`, cen.tenant, cen.chaveNFeA).Scan(&nota); err != nil {
		t.Fatal(err)
	}
	const antigoPedido, antigaCotacao = "antigopedidoenviado0000001", "antigacotacaoenviada000001"
	antigaNota := "tok" + nota

	banco, err := sql.Open("pgx", dbtest.Ambiente().Admin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = banco.Close() })
	provedor, err := goose.NewProvider(goose.DialectPostgres, banco, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = provedor.Up(context.Background()) })

	// há link cifrado: o Down se recusa a apagá-lo
	sqlLink(t, h, `UPDATE cotacao_fornecedores SET token = $2 WHERE cotacao_id = $1`, cotacao, antigaCotacao)
	if _, err := provedor.ApplyVersion(ctx, 1890, false); err == nil || !strings.Contains(err.Error(), "links cifrados") {
		t.Fatalf("o Down deveria se recusar: %v", err)
	}
	// o banco como era antes: sem a tabela dos links e com os tokens em claro. A 1980 (link da NFS-e) mexe na mesma tabela: desce e
	// sobe junto, senão os testes seguintes, no mesmo banco, ficam sem a coluna dela.
	sqlLink(t, h, `DELETE FROM links_publicos`)
	for _, versao := range []int64{1980, 1890} {
		if _, err := provedor.ApplyVersion(ctx, versao, false); err != nil {
			t.Fatal(err)
		}
	}
	sqlLink(t, h, `UPDATE pedidos SET token = $2 WHERE id = $1`, pedido, antigoPedido)
	for _, versao := range []int64{1890, 1980} {
		if _, err := provedor.ApplyVersion(ctx, versao, true); err != nil {
			t.Fatal(err)
		}
	}

	for nome, caso := range map[string]struct {
		coluna, id string
		dias       int
	}{"pedido": {"pedido_id", pedido, 90}, "nota": {"nota_id", nota, 365}} {
		if contar(t, h, `SELECT count(*) FROM links_publicos WHERE `+caso.coluna+` = $1 AND legado
			AND expira_em BETWEEN now() + make_interval(days => $2) - interval '1 hour' AND now() + make_interval(days => $2)`, caso.id, caso.dias) != 1 {
			t.Errorf("%s: o prazo conta da migration", nome)
		}
	}
	nada := "/v1/publico/pedidos/zzzzzzzzzzzzzzzzzzzzzzzzzz"
	expect(t, h.anon().do("GET", "/v1/publico/pedidos/"+antigoPedido, nil), 200)
	expect(t, h.anon().do("GET", "/v1/publico/notas/"+antigaNota+"/danfe", nil), 200)
	expect(t, h.anon().do("GET", "/v1/publico/cotacoes/"+antigaCotacao, nil), 200)
	if s := linkDe(t, c, "GET", "/v1/orcamentos/"+pedido); s.ValeAte != emDias(90) || !strings.HasSuffix(s.Link, antigoPedido) {
		t.Errorf("pedido migrado: %+v", s)
	}
	if s := linkDe(t, c, "GET", "/v1/fiscal/nfe/"+nota); s.ValeAte != emDias(365) || !strings.HasSuffix(s.Link, antigaNota) {
		t.Errorf("nota migrada: %+v", s)
	}
	if s := linkDe(t, c, "GET", "/v1/cotacoes/"+cotacao+"/fornecedores/"+forn); s.ValeAte != emDias(30) || !strings.HasSuffix(s.Link, antigaCotacao) {
		t.Errorf("cotação migrada (o maior entre 30 dias e o prazo de resposta): %+v", s)
	}
	if a := assinaturaDe(c.do("GET", "/v1/orcamentos/"+pedido, nil)); a["nome"] != "Ana Paula Lima" || a["assinado_em"] == nil {
		t.Errorf("assinatura perdida: %v", a)
	}

	// o código anterior lê o token como texto: nenhum registro, antigo ou novo, pode ficar nulo
	novo, _ := novoOrcamentoAss(t, c, x, x.cliente, "")
	for _, consulta := range []string{`SELECT token FROM pedidos`, `SELECT token FROM notas_fiscais`, `SELECT token FROM cotacao_fornecedores`} {
		rows, err := h.db.Sys.Query(ctx, consulta)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for rows.Next() {
			var tok string
			if err := rows.Scan(&tok); err != nil {
				t.Fatalf("%s: %v", consulta, err)
			}
			n++
		}
		rows.Close()
		if rows.Err() != nil || n == 0 {
			t.Fatalf("%s: %d linhas, %v", consulta, n, rows.Err())
		}
	}
	var marcador string
	if err := h.db.Sys.QueryRow(ctx, `SELECT token FROM pedidos WHERE id = $1`, novo).Scan(&marcador); err != nil {
		t.Fatal(err)
	}
	semLink(t, h, "/v1/publico/pedidos/"+marcador, nada, "")
}

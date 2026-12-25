package app_test

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/mail"
)

// NPS-01: pesquisa de satisfação pós-venda. A rotina diária publica «satisfacao.devida», o consumidor manda o e-mail (na memória,
// nunca um envio real) e o cliente responde pelo link público. Os e-mails de teste usam @nitrous.test.

type npsCen struct {
	c      *client
	tenant uuid.UUID
	loja   string
	x      cenarioVenda
	email  string
}

func novoNPS(t *testing.T, h *harness, nome string) npsCen {
	t.Helper()
	c, adminEmail := h.empresa(nome)
	n := npsCen{c: c, tenant: tenantDe(t, h, adminEmail), x: montarVendas(t, c), email: "compras@serra.nitrous.test"}
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM lojas WHERE tenant_id = $1 ORDER BY created_at LIMIT 1`, n.tenant).Scan(&n.loja); err != nil {
		t.Fatal(err)
	}
	n.consente(t, h, true)
	return n
}

func (n npsCen) consente(t *testing.T, h *harness, sim bool) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET promo_email_consentimento = $2, promo_email_em = now() WHERE id = $1`, n.x.cliente, sim); err != nil {
		t.Fatal(err)
	}
}

func (n npsCen) config(t *testing.T, ativo bool, dias int, lojas ...string) {
	t.Helper()
	if lojas == nil {
		lojas = []string{}
	}
	expect(t, n.c.do("PUT", "/v1/vendas/satisfacao/config", map[string]any{"ativo": ativo, "dias_apos": dias, "validade_dias": 30, "lojas": lojas}), 200)
}

// vendaPagaHa cria uma venda recebida e leva a data da baixa para «dias» dias atrás.
func (n npsCen) vendaPagaHa(t *testing.T, h *harness, dias int) uuid.UUID {
	t.Helper()
	venda := vendaRecebida(t, n.c, n.x, "3", "46,80")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lancamentos SET data_baixa = $2::date WHERE origem = 'venda' AND origem_id = $1`, venda, diaRelogio(-dias)); err != nil {
		t.Fatal(err)
	}
	return uuid.MustParse(venda)
}

var reLinkPesquisa = regexp.MustCompile(`/pesquisa/([A-Za-z0-9_-]+)`)

func (n npsCen) emails(h *harness) []mail.Msg { return emailsDoCliente(h, n.email) }

// token entrega o e-mail da pesquisa (o único) e devolve o token do link.
func (n npsCen) token(t *testing.T, h *harness) string {
	t.Helper()
	ms := n.emails(h)
	if len(ms) != 1 {
		t.Fatalf("e-mails da pesquisa: %d", len(ms))
	}
	m := reLinkPesquisa.FindStringSubmatch(ms[0].Corpo)
	if m == nil {
		t.Fatalf("o e-mail não traz o link da pesquisa: %s", ms[0].Corpo)
	}
	return m[1]
}

func devidas(t *testing.T, h *harness, n npsCen) int {
	return len(eventosDe(t, h, n.tenant, "satisfacao.devida"))
}

func TestSatisfacaoDesligadaPorPadraoENaoEnviaSemConsentimento(t *testing.T) {
	h := setup(t)
	n := novoNPS(t, h, "NPS Elegivel")
	var cfg struct {
		Ativo    bool `json:"ativo"`
		DiasApos int  `json:"dias_apos"`
		Envio    bool `json:"envio_disponivel"`
	}
	n.c.do("GET", "/v1/vendas/satisfacao/config", nil).JSON(&cfg)
	if cfg.Ativo || cfg.DiasApos != 3 || !cfg.Envio {
		t.Fatalf("padrão: %+v", cfg)
	}
	n.vendaPagaHa(t, h, 5)

	// desligada: a rotina não publica nada
	preparaTempo(t, h)
	if r := rodaTempo(t, h, time.Now()); r.Satisfacao != 0 || devidas(t, h, n) != 0 {
		t.Fatalf("desligada publicou: %+v", r)
	}

	// ligada, mas o cliente não aceita e-mails
	n.config(t, true, 3)
	n.consente(t, h, false)
	novaRodada(t, h)
	if r := rodaTempo(t, h, time.Now()); r.Satisfacao != 0 {
		t.Fatalf("sem consentimento publicou: %+v", r)
	}

	// aceita, mas pediu para sair (bloqueio de marketing)
	n.consente(t, h, true)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO mk_bloqueios (tenant_id, email_normalizado, motivo) VALUES ($1, $2, 'descadastro')`, n.tenant, n.email); err != nil {
		t.Fatal(err)
	}
	novaRodada(t, h)
	if r := rodaTempo(t, h, time.Now()); r.Satisfacao != 0 {
		t.Fatalf("bloqueado publicou: %+v", r)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `DELETE FROM mk_bloqueios WHERE tenant_id = $1`, n.tenant); err != nil {
		t.Fatal(err)
	}

	// filtro de lojas: outra loja que não a da venda
	lj := n.c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial NPS"})
	expect(t, lj, 201)
	outra := lj.M()["id"].(string)
	n.config(t, true, 3, outra)
	novaRodada(t, h)
	if r := rodaTempo(t, h, time.Now()); r.Satisfacao != 0 {
		t.Fatalf("loja fora do filtro publicou: %+v", r)
	}
	n.config(t, true, 3, n.loja)
	novaRodada(t, h)
	if r := rodaTempo(t, h, time.Now()); r.Satisfacao != 1 {
		t.Fatalf("loja no filtro: %+v", r)
	}
}

func TestSatisfacaoJanelaEUmaPorCliente(t *testing.T) {
	h := setup(t)
	n := novoNPS(t, h, "NPS Janela")
	n.config(t, true, 3)
	antiga := n.vendaPagaHa(t, h, 30) // o dia da pesquisa passou há mais de 7 dias: ligar a função não manda sobre venda antiga
	recente := n.vendaPagaHa(t, h, 4) // chegou o dia
	irma := n.vendaPagaHa(t, h, 5)    // chegou o dia, do mesmo cliente: a rotina publica as duas (ainda não há pesquisa); o envio manda uma só
	cedo := n.vendaPagaHa(t, h, 1)    // ainda não
	preparaTempo(t, h)
	r := rodaTempo(t, h, time.Now())
	ev := eventosDe(t, h, n.tenant, "satisfacao.devida")
	if r.Satisfacao != 2 || len(ev) != 2 || tem(t, ev, antiga) || tem(t, ev, cedo) || !tem(t, ev, recente) || !tem(t, ev, irma) {
		t.Fatalf("janela: %+v eventos %d", r, len(ev))
	}
	// a rotina repetida não duplica
	novaRodada(t, h)
	if r := rodaTempo(t, h, time.Now()); r.Satisfacao != 0 || devidas(t, h, n) != 2 {
		t.Fatalf("repetição: %+v", r)
	}
	// uma por cliente: das duas vendas devidas, o envio manda um e-mail só e a outra pesquisa fica «ignorada»
	entregaTudo(t, h)
	_ = n.token(t, h)
	porEstado := map[string]int{}
	rows, err := h.db.Sys.Query(context.Background(), `SELECT estado, count(*) FROM pesquisas_satisfacao WHERE tenant_id = $1 GROUP BY estado`, n.tenant)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var e string
		var q int
		if err := rows.Scan(&e, &q); err != nil {
			t.Fatal(err)
		}
		porEstado[e] = q
	}
	rows.Close()
	if len(porEstado) != 2 || porEstado["enviada"] != 1 || porEstado["ignorada"] != 1 {
		t.Fatalf("uma por cliente: %v", porEstado)
	}
}

func TestSatisfacaoFluxoCompleto(t *testing.T) {
	h := setup(t)
	n := novoNPS(t, h, "NPS Fluxo")
	n.config(t, true, 3)
	venda := n.vendaPagaHa(t, h, 5)
	preparaTempo(t, h)
	if r := rodaTempo(t, h, time.Now()); r.Satisfacao != 1 {
		t.Fatalf("rotina: %+v", r)
	}
	entregaTudo(t, h)
	tok := n.token(t, h)
	msg := n.emails(h)[0]
	if !msg.Aviso || !strings.Contains(msg.Corpo, "/d/") || !strings.Contains(msg.Assunto, "Como foi sua compra") {
		t.Fatalf("e-mail: %+v", msg)
	}
	// o banco guarda só o hash; o evento repetido não manda outro e-mail
	var estado string
	var hash []byte
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT estado, token_hash FROM pesquisas_satisfacao WHERE pedido_id = $1`, venda).Scan(&estado, &hash); err != nil || estado != "enviada" || len(hash) != 32 || strings.Contains(string(hash), tok) {
		t.Fatalf("pesquisa: %q %v", estado, err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE evento_entregas SET estado = 'pendente', entregue_em = NULL WHERE consumidor = 'satisfacao'`); err != nil {
		t.Fatal(err)
	}
	entregaTudo(t, h)
	if len(n.emails(h)) != 1 {
		t.Fatalf("e-mail repetido: %d", len(n.emails(h)))
	}

	// link público: só a loja, sem valores; cabeçalhos de sigilo
	pub := "/v1/publico/satisfacao/"
	r := h.anon().do("GET", pub+tok, nil)
	expect(t, r, 200)
	if r.Header.Get("Cache-Control") != httpapi.CacheNunca || r.Header.Get("Referrer-Policy") != "no-referrer" || !strings.Contains(r.Header.Get("X-Robots-Tag"), "noindex") {
		t.Fatalf("cabeçalhos: %v", r.Header)
	}
	var p map[string]any
	r.JSON(&p)
	if p["loja"] == "" || p["respondida"] != false || len(p) != 2 {
		t.Fatalf("página pública: %s", r.Body)
	}
	// link errado e link vencido dão o mesmo 404
	errado := h.anon().do("GET", pub+strings.Repeat("a", 32), nil)
	expect(t, errado, 404)
	if errado.Header.Get("Cache-Control") != httpapi.CacheNunca || errado.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("cabeçalhos do 404: %v", errado.Header)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pesquisas_satisfacao SET expira_em = now() - interval '1 day' WHERE pedido_id = $1`, venda); err != nil {
		t.Fatal(err)
	}
	vencido := h.anon().do("GET", pub+tok, nil)
	expect(t, vencido, 404)
	if string(vencido.Body) != string(errado.Body) {
		t.Fatalf("404 diferente: %s x %s", vencido.Body, errado.Body)
	}
	expect(t, h.anon().do("POST", pub+tok, map[string]any{"nota": 5}), 404)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pesquisas_satisfacao SET expira_em = now() + interval '1 day' WHERE pedido_id = $1`, venda); err != nil {
		t.Fatal(err)
	}

	// validações
	expect(t, h.anon().do("POST", pub+tok, map[string]any{"nota": 11}), 422)
	expect(t, h.anon().do("POST", pub+tok, map[string]any{"nota": -1}), 422)
	expect(t, h.anon().do("POST", pub+tok, map[string]any{"nota": 4, "comentario": strings.Repeat("x", 1001)}), 422)

	// resposta: nota 4 (detrator) com comentário; a segunda chamada não muda nada
	preparaEventosSemApagarPesquisa(t, h)
	r = h.anon().do("POST", pub+tok, map[string]any{"nota": 4, "comentario": "  A entrega demorou.  "})
	expect(t, r, 200)
	r.JSON(&p)
	if p["respondida"] != true || p["nota"] != float64(4) {
		t.Fatalf("resposta: %s", r.Body)
	}
	r = h.anon().do("POST", pub+tok, map[string]any{"nota": 10, "comentario": "outra"})
	expect(t, r, 200)
	r.JSON(&p)
	if p["nota"] != float64(4) {
		t.Fatalf("a segunda resposta mudou a nota: %s", r.Body)
	}
	var nota int
	var coment string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT nota, comentario FROM pesquisas_satisfacao WHERE pedido_id = $1`, venda).Scan(&nota, &coment); err != nil || nota != 4 || coment != "A entrega demorou." {
		t.Fatalf("gravado: %d %q %v", nota, coment, err)
	}
	if baixas := eventosDe(t, h, n.tenant, "satisfacao.nota_baixa"); len(baixas) != 1 {
		t.Fatalf("avisos de nota baixa: %d", len(baixas))
	}

	// o aviso chega ao sino do gestor, sem o nome do cliente
	entregaTudo(t, h)
	var sino notifPagina
	n.c.do("GET", "/v1/notificacoes", nil).JSON(&sino)
	achou := false
	for _, a := range sino.Items {
		if a.Aviso == "satisfacao_baixa" {
			achou = true
			if !strings.Contains(a.Titulo, "Nota 4") || !strings.Contains(a.Texto, "A entrega demorou") || strings.Contains(a.Texto+a.Titulo, "Serra") {
				t.Fatalf("aviso: %+v", a)
			}
		}
	}
	if !achou {
		t.Fatalf("sem aviso no sino: %+v", sino.Items)
	}

	// relatório, Painel e MCP mostram o mesmo resultado
	hoje := diaRelogio(0)
	rel := gerarRel(t, n.c, "/v1/relatorios/satisfacao?de="+hoje+"&ate="+hoje)
	cartoes := map[string]string{}
	for _, c := range rel.Cartoes {
		cartoes[c["rotulo"].(string)] = c["valor"].(string)
	}
	if rel.Total != 1 || cartoes["Respostas"] != "1" || cartoes["NPS"] != "-100" || cartoes["Nota média"] != "4,0" || len(rel.Blocos) < 3 {
		t.Fatalf("relatório: %+v %v", rel.Total, cartoes)
	}
	pr := n.c.do("POST", "/v1/painel/dados", map[string]any{"de": hoje, "ate": hoje, "widgets": []map[string]string{{"uid": "nps", "tipo": "kpi_nps"}}})
	expect(t, pr, 200)
	if !strings.Contains(string(pr.Body), `"valor":"-100"`) || !strings.Contains(string(pr.Body), "nota média 4,0") {
		t.Fatalf("painel: %s", pr.Body)
	}
	var res struct {
		Totais struct {
			Respostas  int    `json:"respostas"`
			NPS        string `json:"nps"`
			Detratores int    `json:"detratores"`
		} `json:"totais"`
		PorLoja []struct {
			Rotulo string `json:"rotulo"`
		} `json:"por_loja"`
	}
	n.c.do("GET", "/v1/vendas/satisfacao/resultado?de="+hoje+"&ate="+hoje, nil).JSON(&res)
	if res.Totais.Respostas != 1 || res.Totais.NPS != "-100" || res.Totais.Detratores != 1 || len(res.PorLoja) != 1 {
		t.Fatalf("resultado: %+v", res)
	}
	// a chave mcp:read não leva «comissões de todos» (SEG-17/SEG-20): ela vê o que o vendedor de quem a criou vê. O MCP é conferido com a
	// chave de um vendedor dono da resposta, e o resultado tem de ser o mesmo do HTTP.
	agente := usuarioComLojas(t, h, n.c, "NPS Agente", []string{"relatorios.vendas.ver", "vendas.vendas.ver", "config.chaves_api"}, []string{n.loja})
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pesquisas_satisfacao SET vendedor_id = (SELECT id FROM funcionarios WHERE nome = 'Usuário NPS Agente' AND tenant_id = $1) WHERE tenant_id = $1`, n.tenant); err != nil {
		t.Fatal(err)
	}
	s := h.sessaoMCPNome(t, agente, "Agente NPS")
	out, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "resultado_satisfacao", Arguments: map[string]any{"de": hoje, "ate": hoje}})
	if err != nil || out.IsError {
		t.Fatalf("mcp: %v %+v", err, out)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(textoMCP(out)), &m); err != nil || m["totais"].(map[string]any)["nps"] != "-100" {
		t.Fatalf("mcp resultado: %v %v", err, m)
	}
}

// preparaEventosSemApagarPesquisa limpa só os eventos já entregues para contar os que a resposta publica.
func preparaEventosSemApagarPesquisa(t *testing.T, h *harness) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `DELETE FROM eventos WHERE tipo = 'satisfacao.nota_baixa'`); err != nil {
		t.Fatal(err)
	}
}

func TestSatisfacaoLimiteDeRespostasPorIP(t *testing.T) {
	h := setup(t)
	tok := strings.Repeat("b", 32)
	var ultimo int
	for range 30 {
		ultimo = h.anon().do("POST", "/v1/publico/satisfacao/"+tok, map[string]any{"nota": 5}).Status
		if ultimo == 429 {
			return
		}
	}
	t.Fatalf("sem limite: último status %d", ultimo)
}

func TestSatisfacaoPermissaoDaConfiguracao(t *testing.T) {
	h := setup(t)
	expect(t, h.anon().do("GET", "/v1/vendas/satisfacao/config", nil), 401)
	expect(t, h.anon().do("PUT", "/v1/vendas/satisfacao/config", map[string]any{"ativo": true, "dias_apos": 3, "validade_dias": 30, "lojas": []string{}}), 401)
	c, _ := h.empresa("NPS Config")
	expect(t, c.do("PUT", "/v1/vendas/satisfacao/config", map[string]any{"ativo": true, "dias_apos": 0, "validade_dias": 30, "lojas": []string{}}), 422)
	expect(t, c.do("PUT", "/v1/vendas/satisfacao/config", map[string]any{"ativo": true, "dias_apos": 3, "validade_dias": 30, "lojas": []string{uuid.NewString()}}), 422)
	// edição concorrente: a versão velha é recusada
	var cfg struct {
		AtualizadoEm string `json:"atualizado_em"`
	}
	c.do("GET", "/v1/vendas/satisfacao/config", nil).JSON(&cfg)
	ok := map[string]any{"ativo": true, "dias_apos": 5, "validade_dias": 30, "lojas": []string{}, "versao": cfg.AtualizadoEm}
	expect(t, c.do("PUT", "/v1/vendas/satisfacao/config", ok), 200)
	expect(t, c.do("PUT", "/v1/vendas/satisfacao/config", ok), 409)
}

func TestIsolamentoSatisfacao(t *testing.T) {
	h := setup(t)
	n := novoNPS(t, h, "NPS RLS")
	n.config(t, true, 3, n.loja)
	n.vendaPagaHa(t, h, 5)
	preparaTempo(t, h)
	rodaTempo(t, h, time.Now())
	entregaTudo(t, h)
	n.token(t, h)
	for _, tabela := range []string{"satisfacao_config", "satisfacao_config_lojas", "pesquisas_satisfacao"} {
		var total, visiveis int
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM `+tabela).Scan(&total); err != nil || total == 0 {
			t.Fatalf("%s sem dados: %d %v", tabela, total, err)
		}
		if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM `+tabela).Scan(&visiveis); err != nil || visiveis != 0 {
			t.Fatalf("RLS de %s: %d %v", tabela, visiveis, err)
		}
	}
	// outra empresa não vê a configuração nem o resultado
	outra, _ := h.empresa("NPS RLS B")
	var cfg struct {
		Ativo bool        `json:"ativo"`
		Lojas []uuid.UUID `json:"lojas"`
	}
	outra.do("GET", "/v1/vendas/satisfacao/config", nil).JSON(&cfg)
	if cfg.Ativo || len(cfg.Lojas) != 0 {
		t.Fatalf("config da outra empresa: %+v", cfg)
	}
}

func TestSatisfacaoVendaDevolvidaOuCanceladaNaoRecebe(t *testing.T) {
	h := setup(t)
	n := novoNPS(t, h, "NPS Devolvida")
	n.config(t, true, 3)
	devolvida := n.vendaPagaHa(t, h, 5)
	cancelada := n.vendaPagaHa(t, h, 5)
	boa := n.vendaPagaHa(t, h, 5)
	expect(t, devolverItem(n.c, devolvida.String(), "1", "vale"), 201)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET situacao_venda_id = (SELECT id FROM situacoes_pedido WHERE tenant_id = $2 AND etapa = 'venda' AND nome = 'Cancelada') WHERE id = $1`, cancelada, n.tenant); err != nil {
		t.Fatal(err)
	}
	preparaTempo(t, h)
	rodaTempo(t, h, time.Now())
	ev := eventosDe(t, h, n.tenant, "satisfacao.devida")
	if len(ev) != 1 || !tem(t, ev, boa) {
		t.Fatalf("só a venda sem devolução nem cancelamento recebe: %d", len(ev))
	}
	// no envio também: a devolução chegou depois do evento
	expect(t, devolverItem(n.c, boa.String(), "1", "vale"), 201)
	entregaTudo(t, h)
	if len(n.emails(h)) != 0 {
		t.Fatalf("e-mail de venda devolvida: %d", len(n.emails(h)))
	}
}

func TestSatisfacaoReenvioMantemOLinkERegrasNoEnvio(t *testing.T) {
	h := setup(t)
	n := novoNPS(t, h, "NPS Reenvio")
	n.config(t, true, 3)
	// duas vendas do mesmo cliente: a rotina publica as duas, porque ainda não há pesquisa; as regras são conferidas no envio
	n.vendaPagaHa(t, h, 5)
	n.vendaPagaHa(t, h, 5)
	lj := n.c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Reenvio"})
	expect(t, lj, 201)
	preparaTempo(t, h)
	if r := rodaTempo(t, h, time.Now()); r.Satisfacao != 2 {
		t.Fatalf("rotina: %+v", r)
	}
	reentrega := func() {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE evento_entregas SET estado = 'pendente', entregue_em = NULL WHERE consumidor = 'satisfacao'`); err != nil {
			t.Fatal(err)
		}
		entregaTudo(t, h)
	}
	contaPesquisas := func() (total int) {
		t.Helper()
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM pesquisas_satisfacao WHERE tenant_id = $1`, n.tenant).Scan(&total); err != nil {
			t.Fatal(err)
		}
		return total
	}

	// a loja da venda sai do filtro antes do envio: nenhuma pesquisa nasce
	n.config(t, true, 3, lj.M()["id"].(string))
	entregaTudo(t, h)
	if q := contaPesquisas(); q != 0 || len(n.emails(h)) != 0 {
		t.Fatalf("loja fora do filtro criou pesquisa: %d", q)
	}

	// filtro de volta: uma pesquisa é enviada e a outra, do mesmo cliente, é ignorada pela regra dos 30 dias
	n.config(t, true, 3)
	reentrega()
	primeiro := n.token(t, h)
	var enviadas, ignoradas int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE estado = 'enviada'), count(*) FILTER (WHERE estado = 'ignorada' AND motivo LIKE '%30 dias%')
		FROM pesquisas_satisfacao WHERE tenant_id = $1`, n.tenant).Scan(&enviadas, &ignoradas); err != nil || enviadas != 1 || ignoradas != 1 {
		t.Fatalf("a regra dos 30 dias no envio: enviadas %d, ignoradas %d, %v", enviadas, ignoradas, err)
	}

	// falha do envio: a pesquisa volta a «pendente» e o evento é entregue de novo; o link é o mesmo e o primeiro continua valendo
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pesquisas_satisfacao SET estado = 'pendente', enviada_em = NULL WHERE tenant_id = $1 AND estado = 'enviada'`, n.tenant); err != nil {
		t.Fatal(err)
	}
	reentrega()
	ms := n.emails(h)
	if len(ms) != 2 || reLinkPesquisa.FindStringSubmatch(ms[1].Corpo)[1] != primeiro {
		t.Fatalf("o reenvio mudou o link: %d e-mails", len(ms))
	}
	expect(t, h.anon().do("GET", "/v1/publico/satisfacao/"+primeiro, nil), 200)
	if q := contaPesquisas(); q != 2 {
		t.Fatalf("o reenvio criou outra pesquisa: %d", q)
	}
}

func TestSatisfacaoVendedorSoVeAsProprias(t *testing.T) {
	h := setup(t)
	n := novoNPS(t, h, "NPS Vendedor")
	n.config(t, true, 3)
	vend := usuarioComLojas(t, h, n.c, "NPS Vendedor Grupo", []string{"relatorios.vendas.ver", "vendas.vendas.ver"}, []string{n.loja})
	var func_ string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM funcionarios WHERE nome = 'Usuário NPS Vendedor Grupo'`).Scan(&func_); err != nil {
		t.Fatal(err)
	}
	minha, outra := n.vendaPagaHa(t, h, 5), n.vendaPagaHa(t, h, 5)
	for _, v := range []uuid.UUID{minha, outra} {
		if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pesquisas_satisfacao (tenant_id, pedido_id, loja_id, cliente_id, vendedor_id, token_hash, estado, nota, comentario, expira_em, enviada_em, respondida_em)
			SELECT tenant_id, id, loja_id, cliente_id, $2, sha256(id::text::bytea), 'respondida', 3, 'comentario ' || id, now() + interval '9 days', now(), now() FROM pedidos WHERE id = $1`, v, map[bool]any{true: func_, false: nil}[v == minha]); err != nil {
			t.Fatal(err)
		}
	}
	hoje := diaRelogio(0)
	corpo := func(c *client) (int, string) {
		rel := gerarRel(t, c, "/v1/relatorios/satisfacao?de="+hoje+"&ate="+hoje)
		var res struct {
			Totais struct {
				Respostas int `json:"respostas"`
			} `json:"totais"`
		}
		c.do("GET", "/v1/vendas/satisfacao/resultado?de="+hoje+"&ate="+hoje, nil).JSON(&res)
		return rel.Total*10 + res.Totais.Respostas, ""
	}
	if got, _ := corpo(n.c); got != 22 {
		t.Fatalf("o gestor vê tudo (relatório e resultado): %d", got)
	}
	if got, _ := corpo(vend); got != 11 {
		t.Fatalf("o vendedor vê só a própria venda (relatório e resultado): %d", got)
	}
	// pedir o vendedor de outro não amplia o escopo
	if rel := gerarRel(t, vend, "/v1/relatorios/satisfacao?de="+hoje+"&ate="+hoje+"&vendedor_id="+uuid.NewString()); rel.Total != 1 {
		t.Fatalf("filtro de outro vendedor ampliou o escopo: %d", rel.Total)
	}
}

func TestSatisfacaoComentarioSemCaracteresInvisiveis(t *testing.T) {
	h := setup(t)
	n := novoNPS(t, h, "NPS Comentario")
	n.config(t, true, 3)
	venda := n.vendaPagaHa(t, h, 5)
	preparaTempo(t, h)
	rodaTempo(t, h, time.Now())
	entregaTudo(t, h)
	tok := n.token(t, h)
	expect(t, h.anon().do("POST", "/v1/publico/satisfacao/"+tok, map[string]any{"nota": 9, "comentario": "Ótimo\u202e\u200batendimento\u0007"}), 200)
	var c string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT comentario FROM pesquisas_satisfacao WHERE pedido_id = $1`, venda).Scan(&c); err != nil || c != "Ótimoatendimento" {
		t.Fatalf("comentário: %q %v", c, err)
	}
}

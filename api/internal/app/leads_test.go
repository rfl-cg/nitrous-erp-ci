package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/turnstile"
)

// CRM-G10: entrada de leads na prospecção (formulário público, contato novo no WhatsApp, planilha, API e MCP). O lead é a mesma
// ficha da prospecção, com origem. E-mails de teste usam @nitrous.test.

const (
	leadsURL   = "/v1/campo/prospeccoes/leads"
	publicoURL = "/v1/publico/leads/"
)

func lojaPrincipal(t *testing.T, h *harness, tenant uuid.UUID) string {
	t.Helper()
	var loja string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM lojas WHERE tenant_id = $1 ORDER BY created_at LIMIT 1`, tenant).Scan(&loja); err != nil {
		t.Fatal(err)
	}
	return loja
}

type cenarioLeads struct {
	h      *harness
	c      *client
	tenant uuid.UUID
	loja   string
	token  string
}

// novoLeads monta a empresa com o formulário ligado: link gerado, loja escolhida, título e campos.
func novoLeads(t *testing.T, h *harness, nome string) cenarioLeads {
	t.Helper()
	c, email := h.empresa(nome)
	x := cenarioLeads{h: h, c: c, tenant: tenantDe(t, h, email)}
	x.loja = lojaPrincipal(t, h, x.tenant)
	x.token = x.gerarLink(t)
	expect(t, c.do("PUT", leadsURL+"/config", map[string]any{"loja_id": x.loja, "formulario_ativo": true, "titulo": "Peça sua tabela", "texto": "Respondemos em um dia útil.",
		"pedir_email": true, "pedir_endereco": true, "pedir_mensagem": true, "whatsapp_cria_lead": false}), 200)
	return x
}

func (x cenarioLeads) gerarLink(t *testing.T) string {
	t.Helper()
	r := x.c.do("POST", leadsURL+"/config/link", nil)
	expect(t, r, 200)
	tok, _ := r.M()["token"].(string)
	url, _ := r.M()["url"].(string)
	if len(tok) < 40 || !strings.HasSuffix(url, "/lead/"+tok) {
		t.Fatalf("link gerado: %s", r.Body)
	}
	return tok
}

func leadForm(nome, telefone string, extra map[string]any) map[string]any {
	m := map[string]any{"nome": nome, "telefone": telefone, "consentimento": true}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func (x cenarioLeads) enviar(corpo map[string]any) resp {
	return x.h.anon().do("POST", publicoURL+x.token, corpo)
}

func fichasDeLead(t *testing.T, h *harness, tenant uuid.UUID, origem string) int {
	t.Helper()
	return contar(t, h, `SELECT count(*) FROM prospeccoes WHERE tenant_id = $1 AND origem = $2`, tenant, origem)
}

func TestLeadsFormularioPublico(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Leads Formulario Privado")
	tenant := tenantDe(t, h, email)
	loja := lojaPrincipal(t, h, tenant)

	// sem configuração: tudo desligado; o formulário não existe para ninguém
	cfg := c.do("GET", leadsURL+"/config", nil)
	expect(t, cfg, 200)
	if cfg.M()["formulario_ativo"] != false || cfg.M()["tem_link"] != false {
		t.Fatalf("config inicial: %s", cfg.Body)
	}
	expect(t, c.do("PUT", leadsURL+"/config", map[string]any{"loja_id": loja, "formulario_ativo": true, "titulo": "x", "texto": "", "pedir_email": true, "pedir_endereco": true, "pedir_mensagem": true}), 422) // sem link
	expect(t, h.anon().do("GET", publicoURL+"tokeninexistente0123456789abcdef", nil), 404)

	x := novoLeads(t, h, "Leads Formulario Aberto")
	pub := h.anon().do("GET", publicoURL+x.token, nil)
	expect(t, pub, 200)
	if pub.Header.Get("Cache-Control") != "no-store" || pub.Header.Get("X-Robots-Tag") != "noindex, nofollow" || pub.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("cabeçalhos da página pública: %v", pub.Header)
	}
	if pub.M()["titulo"] != "Peça sua tabela" {
		t.Fatalf("a página deveria mostrar o título escolhido: %s", pub.Body)
	}
	// o link não entrega a empresa: nem nome, nem id, nem loja
	for _, vaza := range []string{"Leads Formulario Aberto", x.tenant.String(), x.loja} {
		if strings.Contains(string(pub.Body), vaza) {
			t.Fatalf("a página pública vazou %q: %s", vaza, pub.Body)
		}
	}

	// envio: o corpo da resposta não devolve o que foi digitado
	r := x.enviar(leadForm("Mercadinho Bom Preço", "(75) 3221-6181", map[string]any{"email": "compras@bompreco.nitrous.test", "cidade": "Feira de Santana", "uf": "BA", "mensagem": "Quero a tabela de atacado"}))
	expect(t, r, 200)
	if r.M()["recebido"] != true || strings.Contains(string(r.Body), "Bom Preço") || strings.Contains(string(r.Body), "3221") {
		t.Fatalf("resposta do envio: %s", r.Body)
	}
	if n := fichasDeLead(t, h, x.tenant, "formulario"); n != 1 {
		t.Fatalf("esperava 1 ficha do formulário, vieram %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM prospeccoes WHERE tenant_id = $1 AND origem = 'formulario' AND consentimento_em IS NOT NULL AND lat = 0 AND lng = 0 AND octet_length(foto) = 0 AND vendedor_id IS NULL AND loja_id = $2`, x.tenant, x.loja); n != 1 {
		t.Fatalf("a ficha deveria nascer com consentimento, sem foto, sem ponto e sem dono: %d", n)
	}

	// consentimento obrigatório; armadilha de robô descarta em silêncio; campo escondido pela empresa não é gravado
	expect(t, x.enviar(map[string]any{"nome": "Sem aceite", "telefone": "75999990001", "consentimento": false}), 422)
	expect(t, x.enviar(leadForm("Robô", "75999990002", map[string]any{"site": "http://spam.example"})), 200)
	expect(t, x.enviar(leadForm("", "75999990003", nil)), 422)
	if n := fichasDeLead(t, h, x.tenant, "formulario"); n != 1 {
		t.Fatalf("robô e inválidos não podem criar ficha: %d", n)
	}
	expect(t, x.c.do("PUT", leadsURL+"/config", map[string]any{"loja_id": x.loja, "formulario_ativo": true, "titulo": "Peça sua tabela", "texto": "", "pedir_email": false, "pedir_endereco": false, "pedir_mensagem": false}), 200)
	expect(t, x.enviar(leadForm("Campos escondidos", "75999990004", map[string]any{"email": "escondido@nitrous.test", "cidade": "Salvador", "uf": "BA", "mensagem": "não deveria gravar"})), 200)
	if n := contar(t, h, `SELECT count(*) FROM prospeccoes WHERE tenant_id = $1 AND nome = 'Campos escondidos' AND email = '' AND cidade = '' AND mensagem = ''`, x.tenant); n != 1 {
		t.Fatalf("o que a empresa não pergunta não pode ser gravado: %d", n)
	}

	// repetido (outro formato do mesmo telefone, ou o mesmo e-mail): mescla na ficha, sem duplicar, e a resposta é a mesma
	expect(t, x.enviar(leadForm("Bom Preço de novo", "+55 75 3221-6181", nil)), 200)
	if n := fichasDeLead(t, h, x.tenant, "formulario"); n != 2 {
		t.Fatalf("telefone repetido não pode criar outra ficha: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM prospeccao_eventos e JOIN prospeccoes p ON p.id = e.prospeccao_id WHERE p.tenant_id = $1 AND e.tipo = 'contato_repetido'`, x.tenant); n != 1 {
		t.Fatalf("o repetido deveria virar um evento na ficha: %d", n)
	}

	// o link trocado derruba o anterior; formulário desligado dá o mesmo 404
	antigo := x.token
	x.token = x.gerarLink(t)
	expect(t, h.anon().do("GET", publicoURL+antigo, nil), 404)
	expect(t, h.anon().do("POST", publicoURL+antigo, leadForm("Link velho", "75999990005", nil)), 404)
	expect(t, h.anon().do("GET", publicoURL+x.token, nil), 200)
	expect(t, x.c.do("PUT", leadsURL+"/config", map[string]any{"loja_id": x.loja, "formulario_ativo": false, "titulo": "", "texto": "", "pedir_email": true, "pedir_endereco": true, "pedir_mensagem": true}), 200)
	expect(t, h.anon().do("GET", publicoURL+x.token, nil), 404)
}

func TestLeadsConfigPermissoes(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Leads Permissoes")
	ver, _ := funcionarioComAcesso(t, h, x.admin, "Leads So Ver", []string{"prospeccao.ver"}, []string{x.lojaA})
	edit, _ := funcionarioComAcesso(t, h, x.admin, "Leads Editor", []string{"prospeccao.ver", "prospeccao.editar"}, []string{x.lojaA})
	sem, _ := funcionarioComAcesso(t, h, x.admin, "Leads Sem Nada", []string{"rotas.visitar"}, []string{x.lojaA})
	corpo := map[string]any{"loja_id": x.lojaA, "formulario_ativo": false, "titulo": "", "texto": "", "pedir_email": true, "pedir_endereco": true, "pedir_mensagem": true}

	expect(t, sem.do("GET", leadsURL+"/config", nil), 403)
	expect(t, sem.do("POST", leadsURL, map[string]any{"nome": "Sem permissão", "telefone": "75999990010"}), 403)
	expect(t, ver.do("GET", leadsURL+"/config", nil), 200)
	expect(t, ver.do("POST", leadsURL, map[string]any{"nome": "Só ver", "telefone": "75999990011"}), 403)
	// ligar o formulário e trocar o link: só administrador, mesmo com prospeccao.editar
	expect(t, edit.do("PUT", leadsURL+"/config", corpo), 403)
	expect(t, edit.do("POST", leadsURL+"/config/link", nil), 403)
	expect(t, ver.do("GET", leadsURL+"/importacoes/modelo", nil), 403)
	r := edit.do("POST", leadsURL, map[string]any{"nome": "Lead do vendedor", "telefone": "(75) 99910-0012"})
	expect(t, r, 200)
	if r.M()["novo"] != true {
		t.Fatalf("criar-lead: %s", r.Body)
	}
	l := ver.do("GET", prospecURL+"?origem=api", nil)
	expect(t, l, 200)
	if l.M()["total"] != float64(1) {
		t.Fatalf("filtro por origem: %s", l.Body)
	}
	expect(t, x.admin.do("PUT", leadsURL+"/config", map[string]any{"loja_id": uuid.NewString(), "formulario_ativo": false, "titulo": "", "texto": "", "pedir_email": true, "pedir_endereco": true, "pedir_mensagem": true}), 422) // loja de fora
}

func TestLeadsDistribuemPelaRegiaoDaCarteira(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Leads Regioes")
	_, vendedor := funcionarioComAcesso(t, h, x.admin, "Vendedor Leads Regiao", []string{"prospeccao.ver", "prospeccao.editar", "rotas.visitar"}, []string{x.lojaA})
	expect(t, x.admin.do("POST", "/v1/carteira/regioes", map[string]any{"nome": "Salvador", "tipo": "cidade", "uf": "BA", "cidade": "Salvador", "vendedor_id": vendedor}), 201)
	tenant := tenantDaLoja(t, h, x.lojaA)
	l := cenarioLeads{h: h, c: x.admin, tenant: tenant, loja: x.lojaA}
	l.token = l.gerarLink(t)
	expect(t, x.admin.do("PUT", leadsURL+"/config", map[string]any{"loja_id": x.lojaA, "formulario_ativo": true, "titulo": "t", "texto": "", "pedir_email": true, "pedir_endereco": true, "pedir_mensagem": true}), 200)

	expect(t, l.enviar(leadForm("Lead de Salvador", "75999990021", map[string]any{"cidade": "SALVADOR", "uf": "BA"})), 200)
	expect(t, l.enviar(leadForm("Lead de Recife", "81999990022", map[string]any{"cidade": "Recife", "uf": "PE"})), 200) // fora da área: fica sem dono, não é descartado
	expect(t, l.enviar(leadForm("Lead sem endereço", "75999990023", nil)), 200)
	dono := func(nome string) any {
		var v *string
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT vendedor_id::text FROM prospeccoes WHERE tenant_id = $1 AND nome = $2`, tenant, nome).Scan(&v); err != nil {
			t.Fatal(err)
		}
		if v == nil {
			return nil
		}
		return *v
	}
	if dono("Lead de Salvador") != vendedor || dono("Lead de Recife") != nil || dono("Lead sem endereço") != nil {
		t.Fatalf("distribuição errada: salvador=%v recife=%v semendereco=%v (vendedor %s)", dono("Lead de Salvador"), dono("Lead de Recife"), dono("Lead sem endereço"), vendedor)
	}
	fila := x.admin.do("GET", prospecURL+"?origem=formulario&sem_dono=true", nil)
	expect(t, fila, 200)
	if fila.M()["total"] != float64(2) {
		t.Fatalf("a fila sem dono deveria ter os 2 leads de fora da área: %s", fila.Body)
	}
	// cliente que já existe: a ficha nasce mesmo assim e o histórico avisa o vendedor
	expect(t, x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Antigo", "celular": "(75) 98888-0024", "vendedor_id": vendedor}), 201)
	expect(t, l.enviar(leadForm("Cliente Antigo pelo site", "75988880024", nil)), 200)
	if n := contar(t, h, `SELECT count(*) FROM prospeccao_eventos e WHERE e.tenant_id = $1 AND e.tipo = 'cliente_existente' AND e.recado LIKE 'Cliente nº %'`, tenant); n != 1 {
		t.Fatalf("o aviso de cliente existente deveria estar no histórico: %d", n)
	}
}

func TestLeadsTurnstileELimite(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteCadastroIPHora = 10 }) // o mesmo teto por IP do cadastro público (o harness o sobe)
	x := novoLeads(t, h, "Leads Turnstile")
	f := &turnstileFalso{aceita: "token-bom", acao: "lead"}
	h.app.IAM.Turnstile = &turnstile.Verificador{SiteKey: "site-key-leads", Secret: "segredo-leads", Cliente: f}
	t.Cleanup(func() { h.app.IAM.Turnstile = nil })

	pub := h.anon().do("GET", publicoURL+x.token, nil)
	if pub.M()["turnstile_site_key"] != "site-key-leads" || strings.Contains(string(pub.Body), "segredo-leads") {
		t.Fatalf("a página deveria levar só a chave pública: %s", pub.Body)
	}
	r := x.enviar(leadForm("Sem desafio", "75999990031", nil))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "turnstile_token") {
		t.Fatalf("o erro deveria apontar o campo do desafio: %s", r.Body)
	}
	// o desafio vem antes do link: quem não resolve o desafio não descobre se o link existe
	rInvalido := h.anon().do("POST", publicoURL+"tokeninexistente0123456789abcdef", leadForm("X", "75999990032", nil))
	expect(t, rInvalido, 422)
	expect(t, x.enviar(leadForm("Desafio ruim", "75999990033", map[string]any{"turnstile_token": "falso"})), 422)
	if n := fichasDeLead(t, h, x.tenant, "formulario"); n != 0 {
		t.Fatalf("sem desafio não pode criar ficha: %d", n)
	}
	expect(t, x.enviar(leadForm("Desafio bom", "75999990034", map[string]any{"turnstile_token": "token-bom"})), 200)
	if n := fichasDeLead(t, h, x.tenant, "formulario"); n != 1 {
		t.Fatalf("com desafio deveria criar a ficha: %d", n)
	}
	// com a conferência desligada o formulário segue protegido pelo limite por IP (10 por hora)
	h.app.IAM.Turnstile = nil
	var ultimo resp
	for i := 0; i < 12; i++ {
		ultimo = x.enviar(leadForm(fmt.Sprintf("Lote %d", i), fmt.Sprintf("7599999%04d", 100+i), nil))
		if ultimo.Status == 429 {
			break
		}
	}
	expect(t, ultimo, 429)
	if ultimo.Header.Get("Retry-After") == "" {
		t.Fatal("429 sem Retry-After")
	}
}

func TestLeadsWhatsAppContatoNovo(t *testing.T) {
	h := setup(t)
	x := montarMsg(t, h, "Leads WhatsApp", 0)
	loja := lojaPrincipal(t, h, x.tenant)
	const novo = "5575999990041"

	// desligado (padrão): ninguém vira lead
	if err := h.app.Mensageria.SimularEntrada(x.ctx, novo, "Oi, quero saber o preço"); err != nil {
		t.Fatal(err)
	}
	if n := fichasDeLead(t, h, x.tenant, "whatsapp"); n != 0 {
		t.Fatalf("sem a opção ligada não pode haver lead: %d", n)
	}
	expect(t, x.c.do("PUT", leadsURL+"/config", map[string]any{"loja_id": loja, "formulario_ativo": false, "titulo": "", "texto": "", "pedir_email": true, "pedir_endereco": true, "pedir_mensagem": true, "whatsapp_cria_lead": true}), 200)

	// ligado: o número novo vira UMA ficha; mais mensagens do mesmo número não criam outra
	if err := h.app.Mensageria.SimularEntrada(x.ctx, "5575999990042", "Bom dia"); err != nil {
		t.Fatal(err)
	}
	if err := h.app.Mensageria.SimularEntrada(x.ctx, "5575999990042", "Alguém aí?"); err != nil {
		t.Fatal(err)
	}
	if n := fichasDeLead(t, h, x.tenant, "whatsapp"); n != 1 {
		t.Fatalf("esperava 1 lead do WhatsApp, vieram %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM prospeccoes WHERE tenant_id = $1 AND origem = 'whatsapp' AND right(regexp_replace(telefone, '\D', '', 'g'), 8) = '99990042' AND loja_id = $2 AND vendedor_id IS NULL`, x.tenant, loja); n != 1 {
		t.Fatalf("o lead deveria ter o telefone, a loja da configuração e ficar sem dono: %d", n)
	}
	// número que já é de cliente não vira lead; quem pediu para sair também não
	expect(t, x.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente do Zap", "celular": "(75) 99999-0043"}), 201)
	if err := h.app.Mensageria.SimularEntrada(x.ctx, "5575999990043", "Oi, sou cliente"); err != nil {
		t.Fatal(err)
	}
	if err := h.app.Mensageria.SimularEntrada(x.ctx, "5575999990044", "SAIR"); err != nil {
		t.Fatal(err)
	}
	if n := fichasDeLead(t, h, x.tenant, "whatsapp"); n != 1 {
		t.Fatalf("cliente e pedido de saída não viram lead: %d", n)
	}
	// o mesmo número já na prospecção (digitado em campo): a conversa nova só soma uma linha no histórico dele
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO prospeccoes(id, tenant_id, loja_id, nome, telefone, porte, lat, lng, foto) VALUES ($1, $2, $3, 'Já prospectado', '(75) 99999-0045', 'P', -12.9, -38.5, '\x010203')`, uuid.New(), x.tenant, loja); err != nil {
		t.Fatal(err)
	}
	if err := h.app.Mensageria.SimularEntrada(x.ctx, "5575999990045", "Oi de novo"); err != nil {
		t.Fatal(err)
	}
	if n := contar(t, h, `SELECT count(*) FROM prospeccoes WHERE tenant_id = $1 AND right(regexp_replace(telefone, '\D', '', 'g'), 8) = '99990045'`, x.tenant); n != 1 {
		t.Fatalf("o número já prospectado não pode duplicar: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM prospeccao_eventos WHERE tenant_id = $1 AND tipo = 'contato_repetido'`, x.tenant); n != 1 {
		t.Fatalf("o repetido deveria ficar no histórico: %d", n)
	}
}

func TestLeadsImportarPlanilha(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Leads Planilha")
	_, vendedor := funcionarioComAcesso(t, h, x.admin, "Vendedor Planilha", []string{"prospeccao.ver", "prospeccao.editar", "rotas.visitar"}, []string{x.lojaA})
	expect(t, x.admin.do("POST", "/v1/carteira/regioes", map[string]any{"nome": "Salvador", "tipo": "cidade", "uf": "BA", "cidade": "Salvador", "vendedor_id": vendedor}), 201)
	csv := "Nome;Telefone;E-mail;Cidade;UF\n" +
		"Ana Paula;(75) 99104-9960;ana@nitrous.test;Salvador;BA\n" +
		"Bia Comércio;(81) 98888-7777;bia@nitrous.test;Recife;PE\n" +
		"Ana repetida;75991049960;;;\n" + // mesmo telefone da linha 2 da planilha
		"Sem contato;;;;\n"
	r := x.admin.upload(leadsURL+"/importacoes", "leads.csv", []byte(csv))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	prev := x.admin.do("PUT", "/v1/importacoes-leads/"+id+"/mapeamento", map[string]any{"mapeamento": map[string]string{"Nome": "nome", "Telefone": "telefone", "E-mail": "email", "Cidade": "cidade", "UF": "uf"}})
	expect(t, prev, 200)
	if prev.M()["validas"] != float64(2) || prev.M()["invalidas"] != float64(2) {
		t.Fatalf("conferência: %s", prev.Body)
	}
	ok := x.admin.do("POST", "/v1/importacoes-leads/"+id+"/confirmar", nil)
	expect(t, ok, 200)
	if ok.M()["importados"] != float64(2) {
		t.Fatalf("importação: %s", ok.Body)
	}
	tenant := tenantDaLoja(t, h, x.lojaA)
	if n := fichasDeLead(t, h, tenant, "planilha"); n != 2 {
		t.Fatalf("esperava 2 fichas da planilha: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM prospeccoes WHERE tenant_id = $1 AND nome = 'Ana Paula' AND vendedor_id = $2`, tenant, vendedor); n != 1 {
		t.Fatalf("a linha de Salvador deveria ir ao vendedor da região: %d", n)
	}
	// importar de novo a mesma planilha não duplica: mescla pelo telefone e pelo e-mail
	r = x.admin.upload(leadsURL+"/importacoes", "leads.csv", []byte(csv))
	id2 := r.M()["id"].(string)
	expect(t, x.admin.do("PUT", "/v1/importacoes-leads/"+id2+"/mapeamento", map[string]any{"mapeamento": map[string]string{"Nome": "nome", "Telefone": "telefone", "E-mail": "email", "Cidade": "cidade", "UF": "uf"}}), 200)
	expect(t, x.admin.do("POST", "/v1/importacoes-leads/"+id2+"/confirmar", nil), 200)
	if n := fichasDeLead(t, h, tenant, "planilha"); n != 2 {
		t.Fatalf("a segunda importação não pode duplicar: %d", n)
	}
	// sem permissão de editar a prospecção
	ver, _ := funcionarioComAcesso(t, h, x.admin, "Planilha So Ver", []string{"prospeccao.ver"}, []string{x.lojaA})
	expect(t, ver.upload(leadsURL+"/importacoes", "leads.csv", []byte(csv)), 403)
	expect(t, ver.do("GET", "/v1/importacoes-leads/"+id, nil), 403)
	modelo := x.admin.do("GET", leadsURL+"/importacoes/modelo", nil)
	expect(t, modelo, 200)
}

func TestLeadsMCP(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Leads MCP")
	_, vendedor := funcionarioComAcesso(t, h, x.admin, "Vendedor Leads MCP", []string{"prospeccao.ver", "prospeccao.editar", "rotas.visitar"}, []string{x.lojaA})
	expect(t, x.admin.do("POST", "/v1/carteira/regioes", map[string]any{"nome": "Salvador", "tipo": "cidade", "uf": "BA", "cidade": "Salvador", "vendedor_id": vendedor}), 201)
	regrasMCP(t, x.admin, true, map[string]string{"cadastros": "liberar"})
	ag, _ := novoAgente(t, h, x.admin, "Agente leads")

	// leitura: a configuração (sem o link)
	if r := ag.chama("obter_config_leads", map[string]any{}); r.IsError || strings.Contains(textoMCP(r), "/lead/") {
		t.Fatalf("obter_config_leads: %s", textoMCP(r))
	}
	expect(t, x.admin.do("PUT", leadsURL+"/config", map[string]any{"loja_id": x.lojaA, "formulario_ativo": false, "titulo": "", "texto": "", "pedir_email": true, "pedir_endereco": true, "pedir_mensagem": true}), 200)
	mcp := mapaMCP(t, ag, "criar_lead", map[string]any{"nome": "Lead do agente", "telefone": "(75) 99999-0052", "cidade": "Salvador", "uf": "BA"})
	if mcp["novo"] != true || mcp["vendedor_id"] != vendedor {
		t.Fatalf("criar_lead: %v", mcp)
	}
	// o mesmo service: o HTTP repete o mesmo telefone e recebe a mesma ficha, sem duplicar
	http := x.admin.do("POST", leadsURL, map[string]any{"nome": "Lead do agente", "telefone": "75999990052"})
	expect(t, http, 200)
	if http.M()["id"] != mcp["id"] || http.M()["novo"] != false {
		t.Fatalf("HTTP e MCP deveriam cair na mesma ficha: %s / %v", http.Body, mcp)
	}
	lista := mapaMCP(t, ag, "listar_prospeccoes", map[string]any{"origem": "api"})
	itens, _ := lista["items"].([]any)
	if len(itens) != 1 || strings.Contains(textoMCP(ag.chama("listar_prospeccoes", map[string]any{"origem": "api"})), "99999-0052") {
		t.Fatalf("listar_prospeccoes por origem (sem telefone): %v", lista)
	}
	// só leitura: criar é escrita
	leitor, _ := novoAgente(t, h, x.admin, "Agente leitor leads", "mcp:read")
	if r := leitor.chama("criar_lead", map[string]any{"nome": "Leitor", "telefone": "75999990053"}); !r.IsError {
		t.Fatal("chave de leitura não pode criar lead")
	}
}

func TestIsolamentoLeads(t *testing.T) {
	h := setup(t)
	a := novoLeads(t, h, "Leads Isolada A")
	b, emailB := h.empresa("Leads Isolada B")
	tenantB := tenantDe(t, h, emailB)

	expect(t, a.enviar(leadForm("Lead da empresa A", "75999990061", map[string]any{"email": "a@nitrous.test"})), 200)
	// a empresa B não vê a configuração, o link nem as fichas da A
	cfg := b.do("GET", leadsURL+"/config", nil)
	expect(t, cfg, 200)
	if cfg.M()["tem_link"] != false || cfg.M()["loja_id"] != nil {
		t.Fatalf("B não pode ver a configuração de A: %s", cfg.Body)
	}
	l := b.do("GET", prospecURL+"?origem=formulario", nil)
	expect(t, l, 200)
	if l.M()["total"] != float64(0) {
		t.Fatalf("a lista de B vazou fichas de A: %s", l.Body)
	}
	// o link de A grava só na empresa A
	if n := fichasDeLead(t, h, tenantB, "formulario"); n != 0 {
		t.Fatalf("a empresa B recebeu lead do link de A: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM leads_config WHERE tenant_id = $1`, tenantB); n != 0 {
		t.Fatalf("B não tem configuração: %d", n)
	}
	// o endereço da B não existe como link: B ainda não gerou
	expect(t, h.anon().do("POST", publicoURL+a.token+"x", leadForm("Token adulterado", "75999990062", nil)), 404)
	// B só liga o formulário com loja dela
	expect(t, b.do("PUT", leadsURL+"/config", map[string]any{"loja_id": a.loja, "formulario_ativo": false, "titulo": "", "texto": "", "pedir_email": true, "pedir_endereco": true, "pedir_mensagem": true}), 422)
	for _, tabela := range []string{"leads_config", "prospeccoes"} {
		if n := contar(t, h, "SELECT count(*) FROM "+tabela+" WHERE tenant_id = $1", a.tenant); n < 1 {
			t.Fatalf("%s: A deveria ter linha (RLS de superusuário): %d", tabela, n)
		}
	}
}

// LGPD (CAD-02 × CRM-G10): o lead que ainda não virou cliente não tem cadastro ligado; o relatório e a anonimização do titular o acham
// pelo e-mail e pelo telefone dele, e só dele.
func TestLeadsPrivacidadeDoTitular(t *testing.T) {
	h := setup(t)
	x := novoLeads(t, h, "Leads Privacidade")
	id := novaPessoa(t, x.c, "clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Ana Titular", "email": "ana.titular@nitrous.test", "celular": "(75) 98888-0031"})
	expect(t, x.enviar(leadForm("Ana pelo site", "", map[string]any{"email": "Ana.Titular@nitrous.test", "mensagem": "quero a tabela"})), 200)      // pelo e-mail
	expect(t, x.enviar(leadForm("Ana no WhatsApp", "+55 75 98888-0031", nil)), 200)                                                                 // pelo telefone
	expect(t, x.enviar(leadForm("Outra Pessoa", "75977770032", map[string]any{"email": "outra@nitrous.test", "mensagem": "não é a titular"})), 200) // de outra pessoa
	if n := fichasDeLead(t, h, x.tenant, "formulario"); n != 3 {
		t.Fatalf("esperava 3 fichas de lead: %d", n)
	}
	rel := x.c.do("POST", "/v1/clientes/"+id+"/privacidade/relatorio", map[string]any{"formato": "json", "solicitante": "por e-mail"})
	expect(t, rel, 200)
	corpo := string(rel.Body)
	if !strings.Contains(corpo, `"prospeccoes.leads"`) || !strings.Contains(corpo, "Ana pelo site") || !strings.Contains(corpo, "Ana no WhatsApp") {
		t.Fatalf("o relatório deveria trazer os leads da titular: %s", corpo)
	}
	if strings.Contains(corpo, "Outra Pessoa") || strings.Contains(corpo, "não é a titular") {
		t.Fatal("o relatório trouxe o lead de outra pessoa")
	}
	var cod int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT codigo FROM pessoas WHERE id = $1`, id).Scan(&cod); err != nil {
		t.Fatal(err)
	}
	expect(t, x.c.do("POST", "/v1/clientes/"+id+"/privacidade/anonimizar", map[string]any{"confirmacao": "ANONIMIZAR " + itoa(cod)}), 200)
	if n := contar(t, h, `SELECT count(*) FROM prospeccoes WHERE tenant_id = $1 AND nome = '[anonimizado]' AND email = '' AND telefone = '' AND mensagem = '' AND sem_interesse AND consentimento_em IS NOT NULL`, x.tenant); n != 2 {
		t.Fatalf("os 2 leads da titular deveriam estar anonimizados (consentimento fica como prova): %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM prospeccoes WHERE tenant_id = $1 AND nome = 'Outra Pessoa' AND email = 'outra@nitrous.test' AND NOT sem_interesse`, x.tenant); n != 1 {
		t.Fatal("o lead de outra pessoa não pode ser tocado")
	}
}

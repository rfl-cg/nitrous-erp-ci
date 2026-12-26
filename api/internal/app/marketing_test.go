package app_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/marketing"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mail/mailtest"
)

const segredoMarketingTeste = "segredo-de-teste-com-tamanho-suficiente"

func clienteMarketing(t *testing.T, c *client, email string) string {
	t.Helper()
	r := c.do("POST", "/v1/clientes", map[string]any{"nome": "Cliente Marketing", "tipo_pessoa": "PF", "email": email})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func TestMarketingConsentimento(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.JWTSecret = segredoMarketingTeste })
	a, _ := h.empresa("Marketing A")
	b, _ := h.empresa("Marketing B")
	const email = "cliente@nitrous.test"
	id := clienteMarketing(t, a, email)
	ficha := "/v1/clientes/" + id + "/consentimento-email"
	if r := a.do("GET", ficha, nil); r.M()["ativo"] != false {
		t.Fatalf("consentimento inicial: %s", r.Body)
	}
	expect(t, b.do("GET", ficha, nil), 404)
	expect(t, a.do("PUT", ficha, map[string]any{"ativo": true, "origem": "link"}), 422)
	expect(t, a.do("PUT", ficha, map[string]any{"ativo": true, "origem": "balcao"}), 200)
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), "SELECT tenant_id FROM pessoas WHERE id=$1", id).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	s := marketing.New(h.api, nil, segredoMarketingTeste, "")
	token := s.LinkDescadastro(tenant, uuid.MustParse(id), email)
	path := "/v1/publico/descadastro/" + token
	r := h.anon().do("GET", path, nil)
	expect(t, r, 200)
	if r.M()["email"] == email || r.M()["ativo"] != true {
		t.Fatalf("prévia pública: %s", r.Body)
	}
	req, _ := http.NewRequest("POST", h.srv.URL+path, strings.NewReader("List-Unsubscribe=One-Click"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	expect(t, h.anon().send(req), 204)
	r = a.do("GET", ficha, nil)
	expect(t, r, 200)
	if r.M()["ativo"] != false || len(r.M()["historico"].([]any)) != 2 {
		t.Fatalf("revogação: %s", r.Body)
	}
	r = a.do("GET", "/v1/marketing/bloqueios", nil)
	expect(t, r, 200)
	bloqueio := r.M()["items"].([]any)[0].(map[string]any)
	expect(t, a.do("DELETE", "/v1/marketing/bloqueios/"+bloqueio["id"].(string), nil), 409)
	r = h.anon().do("POST", path+"/confirmar", map[string]any{})
	expect(t, r, 200)
	retorno := "/v1/publico/consentimento/" + r.M()["retorno"].(string)
	expect(t, h.anon().do("POST", retorno, map[string]any{}), 200)
	expect(t, h.anon().do("POST", retorno, map[string]any{}), 404)
	expect(t, a.do("PUT", "/v1/clientes/"+id, map[string]any{"nome": "Cliente Marketing", "tipo_pessoa": "PF", "email": "novo@nitrous.test"}), 200)
	r = a.do("GET", ficha, nil)
	if r.M()["ativo"] != false {
		t.Fatalf("mudança de e-mail: %s", r.Body)
	}
	expect(t, h.anon().do("GET", path, nil), 404)
}

func TestMarketingDescadastroEnderecoCompartilhado(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.JWTSecret = segredoMarketingTeste })
	empresa, _ := h.empresa("Marketing endereço compartilhado")
	outra, _ := h.empresa("Marketing outro tenant")
	const email = "compartilhado@nitrous.test"
	a, b, externo := clienteMarketing(t, empresa, email), clienteMarketing(t, empresa, email), clienteMarketing(t, outra, email)
	ficha := func(id string) string { return "/v1/clientes/" + id + "/consentimento-email" }
	conceder := map[string]any{"ativo": true, "origem": "escrito", "detalhe": "Cliente autorizou por escrito."}
	expect(t, empresa.do("PUT", ficha(a), conceder), 200)
	expect(t, empresa.do("PUT", ficha(b), conceder), 200)
	expect(t, outra.do("PUT", ficha(externo), conceder), 200)

	ctx := context.Background()
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, "SELECT tenant_id FROM pessoas WHERE id=$1", a).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	var bloqueio string
	if err := h.db.Sys.QueryRow(ctx,
		"INSERT INTO mk_bloqueios (tenant_id,email_normalizado,motivo) VALUES ($1,$2,'spam') RETURNING id", tenant, email).Scan(&bloqueio); err != nil {
		t.Fatal(err)
	}
	if r := empresa.do("PUT", ficha(b), conceder); r.M()["bloqueado"] != true || len(r.M()["historico"].([]any)) != 1 {
		t.Fatalf("consentimento ativo não deve liberar o bloqueio nem criar evento: %s", r.Body)
	}
	if _, err := h.db.Sys.Exec(ctx, "UPDATE mk_bloqueios SET motivo='devolvido' WHERE id=$1", bloqueio); err != nil {
		t.Fatal(err)
	}
	s := marketing.New(h.api, nil, segredoMarketingTeste, "")
	token := s.LinkDescadastro(tenant, uuid.MustParse(a), email)
	r := h.anon().do("POST", "/v1/publico/descadastro/"+token+"/confirmar", map[string]any{})
	expect(t, r, 200)
	expect(t, empresa.do("DELETE", "/v1/marketing/bloqueios/"+bloqueio, nil), 409)
	for _, id := range []string{a, b} {
		if ficha := empresa.do("GET", ficha(id), nil); ficha.M()["ativo"] != false || len(ficha.M()["historico"].([]any)) != 2 {
			t.Fatalf("a ficha deve registrar a revogação: %s", ficha.Body)
		}
	}
	if r := outra.do("GET", ficha(externo), nil); r.M()["ativo"] != true {
		t.Fatalf("o outro tenant deve manter o consentimento: %s", r.Body)
	}
	retorno := r.M()["retorno"].(string)
	expect(t, h.anon().do("POST", "/v1/publico/descadastro/"+retorno+"/motivo", map[string]any{"motivo": "desinteresse"}), 204)
	if r := empresa.do("PUT", ficha(b), conceder); r.M()["bloqueado"] != false || len(r.M()["historico"].([]any)) != 3 {
		t.Fatalf("novo consentimento documentado deve liberar o endereço: %s", r.Body)
	}
}

func TestMarketingMCPConsentimentoSoRevoga(t *testing.T) {
	h := setup(t)
	dono, _ := h.empresa("Marketing MCP consentimento")
	id := clienteMarketing(t, dono, "mcp-consentimento@nitrous.test")
	ficha := "/v1/clientes/" + id + "/consentimento-email"
	regrasMCP(t, dono, true, map[string]string{"sistema": "liberar"})
	ag, _ := novoAgente(t, h, dono, "Agente consentimento")
	args := map[string]any{"id": id, "ativo": true, "origem": "escrito", "detalhe": "Autorização por escrito."}
	if r := ag.chama("registrar_consentimento_email", args); !r.IsError || !strings.Contains(textoMCP(r), "só pode registrar revogações") {
		t.Fatalf("a concessão pelo MCP deve ser recusada: %s", textoMCP(r))
	}
	expect(t, dono.do("PUT", ficha, map[string]any{"ativo": true, "origem": "balcao"}), 200)
	args["ativo"] = false
	if r := ag.chama("registrar_consentimento_email", args); r.IsError {
		t.Fatalf("a revogação pelo MCP deve ser aceita: %s", textoMCP(r))
	}
	if r := dono.do("GET", ficha, nil); r.M()["ativo"] != false {
		t.Fatalf("a revogação deve ser registrada: %s", r.Body)
	}
	idExcluido := clienteMarketing(t, dono, "mcp-consentimento@nitrous.test")
	expect(t, dono.do("DELETE", "/v1/clientes/"+idExcluido, nil), 204)
	args["ativo"] = true
	if r := ag.chama("registrar_consentimento_email", args); !r.IsError {
		t.Fatal("o MCP não deve liberar um bloqueio por pedido de exclusão")
	}
	bloqueios := dono.do("GET", "/v1/marketing/bloqueios?motivo=pedido", nil)
	expect(t, bloqueios, 200)
	if bloqueios.M()["total"] != float64(1) {
		t.Fatalf("o bloqueio por pedido de exclusão deve permanecer: %s", bloqueios.Body)
	}
}

func TestMarketingMudancaEmailSemConsentimento(t *testing.T) {
	h := setup(t)
	empresa, _ := h.empresa("Marketing cadastro inicial")
	id := clienteMarketing(t, empresa, "antes@nitrous.test")
	base := "/v1/clientes/" + id
	expect(t, empresa.do("PUT", base, map[string]any{"nome": "Cliente Marketing", "tipo_pessoa": "PF", "email": "depois@nitrous.test"}), 200)
	if r := empresa.do("GET", base+"/consentimento-email", nil); r.M()["ativo"] != false || r.M()["origem"] != "" || r.M()["em"] != nil {
		t.Fatalf("a troca de e-mail não deve registrar revogação sem autorização anterior: %s", r.Body)
	}
}

func TestIsolamentoMarketing(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Marketing Isolada")
	b, _ := h.empresa("Marketing Vizinha")
	id := clienteMarketing(t, a, "isolado@nitrous.test")
	expect(t, a.do("PUT", "/v1/clientes/"+id+"/consentimento-email", map[string]any{"ativo": true, "origem": "balcao"}), 200)
	expect(t, a.do("POST", "/v1/marketing/bloqueios", map[string]any{"emails": []string{"isolado@nitrous.test"}}), 204)
	r := a.do("POST", "/v1/clientes/etiquetas", map[string]any{"nome": "VIP"})
	expect(t, r, 200)
	etiqueta := r.M()["id"].(string)
	vinculos := map[string]any{"etiquetas": []string{etiqueta}}
	expect(t, a.do("PUT", "/v1/clientes/"+id+"/etiquetas", vinculos), 200)
	vizinho := clienteMarketing(t, b, "vizinho@nitrous.test")
	expect(t, b.do("PUT", "/v1/clientes/"+vizinho+"/etiquetas", vinculos), 404)
	r = a.do("GET", "/v1/clientes?etiqueta_id="+etiqueta, nil)
	expect(t, r, 200)
	if r.M()["total"] != float64(1) {
		t.Fatalf("filtro de etiqueta: %s", r.Body)
	}
	expect(t, a.do("POST", "/v1/marketing/publicos", map[string]any{"nome": "Isolado", "combinar": "e", "condicoes": []any{}}), 200)
	rascunho := a.do("POST", "/v1/marketing/campanhas", map[string]any{
		"nome": "Promoção isolada", "combinar": "e", "condicoes": []any{}, "blocos": []any{},
	})
	expect(t, rascunho, 200)
	expect(t, b.do("GET", "/v1/marketing/campanhas/"+rascunho.M()["id"].(string), nil), 404)
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `WITH envio AS (
		INSERT INTO mk_envios(tenant_id,campanha_id,email)
		SELECT tenant_id,id,'isolado@nitrous.test' FROM mk_campanhas WHERE id=$1 RETURNING id,tenant_id
	) INSERT INTO mk_eventos(tenant_id,envio_id,tipo,ocorrido_em)
	SELECT tenant_id,id,'opened',now() FROM envio`, rascunho.M()["id"]); err != nil {
		t.Fatal(err)
	}

	campanha := campanhaROI(t, a, "Investimento isolado", "2026-11-29", rascunho.M()["id"])
	expect(t, b.do("GET", rotaCampanhasROI+"/"+campanha, nil), 404)
	var outra uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, "SELECT id FROM tenants WHERE nome='Marketing Vizinha'").Scan(&outra); err != nil {
		t.Fatal(err)
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: outra})
	if err := h.api.Tx(ctx, func(tx pgx.Tx) error {
		for _, tabela := range []string{"cliente_consentimentos", "mk_bloqueios", "cliente_etiquetas", "cliente_etiqueta_vinculos", "mk_publicos", "mk_campanhas", "mk_envios", "mk_eventos", "roi_campanhas", "roi_campanha_custos"} {
			var total int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+tabela).Scan(&total); err != nil {
				return err
			}
			if total != 0 {
				return fmt.Errorf("%s expôs %d registros", tabela, total)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestMarketingPublicos(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Marketing Públicos")
	b, _ := h.empresa("Marketing Outros")
	for _, email := range []string{"pessoa@nitrous.test", "PESSOA@nitrous.test", "local@nitrous.test", "brevo@nitrous.test", "sem@nitrous.test"} {
		id := clienteMarketing(t, a, email)
		if email != "sem@nitrous.test" {
			expect(t, a.do("PUT", "/v1/clientes/"+id+"/consentimento-email", map[string]any{"ativo": true, "origem": "campo"}), 200)
		}
	}
	expect(t, a.do("POST", "/v1/marketing/bloqueios", map[string]any{"emails": []string{"local@nitrous.test"}}), 204)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO email_supressoes(destinatario_hash,motivo)
		VALUES (sha256(convert_to('brevo@nitrous.test','UTF8')),'spam') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	const base = "/v1/marketing/publicos"
	r := a.do("POST", base+"/contar", map[string]any{"combinar": "e", "condicoes": []any{}})
	expect(t, r, 200)
	for key, want := range map[string]float64{"atendem": 5, "com_email": 5, "com_consentimento": 4, "fora_do_bloqueio": 1, "bloqueados": 2, "duplicados": 1} {
		if r.M()[key] != want {
			t.Fatalf("%s: %s", key, r.Body)
		}
	}
	pagina := a.do("POST", base+"/contar?page=2&per_page=1", map[string]any{"combinar": "e", "condicoes": []any{}})
	expect(t, pagina, 200)
	amostra := pagina.M()["amostra"].(map[string]any)
	if amostra["total"] != float64(1) || len(amostra["items"].([]any)) != 0 {
		t.Fatalf("a página vazia deve manter o total deduplicado: %s", pagina.Body)
	}
	sess := h.sessaoMCP(t, a)
	mcpRes, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "contar_publico_promocao",
		Arguments: map[string]any{"combinar": "e", "condicoes": []any{}}})
	if err != nil || mcpRes.IsError || !strings.Contains(textoMCP(mcpRes), `"fora_do_bloqueio":1`) {
		t.Fatalf("MCP de público: %v, %+v", err, mcpRes)
	}

	r = a.do("POST", base+"/contar", map[string]any{"combinar": "ou", "condicoes": []map[string]any{
		{"tipo": "inativos", "dias": 60}, {"tipo": "aniversario", "mes": 1}, {"tipo": "cidade", "cidade": "Salvador", "uf": "BA"},
	}})
	expect(t, r, 200)
	if r.M()["atendem"] != float64(0) {
		t.Fatalf("condições: %s", r.Body)
	}
	r = a.do("POST", base, map[string]any{"nome": "Todos", "combinar": "e", "condicoes": []any{}})
	expect(t, r, 200)
	r = b.do("GET", base, nil)
	expect(t, r, 200)
	if r.M()["total"] != float64(0) {
		t.Fatalf("público de outra empresa: %s", r.Body)
	}
}

func TestMarketingWhatsApp(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) {
		c.AppURL = "https://erp.nitrous.test"
		c.JWTSecret = segredoMarketingTeste
	})
	a, _ := h.empresa("Consentimento WhatsApp")
	b, _ := h.empresa("Empresa Vizinha WhatsApp")
	r := a.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente", "email": "whatsapp@nitrous.test", "celular": "(71) 99999-0000"})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	ficha := "/v1/clientes/" + id + "/consentimento-email"
	expect(t, b.do("POST", ficha+"/whatsapp", nil), 404)
	expect(t, a.do("PUT", ficha, map[string]any{"ativo": true, "origem": "balcao"}), 200)
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), "SELECT tenant_id FROM pessoas WHERE id=$1", id).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	tokenDescadastro := h.app.Marketing.LinkDescadastro(tenant, uuid.MustParse(id), "whatsapp@nitrous.test")
	expect(t, h.anon().do("POST", "/v1/publico/descadastro/"+tokenDescadastro+"/confirmar", map[string]any{}), 200)
	bloqueios := a.do("GET", "/v1/marketing/bloqueios?motivo=manual&q=whatsapp", nil)
	expect(t, bloqueios, 200)
	if totais := bloqueios.M()["totais_por_motivo"].(map[string]any); totais["descadastro"] != float64(1) || bloqueios.M()["total"] != float64(0) {
		t.Fatalf("os totais por motivo devem considerar a busca: %s", bloqueios.Body)
	}
	r = a.do("POST", ficha+"/whatsapp", nil)
	expect(t, r, 200)
	wa, err := url.Parse(r.M()["url"].(string))
	if err != nil || wa.Host != "wa.me" || wa.Path != "/5571999990000" {
		t.Fatalf("link WhatsApp: %s", r.Body)
	}
	_, token, ok := strings.Cut(wa.Query().Get("text"), "/consentimento/")
	if !ok || token == "" {
		t.Fatalf("link público: %s", r.Body)
	}
	caminho := "/v1/publico/consentimento/" + token
	expect(t, h.anon().do("GET", caminho+"x", nil), 404)
	expect(t, h.anon().do("GET", caminho, nil), 200)
	if r := a.do("GET", ficha, nil); r.M()["ativo"] != false {
		t.Fatalf("GET alterou o consentimento: %s", r.Body)
	}
	expect(t, h.anon().do("POST", caminho, map[string]any{}), 200)
	r = a.do("GET", ficha, nil)
	if r.M()["ativo"] != true || r.M()["origem"] != "link" || r.M()["em"] == nil {
		t.Fatalf("origem e data: %s", r.Body)
	}
	historico := r.M()["historico"].([]any)
	ultimo := historico[0].(map[string]any)
	if r.M()["bloqueado"] != false || len(historico) != 3 || ultimo["acao"] != "concedido" || ultimo["origem"] != "link" {
		t.Fatalf("a reconfirmação deve liberar o descadastro e registrar a origem: %s", r.Body)
	}
	expect(t, h.anon().do("POST", caminho, map[string]any{}), 404)
}

func TestMarketingPublicoCompras(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Marketing Compras")
	x := montarVendas(t, c)
	expect(t, c.do("PUT", "/v1/clientes/"+x.cliente+"/consentimento-email", map[string]any{"ativo": true, "origem": "balcao"}), 200)
	ctx := context.Background()
	var grupo uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `INSERT INTO grupos_produtos(id,tenant_id,nome)
		SELECT gen_random_uuid(),tenant_id,'Grupo Marketing' FROM lojas WHERE id=$1 RETURNING id`, x.b.loja).Scan(&grupo); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE itens SET grupo_id=$1 WHERE id=$2`, grupo, x.arroz); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `WITH vendas AS (
		INSERT INTO pedidos(id,tenant_id,loja_id,cliente_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,token)
		SELECT gen_random_uuid(),l.tenant_id,l.id,$2,'venda',n.numero,$3,current_date-n.dias,10,10,gen_random_uuid()::text
		FROM lojas l CROSS JOIN (VALUES (901,65),(902,80)) AS n(numero,dias) WHERE l.id=$1
		RETURNING id,tenant_id
	) INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,valor_unit,subtotal)
	SELECT tenant_id,id,1,$4,'produto',1,10,10 FROM vendas`, x.b.loja, x.cliente, x.sitVen["Concretizada"], x.arroz); err != nil {
		t.Fatal(err)
	}
	condicoes := []map[string]any{{"tipo": "inativos", "dias": 60}, {"tipo": "produto", "id": x.arroz, "meses": 3},
		{"tipo": "grupo", "id": grupo, "meses": 3}, {"tipo": "loja", "id": x.b.loja}}
	r := c.do("POST", "/v1/marketing/publicos/contar", map[string]any{"combinar": "e", "condicoes": condicoes})
	expect(t, r, 200)
	if r.M()["fora_do_bloqueio"] != float64(1) {
		t.Fatalf("compras e inatividade: %s", r.Body)
	}
	condicoes[1]["meses"] = 1
	r = c.do("POST", "/v1/marketing/publicos/contar", map[string]any{"combinar": "e", "condicoes": condicoes})
	expect(t, r, 200)
	if r.M()["atendem"] != float64(0) {
		t.Fatalf("período sem compras: %s", r.Body)
	}
}

func TestMarketingCampanhaFilaEWebhook(t *testing.T) {
	smtp := servidorFalso(t, mailtest.Opcoes{})
	h := setupCfg(t, func(c *config.Config) {
		c.SMTPAddr = fmt.Sprintf("%s:%d", smtp.Host, smtp.Porta)
		c.SMTPFrom = "envio@nitrous.test"
		c.MarketingMailpit = true
		c.PublicURL = "https://api.nitrous.test"
		c.AppURL = "https://app.nitrous.test"
		c.SMTPBrevoWebhookSecret = "segredo-webhook-campanha"
	})
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, "TRUNCATE mk_cota_diaria"); err != nil {
		t.Fatal(err)
	}
	a, login := h.empresa("Marketing Campanha")
	b, vizinho := h.empresa("Marketing Campanha Vizinha")
	if _, err := h.db.Sys.Exec(ctx, `UPDATE users SET email=$2 WHERE email=$1`, login, "revisao@nitrous.test"); err != nil {
		t.Fatal(err)
	}
	const email = "campanha@nitrous.test"
	for _, c := range []string{email, strings.ToUpper(email), "revogado@nitrous.test"} {
		id := clienteMarketing(t, a, c)
		expect(t, a.do("PUT", "/v1/clientes/"+id+"/consentimento-email", map[string]any{"ativo": true, "origem": "campo"}), 200)
	}
	r := a.do("POST", "/v1/marketing/campanhas", map[string]any{
		"nome": "Oferta", "assunto": "Semana de ofertas", "combinar": "e", "condicoes": []any{},
		"blocos": []any{map[string]any{"tipo": "texto", "texto": "Olá, {{primeiro_nome}}!"}},
	})
	expect(t, r, 200)
	id := r.M()["id"].(string)
	base := "/v1/marketing/campanhas/" + id
	expect(t, b.do("GET", base+"/relatorio", nil), 404)
	expect(t, a.do("POST", base+"/teste", map[string]any{"emails": []string{"revisao@nitrous.test", vizinho}}), 422)
	trava, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer trava.Rollback(ctx)
	if _, err := trava.Exec(ctx, "SELECT pg_advisory_xact_lock(673151)"); err != nil {
		t.Fatal(err)
	}
	resposta := make(chan resp, 1)
	go func() {
		resposta <- a.do("POST", base+"/teste", map[string]any{"emails": []string{"revisao@nitrous.test"}})
	}()
	dbtest.Esperar(t, func() bool {
		var esperando bool
		err := h.db.Sys.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_locks
			WHERE locktype='advisory' AND classid=0 AND objid=673151 AND objsubid=1 AND NOT granted
			AND database=(SELECT oid FROM pg_database WHERE datname=current_database()))`).Scan(&esperando)
		if err != nil {
			t.Fatal(err)
		}
		if !esperando {
			select {
			case r := <-resposta:
				t.Fatalf("o teste respondeu antes de obter a trava: %d %s", r.Status, r.Body)
			default:
			}
		}
		return esperando
	}, 5*time.Second, func() string { return "o envio de teste não esperou a trava" }, 20*time.Millisecond)
	if err := trava.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-resposta:
		expect(t, r, 204)
	case <-time.After(5 * time.Second):
		t.Fatal("o envio de teste não retomou após a liberação da trava")
	}
	if msgs := smtp.Mensagens(); len(msgs) != 1 || !strings.Contains(msgs[0].Dados, "[TESTE]") {
		t.Fatalf("mensagens de teste: %d", len(msgs))
	}
	bahia := time.FixedZone("Bahia", -3*60*60)
	hoje := relogioFixo(t).In(bahia)
	inicio := time.Date(hoje.Year(), hoje.Month(), hoje.Day()+1, 8, 0, 0, 0, bahia)
	expect(t, a.do("POST", base+"/enviar", map[string]any{"versao": r.M()["versao"], "agendada_para": inicio}), 200)
	if ok, err := h.app.Marketing.RodarFila(ctx, inicio.Add(-time.Second)); ok || err != nil {
		t.Fatalf("fora da janela: %v %v", ok, err)
	}
	if _, err := h.app.Marketing.RodarFila(ctx, inicio); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pessoas SET promo_email_consentimento=false WHERE email='revogado@nitrous.test'`); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 4; i++ {
		if _, err := h.app.Marketing.RodarFila(ctx, inicio.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	msgs := smtp.Mensagens()
	if len(msgs) != 2 || msgs[1].Para != email || !strings.Contains(msgs[1].Dados, "List-Unsubscribe-Post: List-Unsubscribe=One-Click") {
		t.Fatalf("esperado um único envio real no servidor falso, mais o teste: %d", len(msgs))
	}
	r = a.do("GET", base+"/relatorio", nil)
	expect(t, r, 200)
	var envio string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM mk_envios WHERE campanha_id=$1 AND email=$2`, id, email).Scan(&envio); err != nil {
		t.Fatal(err)
	}
	header := map[string]string{"Authorization": "Bearer segredo-webhook-campanha"}
	for _, evento := range []string{"delivered", "opened", "click", "click"} {
		body := fmt.Sprintf(`{"event":%q,"email":%q,"X-Mailin-custom":%q,"ts_event":%d,"link":"https://wa.me/5571999990000"}`,
			evento, email, "nitrous_envio:"+envio, inicio.Add(time.Minute).Unix())
		expect(t, requisicaoJSON(t, h, http.MethodPost, webhookBrevo, body, header), 204)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO pedidos(id,tenant_id,loja_id,cliente_id,etapa,numero_venda,situacao_venda_id,
		data_venda,total,total_produtos,token,created_at)
		SELECT gen_random_uuid(),m.tenant_id,c.loja_id,m.cliente_id,'venda',s.numero,
		       (SELECT id FROM situacoes_pedido WHERE tenant_id=m.tenant_id AND etapa='venda' AND lanca_financeiro ORDER BY id LIMIT 1),
		       ($2::timestamptz+s.intervalo)::date,s.total,s.total,gen_random_uuid()::text,$2::timestamptz+s.intervalo
		FROM mk_envios m JOIN mk_campanhas c ON c.id=m.campanha_id
		CROSS JOIN (VALUES(901,interval '3 days',50.00),(902,interval '8 days',60.00)) AS s(numero,intervalo,total)
		WHERE m.id=$1`, envio, inicio.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	r = a.do("GET", base+"/relatorio", nil)
	expect(t, r, 200)
	if r.M()["vendas"] != float64(1) || r.M()["valor_vendas"] != "50.00" {
		t.Fatalf("atribuição em até sete dias: %s", r.Body)
	}
	for _, campo := range []string{"enviados", "entregues", "abertos", "clicados"} {
		if r.M()[campo] != float64(1) {
			t.Fatalf("%s: %s", campo, r.Body)
		}
	}
	var eventos int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM mk_eventos WHERE envio_id=$1`, envio).Scan(&eventos); err != nil || eventos != 3 {
		t.Fatalf("webhook idempotente: %d (%v)", eventos, err)
	}
	semData := fmt.Sprintf(`{"event":"opened","email":%q,"X-Mailin-custom":%q}`, email, "nitrous_envio:"+envio)
	antes := time.Now().Add(-time.Second)
	for range 2 {
		expect(t, requisicaoJSON(t, h, http.MethodPost, webhookBrevo, semData, header), 204)
	}
	var ocorrido time.Time
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*),min(ocorrido_em) FROM mk_eventos
		WHERE envio_id=$1 AND payload @> '{"sem_data":true}'`, envio).Scan(&eventos, &ocorrido); err != nil || eventos != 1 || ocorrido.Before(antes) {
		t.Fatalf("evento sem data: %d, %v (%v)", eventos, ocorrido, err)
	}

	duplicado := clienteMarketing(t, a, email)
	ficha := "/v1/clientes/" + duplicado + "/consentimento-email"
	expect(t, a.do("PUT", ficha, map[string]any{"ativo": true, "origem": "balcao"}), 200)
	body := fmt.Sprintf(`{"event":"unsubscribed","email":%q,"X-Mailin-custom":%q,"ts_event":%d}`,
		email, "nitrous_envio:"+envio, inicio.Add(2*time.Minute).Unix())
	expect(t, requisicaoJSON(t, h, http.MethodPost, webhookBrevo, body, header), 204)
	if r := a.do("GET", ficha, nil); r.M()["ativo"] != false {
		t.Fatalf("o descadastro pelo webhook deve revogar a ficha duplicada: %s", r.Body)
	}
	// A cota diária de promoções é global e o dia pode já ter outros envios desta mesma rotina
	// (o dia da cota e o da campanha coincidem ou não conforme a hora): confere o acréscimo.
	var cotaAntes int
	if err := h.db.Sys.QueryRow(ctx, `SELECT coalesce((SELECT enviados_promocao FROM mk_cota_diaria
		WHERE dia=(now() AT TIME ZONE 'UTC')::date),0)`).Scan(&cotaAntes); err != nil {
		t.Fatal(err)
	}
	for range 9 {
		expect(t, a.do("POST", base+"/teste", map[string]any{"emails": []string{"REVISAO@nitrous.test", "revisao@nitrous.test"}}), 204)
	}
	expect(t, a.do("POST", base+"/teste", map[string]any{"emails": []string{"revisao@nitrous.test"}}), 409)
	var testes, cota int
	if err := h.db.Sys.QueryRow(ctx, `SELECT (q.testes_por_empresa->>c.tenant_id::text)::integer, q.enviados_promocao
		FROM mk_cota_diaria q CROSS JOIN mk_campanhas c WHERE c.id=$1 AND q.dia=(now() AT TIME ZONE 'UTC')::date`, id).Scan(&testes, &cota); err != nil || testes != 10 || cota-cotaAntes != 9 {
		t.Fatalf("cota de testes: %d/%d desde %d (%v)", testes, cota, cotaAntes, err)
	}

	var vizinha uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM tenants WHERE nome='Marketing Campanha Vizinha'`).Scan(&vizinha); err != nil {
		t.Fatal(err)
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: vizinha})
	if err := h.api.Tx(ctx, func(tx pgx.Tx) error {
		for _, tabela := range []string{"mk_envios", "mk_eventos"} {
			var n int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+tabela).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				return fmt.Errorf("%s expôs dados de outra empresa", tabela)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestMarketingMCPExigeAprovacaoMesmoNoModoLiberar(t *testing.T) {
	smtp := servidorFalso(t, mailtest.Opcoes{})
	h := setupCfg(t, func(c *config.Config) {
		c.SMTPAddr = fmt.Sprintf("%s:%d", smtp.Host, smtp.Porta)
		c.SMTPFrom = "envio@nitrous.test"
		c.MarketingMailpit = true
	})
	dono, _ := h.empresa("Marketing MCP")
	aprov, _ := usuarioNoGrupo(t, h, dono, "Aprovador Marketing", []string{"mcp.aprovar", "mcp.aprovacoes.ver", "marketing.promocoes.enviar"})
	regrasMCP(t, dono, true, map[string]string{"sistema": "liberar"})
	ag, _ := novoAgente(t, h, dono, "Agente Marketing")
	r := dono.do("POST", "/v1/marketing/campanhas", map[string]any{
		"nome": "Oferta MCP", "assunto": "Ofertas da semana", "combinar": "e", "condicoes": []any{},
		"blocos": []any{map[string]any{"tipo": "titulo", "texto": "Promoção"}},
	})
	expect(t, r, 200)
	id := r.M()["id"].(string)
	pedido := pendenteDe(t, ag.chama("enviar_promocao", map[string]any{"id": id, "versao": r.M()["versao"]}))
	base := "/v1/marketing/campanhas/" + id
	if c := dono.do("GET", base, nil).M(); c["situacao"] != "rascunho" {
		t.Fatalf("campanha mudou antes da aprovação: %v", c)
	}
	expect(t, aprov.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{}), 200)
	if c := dono.do("GET", base, nil).M(); c["situacao"] != "agendada" {
		t.Fatalf("campanha não entrou na fila: %v", c)
	}
	if len(smtp.Mensagens()) != 0 {
		t.Fatal("aprovação deve apenas agendar, sem enviar durante a requisição")
	}
}

// MCP-54: o e-mail de teste da promoção só sai depois de uma pessoa aprovar (nunca direto, mesmo com a classe em «liberar»); as leituras e as
// escritas que não mandam nada (ver, duplicar, pausar) vão ao mesmo service das rotas HTTP. Nenhum e-mail real: o SMTP é o falso do mailtest.
func TestMarketingMCPParidadePorOperacao(t *testing.T) {
	smtp := servidorFalso(t, mailtest.Opcoes{})
	h := setupCfg(t, func(c *config.Config) {
		c.SMTPAddr = fmt.Sprintf("%s:%d", smtp.Host, smtp.Porta)
		c.SMTPFrom = "envio@nitrous.test"
		c.MarketingMailpit = true
	})
	dono, _ := h.empresa("Marketing MCP paridade")
	regrasMCP(t, dono, true, map[string]string{"sistema": "liberar"})
	ag, _ := novoAgente(t, h, dono, "Agente paridade marketing")
	r := dono.do("POST", "/v1/marketing/campanhas", map[string]any{
		"nome": "Oferta paridade", "assunto": "Ofertas da semana", "combinar": "e", "condicoes": []any{},
		"blocos": []any{map[string]any{"tipo": "titulo", "texto": "Promoção"}},
	})
	expect(t, r, 200)
	id := r.M()["id"].(string)

	if res := ag.chama("ver_promocao_email", map[string]any{"id": id}); res.IsError || !strings.Contains(textoMCP(res), "Oferta paridade") {
		t.Fatalf("ver_promocao_email deve devolver a promoção: %s", textoMCP(res))
	}
	if res := ag.chama("resumo_promocoes_email", map[string]any{}); res.IsError {
		t.Fatalf("resumo_promocoes_email: %s", textoMCP(res))
	}
	if res := ag.chama("duplicar_promocao_email", map[string]any{"id": id, "so_quem_nao_abriu": false}); res.IsError {
		t.Fatalf("duplicar_promocao_email deve gravar o rascunho: %s", textoMCP(res))
	}
	if l := dono.do("GET", "/v1/marketing/campanhas", nil); l.M()["total"] != float64(2) {
		t.Fatalf("a cópia deve aparecer na lista da API: %s", l.Body)
	}
	if res := ag.chama("pausar_promocao_email", map[string]any{"id": id}); !res.IsError || !strings.Contains(textoMCP(res), "não permite") {
		t.Fatalf("pausar um rascunho deve ser recusado pelo service: %s", textoMCP(res))
	}

	pedido := pendenteDe(t, ag.chama("enviar_teste_promocao_email", map[string]any{"id": id, "emails": []string{"teste-mcp@nitrous.test"}}))
	if n := len(smtp.Mensagens()); n != 0 {
		t.Fatalf("o e-mail de teste não pode sair antes da aprovação: %d mensagens", n)
	}
	expect(t, dono.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/rejeitar", map[string]any{"motivo": "Teste sem envio"}), 200)
	if n := len(smtp.Mensagens()); n != 0 {
		t.Fatalf("pedido rejeitado não manda e-mail: %d mensagens", n)
	}
}

type brevoFalhandoMarketing struct{}

func (brevoFalhandoMarketing) Ativo() bool { return true }
func (brevoFalhandoMarketing) EnviarPromocao(context.Context, mail.Promocao) (string, error) {
	return "", mail.ErroBrevo{Status: 429}
}

func TestMarketingCotaEPausaPorLimiteDoProvedor(t *testing.T) {
	h := setup(t)
	h.app.Marketing.ConfigurarEnvio(brevoFalhandoMarketing{}, "https://api.nitrous.test")
	a, _ := h.empresa("Marketing Cota")
	idCliente := clienteMarketing(t, a, "cota@nitrous.test")
	expect(t, a.do("PUT", "/v1/clientes/"+idCliente+"/consentimento-email", map[string]any{"ativo": true, "origem": "campo"}), 200)
	r := a.do("POST", "/v1/marketing/campanhas", map[string]any{"nome": "Cota", "assunto": "Limite", "combinar": "e",
		"condicoes": []any{}, "blocos": []any{map[string]any{"tipo": "titulo", "texto": "Oferta"}}})
	expect(t, r, 200)
	campanha := r.M()["id"].(string)
	base := "/v1/marketing/campanhas/" + campanha
	agora := time.Date(2040, 1, 10, 11, 0, 0, 0, time.UTC)
	expect(t, a.do("POST", base+"/enviar", map[string]any{"versao": r.M()["versao"], "agendada_para": agora}), 200)
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO mk_cota_diaria(dia,enviados_promocao,enviados_sistema) VALUES('2040-01-10',260,40)
		ON CONFLICT(dia) DO UPDATE SET enviados_promocao=260,enviados_sistema=40,ultima_tentativa=NULL`); err != nil {
		t.Fatal(err)
	}
	if ok, err := h.app.Marketing.RodarFila(ctx, agora); ok || err != nil {
		t.Fatalf("cota esgotada: %v, %v", ok, err)
	}
	if c := a.do("GET", base, nil).M(); c["situacao"] != "agendada" {
		t.Fatalf("cota esgotada avançou a campanha: %v", c)
	}
	amanha := agora.AddDate(0, 0, 1)
	for i := 0; i < 2; i++ {
		if _, err := h.app.Marketing.RodarFila(ctx, amanha.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if c := a.do("GET", base, nil).M(); c["situacao"] != "enviando" || c["pausa_motivo"] != nil {
		t.Fatalf("429 deve manter a campanha na fila: %v", c)
	}
	var n int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM eventos WHERE tipo='marketing.promocao_pausada' AND agregado_id=$1`, campanha).Scan(&n); err != nil || n != 0 {
		t.Fatalf("429 deve suspender a conta sem avisar a empresa: %d (%v)", n, err)
	}
}

type provedorCampanhaTeste func(mail.Promocao) (string, error)

func (provedorCampanhaTeste) Ativo() bool { return true }
func (f provedorCampanhaTeste) EnviarPromocao(_ context.Context, envio mail.Promocao) (string, error) {
	return f(envio)
}

func TestMarketingFilaFalhasERecuperacao(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, _ := h.empresa("Marketing Fila Falhas")
	b, _ := h.empresa("Marketing Fila Seguinte")
	email := "fila-seguinte@nitrous.test"
	cliente := clienteMarketing(t, b, email)
	expect(t, b.do("PUT", "/v1/clientes/"+cliente+"/consentimento-email", map[string]any{"ativo": true, "origem": "campo"}), 200)

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	rodar := func(agora time.Time) {
		t.Helper()
		if _, err := h.app.Marketing.RodarFila(ctx, agora); err != nil {
			t.Fatal(err)
		}
	}
	bahia := time.FixedZone("Bahia", -3*60*60)
	hoje := relogioFixo(t).In(bahia)
	agora := time.Date(hoje.Year(), hoje.Month(), hoje.Day()+2, 9, 0, 0, 0, bahia)
	dia := agora.UTC().Format(time.DateOnly)
	totalChamadas := 0
	verificar := func(id, campanha, envio string, cota, chamadas int) {
		t.Helper()
		var c, e string
		var usados int
		err := h.db.Sys.QueryRow(ctx, `SELECT c.situacao,m.situacao,q.enviados_promocao
			FROM mk_campanhas c JOIN mk_envios m ON m.campanha_id=c.id
			JOIN mk_cota_diaria q ON q.dia=$2::text::date WHERE c.id=$1`, id, dia).Scan(&c, &e, &usados)
		if err != nil || c != campanha || e != envio || usados != cota || totalChamadas != chamadas {
			t.Fatalf("campanha=%q/%q envio=%q/%q cota=%d/%d chamadas=%d/%d err=%v", c, campanha, e, envio, usados, cota, totalChamadas, chamadas, err)
		}
	}
	exec("TRUNCATE mk_cota_diaria")
	var status, cotaEsperada int
	var idEnvio uuid.UUID
	h.app.Marketing.ConfigurarEnvio(provedorCampanhaTeste(func(m mail.Promocao) (string, error) {
		totalChamadas++
		verificar(m.CampanhaID.String(), "enviando", "processando", cotaEsperada, totalChamadas)
		if idEnvio != uuid.Nil && m.ID != idEnvio {
			t.Fatalf("retentativa mudou a chave de idempotência: %s", m.ID)
		}
		if status == -1 {
			return "", &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
		}
		if status != 0 {
			return "", mail.ErroBrevo{Status: status}
		}
		return "<fila@nitrous.test>", nil
	}), "https://api.nitrous.test")
	criar := func(c *client, nome string) string {
		t.Helper()
		r := c.do("POST", "/v1/marketing/campanhas", map[string]any{
			"nome": nome, "assunto": "Oferta", "combinar": "e", "condicoes": []any{},
			"blocos": []any{map[string]any{"tipo": "texto", "texto": "Olá!"}},
		})
		expect(t, r, 200)
		id := r.M()["id"].(string)
		expect(t, c.do("POST", "/v1/marketing/campanhas/"+id+"/enviar", map[string]any{
			"agendada_para": agora, "versao": r.M()["versao"],
		}), 200)
		return id
	}
	quebrada := criar(a, "Campanha quebrada")
	boa := criar(b, "Campanha seguinte")
	exec("DROP TRIGGER IF EXISTS mk_teste_falha_preparo ON mk_campanhas")
	exec("DROP FUNCTION IF EXISTS mk_teste_falha_preparo()")
	exec(`CREATE FUNCTION mk_teste_falha_preparo() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.nome='Campanha quebrada' THEN
				RAISE EXCEPTION 'falha transitória de teste' USING ERRCODE='40001';
			END IF;
			RETURN NEW;
		END $$`)
	exec(`CREATE TRIGGER mk_teste_falha_preparo BEFORE UPDATE ON mk_campanhas FOR EACH ROW EXECUTE FUNCTION mk_teste_falha_preparo()`)
	t.Cleanup(func() {
		exec("DROP TRIGGER IF EXISTS mk_teste_falha_preparo ON mk_campanhas")
		exec("DROP FUNCTION IF EXISTS mk_teste_falha_preparo()")
	})
	exec(`INSERT INTO mk_cota_diaria(dia,ultima_empresa) SELECT $1::text::date,tenant_id FROM mk_campanhas WHERE id=$2`, dia, boa)
	rodar(agora)
	var situacao string
	if err := h.db.Sys.QueryRow(ctx, "SELECT situacao FROM mk_campanhas WHERE id=$1", quebrada).Scan(&situacao); err != nil || situacao != "agendada" {
		t.Fatalf("falha de serialização pausou a campanha: %s (%v)", situacao, err)
	}
	verificar(boa, "enviando", "fila", 0, 0)
	exec("DROP TRIGGER mk_teste_falha_preparo ON mk_campanhas")
	exec("UPDATE mk_campanhas SET assunto='' WHERE id=$1", quebrada)
	exec("UPDATE mk_envios SET tentar_em=$2 WHERE campanha_id=$1", boa, agora.Add(time.Second))
	rodar(agora)
	var motivo string
	if err := h.db.Sys.QueryRow(ctx, "SELECT pausa_motivo FROM mk_campanhas WHERE id=$1 AND situacao='pausada'", quebrada).Scan(&motivo); err != nil || motivo == "" {
		t.Fatalf("campanha quebrada sem pausa: %q, %v", motivo, err)
	}
	var avisos int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM eventos WHERE tipo='marketing.promocao_pausada' AND agregado_id=$1`, quebrada).Scan(&avisos); err != nil || avisos != 1 {
		t.Fatalf("aviso da campanha quebrada: %d (%v)", avisos, err)
	}
	verificar(boa, "enviando", "fila", 0, 0)

	if err := h.db.Sys.QueryRow(ctx, "SELECT id FROM mk_envios WHERE campanha_id=$1", boa).Scan(&idEnvio); err != nil {
		t.Fatal(err)
	}
	cotaEsperada = 1
	for i, codigo := range []int{http.StatusServiceUnavailable, -1, http.StatusTooManyRequests} {
		status = codigo
		tentativa := agora.Add(time.Duration(i*6+1) * time.Minute)
		rodar(tentativa)
		verificar(boa, "enviando", "fila", 1, i+1)
		resumo := b.do("GET", "/v1/marketing/campanhas/resumo", nil)
		expect(t, resumo, 200)
		if resumo.M()["pausa_ate"] == nil || resumo.M()["pausa_motivo"] == nil {
			t.Fatalf("resumo sem pausa global: %s", resumo.Body)
		}
		rodar(tentativa.Add(4 * time.Minute))
		verificar(boa, "enviando", "fila", 1, i+1)
	}
	status = 0
	// A retentativa já reservada segue mesmo que a cota restante acabe durante a pausa.
	exec("UPDATE mk_cota_diaria SET enviados_sistema=299 WHERE dia=$1::text::date", dia)
	rodar(agora.Add(19 * time.Minute))
	verificar(boa, "enviada", "enviado", 1, 4)
	exec("UPDATE mk_cota_diaria SET enviados_sistema=0 WHERE dia=$1::text::date", dia)
	idEnvio = uuid.Nil

	interrompida := criar(b, "Campanha interrompida")
	rodar(agora.Add(20 * time.Minute))
	exec(`UPDATE mk_envios SET situacao='processando',tentar_em=now()-interval '6 minutes' WHERE campanha_id=$1`, interrompida)
	rodar(agora.Add(21 * time.Minute))
	verificar(interrompida, "enviada", "erro", 1, 4)

	for i, codigo := range []int{http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden} {
		pendente := criar(b, fmt.Sprintf("Campanha com conta suspensa %d", codigo))
		inicio := agora.Add(time.Duration(22+i*3) * time.Minute)
		rodar(inicio)
		status = codigo
		cotaEsperada++
		rodar(inicio.Add(time.Second))
		verificar(pendente, "enviando", "fila", 2+i, 5+i)
		rodar(inicio.AddDate(0, 0, 1))
		verificar(pendente, "enviando", "fila", 2+i, 5+i)
		exec("UPDATE mk_cota_diaria SET pausa_ate=NULL,pausa_motivo='' WHERE dia=$1::text::date", dia)
		exec("UPDATE mk_campanhas SET situacao='cancelada' WHERE id=$1", pendente)
	}
}

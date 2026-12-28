package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/mail"
)

// NOT-04: entrega dos avisos do sino por e-mail, por pessoa (nunca, na hora, resumo diário às 08:00). Sem envio real: o remetente é mail.Memoria.

// confirmaEmailPessoa confirma o endereço da pessoa (o padrão do teste é não confirmado) e o devolve.
func confirmaEmailPessoa(t *testing.T, h *harness, tenant uuid.UUID, nome string, confirmado bool) string {
	t.Helper()
	var email string
	err := h.db.Sys.QueryRow(context.Background(), `UPDATE users SET email_confirmado = $3 WHERE tenant_id = $1 AND nome = $2 RETURNING email`, tenant, nome, confirmado).Scan(&email)
	if err != nil {
		t.Fatal(err)
	}
	return email
}

func totalEmails(h *harness, para string) int { return len(emailsPara(h, para, "Nitrous —")) }

// amanhaAs devolve o instante de amanhã (Brasília) na hora dada: o dia de hoje vira «o dia anterior» do resumo.
func amanhaAs(hora int) time.Time {
	n := relogioDia().In(br.Fuso).AddDate(0, 0, 1) // meio-dia de hoje em Brasília: não cruza a virada do dia
	return time.Date(n.Year(), n.Month(), n.Day(), hora, 0, 0, 0, br.Fuso)
}

func TestNotificacoesEmailPorPessoa(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Notif Email")
	y := novoCenarioLojas(t, h, "Notif Email Outra")
	var tid, tidY uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM lojas WHERE id = $1`, x.lojaA).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM lojas WHERE id = $1`, y.lojaA).Scan(&tidY); err != nil {
		t.Fatal(err)
	}
	emailA := confirmaEmailPessoa(t, h, tid, "Usuário So A", true)
	// confirmado só para salvar as preferências (quem não confirmou o e-mail recebe 403 em toda rota); logo depois deixa de ser
	emailAmbas := confirmaEmailPessoa(t, h, tid, "Usuário Ambas", true)
	emailY := confirmaEmailPessoa(t, h, tidY, "Usuário So A", true)
	limpaEventos(t, h)
	salvar := func(c *client, avisos ...map[string]any) {
		t.Helper()
		expect(t, c.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": avisos}), 200)
	}
	pref := func(aviso, email string) map[string]any {
		return map[string]any{"aviso": aviso, "sino": true, "email": email}
	}
	rodar := func(agora time.Time) {
		t.Helper()
		if err := h.app.Notificacoes.RodarEmail(ctx, agora); err != nil {
			t.Fatal(err)
		}
	}

	// padrão: nunca. O aviso chega ao sino e nenhum e-mail sai, mesmo no horário do resumo
	var lidas struct {
		Avisos []struct{ Chave, Email string }
	}
	r := x.soA.do("GET", "/v1/notificacoes/preferencias", nil)
	expect(t, r, 200)
	r.JSON(&lidas)
	for _, a := range lidas.Avisos {
		if a.Email != "nunca" {
			t.Fatalf("o padrão de e-mail é nunca: %+v", a)
		}
	}
	publicaNaLoja(t, h, tid, eventos.NotaRejeitada, uuid.New(), &x.lojaA, map[string]any{"tipo": "nfe", "numero": 501})
	publicaNaLoja(t, h, tid, eventos.BoletoPago, uuid.New(), &x.lojaA, map[string]any{"valor_pago": "10.00"})
	entregaTudo(t, h)
	rodar(amanhaAs(9))
	if n := totalEmails(h, emailA); n != 0 {
		t.Fatalf("com o padrão nunca não sai e-mail: %d", n)
	}

	// validações
	expect(t, x.soA.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []map[string]any{{"aviso": "boleto_pago", "sino": true, "email": "sempre"}}}), 422)

	// na hora (nota rejeitada, crítica: só com a escolha da pessoa) e resumo (boleto pago); a segunda pessoa e a outra empresa também escolhem
	salvar(x.soA, pref("nota_rejeitada", "na_hora"), pref("boleto_pago", "resumo"))
	salvar(x.ambas, pref("boleto_pago", "resumo"), pref("nota_rejeitada", "na_hora"))
	confirmaEmailPessoa(t, h, tid, "Usuário Ambas", false) // endereço não confirmado: nunca recebe
	salvar(y.soA, pref("boleto_pago", "resumo"))
	publicaNaLoja(t, h, tid, eventos.NotaRejeitada, uuid.New(), &x.lojaA, map[string]any{"tipo": "nfe", "numero": 502})
	publicaNaLoja(t, h, tid, eventos.BoletoPago, uuid.New(), &x.lojaA, map[string]any{"valor_pago": "20.00"})
	publicaNaLoja(t, h, tid, eventos.BoletoPago, uuid.New(), &x.lojaB, map[string]any{"valor_pago": "30.00"}) // loja a que soA não tem acesso
	publicaNaLoja(t, h, tidY, eventos.NotaRejeitada, uuid.New(), &y.lojaA, map[string]any{"tipo": "nfe", "numero": 777})
	publicaNaLoja(t, h, tidY, eventos.BoletoPago, uuid.New(), &y.lojaA, map[string]any{"valor_pago": "40.00"})
	entregaTudo(t, h)

	// na hora: um e-mail por aviso, uma vez só, e antes das 08:00 o resumo não sai
	manha := amanhaAs(7)
	rodar(manha)
	rodar(manha)
	if got := emailsPara(h, emailA, "NF-e 502"); len(got) != 1 {
		t.Fatalf("na hora: esperava 1 e-mail da nota 502, veio %d", len(got))
	}
	if n := totalEmails(h, emailA); n != 1 {
		t.Fatalf("antes das 08:00 só o aviso na hora: %d", n)
	}
	if n := totalEmails(h, emailAmbas); n != 0 {
		t.Fatalf("endereço não confirmado não recebe: %d", n)
	}
	if n := totalEmails(h, emailY); n != 0 {
		t.Fatalf("a outra empresa só escolheu resumo: %d", n)
	}

	// resumo: junta os não lidos do dia anterior (nota 501 não entra: o tipo dela é «na hora»; o boleto da loja B, sem acesso, também não)
	rodar(amanhaAs(9))
	resumo := emailsPara(h, emailA, "resumo dos seus avisos")
	if len(resumo) != 1 || !strings.Contains(resumo[0].Assunto, "(2)") {
		t.Fatalf("esperava 1 resumo com 2 avisos: %+v", resumo)
	}
	corpo := resumo[0].Corpo
	if strings.Contains(corpo, "777") || strings.Contains(corpo, "30,00") || strings.Contains(corpo, "30.00") {
		t.Fatalf("o resumo traz dado de outra loja ou empresa: %s", corpo)
	}
	// segunda rodada e rodada depois de «reinício» (mesmo banco): não duplica
	rodar(amanhaAs(9))
	rodar(amanhaAs(10))
	if got := emailsPara(h, emailA, "resumo dos seus avisos"); len(got) != 1 {
		t.Fatalf("o resumo duplicou: %d", len(got))
	}
	if got := emailsPara(h, emailY, "resumo dos seus avisos"); len(got) != 1 || strings.Contains(got[0].Corpo, "502") {
		t.Fatalf("resumo da outra empresa: %+v", got)
	}
	if n := totalEmails(h, emailAmbas); n != 0 {
		t.Fatalf("endereço não confirmado não recebe resumo: %d", n)
	}

	// a reserva do resumo existe só para quem pode receber
	var enviados int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM usuario_notificacao_envios WHERE tenant_id = $1`, tid).Scan(&enviados); err != nil || enviados != 1 {
		t.Fatalf("uma reserva do resumo (só quem pode receber): %d %v", enviados, err)
	}

	// MCP: as duas ferramentas existem e chamam o mesmo service
	s := h.sessaoMCPNome(t, x.soA, "Agente", "mcp:read")
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "ler_preferencias_notificacao"})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"email":"na_hora"`) {
		t.Fatalf("ler_preferencias_notificacao: %v %v", err, res)
	}
	tools, _ := s.ListTools(ctx, nil)
	achou := false
	for _, tl := range tools.Tools {
		achou = achou || tl.Name == "salvar_preferencias_notificacao"
	}
	if !achou {
		t.Fatal("falta a ferramenta salvar_preferencias_notificacao")
	}
}

// Chave de API/OAuth só desliga o e-mail dos avisos da própria pessoa; não liga e-mail, não mexe no sino e não toca em outra pessoa.
func TestNotificacoesEmailChaveSoDesliga(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Notif Email Chave")
	var tid, soA uuid.UUID
	var perms []string
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM lojas WHERE id = $1`, x.lojaA).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Sys.QueryRow(ctx, `SELECT u.id, g.permissoes FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.tenant_id = $1 AND u.nome = 'Usuário So A'`, tid).Scan(&soA, &perms); err != nil {
		t.Fatal(err)
	}
	set := func(c *client, aviso, email string) {
		expect(t, c.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []map[string]any{{"aviso": aviso, "sino": true, "email": email}}}), 200)
	}
	set(x.soA, "boleto_pago", "resumo")
	set(x.admin, "boleto_pago", "resumo")
	chave := authctx.Principal{TenantID: tid, UserID: soA, LojasDe: soA, Tipo: "chave_api", Perms: perms}
	kctx := authctx.With(ctx, chave)
	emailDe := func(c *client) string {
		var p struct {
			Avisos []struct{ Chave, Email string }
		}
		r := c.do("GET", "/v1/notificacoes/preferencias", nil)
		expect(t, r, 200)
		r.JSON(&p)
		for _, a := range p.Avisos {
			if a.Chave == "boleto_pago" {
				return a.Email
			}
		}
		return ""
	}

	// HTTP: PUT de preferências é só da sessão da pessoa (a API HTTP não aceita chave de API: 401)
	r := x.soA.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente", "escopos": []string{"mcp:read", "mcp:write"}})
	expect(t, r, 201)
	if res := (&client{h: h, token: r.M()["chave"].(string)}).do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []map[string]any{{"aviso": "boleto_pago", "sino": true, "email": "nunca"}}}); res.Status != 401 {
		t.Fatalf("a chave não grava preferências pelo HTTP: %d %s", res.Status, res.Body)
	}

	// não liga e-mail
	if _, err := h.app.Notificacoes.DesligarEmailPorChave(kctx, []notificacoes.NotificacaoPreferenciaIn{{Aviso: "estoque_minimo", Sino: true, Email: "na_hora"}}); err == nil || !strings.Contains(err.Error(), "tela") {
		t.Fatalf("a chave ligou o e-mail: %v", err)
	}
	// não desliga o sino
	if _, err := h.app.Notificacoes.DesligarEmailPorChave(kctx, []notificacoes.NotificacaoPreferenciaIn{{Aviso: "boleto_pago", Sino: false, Email: "nunca"}}); err == nil {
		t.Fatal("a chave desligou o sino")
	}
	if emailDe(x.soA) != "resumo" {
		t.Fatal("as tentativas recusadas não podem mudar nada")
	}
	// desliga o e-mail sem tocar no sino
	if _, err := h.app.Notificacoes.DesligarEmailPorChave(kctx, []notificacoes.NotificacaoPreferenciaIn{{Aviso: "boleto_pago", Sino: true, Email: "nunca"}}); err != nil {
		t.Fatal(err)
	}
	if emailDe(x.soA) != "nunca" {
		t.Fatal("a chave deveria desligar o e-mail")
	}
	// só as preferências da dona da chave: a de outra pessoa continua como estava
	if emailDe(x.admin) != "resumo" {
		t.Fatal("a chave mexeu na preferência de outra pessoa")
	}
	// a sessão (tela) continua ligando; a sessão não usa a ferramenta da chave
	set(x.soA, "boleto_pago", "na_hora")
	for _, tipo := range []string{"usuario", "contador", "sistema", ""} {
		if _, err := h.app.Notificacoes.DesligarEmailPorChave(authctx.With(ctx, authctx.Principal{TenantID: tid, UserID: soA, LojasDe: soA, Tipo: tipo, Perms: perms}), nil); err == nil {
			t.Fatalf("o tipo %q não usa a ferramenta da chave", tipo)
		}
	}
	// o OAuth do MCP também pode (só desligar)
	if _, err := h.app.Notificacoes.DesligarEmailPorChave(authctx.With(ctx, authctx.Principal{TenantID: tid, UserID: soA, LojasDe: soA, Tipo: "oauth", Perms: perms}), []notificacoes.NotificacaoPreferenciaIn{{Aviso: "boleto_pago", Sino: true, Email: "nunca"}}); err != nil {
		t.Fatalf("o OAuth do MCP deveria poder desligar: %v", err)
	}
}

// «Na hora» confere o escopo da pessoa no momento do envio (como o resumo): aviso de loja a que ela não tem acesso não sai por e-mail.
func TestNotificacoesEmailNaHoraRespeitaLoja(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Notif Email Loja")
	var tid, soA uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM lojas WHERE id = $1`, x.lojaA).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	email := confirmaEmailPessoa(t, h, tid, "Usuário So A", true)
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM users WHERE tenant_id = $1 AND nome = 'Usuário So A'`, tid).Scan(&soA); err != nil {
		t.Fatal(err)
	}
	expect(t, x.soA.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []map[string]any{{"aviso": "nota_rejeitada", "sino": true, "email": "na_hora"}}}), 200)
	for titulo, loja := range map[string]string{"Nota da loja A": x.lojaA, "Nota da loja B proibida": x.lojaB} {
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO notificacoes (id, tenant_id, user_id, evento_id, aviso, categoria, importancia, titulo, loja_id, ocorrida_em, email_pendente)
			VALUES (gen_random_uuid(), $1, $2, gen_random_uuid(), 'nota_rejeitada', 'fiscal', 'critica', $3, $4, now(), true)`, tid, soA, titulo, loja); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.app.Notificacoes.RodarEmail(ctx, amanhaAs(7)); err != nil {
		t.Fatal(err)
	}
	if got := emailsPara(h, email, "Nota da loja A"); len(got) != 1 {
		t.Fatalf("o aviso da loja A deveria sair: %d", len(got))
	}
	if got := emailsPara(h, email, "proibida"); len(got) != 0 {
		t.Fatalf("o aviso de loja sem acesso foi enviado por e-mail: %d", len(got))
	}
	var pendentes int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM notificacoes WHERE tenant_id = $1 AND email_pendente`, tid).Scan(&pendentes); err != nil || pendentes != 0 {
		t.Fatalf("a marca deve sair dos dois (enviado ou descartado): %d %v", pendentes, err)
	}
}

// SMTP que não aceita nada: o «na hora» desiste na 5ª tentativa e o resumo na 3ª do dia (com 2 h entre elas); nada fica em laço.
func TestNotificacoesEmailTentativasLimitadas(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Notif Email Falha")
	var tid, soA uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM lojas WHERE id = $1`, x.lojaA).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	confirmaEmailPessoa(t, h, tid, "Usuário So A", true)
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM users WHERE tenant_id = $1 AND nome = 'Usuário So A'`, tid).Scan(&soA); err != nil {
		t.Fatal(err)
	}
	limpaEventos(t, h)
	memoria := h.app.Mail.(*mail.Memoria)
	memoria.Erro = errors.New("smtp fora do ar")
	defer func() { memoria.Erro = nil }()
	rodar := func(agora time.Time) { _ = h.app.Notificacoes.RodarEmail(ctx, agora) }
	conta := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := h.db.Sys.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// na hora: 5 tentativas e a marca sai
	expect(t, x.soA.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []map[string]any{{"aviso": "nota_rejeitada", "sino": true, "email": "na_hora"}, {"aviso": "boleto_pago", "sino": true, "email": "resumo"}}}), 200)
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO notificacoes (id, tenant_id, user_id, evento_id, aviso, categoria, importancia, titulo, loja_id, ocorrida_em, email_pendente)
		VALUES (gen_random_uuid(), $1, $2, gen_random_uuid(), 'nota_rejeitada', 'fiscal', 'critica', 'Nota que não sai', $3, now(), true)`, tid, soA, x.lojaA); err != nil {
		t.Fatal(err)
	}
	for range 8 {
		rodar(amanhaAs(7))
	}
	if n := conta(`SELECT email_tentativas FROM notificacoes WHERE tenant_id = $1 AND titulo = 'Nota que não sai'`, tid); n != 5 {
		t.Fatalf("o «na hora» deveria desistir na 5ª tentativa: %d", n)
	}
	if n := conta(`SELECT count(*) FROM notificacoes WHERE tenant_id = $1 AND email_pendente`, tid); n != 0 {
		t.Fatalf("depois de desistir não fica pendente: %d", n)
	}

	// resumo: 3 tentativas no dia, espaçadas
	publicaNaLoja(t, h, tid, eventos.BoletoPago, uuid.New(), &x.lojaA, map[string]any{"valor_pago": "10.00"})
	entregaTudo(t, h)
	tentativas := func() int {
		return conta(`SELECT coalesce(max(tentativas), 0) FROM usuario_notificacao_envios WHERE tenant_id = $1`, tid)
	}
	rodar(amanhaAs(9))
	if tentativas() != 1 {
		t.Fatalf("1ª falha do resumo: %d", tentativas())
	}
	rodar(amanhaAs(9)) // ainda dentro das 2 h de espera: não tenta
	if tentativas() != 1 {
		t.Fatalf("o resumo não tenta de novo antes da espera: %d", tentativas())
	}
	for range 5 {
		if _, err := h.db.Sys.Exec(ctx, `UPDATE usuario_notificacao_envios SET proxima_em = now() - interval '1 minute' WHERE tenant_id = $1`, tid); err != nil {
			t.Fatal(err)
		}
		rodar(amanhaAs(9))
	}
	if tentativas() != 3 {
		t.Fatalf("o resumo desiste na 3ª tentativa do dia: %d", tentativas())
	}
	if len(memoria.Todas()) != 0 {
		t.Fatalf("com o SMTP falhando nada é guardado como enviado: %d", len(memoria.Todas()))
	}
}

// O expurgo dos resumos já enviados (nitrous_sys) apaga só o que tem mais de 90 dias.
func TestNotificacoesEmailExpurgoDosEnvios(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Notif Email Expurgo")
	var tid, soA uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM lojas WHERE id = $1`, x.lojaA).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM users WHERE tenant_id = $1 AND nome = 'Usuário So A'`, tid).Scan(&soA); err != nil {
		t.Fatal(err)
	}
	for _, dias := range []int{100, 91, 89, 1} {
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO usuario_notificacao_envios (tenant_id, user_id, tipo, dia) VALUES ($1, $2, 'resumo', current_date - $3::int)`, tid, soA, dias); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.app.Notificacoes.RodarEmail(ctx, amanhaAs(7)); err != nil {
		t.Fatal(err)
	}
	var restam, antigos int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE dia < current_date - 90) FROM usuario_notificacao_envios WHERE tenant_id = $1`, tid).Scan(&restam, &antigos); err != nil {
		t.Fatal(err)
	}
	if restam != 2 || antigos != 0 {
		t.Fatalf("o expurgo deveria deixar só os de 89 e 1 dia: restam %d, antigos %d", restam, antigos)
	}
}

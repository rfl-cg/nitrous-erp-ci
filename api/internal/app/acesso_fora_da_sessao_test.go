package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/mail"
)

// O que roda em nome de uma pessoa sem ela na tela (avisos, resumos, sincronização) usa o acesso de hoje dela, com as camadas novas: a ação
// desligada na pessoa vale também no e-mail. Quem não tem nada desligado continua recebendo o mesmo.

// camadasAtivas liga as camadas novas na empresa da pessoa.
func camadasAtivas(t *testing.T, h *harness, usuario any) {
	t.Helper()
	r, err := h.db.Sys.Exec(context.Background(), `UPDATE acesso_config SET modo = '{"*":"ativo"}'::jsonb WHERE tenant_id = (SELECT tenant_id FROM users WHERE id = $1)`, usuario)
	if err != nil || r.RowsAffected() != 1 {
		t.Fatalf("camadas: %d %v", r.RowsAffected(), err)
	}
}

// negar desliga ações na pessoa: o que a tela passa a recusar a ela.
func negar(t *testing.T, h *harness, usuario any, acoes ...string) {
	t.Helper()
	ctx := context.Background()
	camadasAtivas(t, h, usuario)
	for _, a := range acoes {
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO usuario_ajustes (tenant_id, usuario_id, acao, efeito, motivo, por_id)
			SELECT tenant_id, id, $2, 'desliga', 'teste', id FROM users WHERE id = $1`, usuario, a); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE users SET acesso_versao = acesso_versao + 1 WHERE id = $1`, usuario); err != nil {
		t.Fatal(err)
	}
}

func idDoEmail(t *testing.T, h *harness, email string) (id, tenant uuid.UUID) {
	t.Helper()
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id, tenant_id FROM users WHERE email = $1`, email).Scan(&id, &tenant); err != nil {
		t.Fatal(err)
	}
	return id, tenant
}

func TestForaDaSessaoAvisoDoSinoPorEmail(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Fora Sino")
	var tid uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM lojas WHERE id = $1`, x.lojaA).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	sem := confirmaEmailPessoa(t, h, tid, "Usuário So A", true)
	com := confirmaEmailPessoa(t, h, tid, "Usuário Ambas", true)
	pref := map[string]any{"avisos": []map[string]any{{"aviso": "nota_rejeitada", "sino": true, "email": "na_hora"}}}
	expect(t, x.soA.do("PUT", "/v1/notificacoes/preferencias", pref), 200)
	expect(t, x.ambas.do("PUT", "/v1/notificacoes/preferencias", pref), 200)
	semID, _ := idDoEmail(t, h, sem)
	negar(t, h, semID, "fiscal.notas.ver", "fiscal.nfse.ver")
	for titulo, email := range map[string]string{"Nota de quem perdeu": sem, "Nota de quem segue": com} {
		id, _ := idDoEmail(t, h, email)
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO notificacoes (id, tenant_id, user_id, evento_id, aviso, categoria, importancia, titulo, loja_id, ocorrida_em, email_pendente)
			VALUES (gen_random_uuid(), $1, $2, gen_random_uuid(), 'nota_rejeitada', 'fiscal', 'critica', $3, $4, now(), true)`, tid, id, titulo, x.lojaA); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.app.Notificacoes.RodarEmail(ctx, amanhaAs(7)); err != nil {
		t.Fatal(err)
	}
	if n := len(emailsPara(h, sem, "Nota de quem perdeu")); n != 0 {
		t.Errorf("quem teve a permissão desligada recebeu %d e-mail(s)", n)
	}
	if n := len(emailsPara(h, com, "Nota de quem segue")); n != 1 {
		t.Errorf("quem segue com a permissão: %d", n)
	}
}

func TestForaDaSessaoAvisosDeContas(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Fora Avisos")
	us := usuariosDosAvisos(t, x.admin)
	sem, com := us["Usuário So A"], us["Usuário Ambas"]
	var venc string
	if err := h.db.Sys.QueryRow(ctx, `SELECT current_date::text`).Scan(&venc); err != nil {
		t.Fatal(err)
	}
	fin := montarFin(t, x.admin)
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(map[string]any{"descricao": "Conta do aviso", "vencimento": venc})), 201)
	expect(t, x.admin.do("PUT", "/v1/config/avisos-email", map[string]any{"avisos": []any{aviso("pagar", true, 10, sem.ID, com.ID)}}), 200)
	negar(t, h, sem.ID, "financeiro.pagar.ver")
	if err := h.app.Avisos.Rodar(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(emailsPara(h, sem.Email, "pagar")); n != 0 {
		t.Errorf("quem teve a permissão desligada recebeu %d e-mail(s)", n)
	}
	if n := len(emailsPara(h, com.Email, "pagar")); n != 1 {
		t.Errorf("quem segue com a permissão: %d", n)
	}
}

func TestForaDaSessaoResumoDaIA(t *testing.T) {
	h := setup(t)
	novoAppResumo(t, h, nil)
	c := novoCenarioResumo(t, h, "Fora Resumo IA")
	c.config(t, nil)
	negar(t, h, c.ids["Financeiro"], "financeiro.receber.ver")
	negar(t, h, c.ids["GerenteB"], "ia.usar")
	ctx := context.Background()
	if err := h.app.IAResumo.Rodar(ctx, c.agora); err != nil {
		t.Fatal(err)
	}
	_, fin := c.ultimo(c.financeiro)
	if valorResumo(fin, "receber") != "" || valorResumo(fin, "pagar") != "R$ 1.234,56" {
		t.Errorf("com «receber» desligado: %v", fin)
	}
	var n int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM ia_resumos WHERE usuario_id = $1`, c.ids["GerenteB"]).Scan(&n); err != nil || n != 0 {
		t.Errorf("com «ia.usar» desligado ganhou %d resumo(s) %v", n, err)
	}
	if _, adm := c.ultimo(c.x.admin); valorResumo(adm, "receber") != "R$ 500,00" {
		t.Errorf("o administrador mudou: %v", adm)
	}
}

func TestForaDaSessaoResumoDaAgenda(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Fora Agenda")
	perms := []string{"agenda.ver", "agenda.editar", "financeiro.pagar.ver"}
	sem := usuarioComLojas(t, h, x.admin, "Fora Agenda Sem", perms, []string{x.lojaA})
	com := usuarioComLojas(t, h, x.admin, "Fora Agenda Com", perms, []string{x.lojaA})
	fin := montarFin(t, x.admin)
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(map[string]any{"descricao": "Aluguel do resumo", "vencimento": diaApos(relogioDia(), 0)})), 201)
	relogioAgenda(h, 6, 0)
	for _, c := range []*client{sem, com} {
		expect(t, c.do("PUT", "/v1/agenda/preferencias", prefsAgenda(map[string]any{"resumo_email": true, "resumo_hora": 8})), 200)
		expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Visita combinada", "inicio": horaAg(0, 15, 0)}), 201)
	}
	semID, _ := idDoEmail(t, h, emailDe(t, h, sem))
	negar(t, h, semID, "financeiro.pagar.ver")
	relogioAgenda(h, 8, 0)
	if err := h.app.Agenda.Rodar(context.Background()); err != nil {
		t.Fatal(err)
	}
	memoria := h.app.Mail.(*mail.Memoria)
	for email, temConta := range map[string]bool{emailDe(t, h, sem): false, emailDe(t, h, com): true} {
		ms := resumosPara(memoria, email)
		if len(ms) != 1 || !strings.Contains(ms[0].Corpo, "Visita combinada") || strings.Contains(ms[0].Corpo, "Aluguel do resumo") != temConta {
			t.Errorf("resumo de %s (conta a pagar esperada: %v): %+v", email, temConta, ms)
		}
	}
}

func TestForaDaSessaoGoogleAgenda(t *testing.T) {
	h, f := setupGoogle(t)
	x := novoCenarioLojas(t, h, "Fora Google")
	ana := usuarioComLojas(t, h, x.admin, "Fora Google Ana", []string{"agenda.ver", "agenda.editar"}, []string{x.lojaA})
	conectarGoogle(t, h, ana)
	novo := func(titulo string, dia int) {
		expect(t, ana.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "lembrete", "titulo": titulo, "inicio": horaAg(dia, 8, 0)}), 201)
	}
	novo("Antes de perder o acesso", 1)
	if err := h.app.Google.Rodar(context.Background(), time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	novo("Depois de perder o acesso", 2)
	id, _ := idDoEmail(t, h, emailDe(t, h, ana))
	negar(t, h, id, "agenda.ver")
	if err := h.app.Google.Rodar(context.Background(), time.Now().Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := f.Contagem("evento.criar"); n != 1 {
		t.Errorf("com «agenda.ver» desligado, eventos criados no Google: %d", n)
	}
}

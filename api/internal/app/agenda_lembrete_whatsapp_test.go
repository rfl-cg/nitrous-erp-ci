package app_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/mensageria"
)

// AG-13: lembrete da agenda também no WhatsApp do próprio celular confirmado. Só o provedor falso; desligado por padrão.

const celularAgenda = "+5575988887777"

// agendarComSino cria um compromisso que começa em `em` e avisa 60 min antes: a hora do aviso já passou, sai no próximo tick.
func agendarComSino(t *testing.T, c *client, titulo string, em time.Duration) string {
	t.Helper()
	r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": titulo, "inicio": time.Now().In(br.Fuso).Add(em).Format(time.RFC3339),
		"lembretes": []map[string]any{{"antes_min": 60, "canal": "sino"}}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func prefsWhatsApp(t *testing.T, c *client, ligado bool) {
	t.Helper()
	expect(t, c.do("PUT", "/v1/agenda/preferencias", map[string]any{"camadas_ocultas": []string{}, "visao_padrao": "semana", "lembrete_min": nil, "lembrete_email": false, "lembrete_whatsapp": ligado}), 200)
}

func gravarCelular(t *testing.T, h *harness, tenant any, verificado bool) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO usuario_celular (tenant_id, user_id, numero, verificado_em)
		SELECT $1, id, $2, CASE WHEN $3::boolean THEN now() END FROM users WHERE tenant_id = $1
		ON CONFLICT (user_id) DO UPDATE SET numero = EXCLUDED.numero, verificado_em = EXCLUDED.verificado_em`, tenant, celularAgenda, verificado); err != nil {
		t.Fatal(err)
	}
}

func rodarAgenda(t *testing.T, h *harness) {
	t.Helper()
	for range 2 { // repetir a rotina não duplica
		if err := h.app.Agenda.Rodar(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

func zapsDaAgenda(t *testing.T, h *harness) int {
	t.Helper()
	return contar(t, h, `SELECT count(*) FROM msg_outbox WHERE origem = 'agenda'`)
}

func sinosDaAgenda(t *testing.T, c *client) int {
	t.Helper()
	var n struct{ Total int }
	c.do("GET", "/v1/notificacoes?categoria=agenda", nil).JSON(&n)
	return n.Total
}

func TestAgendaLembreteWhatsApp(t *testing.T) {
	h := setup(t)
	x := montarMsg(t, h, "Agenda Zap", 0)
	c := x.c
	ctx := context.Background()

	var p map[string]any
	c.do("GET", "/v1/agenda/preferencias", nil).JSON(&p)
	if p["lembrete_whatsapp"] != false {
		t.Fatalf("desligado por padrão: %v", p)
	}
	gravarCelular(t, h, x.tenant, true)
	agendarComSino(t, c, "Sem ligar", 20*time.Minute)
	rodarAgenda(t, h)
	if n := zapsDaAgenda(t, h); n != 0 || sinosDaAgenda(t, c) != 1 {
		t.Fatalf("sem ligar só o sino: zaps=%d", n)
	}

	prefsWhatsApp(t, c, true)
	// Salvar sem o campo (a tela das camadas) mantém ligado.
	expect(t, c.do("PUT", "/v1/agenda/preferencias", map[string]any{"camadas_ocultas": []string{}, "visao_padrao": "mes", "lembrete_min": nil, "lembrete_email": false}), 200)
	c.do("GET", "/v1/agenda/preferencias", nil).JSON(&p)
	if p["lembrete_whatsapp"] != true {
		t.Fatalf("omitido deveria manter: %v", p)
	}
	gravarCelular(t, h, x.tenant, false) // número ainda não confirmado
	agendarComSino(t, c, "Sem confirmar", 21*time.Minute)
	rodarAgenda(t, h)
	if n := zapsDaAgenda(t, h); n != 0 || sinosDaAgenda(t, c) != 2 {
		t.Fatalf("celular pendente não recebe: zaps=%d", n)
	}

	gravarCelular(t, h, x.tenant, true)
	id := agendarComSino(t, c, "Ligar para o contador", 22*time.Minute)
	rodarAgenda(t, h)
	if n := zapsDaAgenda(t, h); n != 1 || sinosDaAgenda(t, c) != 3 {
		t.Fatalf("um WhatsApp e um sino: zaps=%d", n)
	}
	x.fake.Reiniciar()
	x.rodar(t)
	env := x.fake.Enviadas()
	if len(env) != 1 || env[0].Mensagem.Destino != "5575988887777" || !strings.Contains(env[0].Mensagem.Texto, "Ligar para o contador") {
		t.Fatalf("envio pelo provedor falso: %+v", env)
	}

	// Editar sem mudar a hora regrava o lembrete (o sino avisa de novo, como antes), mas o WhatsApp não repete.
	lembretes := []map[string]any{{"antes_min": 60, "canal": "sino"}}
	expect(t, c.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"titulo": "Ligar para a contadora", "lembretes": lembretes}), 200)
	rodarAgenda(t, h)
	if n := zapsDaAgenda(t, h); n != 1 {
		t.Fatalf("editar o título não repete o WhatsApp: %d", n)
	}
	// Remarcar é um aviso novo, um só.
	expect(t, c.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"inicio": time.Now().In(br.Fuso).Add(40 * time.Minute).Format(time.RFC3339), "lembretes": lembretes}), 200)
	rodarAgenda(t, h)
	if n := zapsDaAgenda(t, h); n != 2 {
		t.Fatalf("remarcado avisa uma vez: %d", n)
	}

	// Silêncio do canal: fica o sino.
	if _, err := h.db.Sys.Exec(ctx, `UPDATE msg_canais SET silencio_inicio = ((now() AT TIME ZONE 'America/Sao_Paulo') - interval '1 hour')::time,
		silencio_fim = ((now() AT TIME ZONE 'America/Sao_Paulo') + interval '1 hour')::time WHERE tenant_id = $1`, x.tenant); err != nil {
		t.Fatal(err)
	}
	antes := sinosDaAgenda(t, c)
	agendarComSino(t, c, "No silêncio", 23*time.Minute)
	rodarAgenda(t, h)
	if n := zapsDaAgenda(t, h); n != 2 || sinosDaAgenda(t, c) != antes+1 {
		t.Fatalf("no silêncio só o sino: %d", n)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE msg_canais SET silencio_inicio = NULL, silencio_fim = NULL WHERE tenant_id = $1`, x.tenant); err != nil {
		t.Fatal(err)
	}

	// Quem pediu para sair não recebe.
	x.consentir(t, celularAgenda, "revogado")
	agendarComSino(t, c, "Depois de sair", 24*time.Minute)
	rodarAgenda(t, h)
	if n := zapsDaAgenda(t, h); n != 2 {
		t.Fatalf("revogado não recebe: %d", n)
	}
	x.consentir(t, celularAgenda, "concedido")

	// Canal desligado: sem envio e sem erro.
	expect(t, c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": false}), 200)
	antes = sinosDaAgenda(t, c)
	agendarComSino(t, c, "Sem canal", 25*time.Minute)
	rodarAgenda(t, h)
	if n := zapsDaAgenda(t, h); n != 2 || sinosDaAgenda(t, c) != antes+1 {
		t.Fatalf("sem canal só o sino: %d", n)
	}
}

func motivoWhatsApp(t *testing.T, c *client) any {
	t.Helper()
	var p map[string]any
	c.do("GET", "/v1/agenda/preferencias", nil).JSON(&p)
	return p["whatsapp_impedimento"]
}

// O WhatsApp só sai quando o sino mostraria o aviso à pessoa, e antes de o item começar.
func TestAgendaLembreteWhatsAppSoComSino(t *testing.T) {
	h := setup(t)
	x := montarMsg(t, h, "Agenda Zap Sino", 0)
	c := x.c
	ctx := context.Background()
	sys := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	prefsWhatsApp(t, c, true)
	if m := motivoWhatsApp(t, c); m != "sem_celular" {
		t.Fatalf("sem celular: %v", m)
	}
	gravarCelular(t, h, x.tenant, true)
	if m := motivoWhatsApp(t, c); m != nil {
		t.Fatalf("tudo certo: %v", m)
	}
	var user, grupo string
	var perms []string
	if err := h.db.Sys.QueryRow(ctx, `SELECT u.id::text, g.id::text, g.permissoes FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.tenant_id = $1`, x.tenant).Scan(&user, &grupo, &perms); err != nil {
		t.Fatal(err)
	}
	// Os itens nascem antes: mexer no acesso encerra a sessão. Cada caso solta o lembrete do seu.
	ids := map[string]string{}
	for i, titulo := range []string{"Sino desligado", "Sem agenda.ver", "Outra loja", "Já começou", "Agora vai", "Pessoa desativada"} {
		ids[titulo] = agendarComSino(t, c, titulo, time.Duration(20+i)*time.Minute)
	}
	sys(`UPDATE agenda_lembretes SET disparar_em = now() + interval '1 day' WHERE tenant_id = $1`, x.tenant)
	preparar := func(titulo string) string {
		t.Helper()
		sys(`UPDATE agenda_lembretes SET disparar_em = now() WHERE item_id = $1`, ids[titulo])
		return ids[titulo]
	}
	semZap := func(caso string) {
		t.Helper()
		rodarAgenda(t, h)
		if n := zapsDaAgenda(t, h); n != 0 {
			t.Fatalf("%s: não deveria mandar WhatsApp (%d)", caso, n)
		}
	}

	sys(`INSERT INTO notificacao_preferencias (tenant_id, user_id, aviso, sino) VALUES ($1, $2, 'agenda_lembrete', false)`, x.tenant, user)
	preparar("Sino desligado")
	if m := motivoWhatsApp(t, c); m != "sino_desligado" {
		t.Fatalf("sino desligado: %v", m)
	}
	semZap("sino desligado")
	sys(`DELETE FROM notificacao_preferencias WHERE user_id = $1`, user)

	preparar("Sem agenda.ver")
	sys(`UPDATE grupos_acesso SET permissoes = '{agenda.criar}' WHERE id = $1`, grupo)
	semZap("sem agenda.ver")
	sys(`UPDATE grupos_acesso SET permissoes = $2 WHERE id = $1`, grupo, perms)

	id := preparar("Outra loja")
	sys(`UPDATE agenda_itens SET loja_id = (SELECT id FROM lojas WHERE tenant_id = $2 LIMIT 1) WHERE id = $1`, id, x.tenant)
	sys(`UPDATE grupos_acesso SET permissoes = '{agenda.ver}' WHERE id = $1`, grupo)
	sys(`DELETE FROM user_lojas WHERE user_id = $1`, user)
	semZap("loja sem acesso")
	sys(`UPDATE grupos_acesso SET permissoes = $2 WHERE id = $1`, grupo, perms)

	id = preparar("Já começou")
	sys(`UPDATE agenda_itens SET inicio = now() - interval '1 hour' WHERE id = $1`, id)
	semZap("item já começado")

	// Controle: com tudo certo sai, e com uma tentativa só (atrasado não serve).
	preparar("Agora vai")
	rodarAgenda(t, h)
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE origem = 'agenda' AND max_tentativas = 1 AND expira_em IS NOT NULL`); n != 1 {
		t.Fatalf("um aviso com uma tentativa: %d", n)
	}

	// Por último: desativar a pessoa encerra a sessão dela.
	preparar("Pessoa desativada")
	sys(`UPDATE users SET ativo = false WHERE id = $1`, user)
	rodarAgenda(t, h)
	if n := zapsDaAgenda(t, h); n != 1 {
		t.Fatalf("pessoa desativada não recebe: %d", n)
	}
}

// Série repetida: um aviso por ocorrência. Duas rotinas ao mesmo tempo: um só.
func TestAgendaLembreteWhatsAppSerieEConcorrencia(t *testing.T) {
	h := setup(t)
	x := montarMsg(t, h, "Agenda Zap Serie", 0)
	c := x.c
	ctx := context.Background()
	prefsWhatsApp(t, c, true)
	gravarCelular(t, h, x.tenant, true)
	r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Todo dia", "inicio": time.Now().In(br.Fuso).Add(20 * time.Minute).Format(time.RFC3339),
		"repetir": "FREQ=DAILY;COUNT=3", "lembretes": []map[string]any{{"antes_min": 60, "canal": "sino"}}})
	expect(t, r, 201)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := h.app.Agenda.Rodar(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := zapsDaAgenda(t, h); n != 1 || sinosDaAgenda(t, c) != 1 {
		t.Fatalf("duas rotinas ao mesmo tempo, um aviso: zaps=%d", n)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE agenda_lembretes SET disparar_em = now() WHERE disparado_em IS NULL`); err != nil {
		t.Fatal(err)
	}
	rodarAgenda(t, h)
	if n := zapsDaAgenda(t, h); n != 2 {
		t.Fatalf("a ocorrência seguinte avisa uma vez: %d", n)
	}
}

// WhatsApp oficial: fora da janela de 24 h nada é enfileirado e a tela diz por quê; com a janela aberta, sai.
func TestAgendaLembreteWhatsAppOficialForaDaJanela(t *testing.T) {
	h, falso := setupOficial(t)
	x := montarMsg(t, h, "Agenda Zap Oficial", 0)
	c := x.c
	conectarOficial(t, c)
	prefsWhatsApp(t, c, true)
	gravarCelular(t, h, x.tenant, true)
	if m := motivoWhatsApp(t, c); m != mensageria.ImpedeForaDaJanela24 {
		t.Fatalf("a tela precisa do motivo: %v", m)
	}
	agendarComSino(t, c, "Fora da janela", 20*time.Minute)
	rodarAgenda(t, h)
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox`); n != 0 || sinosDaAgenda(t, c) != 1 || len(falso.Enviadas()) != 0 {
		t.Fatalf("o sino fica e nada vai à fila: %d", n)
	}
	// A pessoa escreveu para a empresa há pouco: a janela abre.
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO msg_conversas (id, tenant_id, canal_id, contato, ultima_entrada_em)
		SELECT gen_random_uuid(), tenant_id, id, '5575988887777', now() FROM msg_canais WHERE tenant_id = $1 AND tipo = 'whatsapp'`, x.tenant); err != nil {
		t.Fatal(err)
	}
	if m := motivoWhatsApp(t, c); m != nil {
		t.Fatalf("janela aberta: %v", m)
	}
	agendarComSino(t, c, "Na janela", 21*time.Minute)
	rodarAgenda(t, h)
	if n := zapsDaAgenda(t, h); n != 1 {
		t.Fatalf("dentro da janela enfileira: %d", n)
	}
}

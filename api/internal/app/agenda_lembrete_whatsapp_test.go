package app_test

import (
	"context"
	"strings"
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

// WhatsApp oficial fora da janela de 24 h e sem modelo aprovado: a fila retém, nada sai, e o sino fica.
func TestAgendaLembreteWhatsAppOficialForaDaJanela(t *testing.T) {
	h, falso := setupOficial(t)
	c, email := h.empresa("Agenda Zap Oficial")
	conectarOficial(t, c)
	prefsWhatsApp(t, c, true)
	gravarCelular(t, h, tenantDe(t, h, email), true)
	agendarComSino(t, c, "Fora da janela", 20*time.Minute)
	rodarAgenda(t, h)
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE origem = 'agenda' AND estado = 'bloqueada' AND erro = $1`, mensageria.MotivoForaJanelaOficial); n != 1 {
		t.Fatalf("retida pela janela: %d", n)
	}
	if _, err := h.app.Mensageria.Rodada(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sinosDaAgenda(t, c) != 1 || len(falso.Enviadas()) != 0 {
		t.Fatalf("o sino fica e nada vai à Meta: %d", len(falso.Enviadas()))
	}
}

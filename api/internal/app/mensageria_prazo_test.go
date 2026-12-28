package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/mensageria"
)

// AG-13: aviso com hora marcada na fila (expira_em). No envio ele é decidido de novo e encerrado, nunca adiado nem reenviado depois.

const destinoPrazo = "75999997777"

func (x cenarioMsg) avisoComPrazo(t *testing.T, chave string, em time.Duration) uuid.UUID {
	t.Helper()
	expira := time.Now().Add(em)
	m, err := x.h.app.Mensageria.Enfileirar(x.ctx, mensageria.Entrada{Canal: "whatsapp", Finalidade: mensageria.FinalidadeEquipe, Destino: destinoPrazo,
		Texto: "Lembrete", Chave: chave, Origem: "teste", ExpiraEm: &expira, MaxTentativas: 1})
	if err != nil {
		t.Fatalf("enfileirar: %v", err)
	}
	return m.ID
}

func (x cenarioMsg) encerrada(t *testing.T, id uuid.UUID, motivo string) {
	t.Helper()
	x.fake.Reiniciar()
	x.rodar(t)
	if l := x.linha(t, id); l.estado != "bloqueada" || l.erro != motivo {
		t.Fatalf("esperava encerrada por %q: %+v", motivo, l)
	}
	if n := len(x.fake.Enviadas()); n != 0 {
		t.Fatalf("não deveria enviar: %d", n)
	}
}

func TestMensageriaAvisoComPrazo(t *testing.T) {
	h := setup(t)
	x := montarMsg(t, h, "Msg Prazo", 0)
	sys := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	vencida := x.avisoComPrazo(t, "vencida", -time.Minute)
	x.encerrada(t, vencida, mensageria.MotivoPrazo)
	r := x.c.do("POST", "/v1/canais-mensagem/fila/"+vencida.String()+"/reenviar", nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "horário marcado") || x.linha(t, vencida).estado != "bloqueada" {
		t.Fatalf("vencida não volta à fila: %s", r.Body)
	}

	saiu := x.avisoComPrazo(t, "saiu", time.Hour)
	x.consentir(t, destinoPrazo, "revogado")
	x.encerrada(t, saiu, mensageria.MotivoRevogado)
	x.consentir(t, destinoPrazo, "concedido")

	quieta := x.avisoComPrazo(t, "silencio", time.Hour)
	sys(`UPDATE msg_canais SET silencio_inicio = ((now() AT TIME ZONE 'America/Sao_Paulo') - interval '1 hour')::time,
		silencio_fim = ((now() AT TIME ZONE 'America/Sao_Paulo') + interval '1 hour')::time WHERE tenant_id = $1`, x.tenant)
	x.encerrada(t, quieta, mensageria.MotivoSilencio)
	sys(`UPDATE msg_canais SET silencio_inicio = NULL, silencio_fim = NULL WHERE tenant_id = $1`, x.tenant)

	// Dentro do prazo, sai, com uma tentativa só.
	boa := x.avisoComPrazo(t, "boa", time.Hour)
	x.fake.Reiniciar()
	x.rodar(t)
	if l := x.linha(t, boa); l.estado != "enviada" || len(x.fake.Enviadas()) != 1 {
		t.Fatalf("dentro do prazo sai: %+v", l)
	}
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE id = $1 AND max_tentativas = 1`, boa); n != 1 {
		t.Fatal("uma tentativa só")
	}

	// O limite empurraria para depois do prazo: encerra. Sem prazo, a mesma situação só adia, como sempre.
	sys(`UPDATE msg_canais SET limite_por_dia = 1 WHERE tenant_id = $1`, x.tenant)
	curta := x.avisoComPrazo(t, "limite", 10*time.Minute) // o teto por dia espera 1 h
	x.encerrada(t, curta, mensageria.MotivoPrazo)
	longa := x.avisoComPrazo(t, "limite-longo", 3*time.Hour) // cabe no prazo: adia
	x.rodar(t)
	if l := x.linha(t, longa); l.estado != "pendente" {
		t.Fatalf("cabe no prazo, adia: %+v", l)
	}
	x.consentir(t, "75999996666", "concedido")
	semPrazo := x.enfileirar(t, "sem-prazo", "75999996666")
	x.rodar(t)
	if l := x.linha(t, semPrazo.ID); l.estado != "pendente" || l.tentativas != 0 {
		t.Fatalf("sem prazo segue adiando: %+v", l)
	}
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE id = $1 AND expira_em IS NULL AND max_tentativas = 6`, semPrazo.ID); n != 1 {
		t.Fatal("sem prazo mantém os padrões")
	}
}

package app_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/app"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
)

// ROB-04: banco fora do ar não é «sem acesso» nem «link inexistente». O feed iCal responde 503 com Retry-After (o calendário
// tenta de novo e mantém a assinatura; um 404 a apagaria) e o acesso do atendente devolve Indisponivel. Com o banco de pé, link
// desconhecido segue 404 e pessoa sem loja segue recusada (Forbidden).
func TestROB04BancoForaNaoVira404NemRecusa(t *testing.T) {
	h := setupIcal(t) // o link do feed (e o webcal://) só sai absoluto com o endereço público configurado
	c, _ := h.empresa("ROB04")
	link := icalLink(t, c)

	// banco de pé: o que era 404 continua 404, o link válido dá 200
	if r := icalGet(h, link, ".ics"); r.Status != 200 {
		t.Fatalf("feed válido: %d %s", r.Status, r.Body)
	}
	desconhecido := link[:strings.LastIndex(link, "/")+1] + strings.Repeat("a", 64) + ".ics" // formato válido (64 hex): só o banco diz que não existe
	if r := icalGet(h, desconhecido, ".ics"); r.Status != 404 {
		t.Fatalf("link desconhecido com o banco de pé: esperava 404, veio %d", r.Status)
	}
	if _, err := h.app.IAM.AcessoDoAtendente(context.Background(), uuid.New(), uuid.New()); err == nil {
		t.Fatal("pessoa sem loja devia ser recusada")
	} else if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindForbidden {
		t.Fatalf("pessoa sem loja: %v, esperava Forbidden", err)
	}

	// mesma API com o pool Sys fechado
	urls := dbtest.Ambiente()
	quebrado, err := db.Open(context.Background(), urls.App, urls.Sys)
	if err != nil {
		t.Fatal(err)
	}
	quebrado.Sys.Close()
	a := app.New(config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir(), ConsultasFake: true, LimiteIPPorMin: 100000}, &db.DB{App: quebrado.App, Sys: quebrado.Sys})
	srv := httptest.NewServer(a.Router)
	t.Cleanup(func() { srv.Close(); quebrado.App.Close() })
	hq := &harness{t: t, srv: srv, app: a, db: h.db}

	r := icalGet(hq, link, ".ics")
	if r.Status != 503 || r.Header.Get("Retry-After") != "60" {
		t.Fatalf("feed com o banco fora: esperava 503 com Retry-After 60, veio %d (Retry-After %q)", r.Status, r.Header.Get("Retry-After"))
	}
	if r := icalGet(hq, desconhecido, ".ics"); r.Status != 503 {
		t.Fatalf("link desconhecido com o banco fora: esperava 503, veio %d", r.Status)
	}
	if _, err := a.IAM.AcessoDoAtendente(context.Background(), uuid.New(), uuid.New()); err == nil {
		t.Fatal("esperava erro com o pool fechado")
	} else if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindUnavailable {
		t.Fatalf("AcessoDoAtendente devolveu %v, esperava Indisponivel", err)
	}
}

// ROB-04: se o banco falha só ao montar o acesso da pessoa, a mensagem do WhatsApp NÃO fica como tratada: a reentrega do mesmo
// id é respondida quando o banco volta. Simula a falha tirando do nitrous_sys o SELECT em user_lojas (erro do banco que não é «não achou»).
func TestROB04AtendenteBancoForaNaoMarcaMensagemTratada(t *testing.T) {
	h := setup(t)
	novoAppAtendente(t, h, llmSimples("Resposta do ROB04."), nil)
	c, _ := h.empresa("ROB04 Atendente")
	liberarWhatsApp(t, c, true)
	aceitarAtendente(t, h, c, celAt1)
	ctx := context.Background()

	// idempotente: uma rodada anterior morta no meio não pode deixar o nitrous_sys sem o SELECT neste banco
	if _, err := h.db.Sys.Exec(ctx, `GRANT SELECT ON user_lojas TO nitrous_sys`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `REVOKE SELECT ON user_lojas FROM nitrous_sys`); err != nil {
		t.Fatal(err)
	}
	restaurado := false
	restaurar := func() {
		if !restaurado {
			restaurado = true
			if _, err := h.db.Sys.Exec(ctx, `GRANT SELECT ON user_lojas TO nitrous_sys`); err != nil {
				t.Error(err)
			}
		}
	}
	t.Cleanup(restaurar)

	id := fmt.Sprintf("ROB04-%d", seqMsg.Add(1))
	h.app.WhatsApp.Limpar()
	if st := webhook(t, h, segredoWebhook, eventoMsg(jidDe(celAt1), id, "Oi", false)); st >= 300 {
		t.Fatalf("webhook: %d", st)
	}
	if n := len(h.app.WhatsApp.Enviadas()); n != 0 {
		t.Fatalf("com o banco falhando o atendente devia calar, enviou %d", n)
	}

	restaurar()
	h.app.WhatsApp.Limpar()
	if st := webhook(t, h, segredoWebhook, eventoMsg(jidDe(celAt1), id, "Oi", false)); st >= 300 {
		t.Fatalf("webhook: %d", st)
	}
	var resp []string
	for _, m := range h.app.WhatsApp.Enviadas() {
		resp = append(resp, m.Texto)
	}
	if !strings.Contains(strings.Join(resp, "\n"), "Resposta do ROB04.") {
		t.Fatalf("a reentrega do mesmo id devia ser tratada, veio %q", resp)
	}
}

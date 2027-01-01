package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/mail"
)

// webhook-56: o que o sistema desliga sozinho avisa quem pode religar.

func assuntosPara(h *harness, para string) []string {
	var out []string
	for _, m := range h.app.Mail.(*mail.Memoria).Todas() {
		if m.Para == para {
			out = append(out, m.Assunto)
		}
	}
	return out
}

func TestWebhooksAvisoNoSinoEReenvioDasCanceladas(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioWH(t, h, "Webhooks Aviso", 3)
	lojaB := x.c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial B", "cnpj": "11222333000181"})
	expect(t, lojaB, 201)
	// config.webhooks em uma loja só não administra o webhook (é da empresa toda); sem a permissão também não recebe
	soUmaLoja := usuarioCom(t, h, x.c, "Uma Loja", "wh-umaloja@nitrous.test", []string{"config.webhooks"})
	semPerm := usuarioCom(t, h, x.c, "Sem Webhook", "wh-semperm@nitrous.test", []string{"cadastros.clientes.ver"})
	// o administrador escolheu o e-mail «na hora»: recebe um só, pelo motor de avisos
	if _, err := h.db.Sys.Exec(ctx, `UPDATE users SET email_confirmado = true WHERE email = $1`, x.email); err != nil {
		t.Fatal(err)
	}
	expect(t, x.c.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []any{map[string]any{"aviso": "webhook_desligado", "sino": true, "email": "na_hora"}}}), 200)
	// quem é limitado a uma loja e escolheu o mesmo não recebe pelo motor: continua no e-mail direto
	if _, err := h.db.Sys.Exec(ctx, `UPDATE users SET email_confirmado = true WHERE email = 'wh-umaloja@nitrous.test'`); err != nil {
		t.Fatal(err)
	}
	expect(t, soUmaLoja.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []any{map[string]any{"aviso": "webhook_desligado", "sino": true, "email": "na_hora"}}}), 200)

	rec := novoReceptor(t)
	rec.responder(500)
	w := x.criar(t, rec.URL+"/hooks?token=segredo-no-caminho", "venda.*")
	limpaEventos(t, h)

	// duas entregas esperando nova tentativa; a terceira falha depois de 4 dias só com falha e desliga
	h.app.Eventos.Cfg.Espera = func(int) time.Duration { return time.Hour }
	a1, a2 := uuid.New(), uuid.New()
	x.publicar(t, h, eventos.VendaCriada, a1)
	x.publicar(t, h, eventos.VendaCriada, a2)
	rodadas(t, h, 1)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE webhooks SET primeira_falha_em = now() - interval '4 days' WHERE id = $1`, w.ID); err != nil {
		t.Fatal(err)
	}
	a3 := uuid.New()
	x.publicar(t, h, eventos.VendaCriada, a3)
	entregaTudo(t, h)

	got := x.obter(t, w.ID)
	motivo, _ := got["desligado_motivo"].(string)
	if got["situacao"] != "desligado" || !strings.Contains(motivo, "3 dias") || !strings.Contains(motivo, "Último erro: O destino respondeu HTTP 500.") {
		t.Fatalf("desligado com o motivo e o último erro: %v", got)
	}
	if got["canceladas"].(float64) != 3 {
		t.Fatalf("canceladas: %v", got["canceladas"])
	}

	avisos := avisosDoTipo(t, x.c, "webhook_desligado")
	if len(avisos) != 1 || !strings.Contains(avisos[0], "Último erro") || !strings.HasSuffix(avisos[0], "/configuracoes/webhooks/"+w.ID) {
		t.Fatalf("o administrador recebe um aviso: %q", avisos)
	}
	for _, segredo := range []string{w.Segredo, "segredo-no-caminho", rec.URL} {
		if strings.Contains(avisos[0], segredo) {
			t.Fatalf("o aviso não pode levar o endereço nem o segredo: %q", avisos[0])
		}
	}
	if a := avisosDoTipo(t, soUmaLoja, "webhook_desligado"); len(a) != 0 {
		t.Fatalf("quem não alcança todas as lojas não administra o webhook: %q", a)
	}
	if a := avisosDoTipo(t, semPerm, "webhook_desligado"); len(a) != 0 {
		t.Fatalf("sem permissão não recebe: %q", a)
	}
	if a := assuntosPara(h, x.email); len(a) != 0 {
		t.Fatalf("quem escolheu «na hora» não recebe o e-mail avulso: %q", a)
	}
	if err := h.app.Notificacoes.RodarEmail(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if a := assuntosPara(h, x.email); len(a) != 1 || !strings.Contains(a[0], "Webhook desativado") {
		t.Fatalf("um e-mail só, o do aviso: %q", a)
	}
	diretos := 0
	for _, assunto := range assuntosPara(h, "wh-umaloja@nitrous.test") {
		if strings.Contains(assunto, "desativado após falhas") {
			diretos++
		}
	}
	if diretos != 1 {
		t.Fatalf("o administrador de uma loja continua recebendo o e-mail direto: %q", assuntosPara(h, "wh-umaloja@nitrous.test"))
	}

	// desligado: não reenvia; religado, reenvia tudo uma vez, e quem foi cadastrado depois não recebe o que é antigo
	caminho := "/v1/webhooks/" + w.ID + "/reenviar-canceladas"
	expect(t, x.c.do("POST", caminho, nil), 409)
	expect(t, semPerm.do("POST", caminho, nil), 403)
	expect(t, soUmaLoja.do("POST", caminho, nil), 403)
	expect(t, x.c.do("POST", "/v1/webhooks/"+uuid.NewString()+"/reenviar-canceladas", nil), 404)
	novo := novoReceptor(t)
	x.criar(t, novo.URL, "venda.*")
	expect(t, x.c.do("POST", "/v1/webhooks/"+w.ID+"/religar", nil), 200)
	rec.responder(200)
	antes := len(rec.pedidos())
	r := x.c.do("POST", caminho, nil)
	expect(t, r, 200)
	if r.M()["reenviadas"].(float64) != 3 {
		t.Fatalf("reenviadas: %s", r.Body)
	}
	r = x.c.do("POST", caminho, nil)
	expect(t, r, 200)
	if r.M()["reenviadas"].(float64) != 0 {
		t.Fatalf("repetir não reenvia de novo: %s", r.Body)
	}
	entregaTudo(t, h)
	reqs := rec.pedidos()[antes:]
	if len(reqs) != 3 {
		t.Fatalf("esperava 3 reenvios, vieram %d", len(reqs))
	}
	esperados := map[string]bool{}
	for _, a := range []uuid.UUID{a1, a2, a3} {
		esperados[eventoIDDe(t, h, a, eventos.VendaCriada)] = true
	}
	for _, p := range reqs {
		if !esperados[p.H.Get("Nitrous-Event-Id")] {
			t.Fatalf("evento inesperado: %v", p.H)
		}
		delete(esperados, p.H.Get("Nitrous-Event-Id"))
	}
	if len(novo.pedidos()) != 0 {
		t.Fatalf("o webhook cadastrado depois não recebe os eventos antigos: %d", len(novo.pedidos()))
	}
	if got := x.obter(t, w.ID); got["canceladas"].(float64) != 0 || got["situacao"] != "ativo" {
		t.Fatalf("depois do reenvio: %v", got)
	}
	if len(avisosDoTipo(t, x.c, "webhook_desligado")) != 1 {
		t.Fatal("o aviso sai uma vez por desligamento")
	}
}

// O envio que estava no ar quando o webhook foi pausado não volta a «pendente»: fica cancelado e o reenvio em lote o manda.
func TestWebhookPausadoDuranteOEnvio(t *testing.T) {
	h := setup(t)
	x := novoCenarioWH(t, h, "Webhooks Pausa no Envio", 3)
	var mu sync.Mutex
	var pausar string // id do webhook a pausar no meio da próxima chamada
	status, pausa, recebidos := 500, 0, 0
	destino := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		id := pausar
		pausar = ""
		mu.Unlock()
		if id != "" { // fora da trava: a pausa não pode esperar o envio terminar
			r := x.c.do("POST", "/v1/webhooks/"+id+"/pausar", nil)
			mu.Lock()
			pausa = r.Status
			mu.Unlock()
		}
		mu.Lock()
		recebidos++
		s := status
		mu.Unlock()
		w.WriteHeader(s)
	}))
	t.Cleanup(destino.Close)
	w := x.criar(t, destino.URL, "venda.*")
	limpaEventos(t, h)
	h.app.Eventos.Cfg.Espera = func(int) time.Duration { return time.Hour }
	mu.Lock()
	pausar = w.ID
	mu.Unlock()
	x.publicar(t, h, eventos.VendaCriada, uuid.New())
	rodadas(t, h, 1)

	if pausa != 200 {
		t.Fatalf("pausar durante o envio: HTTP %d", pausa)
	}
	if got := x.obter(t, w.ID); got["canceladas"].(float64) != 1 {
		t.Fatalf("a entrega que estava no ar fica cancelada: %v", got)
	}
	expect(t, x.c.do("POST", "/v1/webhooks/"+w.ID+"/religar", nil), 200)
	mu.Lock()
	status = 200
	mu.Unlock()
	r := x.c.do("POST", "/v1/webhooks/"+w.ID+"/reenviar-canceladas", nil)
	expect(t, r, 200)
	if r.M()["reenviadas"].(float64) != 1 {
		t.Fatalf("reenviadas: %s", r.Body)
	}
	entregaTudo(t, h)
	mu.Lock()
	defer mu.Unlock()
	if recebidos != 2 {
		t.Fatalf("o destino recebe a tentativa e o reenvio: %d", recebidos)
	}
}

// Um reenvio que falha no meio (ao voltar o evento à fila, ou já na confirmação) não deixa entrega «pendente» sem evento:
// vale para o reenvio de uma entrega e para o de todas as canceladas.
func TestReenvioCortadoNaoPrendeEntrega(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioWH(t, h, "Webhooks Reenvio Cortado", 3)
	rec := novoReceptor(t)
	rec.responder(500)
	w := x.criar(t, rec.URL, "venda.*")
	limpaEventos(t, h)
	h.app.Eventos.Cfg.Espera = func(int) time.Duration { return time.Hour }
	x.publicar(t, h, eventos.VendaCriada, uuid.New())
	rodadas(t, h, 1)
	expect(t, x.c.do("POST", "/v1/webhooks/"+w.ID+"/pausar", nil), 200)
	// a nova tentativa marcada para daqui a uma hora vence já: pausado, não envia nada e o evento sai da fila
	h.sysExec(t, `UPDATE evento_entregas SET proxima_em = now() WHERE consumidor = 'webhooks' AND estado = 'pendente'`)
	entregaTudo(t, h)
	expect(t, x.c.do("POST", "/v1/webhooks/"+w.ID+"/religar", nil), 200)
	rec.responder(200)

	var entrega, evento uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT id, evento_id FROM webhook_entregas WHERE webhook_id = $1`, w.ID).Scan(&entrega, &evento); err != nil {
		t.Fatal(err)
	}
	estados := func() string {
		var linha, fila string
		if err := h.db.Sys.QueryRow(ctx, `SELECT d.estado, ee.estado FROM webhook_entregas d
			JOIN evento_entregas ee ON ee.evento_id = d.evento_id AND ee.consumidor = 'webhooks' WHERE d.id = $1`, entrega).Scan(&linha, &fila); err != nil {
			t.Fatal(err)
		}
		return linha + "/" + fila
	}
	caminhos := []string{"/v1/webhooks/" + w.ID + "/entregas/" + entrega.String() + "/reenviar", "/v1/webhooks/" + w.ID + "/reenviar-canceladas"}
	falhaCom := func(tabela, gatilho, quer string) {
		t.Helper()
		h.sysExec(t, `CREATE OR REPLACE FUNCTION teste_reenvio_cortado() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'falha de teste'; END $$`)
		for _, caminho := range caminhos {
			h.sysExec(t, gatilho)
			r := x.c.do("POST", caminho, nil)
			h.sysExec(t, `DROP TRIGGER teste_reenvio_cortado ON `+tabela)
			if r.Status < 400 {
				t.Fatalf("%s: a falha precisa chegar a quem pediu: %d %s", caminho, r.Status, r.Body)
			}
			if got := estados(); got != quer {
				t.Fatalf("%s: entrega/fila = %s, queria %s", caminho, got, quer)
			}
			// o evento que já tinha voltado à fila não envia nada: a entrega segue cancelada
			antes := len(rec.pedidos())
			rodadas(t, h, 1)
			if len(rec.pedidos()) != antes || estados() != "cancelada/entregue" {
				t.Fatalf("%s: depois da rodada: %s, envios %d", caminho, estados(), len(rec.pedidos())-antes)
			}
		}
	}
	t.Cleanup(func() {
		h.db.Sys.Exec(ctx, `DROP TRIGGER IF EXISTS teste_reenvio_cortado ON evento_entregas; DROP TRIGGER IF EXISTS teste_reenvio_cortado ON webhook_entregas; DROP FUNCTION IF EXISTS teste_reenvio_cortado()`)
	})
	// outra transação segura a linha da fila (o expurgo faz isso): o pedido desiste logo, nada muda e a resposta manda repetir
	trava, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = trava.Rollback(ctx) })
	if _, err := trava.Exec(ctx, `SELECT 1 FROM evento_entregas WHERE evento_id = $1 FOR UPDATE`, evento); err != nil {
		t.Fatal(err)
	}
	for _, caminho := range caminhos {
		inicio := time.Now()
		r := x.c.do("POST", caminho, nil)
		if r.Status != 503 || r.Header.Get("Retry-After") == "" || !strings.Contains(string(r.Body), "Tente novamente") {
			t.Fatalf("%s: fila ocupada responde «tente de novo»: %d %s", caminho, r.Status, r.Body)
		}
		if d := time.Since(inicio); d > 12*time.Second {
			t.Fatalf("%s: a espera é curta, não a padrão de 15 s: %s", caminho, d)
		}
		if got := estados(); got != "cancelada/entregue" {
			t.Fatalf("%s: entrega/fila = %s", caminho, got)
		}
	}
	if err := trava.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	// a fila recusa: nada foi gravado
	falhaCom("evento_entregas", `CREATE TRIGGER teste_reenvio_cortado BEFORE UPDATE ON evento_entregas FOR EACH ROW WHEN (NEW.evento_id = '`+evento.String()+`')
		EXECUTE FUNCTION teste_reenvio_cortado()`, "cancelada/entregue")
	// o corte vem na confirmação, depois de o evento voltar à fila
	falhaCom("webhook_entregas", `CREATE CONSTRAINT TRIGGER teste_reenvio_cortado AFTER UPDATE ON webhook_entregas DEFERRABLE INITIALLY DEFERRED
		FOR EACH ROW WHEN (NEW.id = '`+entrega.String()+`' AND NEW.estado = 'pendente') EXECUTE FUNCTION teste_reenvio_cortado()`, "cancelada/pendente")

	antes := len(rec.pedidos())
	r := x.c.do("POST", "/v1/webhooks/"+w.ID+"/reenviar-canceladas", nil)
	expect(t, r, 200)
	if r.M()["reenviadas"].(float64) != 1 {
		t.Fatalf("sem a falha, reenvia: %s", r.Body)
	}
	entregaTudo(t, h)
	if len(rec.pedidos()) != antes+1 || estados() != "entregue/entregue" {
		t.Fatalf("depois do reenvio: %s, envios %d", estados(), len(rec.pedidos())-antes)
	}
}

// O canal que recusa o acesso avisa quem conecta canais, uma vez só.
func TestCanalReconectarAvisaUmaVez(t *testing.T) {
	x := novoCenarioAmazon(t, "Canais Aviso Reconectar")
	conta := x.conectarAmazon(t, vendedorAmazon)
	limpaEventos(t, x.h)
	x.az.RevogarTokens()
	x.az.VencerAcessos()
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE mkt_credenciais SET expira_em = now() WHERE conta_id = $1`, conta); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := x.h.app.Canais.Credencial(context.Background(), x.tenant, conta); err == nil {
			t.Fatal("renovação recusada deveria dar erro")
		}
	}
	entregaTudo(t, x.h)
	a := avisosDoTipo(t, x.c, "integracao_reconectar")
	if len(a) != 1 || !strings.Contains(a[0], "Conecte novamente: Amazon") || !strings.HasSuffix(a[0], "/canais") {
		t.Fatalf("um aviso de reconexão: %q", a)
	}
}

// A integração que passa a «reconectar» avisa uma vez; o erro comum não avisa; Gmail e Outlook têm o aviso próprio do envio.
func TestIntegracaoReconectarAvisaUmaVez(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Integracoes Aviso")
	tid := tenantDe(t, h, email)
	limpaEventos(t, h)
	nova := func(provedor string) uuid.UUID {
		var id uuid.UUID
		if err := h.db.Sys.QueryRow(context.Background(), `INSERT INTO integracoes_conexoes (id, tenant_id, provedor, apelido, ambiente, estado)
			VALUES (gen_random_uuid(), $1, $2, 'Conta da loja', 'producao', 'conectada') RETURNING id`, tid, provedor).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	ctx := authctx.With(context.Background(), authctx.Principal{TenantID: tid, Nome: "Teste", Tipo: "sistema", Canal: "agendador"})
	mp, gm := nova("mp"), nova("gmail")
	h.app.Integracoes.MarcarErro(ctx, mp, "erro", "o serviço está fora")
	entregaTudo(t, h)
	if a := avisosDoTipo(t, c, "integracao_reconectar"); len(a) != 0 {
		t.Fatalf("erro comum não avisa: %q", a)
	}
	h.app.Integracoes.MarcarErro(ctx, mp, "reconectar", "credencial recusada")
	h.app.Integracoes.MarcarErro(ctx, mp, "reconectar", "credencial recusada")
	h.app.Integracoes.MarcarErro(ctx, gm, "reconectar", "revogada")
	entregaTudo(t, h)
	a := avisosDoTipo(t, c, "integracao_reconectar")
	if len(a) != 1 || !strings.Contains(a[0], "Mercado Pago (Conta da loja)") || !strings.HasSuffix(a[0], "/configuracoes/integracoes") {
		t.Fatalf("um aviso de reconexão: %q", a)
	}
}

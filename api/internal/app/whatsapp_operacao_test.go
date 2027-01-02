package app_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mail"
)

// WA-03: estado da conexão (webhook CONNECTION_UPDATE), avisos ao dono, painel de consumo e expurgo dos códigos antigos.

func setupWA03(t *testing.T) *harness {
	t.Helper()
	h := setupCfg(t, func(c *config.Config) {
		consoleCfg(c)
		c.WhatsAppInstancia, c.WhatsAppWebhookSegredo = "nitrous", segredoWebhook
		c.WhatsAppQuedaJanelaMin = 10 // o Load() põe o padrão; aqui o harness monta a config à mão
	})
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `TRUNCATE plataforma_auditoria, plataforma_sessoes, plataforma_metricas, plataforma_whatsapp_estado, plataforma_whatsapp_transicoes, plataforma_sino`); err != nil {
		t.Fatal(err)
	}
	h.app.Plataforma.Sincrono = true
	return h
}

func eventoConexao(instancia, estado string) map[string]any {
	return map[string]any{"event": "connection.update", "instance": instancia, "data": map[string]any{"instance": instancia, "state": estado, "statusReason": 200}}
}

func avisosWA(t *testing.T, h *harness) (n int, titulos []string) {
	t.Helper()
	rows, err := h.db.Sys.Query(context.Background(), `SELECT titulo FROM plataforma_sino ORDER BY criado_em, id`)
	if err != nil {
		t.Fatal(err)
	}
	titulos, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return len(titulos), titulos
}

func emailsWA(h *harness, trecho string) int {
	n := 0
	for _, m := range h.app.Mail.(*mail.Memoria).Todas() {
		if m.Para == emailDono && strings.Contains(m.Assunto, trecho) {
			n++
		}
	}
	return n
}

func TestWA03WebhookConexaoAutenticaEGrava(t *testing.T) {
	h := setupWA03(t)
	if st := webhook(t, h, "", eventoConexao("nitrous", "open")); st != 401 {
		t.Fatalf("sem credencial: %d", st)
	}
	if st := webhook(t, h, "outro-segredo-qualquer-com-mais-de-32-caracteres", eventoConexao("nitrous", "open")); st != 401 {
		t.Fatalf("segredo errado: %d", st)
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_whatsapp_estado`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("nada pode ser gravado sem credencial: %d %v", n, err)
	}
	if st := webhook(t, h, segredoWebhook, eventoConexao("nitrous", "open")); st != 204 {
		t.Fatalf("com segredo: %d", st)
	}
	var estado string
	var da, conectou bool
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT estado, da_plataforma, conectou_antes FROM plataforma_whatsapp_estado WHERE instancia = 'nitrous'`).Scan(&estado, &da, &conectou); err != nil || estado != "open" || !da || !conectou {
		t.Fatalf("estado gravado: %q %v %v %v", estado, da, conectou, err)
	}
	// só a instância da plataforma tem estado aqui: outra instância (sem canal de empresa) é ignorada; nome fora do padrão e estado desconhecido também
	webhook(t, h, segredoWebhook, eventoConexao("empresa-luxus", "open"))
	webhook(t, h, segredoWebhook, eventoConexao("nome inválido!", "open"))
	webhook(t, h, segredoWebhook, eventoConexao("nitrous", "refused"))
	rows, _ := h.db.Sys.Query(context.Background(), `SELECT instancia || ':' || da_plataforma::text || ':' || estado FROM plataforma_whatsapp_estado ORDER BY instancia`)
	got, _ := pgx.CollectRows(rows, pgx.RowTo[string])
	if strings.Join(got, ",") != "nitrous:true:open" {
		t.Fatalf("instâncias: %v", got)
	}
	// a rota de mensagens continua funcionando e um evento de mensagem não mexe no estado
	if st := webhook(t, h, segredoWebhook, eventoMsg(jidDe(celAt1), "ABC1", "oi", true)); st != 204 {
		t.Fatalf("mensagem: %d", st)
	}
}

func TestWA03WebhookSemSegredoResponde404(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { consoleCfg(c); c.WhatsAppInstancia = "nitrous" })
	if st := webhook(t, h, segredoWebhook, eventoConexao("nitrous", "close")); st != 404 {
		t.Fatalf("sem segredo configurado: %d", st)
	}
}

func TestWA03QuedaAvisaUmaVezEVoltou(t *testing.T) {
	h := setupWA03(t)
	enviar := func(inst, estado string) {
		t.Helper()
		if st := webhook(t, h, segredoWebhook, eventoConexao(inst, estado)); st != 204 {
			t.Fatalf("%s %s: %d", inst, estado, st)
		}
	}
	// pareando: nunca esteve conectado, então fechar não é «queda»
	enviar("nitrous", "connecting")
	enviar("nitrous", "close")
	enviar("nitrous", "connecting")
	if n, _ := avisosWA(t, h); n != 0 {
		t.Fatalf("pareamento não gera aviso: %d", n)
	}
	enviar("nitrous", "open")
	enviar("nitrous", "open") // reenvio do mesmo evento
	if n, _ := avisosWA(t, h); n != 0 || emailsWA(h, "reconectado") != 0 {
		t.Fatalf("conectar a primeira vez não gera aviso de «voltou»: %d", n)
	}
	// a queda: sino e e-mail, uma vez, mesmo com o reenvio do webhook e as tentativas de reconexão (close, connecting, close)
	enviar("nitrous", "close")
	enviar("nitrous", "close")
	enviar("nitrous", "connecting")
	enviar("nitrous", "close")
	n, titulos := avisosWA(t, h)
	if n != 1 || !strings.Contains(titulos[0], "desconectado") || emailsWA(h, "desconectado") != 1 {
		t.Fatalf("queda: avisos=%v emails=%d", titulos, emailsWA(h, "desconectado"))
	}
	var corpo string
	for _, m := range h.app.Mail.(*mail.Memoria).Todas() {
		if strings.Contains(m.Assunto, "desconectado") {
			corpo = m.Corpo
		}
	}
	if !strings.Contains(corpo, "desconectou") || strings.Contains(corpo, "55") {
		t.Fatalf("corpo do aviso: %q", corpo)
	}
	// instância de empresa que cai não avisa o dono da plataforma
	enviar("empresa-luxus", "open")
	enviar("empresa-luxus", "close")
	if n, _ := avisosWA(t, h); n != 1 {
		t.Fatalf("instância de empresa não gera aviso: %d", n)
	}
	// reconectou: «voltou» uma vez
	enviar("nitrous", "open")
	enviar("nitrous", "open")
	n, titulos = avisosWA(t, h)
	if n != 2 || !strings.Contains(titulos[1], "reconectado") || emailsWA(h, "reconectado") != 1 {
		t.Fatalf("voltou: avisos=%v emails=%d", titulos, emailsWA(h, "reconectado"))
	}
	// oscilação: nova queda logo depois (dentro da janela): nem sino nem e-mail se repetem, e o «voltou» dela também não sai
	enviar("nitrous", "close")
	enviar("nitrous", "open")
	n, _ = avisosWA(t, h)
	if n != 2 || emailsWA(h, "desconectado") != 1 || emailsWA(h, "reconectado") != 1 {
		t.Fatalf("oscilação: avisos=%d caiu=%d voltou=%d", n, emailsWA(h, "desconectado"), emailsWA(h, "reconectado"))
	}
	// passada a janela, a queda seguinte volta a mandar e-mail
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE plataforma_whatsapp_estado SET ultimo_aviso_queda_em = now() - interval '11 minutes' WHERE instancia = 'nitrous'`); err != nil {
		t.Fatal(err)
	}
	enviar("nitrous", "close")
	if n, _ := avisosWA(t, h); n != 3 || emailsWA(h, "desconectado") != 2 {
		t.Fatalf("depois da janela: avisos=%d emails=%d", n, emailsWA(h, "desconectado"))
	}
	var trans int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_whatsapp_transicoes WHERE instancia = 'nitrous'`).Scan(&trans); err != nil || trans < 8 {
		t.Fatalf("histórico de mudanças: %d %v", trans, err)
	}
}

func TestWA03QuedaSimultaneaAvisaUmaVez(t *testing.T) {
	h := setupWA03(t)
	webhook(t, h, segredoWebhook, eventoConexao("nitrous", "open"))
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			webhook(t, h, segredoWebhook, eventoConexao("nitrous", "close"))
		}()
	}
	wg.Wait()
	if n, _ := avisosWA(t, h); n != 1 || emailsWA(h, "desconectado") != 1 {
		t.Fatalf("avisos=%d emails=%d", n, emailsWA(h, "desconectado"))
	}
}

func TestWA03ConsoleSoDoDonoConsumoESino(t *testing.T) {
	h := setupWA03(t)
	outro, _ := h.empresa("Empresa Comum")
	dono := donoComDuasEtapas(t, h)
	rotas := []struct{ metodo, rota string }{{"GET", "/v1/plataforma/whatsapp-operacao"}, {"GET", "/v1/plataforma/sino"}, {"POST", "/v1/plataforma/sino/lidos"}}
	for _, r := range rotas {
		expect(t, h.anon().do(r.metodo, r.rota, nil), 401)
		expect(t, outro.do(r.metodo, r.rota, nil), 404)
	}
	// dados: uma queda, envios de códigos de dois dias e turnos do Assistente
	webhook(t, h, segredoWebhook, eventoConexao("nitrous", "open"))
	webhook(t, h, segredoWebhook, eventoConexao("nitrous", "close"))
	ctx := context.Background()
	var tenant, user uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id, id FROM users WHERE email = $1`, emailDono).Scan(&tenant, &user); err != nil {
		t.Fatal(err)
	}
	envio := func(fin, canal, status string, atras time.Duration) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO codigos_envios (id, tenant_id, user_id, finalidade, numero_hash, canal, provedor, status, criado_em) VALUES ($1,$2,$3,$4,'h',$5,'simulado',$6, now() - make_interval(secs => $7))`,
			uuid.Must(uuid.NewV7()), tenant, user, fin, canal, status, atras.Seconds()); err != nil {
			t.Fatal(err)
		}
	}
	envio("recuperar", "whatsapp", "enviado", time.Minute)
	envio("recuperar", "whatsapp", "enviado", time.Minute)
	envio("entrada", "whatsapp", "enviado", time.Minute)
	envio("entrada", "whatsapp", "falhou", time.Minute)
	envio("entrada", "email", "enviado", time.Minute)
	envio("confirmar", "whatsapp", "enviado", 49*time.Hour)
	turno := func(tipo string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO whatsapp_turnos (id, tenant_id, user_id, mensagem_id, tipo) VALUES ($1,$2,$3,$4,$5)`, uuid.Must(uuid.NewV7()), tenant, user, uuid.NewString(), tipo); err != nil {
			t.Fatal(err)
		}
	}
	turno("consulta")
	turno("consulta")
	turno("erro")

	var op struct {
		Plataforma struct {
			Estado, Situacao string
			EmQueda          bool `json:"em_queda"`
		}
		Hoje, Total struct {
			CodigosWhats, CodigosEmail, Recuperacao, SegundoFator, Confirmacao, Falhas, Recebidas, Respondidas int
		}
		Dias []struct{ Dia string }
	}
	r := dono.do("GET", "/v1/plataforma/whatsapp-operacao", nil)
	expect(t, r, 200)
	r.JSON(&op)
	// os campos usam nomes com «_»: confere a leitura crua também
	m := r.M()
	hoje := m["hoje"].(map[string]any)
	pegar := func(k string) int { return int(hoje[k].(float64)) }
	if op.Plataforma.Estado != "close" || op.Plataforma.Situacao != "desconectado" || !op.Plataforma.EmQueda || len(op.Dias) != 14 {
		t.Fatalf("estado: %s", r.Body)
	}
	if pegar("codigos_whatsapp") != 3 || pegar("codigos_email") != 1 || pegar("recuperacao") != 2 || pegar("segundo_fator") != 2 || pegar("falhas") != 1 || pegar("recebidas") != 3 || pegar("respondidas") != 2 {
		t.Fatalf("hoje: %v", hoje)
	}
	total := m["total_periodo"].(map[string]any)
	if int(total["codigos_whatsapp"].(float64)) != 4 || int(total["confirmacao"].(float64)) != 1 {
		t.Fatalf("total: %v", total)
	}
	if ao, ok := m["ao_vivo"]; ok && ao == nil {
		t.Fatal("ao_vivo")
	}
	if strings.Contains(string(r.Body), "numero_hash") {
		t.Fatalf("o painel não pode expor o hash do destino: %s", r.Body)
	}

	// o sino: uma queda não lida, depois lida
	a := dono.do("GET", "/v1/plataforma/sino", nil)
	expect(t, a, 200)
	if int(a.M()["nao_lidos"].(float64)) != 1 || len(a.M()["itens"].([]any)) != 1 {
		t.Fatalf("avisos: %s", a.Body)
	}
	l := dono.do("POST", "/v1/plataforma/sino/lidos", nil)
	expect(t, l, 200)
	if int(l.M()["nao_lidos"].(float64)) != 0 || len(l.M()["itens"].([]any)) != 1 {
		t.Fatalf("lidos: %s", l.Body)
	}
}

func TestWA03ExpurgoDosCodigosAntigos(t *testing.T) {
	h := setupWA03(t)
	ctx := context.Background()
	_, _ = h.empresa("Empresa A")
	_, _ = h.empresa("Empresa B")
	rows, err := h.db.Sys.Query(ctx, `SELECT DISTINCT ON (tenant_id) tenant_id, id FROM users ORDER BY tenant_id, id`)
	if err != nil {
		t.Fatal(err)
	}
	type par struct{ t, u uuid.UUID }
	var ps []par
	for rows.Next() {
		var p par
		if err := rows.Scan(&p.t, &p.u); err != nil {
			t.Fatal(err)
		}
		ps = append(ps, p)
	}
	rows.Close()
	if len(ps) != 2 {
		t.Fatalf("empresas: %d", len(ps))
	}
	for _, p := range ps {
		for _, dias := range []int{1, 31, 45} {
			if _, err := h.db.Sys.Exec(ctx, `INSERT INTO codigos_envios (id, tenant_id, user_id, finalidade, numero_hash, canal, provedor, status, criado_em) VALUES ($1,$2,$3,'entrada','h','email','email','enviado', now() - make_interval(days => $4))`,
				uuid.Must(uuid.NewV7()), p.t, p.u, dias); err != nil {
				t.Fatal(err)
			}
			if _, err := h.db.Sys.Exec(ctx, `INSERT INTO codigos_verificacao (id, tenant_id, user_id, finalidade, canal, hash, expira_em, criado_em) VALUES ($1,$2,$3,'entrada','email','x', now(), now() - make_interval(days => $4))`,
				uuid.Must(uuid.NewV7()), p.t, p.u, dias); err != nil {
				t.Fatal(err)
			}
		}
	}
	// guarda de segurança: menos de 2 dias é recusado e nada é apagado
	if _, _, err := h.app.Plataforma.PurgarCodigos(ctx, 1); err == nil {
		t.Fatal("o expurgo não pode aceitar menos de 2 dias")
	}
	cod, env, err := h.app.Plataforma.PurgarCodigos(ctx, 30)
	if err != nil || cod != 4 || env != 4 {
		t.Fatalf("expurgo: códigos=%d envios=%d err=%v", cod, env, err)
	}
	var restam int
	if err := h.db.Sys.QueryRow(ctx, `SELECT (SELECT count(*) FROM codigos_envios) + (SELECT count(*) FROM codigos_verificacao)`).Scan(&restam); err != nil || restam != 4 {
		t.Fatalf("restaram %d (esperado 4: só os de 1 dia)", restam)
	}
	// segunda rodada não apaga mais nada
	if cod, env, _ = h.app.Plataforma.PurgarCodigos(ctx, 30); cod+env != 0 {
		t.Fatalf("segunda rodada: %d %d", cod, env)
	}
}

func TestWA03TetoDeInstancias(t *testing.T) {
	h := setupWA03(t)
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO plataforma_whatsapp_estado (instancia) SELECT 'inst-' || g FROM generate_series(1, 500) g`); err != nil {
		t.Fatal(err)
	}
	// o webhook só repassa a instância da plataforma (as demais são ignoradas na rota); o teto vale no registro, que é o que se testa aqui
	h.app.Plataforma.RegistrarConexao(ctx, "inst-nova", "open")
	var n int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM plataforma_whatsapp_estado WHERE instancia = 'inst-nova'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("instância acima do teto foi gravada: %d %v", n, err)
	}
	// existente ainda atualiza e a da plataforma sempre entra
	h.app.Plataforma.RegistrarConexao(ctx, "inst-7", "open")
	h.app.Plataforma.RegistrarConexao(ctx, "nitrous", "open")
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM plataforma_whatsapp_estado WHERE (instancia = 'inst-7' AND estado = 'open') OR instancia = 'nitrous'`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("existente e plataforma: %d %v", n, err)
	}
}

func TestIsolamentoWA03TabelasDaPlataformaFechadasAoPapelDaAplicacao(t *testing.T) {
	h := setupWA03(t)
	ctx := context.Background()
	for _, tabela := range []string{"plataforma_whatsapp_estado", "plataforma_whatsapp_transicoes", "plataforma_sino"} {
		var tem bool
		if err := h.db.Sys.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = $1 AND column_name = 'tenant_id')`, tabela).Scan(&tem); err != nil || tem {
			t.Fatalf("%s não deve ter tenant_id (%v)", tabela, err)
		}
		if err := h.api.AppTx(ctx, func(tx pgx.Tx) error { _, e := tx.Exec(ctx, `SELECT * FROM `+tabela); return e }); err == nil {
			t.Fatalf("%s: o papel da aplicação leu a tabela da plataforma", tabela)
		}
	}
	for _, fn := range []string{"app_console_codigos_consumo(integer)", "app_console_whatsapp_turnos(integer)"} {
		var app bool
		if err := h.db.Sys.QueryRow(ctx, `SELECT has_function_privilege('nitrous_app', $1, 'EXECUTE')`, fn).Scan(&app); err != nil || app {
			t.Fatalf("%s aberta ao nitrous_app (%v)", fn, err)
		}
	}
}
